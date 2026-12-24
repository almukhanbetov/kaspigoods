-- KASPIGOODS STAGE 04: универсальный классификатор характеристик.
--  * лицензия и область использования источников (Google Product Taxonomy — только разработка и сопоставление);
--  * справочники синонимов категорий, характеристик и значений (ru/kk/en);
--  * переводы групп характеристик; статусы proposed/confirmed у характеристик и привязок;
--  * внешний слой характеристик (external_attributes / external_attribute_values) и их сопоставление;
--  * классы данных характеристик: confirmed / imported / demo.

-- +goose Up

-- ---------- источники: лицензия и область использования ----------
ALTER TABLE data_sources
  ADD COLUMN license_status text NOT NULL DEFAULT 'not_stated'
    CHECK (license_status IN ('verified','not_required','not_stated','restricted')),
  ADD COLUMN usage_scope text NOT NULL DEFAULT 'development'
    CHECK (usage_scope IN ('production','development','demo'));
UPDATE data_sources SET license_status = 'not_required', usage_scope = 'production' WHERE code IN ('system','reference');
UPDATE data_sources SET license_status = 'not_required', usage_scope = 'demo' WHERE is_demo;
UPDATE data_sources SET license_status = 'not_stated', usage_scope = 'production' WHERE code = 'kaspi_api';
UPDATE data_sources SET license_status = 'not_stated', usage_scope = 'development',
       config = config || '{"purpose": "external classifier for development and matching; not an approved commercial classifier"}'
 WHERE code = 'google_product_taxonomy';
ALTER TABLE data_sources ADD CONSTRAINT data_sources_demo_scope CHECK (NOT is_demo OR usage_scope = 'demo');
COMMENT ON COLUMN data_sources.license_status IS
  'Условия использования: verified — проверены; not_required — собственные/стандартные данные; not_stated — не указаны источником; restricted — ограничены';
COMMENT ON COLUMN data_sources.usage_scope IS
  'production — данные могут считаться утверждёнными после проверки оператором; development — только разработка и сопоставление; demo — демонстрация';

INSERT INTO data_sources (code, name, kind, is_demo, is_authorized, license_status, usage_scope, license_notes, config) VALUES
  ('kaspigoods_core', 'KASPIGOODS — редакционный базовый набор (НЕ данные Kaspi)', 'manual', false, true,
   'not_required', 'production',
   'Собственные решения KASPIGOODS: базовые характеристики и синонимы. Требуют подтверждения оператором. Не получены от Kaspi.',
   '{"hierarchy": true}');

-- Класс данных категории: подтверждённая категория источника без проверенной лицензии — license_pending, а не real.
CREATE OR REPLACE VIEW category_data_classes AS
SELECT c.id AS category_id,
       CASE WHEN s.is_demo THEN 'demo'
            WHEN c.is_system THEN 'system'
            WHEN c.placement_status <> 'confirmed' THEN 'unconfirmed'
            WHEN s.usage_scope <> 'production' OR s.license_status NOT IN ('verified', 'not_required') THEN 'license_pending'
            ELSE 'real' END AS data_class,
       s.code AS source_code
FROM categories c JOIN data_sources s ON s.id = c.data_source_id;
COMMENT ON VIEW category_data_classes IS
  'Класс данных категории: real / license_pending (подтверждена, но лицензия источника не проверена) / unconfirmed / demo / system';

-- ---------- синонимы ----------
-- +goose StatementBegin
DO $$
DECLARE t record;
BEGIN
  FOR t IN SELECT * FROM (VALUES ('category_synonyms', 'category_id', 'categories'),
                                 ('attribute_synonyms', 'attribute_id', 'attributes'),
                                 ('attribute_option_synonyms', 'option_id', 'attribute_options')) v(tbl, fk, ref)
  LOOP
    EXECUTE format($f$
      CREATE TABLE %1$I (
        id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
        %2$I             bigint NOT NULL REFERENCES %3$I(id) ON DELETE CASCADE,
        locale           varchar(8) NOT NULL REFERENCES languages(code),
        term             text NOT NULL CHECK (length(btrim(term)) > 0),
        term_normalized  text GENERATED ALWAYS AS (catalog_normalize_title(term)) STORED,
        kind             text NOT NULL DEFAULT 'synonym'
                         CHECK (kind IN ('synonym','abbreviation','misspelling','search_term','former_name','supplier_term')),
        translation_method text NOT NULL DEFAULT 'manual' CHECK (translation_method IN ('source','manual','machine')),
        translation_provider text,
        review_status    text NOT NULL DEFAULT 'unreviewed' CHECK (review_status IN ('unreviewed','approved','rejected')),
        reviewed_by      text,
        reviewed_at      timestamptz,
        data_source_id   bigint NOT NULL REFERENCES data_sources(id),
        created_by       text,
        created_at       timestamptz NOT NULL DEFAULT now(),
        updated_at       timestamptz NOT NULL DEFAULT now(),
        CONSTRAINT %1$s_uq UNIQUE (%2$I, locale, term_normalized),
        CONSTRAINT %1$s_norm_present CHECK (term_normalized IS NOT NULL),
        CHECK (translation_method <> 'machine' OR translation_provider IS NOT NULL),
        CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL))
      )$f$, t.tbl, t.fk, t.ref);
    EXECUTE format('CREATE INDEX %1$s_term_idx ON %1$I (term_normalized, locale)', t.tbl);
    EXECUTE format('CREATE INDEX %1$s_term_trgm ON %1$I USING gin (term_normalized gin_trgm_ops)', t.tbl);
    EXECUTE format('CREATE INDEX %1$s_source_idx ON %1$I (data_source_id)', t.tbl);
    EXECUTE format('CREATE TRIGGER %1$s_updated_at BEFORE UPDATE ON %1$I FOR EACH ROW EXECUTE FUNCTION set_updated_at()', t.tbl);
    EXECUTE format('CREATE TRIGGER %1$s_audit AFTER INSERT OR UPDATE OR DELETE ON %1$I FOR EACH ROW EXECUTE FUNCTION catalog_audit()', t.tbl);
  END LOOP;
END $$;
-- +goose StatementEnd
COMMENT ON TABLE category_synonyms IS 'Синонимы, сокращения и поисковые формы названий категорий (ru/kk/en) для поиска и сопоставления';
COMMENT ON TABLE attribute_synonyms IS 'Синонимы названий характеристик (в т.ч. термины поставщиков) для сопоставления и поиска';
COMMENT ON TABLE attribute_option_synonyms IS 'Синонимы значений справочных характеристик («чёрный» = «black» = «қара»)';

ALTER TABLE category_external_mappings DROP CONSTRAINT category_external_mappings_match_method_check;
ALTER TABLE category_external_mappings ADD CONSTRAINT category_external_mappings_match_method_check
  CHECK (match_method IN ('one_to_one_import','source_hierarchy','exact_code','exact_title','normalized_title',
                          'synonym','fuzzy_title','parent_path','attribute_overlap','manual'));

-- ---------- переводы групп характеристик ----------
CREATE TABLE attribute_group_translations (
  group_id              bigint REFERENCES attribute_groups(id) ON DELETE CASCADE,
  locale                varchar(8) REFERENCES languages(code),
  name                  text NOT NULL CHECK (length(btrim(name)) > 0),
  translation_method    text NOT NULL DEFAULT 'source' CHECK (translation_method IN ('source','manual','machine')),
  translation_provider  text,
  translated_from       varchar(8) REFERENCES languages(code),
  review_status         text NOT NULL DEFAULT 'unreviewed' CHECK (review_status IN ('unreviewed','approved','rejected')),
  reviewed_by           text,
  reviewed_at           timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_id, locale),
  CHECK (translation_method <> 'machine' OR (translation_provider IS NOT NULL AND translated_from IS NOT NULL)),
  CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
  CHECK (translated_from IS DISTINCT FROM locale)
);
CREATE INDEX attribute_group_translations_review_idx ON attribute_group_translations (review_status) WHERE review_status = 'unreviewed';
CREATE INDEX attribute_group_translations_from_idx ON attribute_group_translations (translated_from) WHERE translated_from IS NOT NULL;
CREATE INDEX attribute_group_translations_locale_idx ON attribute_group_translations (locale);
CREATE TRIGGER attribute_group_translations_updated_at BEFORE UPDATE ON attribute_group_translations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
-- перенос существующих названий групп (jsonb names) в таблицу переводов; машинные — по метке seed
INSERT INTO attribute_group_translations (group_id, locale, name, translation_method, translation_provider, translated_from)
SELECT g.id, n.key, n.value,
       CASE WHEN n.key = 'ru' THEN 'source' ELSE 'machine' END,
       CASE WHEN n.key = 'ru' THEN NULL ELSE 'kaspigoods-demo-seed' END,
       CASE WHEN n.key = 'ru' THEN NULL ELSE 'ru' END
FROM attribute_groups g CROSS JOIN LATERAL jsonb_each_text(g.names) n
WHERE n.key IN ('ru','kk','en') AND btrim(n.value) <> '';
COMMENT ON TABLE attribute_group_translations IS 'Названия групп характеристик по языкам с методом перевода и статусом проверки';

-- ---------- статусы характеристик и привязок ----------
ALTER TABLE attributes
  ADD COLUMN status text NOT NULL DEFAULT 'confirmed' CHECK (status IN ('proposed','confirmed','deprecated')),
  ADD COLUMN confirmed_by text,
  ADD COLUMN confirmed_at timestamptz;
ALTER TABLE category_attributes
  ADD COLUMN status text NOT NULL DEFAULT 'confirmed' CHECK (status IN ('proposed','confirmed')),
  ADD COLUMN confirmed_by text,
  ADD COLUMN confirmed_at timestamptz;
CREATE INDEX attributes_status_idx ON attributes (status) WHERE status <> 'confirmed';
CREATE INDEX category_attributes_status_idx ON category_attributes (status) WHERE status <> 'confirmed';
COMMENT ON COLUMN attributes.status IS 'proposed — импортирована/создана автоматически, ждёт оператора; confirmed — подтверждена; deprecated — выведена';
COMMENT ON COLUMN category_attributes.status IS 'proposed — привязка из импорта, синхронизируется с источником; confirmed — подтверждена оператором, импортом не меняется';

CREATE VIEW attribute_data_classes AS
SELECT a.id AS attribute_id,
       CASE WHEN s.is_demo THEN 'demo'
            WHEN a.status = 'deprecated' THEN 'deprecated'
            WHEN a.status = 'confirmed' THEN 'confirmed'
            ELSE 'imported' END AS data_class,
       s.code AS source_code
FROM attributes a JOIN data_sources s ON s.id = a.data_source_id;
COMMENT ON VIEW attribute_data_classes IS 'Класс данных характеристики: confirmed / imported (не подтверждена) / demo / deprecated';

-- ---------- распознавание единиц ----------
-- Код, символ или название (с учётом словоформ) → unit_id. Неоднозначность («г» = грамм или год) → NULL.
-- +goose StatementBegin
CREATE FUNCTION catalog_resolve_unit(p text) RETURNS bigint LANGUAGE sql STABLE PARALLEL SAFE AS $$
  WITH q AS (SELECT lower(btrim(p)) AS raw, rtrim(lower(btrim(p)), '.') AS bare),
  exact AS (
    SELECT DISTINCT u.id FROM units u, q
    WHERE q.raw <> '' AND (lower(u.code) = q.raw
       OR EXISTS (SELECT 1 FROM jsonb_each_text(u.symbols) s WHERE lower(s.value) = q.raw))
  ), loose AS (
    SELECT DISTINCT u.id FROM units u, q
    WHERE q.bare <> '' AND (lower(u.code) = q.bare
       OR EXISTS (SELECT 1 FROM jsonb_each_text(u.symbols) s WHERE rtrim(lower(s.value), '.') = q.bare)
       OR EXISTS (SELECT 1 FROM jsonb_each_text(u.names) n
                  WHERE catalog_stem_title(n.value, n.key) = catalog_stem_title(q.bare, n.key)))
  )
  SELECT CASE WHEN (SELECT count(*) FROM exact) = 1 THEN (SELECT id FROM exact)
              WHEN (SELECT count(*) FROM exact) = 0 AND (SELECT count(*) FROM loose) = 1 THEN (SELECT id FROM loose) END
$$;
-- +goose StatementEnd
COMMENT ON FUNCTION catalog_resolve_unit(text) IS 'Единица по коду, символу или названию (ru/kk/en); NULL, если не найдена или неоднозначна';

-- ---------- внешний слой характеристик ----------
CREATE TABLE external_attributes (
  id                      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id          bigint NOT NULL REFERENCES data_sources(id),
  external_code           text NOT NULL CHECK (length(btrim(external_code)) > 0),
  names                   jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(names) = 'object'),
  descriptions            jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(descriptions) = 'object'),
  group_code              text,
  group_names             jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(group_names) = 'object'),
  data_type_raw           text NOT NULL,
  data_type               text NOT NULL CHECK (data_type IN ('string','integer','decimal','boolean','enum','multi_enum','date','range')),
  is_multiple             boolean NOT NULL DEFAULT false,
  unit_raw                text,
  unit_id                 bigint REFERENCES units(id),
  sort_order              integer NOT NULL DEFAULT 0,
  extra                   jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(extra) = 'object'),
  payload_sha256          bytea CHECK (octet_length(payload_sha256) = 32),
  raw_import_record_id    bigint REFERENCES raw_import_records(id) ON DELETE SET NULL,
  last_import_job_id      bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  is_present_in_source    boolean NOT NULL DEFAULT true,
  first_seen_at           timestamptz NOT NULL DEFAULT now(),
  last_seen_at            timestamptz NOT NULL DEFAULT now(),
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT external_attributes_uq UNIQUE (data_source_id, external_code),
  CONSTRAINT external_attributes_multi_enum CHECK (data_type <> 'multi_enum' OR is_multiple),
  CONSTRAINT external_attributes_unit_raw CHECK (unit_id IS NULL OR unit_raw IS NOT NULL)
);
CREATE INDEX external_attributes_unit_idx ON external_attributes (unit_id) WHERE unit_id IS NOT NULL;
CREATE INDEX external_attributes_raw_idx ON external_attributes (raw_import_record_id) WHERE raw_import_record_id IS NOT NULL;
CREATE INDEX external_attributes_job_idx ON external_attributes (last_import_job_id) WHERE last_import_job_id IS NOT NULL;
CREATE INDEX external_attributes_name_ru_trgm ON external_attributes USING gin (catalog_normalize_title(names->>'ru') gin_trgm_ops);
CREATE TRIGGER external_attributes_updated_at BEFORE UPDATE ON external_attributes FOR EACH ROW EXECUTE FUNCTION set_updated_at();
COMMENT ON TABLE external_attributes IS
  'Характеристики внешних источников как есть (Kaspi, поставщики, маркетплейсы, файлы): одна строка на код характеристики источника';
COMMENT ON COLUMN external_attributes.data_type IS 'Тип, приведённый к типам KASPIGOODS (Kaspi: number→decimal, enum+multiValued→multi_enum)';

CREATE TABLE external_attribute_bindings (
  id                      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  external_attribute_id   bigint NOT NULL REFERENCES external_attributes(id) ON DELETE CASCADE,
  category_source_id      bigint NOT NULL REFERENCES data_sources(id),
  external_category_code  text NOT NULL,
  is_required             boolean NOT NULL DEFAULT false,
  is_filterable           boolean,
  is_variant              boolean NOT NULL DEFAULT false,
  is_excluded             boolean NOT NULL DEFAULT false,
  sort_order              integer NOT NULL DEFAULT 0,
  is_present_in_source    boolean NOT NULL DEFAULT true,
  last_import_job_id      bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT external_attribute_bindings_uq UNIQUE (external_attribute_id, category_source_id, external_category_code),
  CONSTRAINT external_attribute_bindings_category_fk FOREIGN KEY (category_source_id, external_category_code)
    REFERENCES external_categories (data_source_id, external_code),
  CHECK (NOT (is_excluded AND is_required))
);
CREATE INDEX external_attribute_bindings_category_idx ON external_attribute_bindings (category_source_id, external_category_code);
CREATE INDEX external_attribute_bindings_job_idx ON external_attribute_bindings (last_import_job_id) WHERE last_import_job_id IS NOT NULL;
CREATE TRIGGER external_attribute_bindings_updated_at BEFORE UPDATE ON external_attribute_bindings FOR EACH ROW EXECUTE FUNCTION set_updated_at();
COMMENT ON TABLE external_attribute_bindings IS
  'Где действует характеристика источника: категория внешнего классификатора (того же или другого источника), обязательность, фильтр';

COMMENT ON COLUMN external_attributes.extra IS 'Прочие поля источника; derived_* — значения, вычисленные из кода, а не полученные от источника';

CREATE TABLE external_attribute_values (
  id                     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  external_attribute_id  bigint NOT NULL REFERENCES external_attributes(id) ON DELETE CASCADE,
  external_code          text NOT NULL CHECK (length(btrim(external_code)) > 0),
  names                  jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(names) = 'object'),
  sort_order             integer NOT NULL DEFAULT 0,
  option_id              bigint REFERENCES attribute_options(id) ON DELETE SET NULL,
  mapping_status         text NOT NULL DEFAULT 'unmapped' CHECK (mapping_status IN ('unmapped','proposed','confirmed','rejected')),
  match_method           text CHECK (match_method IN ('one_to_one_import','exact_code','exact_title','normalized_title','synonym','manual')),
  confidence             numeric(5,4) CHECK (confidence >= 0 AND confidence <= 1),
  is_present_in_source   boolean NOT NULL DEFAULT true,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT external_attribute_values_uq UNIQUE (external_attribute_id, external_code),
  CHECK ((mapping_status IN ('proposed','confirmed')) = (option_id IS NOT NULL))
);
CREATE INDEX external_attribute_values_option_idx ON external_attribute_values (option_id) WHERE option_id IS NOT NULL;
CREATE TRIGGER external_attribute_values_updated_at BEFORE UPDATE ON external_attribute_values FOR EACH ROW EXECUTE FUNCTION set_updated_at();
COMMENT ON TABLE external_attribute_values IS 'Значения справочных характеристик источника и их сопоставление с attribute_options';

CREATE TABLE attribute_external_mappings (
  id                     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  external_attribute_id  bigint NOT NULL REFERENCES external_attributes(id) ON DELETE CASCADE,
  attribute_id           bigint NOT NULL REFERENCES attributes(id) ON DELETE CASCADE,
  status                 text NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed','confirmed','rejected')),
  match_method           text NOT NULL CHECK (match_method IN ('one_to_one_import','exact_code','exact_title','normalized_title',
                         'synonym','fuzzy_title','code_label','manual')),
  confidence             numeric(5,4) CHECK (confidence >= 0 AND confidence <= 1),
  evidence               jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(evidence) = 'object'),
  value_transform        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(value_transform) = 'object'),
  confirmed_by           text,
  confirmed_at           timestamptz,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT attribute_external_mappings_uq UNIQUE (external_attribute_id, attribute_id),
  CHECK (status <> 'confirmed' OR (confirmed_by IS NOT NULL AND confirmed_at IS NOT NULL))
);
CREATE UNIQUE INDEX attribute_external_mappings_one_confirmed ON attribute_external_mappings (external_attribute_id) WHERE status = 'confirmed';
CREATE INDEX attribute_external_mappings_attr_idx ON attribute_external_mappings (attribute_id);
CREATE INDEX attribute_external_mappings_queue_idx ON attribute_external_mappings (status, confidence DESC) WHERE status = 'proposed';
CREATE TRIGGER attribute_external_mappings_updated_at BEFORE UPDATE ON attribute_external_mappings FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER attribute_external_mappings_audit AFTER INSERT OR UPDATE OR DELETE ON attribute_external_mappings
  FOR EACH ROW EXECUTE FUNCTION catalog_audit();
COMMENT ON TABLE attribute_external_mappings IS
  'Сопоставление характеристик источников с характеристиками KASPIGOODS: proposed (сопоставитель) → confirmed/rejected (оператор)';
COMMENT ON COLUMN attribute_external_mappings.value_transform IS 'Преобразование значений: {"from_unit_id": …} для пересчёта единиц';

-- Аудит изменения действий: подтверждение/отклонение для сопоставлений характеристик
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION catalog_audit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  o jsonb; n jsonb; diff jsonb; act text; eid bigint;
BEGIN
  IF TG_OP = 'INSERT' THEN
    n := to_jsonb(NEW); diff := n; act := 'insert'; eid := (n->>'id')::bigint;
  ELSIF TG_OP = 'DELETE' THEN
    o := to_jsonb(OLD); diff := o; act := 'delete'; eid := (o->>'id')::bigint;
  ELSE
    o := to_jsonb(OLD); n := to_jsonb(NEW); eid := (n->>'id')::bigint;
    SELECT jsonb_object_agg(k, jsonb_build_array(o->k, n->k)) INTO diff
    FROM jsonb_object_keys(n) k
    WHERE k NOT IN ('updated_at', 'version') AND (o->k) IS DISTINCT FROM (n->k);
    IF diff IS NULL THEN RETURN NULL; END IF;
    act := CASE
      WHEN TG_TABLE_NAME = 'categories' AND diff ? 'parent_id' THEN 'tree_move'
      WHEN TG_TABLE_NAME IN ('category_external_mappings','attribute_external_mappings') AND diff ? 'status' AND n->>'status' = 'confirmed' THEN 'mapping_confirm'
      WHEN TG_TABLE_NAME IN ('category_external_mappings','attribute_external_mappings') AND diff ? 'status' AND n->>'status' = 'rejected' THEN 'mapping_reject'
      WHEN diff ? 'status' THEN 'status_change'
      ELSE 'update' END;
  END IF;
  INSERT INTO catalog_audit_logs (actor_type, actor_id, action, entity_type, entity_id, import_job_id, changes)
  VALUES (coalesce(nullif(current_setting('kaspigoods.actor_type', true), ''), 'system'),
          nullif(current_setting('kaspigoods.actor_id', true), ''),
          act, TG_TABLE_NAME, eid,
          nullif(current_setting('kaspigoods.import_job_id', true), '')::bigint,
          diff);
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- ---------- сопоставление категорий по синонимам ----------
-- +goose StatementBegin
CREATE FUNCTION catalog_match_category_synonyms(p_source_id bigint, p_include_demo boolean DEFAULT false)
RETURNS integer LANGUAGE sql AS $$
  WITH ext AS (
    SELECT e.* FROM external_categories e
    WHERE e.data_source_id = p_source_id AND e.is_present_in_source
      AND NOT EXISTS (SELECT 1 FROM category_external_mappings m WHERE m.data_source_id = e.data_source_id
                      AND m.external_code = e.external_code AND m.status = 'confirmed' AND m.mapping_type = 'exact')
  ), cand AS (
    SELECT DISTINCT ON (e.external_code, sy.category_id)
           e.external_code, e.names, e.parent_code, e.path_codes, e.level, sy.category_id,
           jsonb_build_object('locale', n.key, 'external', n.value, 'synonym', sy.term, 'synonym_id', sy.id,
                              'synonym_review', sy.review_status) AS evidence
    FROM ext e
    CROSS JOIN LATERAL jsonb_each_text(e.names) n
    JOIN category_synonyms sy ON sy.locale = n.key AND sy.term_normalized = catalog_normalize_title(n.value)
         AND sy.review_status <> 'rejected'
    JOIN categories c ON c.id = sy.category_id AND c.is_active AND NOT c.is_system AND c.data_source_id <> p_source_id
    JOIN data_sources s ON s.id = c.data_source_id AND (p_include_demo OR NOT s.is_demo)
    ORDER BY e.external_code, sy.category_id, (sy.review_status = 'approved') DESC
  ), up AS (
    INSERT INTO category_external_mappings AS m (data_source_id, external_code, external_title, external_parent_code,
           external_path, external_level, category_id, mapping_type, status, match_method, confidence, evidence, last_seen_at)
    SELECT p_source_id, external_code, coalesce(names->>'ru', names->>'en'), parent_code,
           array_to_string(path_codes, ' > '), level, category_id, 'exact', 'proposed', 'synonym', 0.88, evidence, now()
    FROM cand
    ON CONFLICT (data_source_id, external_code, category_id) DO UPDATE
      SET match_method = 'synonym', confidence = 0.88, evidence = EXCLUDED.evidence, last_seen_at = now()
      WHERE m.status = 'proposed' AND coalesce(m.confidence, 0) < 0.88
    RETURNING 1
  )
  SELECT count(*)::int FROM up
$$;
-- +goose StatementEnd
COMMENT ON FUNCTION catalog_match_category_synonyms(bigint, boolean) IS
  'Предложения сопоставления категорий по справочнику синонимов (match_method = synonym, confidence 0.88)';

-- ---------- сопоставление характеристик ----------
-- Совместимость типов: одинаковые — 0; enum/multi_enum — −0.05; integer/decimal — −0.03; string↔enum — −0.15; иначе несовместимо.
-- +goose StatementBegin
CREATE FUNCTION catalog_attribute_type_penalty(a text, b text) RETURNS numeric LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE
    WHEN a = b THEN 0
    WHEN a IN ('enum','multi_enum') AND b IN ('enum','multi_enum') THEN 0.05
    WHEN a IN ('integer','decimal') AND b IN ('integer','decimal') THEN 0.03
    WHEN (a = 'string' AND b IN ('enum','multi_enum')) OR (b = 'string' AND a IN ('enum','multi_enum')) THEN 0.15
    WHEN a IN ('integer','decimal','range') AND b IN ('integer','decimal','range') THEN 0.10
  END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION catalog_match_external_attributes(
  p_source_id bigint, p_min_similarity real DEFAULT 0.5, p_top int DEFAULT 3, p_include_demo boolean DEFAULT false)
RETURNS integer LANGUAGE plpgsql AS $$
DECLARE v_count integer;
BEGIN
  PERFORM set_config('pg_trgm.similarity_threshold', p_min_similarity::text, true);
  CREATE TEMP TABLE IF NOT EXISTS _amatch_cand (external_attribute_id bigint, attribute_id bigint, method text,
    confidence numeric, evidence jsonb) ON COMMIT DROP;
  TRUNCATE _amatch_cand;
  CREATE TEMP TABLE IF NOT EXISTS _amatch_ext ON COMMIT DROP AS SELECT * FROM external_attributes WITH NO DATA;
  TRUNCATE _amatch_ext;
  INSERT INTO _amatch_ext
  SELECT e.* FROM external_attributes e
  WHERE e.data_source_id = p_source_id AND e.is_present_in_source
    AND NOT EXISTS (SELECT 1 FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'confirmed');

  CREATE TEMP TABLE IF NOT EXISTS _amatch_attr ON COMMIT DROP AS
    SELECT a.id, a.code, a.data_type, a.unit_id, a.data_source_id FROM attributes a WITH NO DATA;
  TRUNCATE _amatch_attr;
  INSERT INTO _amatch_attr
  SELECT a.id, a.code, a.data_type, a.unit_id, a.data_source_id FROM attributes a JOIN data_sources s ON s.id = a.data_source_id
  WHERE a.status <> 'deprecated' AND a.data_source_id <> p_source_id AND (p_include_demo OR NOT s.is_demo);

  -- 1. известный внешний ключ
  INSERT INTO _amatch_cand
  SELECT e.id, x.entity_id, 'exact_code', 1.0, jsonb_build_object('external_identifier', x.id)
  FROM _amatch_ext e JOIN external_identifiers x ON x.data_source_id = e.data_source_id AND x.entity_type = 'attribute'
   AND x.external_id = e.external_code;

  -- 2. названия: точное / нормализованное / основы слов / триграммы
  INSERT INTO _amatch_cand
  SELECT e.id, t.attribute_id,
         CASE WHEN lower(btrim(t.name)) = lower(btrim(n.value)) THEN 'exact_title'
              WHEN catalog_normalize_title(t.name) = catalog_normalize_title(n.value)
                OR catalog_stem_title(t.name, t.locale::text) = catalog_stem_title(n.value, n.key) THEN 'normalized_title'
              ELSE 'fuzzy_title' END,
         CASE WHEN lower(btrim(t.name)) = lower(btrim(n.value)) THEN 0.90
              WHEN catalog_normalize_title(t.name) = catalog_normalize_title(n.value) THEN 0.85
              WHEN catalog_stem_title(t.name, t.locale::text) = catalog_stem_title(n.value, n.key) THEN 0.82
              ELSE round((0.80 * similarity(catalog_normalize_title(t.name), catalog_normalize_title(n.value)))::numeric, 4) END,
         jsonb_build_object('locale', n.key, 'external', n.value, 'internal', t.name)
  FROM _amatch_ext e CROSS JOIN LATERAL jsonb_each_text(e.names) n
  JOIN attribute_translations t ON t.locale = n.key
   AND (catalog_normalize_title(t.name) % catalog_normalize_title(n.value)
        OR catalog_stem_title(t.name, t.locale::text) = catalog_stem_title(n.value, n.key))
  JOIN _amatch_attr a ON a.id = t.attribute_id;

  -- 3. синонимы характеристик
  INSERT INTO _amatch_cand
  SELECT e.id, sy.attribute_id, 'synonym', 0.88,
         jsonb_build_object('locale', n.key, 'external', n.value, 'synonym', sy.term, 'synonym_id', sy.id)
  FROM _amatch_ext e CROSS JOIN LATERAL jsonb_each_text(e.names) n
  JOIN attribute_synonyms sy ON sy.locale = n.key AND sy.term_normalized = catalog_normalize_title(n.value)
   AND sy.review_status <> 'rejected'
  JOIN _amatch_attr a ON a.id = sy.attribute_id;

  -- 4. метка из кода источника (у Kaspi нет названий): сходство с кодом и английским названием, пониженный вес
  INSERT INTO _amatch_cand
  SELECT e.id, a.id, 'code_label',
         round((0.60 * greatest(similarity(lower(e.extra->>'derived_code_label'), lower(a.code)),
                                coalesce(similarity(lower(e.extra->>'derived_code_label'), lower(t.name)), 0)))::numeric, 4),
         jsonb_build_object('derived_code_label', e.extra->>'derived_code_label', 'internal_code', a.code, 'derived', true)
  FROM _amatch_ext e
  JOIN _amatch_attr a ON true
  LEFT JOIN attribute_translations t ON t.attribute_id = a.id AND t.locale = 'en'
  WHERE e.names = '{}'::jsonb AND coalesce(e.extra->>'derived_code_label', '') <> ''
    AND (lower(e.extra->>'derived_code_label') % lower(a.code) OR lower(e.extra->>'derived_code_label') % lower(t.name));

  -- совместимость типов и единиц: несовместимые отбрасываются, близкие — штраф
  DELETE FROM _amatch_cand c USING _amatch_ext e, _amatch_attr a
  WHERE c.external_attribute_id = e.id AND c.attribute_id = a.id
    AND (catalog_attribute_type_penalty(e.data_type, a.data_type) IS NULL
         OR (e.unit_id IS NOT NULL AND a.unit_id IS NOT NULL
             AND (SELECT quantity FROM units WHERE id = e.unit_id) <> (SELECT quantity FROM units WHERE id = a.unit_id)));
  UPDATE _amatch_cand c SET confidence = greatest(c.confidence - catalog_attribute_type_penalty(e.data_type, a.data_type), 0),
         evidence = c.evidence || CASE WHEN e.data_type <> a.data_type
                      THEN jsonb_build_object('type_external', e.data_type, 'type_internal', a.data_type) ELSE '{}' END
  FROM _amatch_ext e, _amatch_attr a
  WHERE c.external_attribute_id = e.id AND c.attribute_id = a.id AND c.method <> 'exact_code';

  -- контекст категории: характеристика уже действует в сопоставленной внутренней категории → +0.08
  UPDATE _amatch_cand c SET confidence = least(c.confidence + 0.08, 0.99),
         evidence = c.evidence || jsonb_build_object('category_context', cm.category_id)
  FROM external_attribute_bindings b
  JOIN category_external_mappings cm ON cm.data_source_id = b.category_source_id AND cm.external_code = b.external_category_code
   AND cm.status = 'confirmed' AND cm.mapping_type = 'exact'
  WHERE c.external_attribute_id = b.external_attribute_id AND c.method <> 'exact_code'
    AND EXISTS (SELECT 1 FROM category_effective_attributes ea WHERE ea.category_id = cm.category_id AND ea.attribute_id = c.attribute_id);

  WITH best AS (
    SELECT DISTINCT ON (external_attribute_id, attribute_id) * FROM _amatch_cand
    ORDER BY external_attribute_id, attribute_id, confidence DESC
  ), ranked AS (
    SELECT b.*, row_number() OVER (PARTITION BY external_attribute_id ORDER BY confidence DESC, attribute_id) AS rn FROM best b
  ), up AS (
    INSERT INTO attribute_external_mappings AS m (external_attribute_id, attribute_id, status, match_method, confidence, evidence,
           value_transform)
    SELECT r.external_attribute_id, r.attribute_id, 'proposed', r.method, r.confidence, r.evidence,
           CASE WHEN e.unit_id IS NOT NULL AND a.unit_id IS NOT NULL AND e.unit_id <> a.unit_id
                THEN jsonb_build_object('from_unit_id', e.unit_id, 'to_unit_id', a.unit_id) ELSE '{}' END
    FROM ranked r JOIN _amatch_ext e ON e.id = r.external_attribute_id JOIN _amatch_attr a ON a.id = r.attribute_id
    WHERE r.rn <= p_top AND r.confidence > 0
    ON CONFLICT (external_attribute_id, attribute_id) DO UPDATE
      SET match_method = EXCLUDED.match_method, confidence = EXCLUDED.confidence, evidence = EXCLUDED.evidence,
          value_transform = EXCLUDED.value_transform
      WHERE m.status = 'proposed'
    RETURNING 1
  )
  SELECT count(*) INTO v_count FROM up;
  RETURN v_count;
END $$;
-- +goose StatementEnd
COMMENT ON FUNCTION catalog_match_external_attributes(bigint, real, int, boolean) IS
  'Автосопоставление характеристик источника: exact_code, названия (точное/нормализованное/основы/триграммы), синонимы, метка кода; '
  'учитывает совместимость типов и единиц и контекст сопоставленной категории';

-- Значения справочных характеристик → опции подтверждённой характеристики.
-- Точное совпадение кода или названия — confirmed; нормализованное, по основам слов или синониму — proposed.
-- +goose StatementBegin
CREATE FUNCTION catalog_match_external_values(p_source_id bigint) RETURNS integer LANGUAGE sql AS $$
  WITH v AS (
    SELECT ev.id AS value_id, ev.external_code, ev.names, m.attribute_id
    FROM external_attribute_values ev
    JOIN external_attributes ea ON ea.id = ev.external_attribute_id AND ea.data_source_id = p_source_id
    JOIN attribute_external_mappings m ON m.external_attribute_id = ea.id AND m.status = 'confirmed'
    WHERE ev.mapping_status IN ('unmapped', 'proposed') AND ev.is_present_in_source
  ), cand AS (
    SELECT v.value_id, o.id AS option_id, 'exact_code' AS method, 1.0 AS conf
    FROM v JOIN attribute_options o ON o.attribute_id = v.attribute_id AND o.is_active AND lower(o.code) = lower(v.external_code)
    UNION ALL
    SELECT v.value_id, o.id, CASE WHEN lower(btrim(t.name)) = lower(btrim(n.value)) THEN 'exact_title' ELSE 'normalized_title' END,
           CASE WHEN lower(btrim(t.name)) = lower(btrim(n.value)) THEN 0.95
                WHEN catalog_normalize_title(t.name) = catalog_normalize_title(n.value) THEN 0.85 ELSE 0.80 END
    FROM v CROSS JOIN LATERAL jsonb_each_text(v.names) n
    JOIN attribute_options o ON o.attribute_id = v.attribute_id AND o.is_active
    JOIN attribute_option_translations t ON t.option_id = o.id AND t.locale = n.key
     AND (catalog_normalize_title(t.name) = catalog_normalize_title(n.value)
          OR catalog_stem_title(t.name, t.locale::text) = catalog_stem_title(n.value, n.key))
    UNION ALL
    SELECT v.value_id, o.id, 'synonym', 0.85
    FROM v CROSS JOIN LATERAL jsonb_each_text(v.names) n
    JOIN attribute_option_synonyms sy ON sy.locale = n.key AND sy.term_normalized = catalog_normalize_title(n.value)
     AND sy.review_status <> 'rejected'
    JOIN attribute_options o ON o.id = sy.option_id AND o.attribute_id = v.attribute_id AND o.is_active
  ), best AS (
    SELECT DISTINCT ON (value_id) * FROM cand ORDER BY value_id, conf DESC, option_id
  ), up AS (
    UPDATE external_attribute_values ev
    SET option_id = b.option_id, match_method = b.method, confidence = b.conf,
        mapping_status = CASE WHEN b.conf >= 0.95 THEN 'confirmed' ELSE 'proposed' END
    FROM best b WHERE ev.id = b.value_id
      AND (ev.option_id IS DISTINCT FROM b.option_id OR ev.mapping_status = 'unmapped')
    RETURNING 1
  )
  SELECT count(*)::int FROM up
$$;
-- +goose StatementEnd

-- ---------- индексы для сопоставления по названиям ----------
CREATE INDEX attribute_translations_norm_trgm ON attribute_translations USING gin (catalog_normalize_title(name) gin_trgm_ops);
CREATE INDEX attribute_translations_stem_idx ON attribute_translations (catalog_stem_title(name, locale::text));
CREATE INDEX attribute_option_translations_norm_idx ON attribute_option_translations (catalog_normalize_title(name));
CREATE INDEX attribute_option_translations_stem_idx ON attribute_option_translations (catalog_stem_title(name, locale::text));

-- ---------- права ----------
GRANT SELECT ON category_synonyms, attribute_synonyms, attribute_option_synonyms, attribute_group_translations,
  external_attributes, external_attribute_values, external_attribute_bindings, attribute_external_mappings,
  attribute_data_classes, category_data_classes TO kaspigoods_api;
GRANT SELECT, INSERT, UPDATE ON external_attributes, external_attribute_values, external_attribute_bindings,
  attribute_external_mappings, attribute_group_translations TO kaspigoods_importer;
GRANT SELECT, INSERT, UPDATE, DELETE ON category_synonyms, attribute_synonyms, attribute_option_synonyms TO kaspigoods_importer;
GRANT SELECT ON attribute_data_classes TO kaspigoods_importer;
GRANT EXECUTE ON FUNCTION catalog_resolve_unit(text), catalog_attribute_type_penalty(text, text) TO kaspigoods_api, kaspigoods_importer;
GRANT EXECUTE ON FUNCTION catalog_match_category_synonyms(bigint, boolean),
  catalog_match_external_attributes(bigint, real, int, boolean), catalog_match_external_values(bigint) TO kaspigoods_importer;

-- +goose Down
REVOKE ALL ON category_synonyms, attribute_synonyms, attribute_option_synonyms, attribute_group_translations,
  external_attributes, external_attribute_values, external_attribute_bindings, attribute_external_mappings, attribute_data_classes
  FROM kaspigoods_api, kaspigoods_importer;
DROP INDEX attribute_option_translations_stem_idx;
DROP INDEX attribute_option_translations_norm_idx;
DROP INDEX attribute_translations_stem_idx;
DROP INDEX attribute_translations_norm_trgm;
DROP FUNCTION catalog_match_external_values(bigint);
DROP FUNCTION catalog_match_external_attributes(bigint, real, int, boolean);
DROP FUNCTION catalog_attribute_type_penalty(text, text);
DROP FUNCTION catalog_match_category_synonyms(bigint, boolean);
DROP TABLE attribute_external_mappings;
DROP TABLE external_attribute_values;
DROP TABLE external_attribute_bindings;
DROP TABLE external_attributes;
DROP FUNCTION catalog_resolve_unit(text);
DROP VIEW attribute_data_classes;
ALTER TABLE category_attributes DROP COLUMN status, DROP COLUMN confirmed_by, DROP COLUMN confirmed_at;
ALTER TABLE attributes DROP COLUMN status, DROP COLUMN confirmed_by, DROP COLUMN confirmed_at;
DROP TABLE attribute_group_translations;
DELETE FROM category_external_mappings WHERE match_method = 'synonym';
ALTER TABLE category_external_mappings DROP CONSTRAINT category_external_mappings_match_method_check;
ALTER TABLE category_external_mappings ADD CONSTRAINT category_external_mappings_match_method_check
  CHECK (match_method IN ('one_to_one_import','source_hierarchy','exact_code','exact_title','normalized_title',
                          'fuzzy_title','parent_path','attribute_overlap','manual'));
DROP TABLE attribute_option_synonyms;
DROP TABLE attribute_synonyms;
DROP TABLE category_synonyms;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION catalog_audit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  o jsonb; n jsonb; diff jsonb; act text; eid bigint;
BEGIN
  IF TG_OP = 'INSERT' THEN
    n := to_jsonb(NEW); diff := n; act := 'insert'; eid := (n->>'id')::bigint;
  ELSIF TG_OP = 'DELETE' THEN
    o := to_jsonb(OLD); diff := o; act := 'delete'; eid := (o->>'id')::bigint;
  ELSE
    o := to_jsonb(OLD); n := to_jsonb(NEW); eid := (n->>'id')::bigint;
    SELECT jsonb_object_agg(k, jsonb_build_array(o->k, n->k)) INTO diff
    FROM jsonb_object_keys(n) k
    WHERE k NOT IN ('updated_at', 'version') AND (o->k) IS DISTINCT FROM (n->k);
    IF diff IS NULL THEN RETURN NULL; END IF;
    act := CASE
      WHEN TG_TABLE_NAME = 'categories' AND diff ? 'parent_id' THEN 'tree_move'
      WHEN TG_TABLE_NAME = 'category_external_mappings' AND diff ? 'status' AND n->>'status' = 'confirmed' THEN 'mapping_confirm'
      WHEN TG_TABLE_NAME = 'category_external_mappings' AND diff ? 'status' AND n->>'status' = 'rejected' THEN 'mapping_reject'
      WHEN diff ? 'status' THEN 'status_change'
      ELSE 'update' END;
  END IF;
  INSERT INTO catalog_audit_logs (actor_type, actor_id, action, entity_type, entity_id, import_job_id, changes)
  VALUES (coalesce(nullif(current_setting('kaspigoods.actor_type', true), ''), 'system'),
          nullif(current_setting('kaspigoods.actor_id', true), ''),
          act, TG_TABLE_NAME, eid,
          nullif(current_setting('kaspigoods.import_job_id', true), '')::bigint,
          diff);
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW category_data_classes AS
SELECT c.id AS category_id,
       CASE WHEN s.is_demo THEN 'demo'
            WHEN c.is_system THEN 'system'
            WHEN c.placement_status <> 'confirmed' THEN 'unconfirmed'
            ELSE 'real' END AS data_class,
       s.code AS source_code
FROM categories c JOIN data_sources s ON s.id = c.data_source_id;
DELETE FROM data_sources WHERE code = 'kaspigoods_core';
ALTER TABLE data_sources DROP CONSTRAINT data_sources_demo_scope;
UPDATE data_sources SET config = config - 'purpose' WHERE code = 'google_product_taxonomy';
ALTER TABLE data_sources DROP COLUMN usage_scope, DROP COLUMN license_status;
