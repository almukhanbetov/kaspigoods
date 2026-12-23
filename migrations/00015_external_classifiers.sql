-- KASPIGOODS STAGE 03: внешние классификаторы категорий, автоматическое сопоставление, классы данных.
--
-- external_categories — дерево внешнего источника «как есть» (Kaspi, Google Product Taxonomy, файлы поставщиков).
-- Внутреннее дерево (categories) строится из него только через сопоставление (category_external_mappings):
--   * подтверждённое 1:1 при «принятии» (adopt) внешнего узла как новой внутренней категории;
--   * предложенное сопоставителем (exact_code / exact_title / normalized_title / fuzzy_title / parent_path)
--     и подтверждённое оператором.

-- +goose Up
INSERT INTO data_sources (code, name, kind, base_url, is_demo, is_authorized, license_notes, config) VALUES
  ('google_product_taxonomy', 'Google Product Taxonomy', 'file_import',
   'https://www.google.com/basepages/producttype/', false, true,
   'Публично опубликована Google для классификации товаров (без авторизации). Условия повторного использования '
   'вне Google Merchant Center на странице загрузки не указаны — перед промышленным использованием требуется '
   'юридическая проверка. Языки: ru-RU, en-US (kk отсутствует).',
   '{"hierarchy": true, "license_status": "not_stated", "locales": ["ru", "en"]}'),
  ('kaspi_fixtures', 'Kaspi API — локальные фикстуры (ДЕМО, НЕ данные Kaspi)', 'demo', NULL, true, true,
   'Ответы API из data/raw/kaspi/fixtures/*.json для разработки без токена. Не являются данными Kaspi.',
   '{"hierarchy": false}');
UPDATE data_sources SET config = config || '{"hierarchy": false, "locales": ["ru"]}'::jsonb WHERE code = 'kaspi_api';

-- Нормализация названия для сопоставления: регистр, ё→е, пунктуация, союзы «и/and».
-- +goose StatementBegin
CREATE FUNCTION catalog_normalize_title(p text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT nullif(btrim(regexp_replace(
           regexp_replace(' ' || regexp_replace(translate(lower(p), 'ё', 'е'), '[^[:alnum:]]+', ' ', 'g') || ' ',
                          ' (и|and|или|or) ', ' ', 'g'),
           '\s+', ' ', 'g')), '')
$$;
-- +goose StatementEnd
COMMENT ON FUNCTION catalog_normalize_title(text) IS
  'Нормализованное название категории для сравнения: нижний регистр, ё→е, без пунктуации и союзов и/and/или/or';

CREATE INDEX category_translations_norm_trgm ON category_translations
  USING gin (catalog_normalize_title(name) gin_trgm_ops);

CREATE TABLE external_categories (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id        bigint NOT NULL REFERENCES data_sources(id),
  external_code         text NOT NULL CHECK (length(btrim(external_code)) > 0),
  parent_code           text,
  names                 jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(names) = 'object'),
  path_codes            text[] NOT NULL DEFAULT '{}',
  level                 smallint NOT NULL DEFAULT 0 CHECK (level >= 0),
  is_leaf               boolean NOT NULL DEFAULT true,
  sort_order            integer NOT NULL DEFAULT 0,
  extra                 jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(extra) = 'object'),
  payload_sha256        bytea CHECK (octet_length(payload_sha256) = 32),
  raw_import_record_id  bigint REFERENCES raw_import_records(id) ON DELETE SET NULL,
  last_import_job_id    bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  is_present_in_source  boolean NOT NULL DEFAULT true,
  first_seen_at         timestamptz NOT NULL DEFAULT now(),
  last_seen_at          timestamptz NOT NULL DEFAULT now(),
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT external_categories_code_uq UNIQUE (data_source_id, external_code),
  CONSTRAINT external_categories_not_self_parent CHECK (parent_code IS DISTINCT FROM external_code),
  CONSTRAINT external_categories_level_root CHECK ((parent_code IS NULL) = (level = 0)),
  CONSTRAINT external_categories_has_name CHECK (names <> '{}'::jsonb),
  CONSTRAINT external_categories_parent_fk FOREIGN KEY (data_source_id, parent_code)
    REFERENCES external_categories (data_source_id, external_code) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX external_categories_parent_idx ON external_categories (data_source_id, parent_code);
CREATE INDEX external_categories_raw_idx ON external_categories (raw_import_record_id) WHERE raw_import_record_id IS NOT NULL;
CREATE INDEX external_categories_job_idx ON external_categories (last_import_job_id) WHERE last_import_job_id IS NOT NULL;
CREATE INDEX external_categories_name_ru_trgm ON external_categories
  USING gin (catalog_normalize_title(names->>'ru') gin_trgm_ops);
CREATE TRIGGER external_categories_updated_at BEFORE UPDATE ON external_categories
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Циклы во внешнем дереве: проверка восхождением от изменённых строк (уровень оператора, один проход на пакет).
-- +goose StatementBegin
CREATE FUNCTION external_categories_cycle_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE v_code text; v_src bigint;
BEGIN
  WITH RECURSIVE up AS (
    SELECT n.data_source_id, n.external_code AS start, n.parent_code AS cur, 1 AS depth
    FROM new_rows n WHERE n.parent_code IS NOT NULL
    UNION ALL
    SELECT u.data_source_id, u.start, e.parent_code, u.depth + 1
    FROM up u JOIN external_categories e ON e.data_source_id = u.data_source_id AND e.external_code = u.cur
    WHERE e.parent_code IS NOT NULL AND u.cur <> u.start AND u.depth < 256
  )
  SELECT data_source_id, start INTO v_src, v_code FROM up WHERE cur = start OR depth >= 256 LIMIT 1;
  IF v_code IS NOT NULL THEN
    PERFORM catalog_raise('EXTERNAL_CATEGORY_CYCLE',
      format('external category %s (source %s) is its own ancestor', v_code, v_src));
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER external_categories_cycle_ins AFTER INSERT ON external_categories
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION external_categories_cycle_check();
CREATE TRIGGER external_categories_cycle_upd AFTER UPDATE ON external_categories
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION external_categories_cycle_check();

-- Существующие сопоставления получают узел внешнего классификатора, затем — внешний ключ на него.
INSERT INTO external_categories (data_source_id, external_code, parent_code, names, level, path_codes)
SELECT DISTINCT ON (m.data_source_id, m.external_code)
       m.data_source_id, m.external_code, NULL, jsonb_build_object('ru', coalesce(m.external_title, m.external_code)), 0,
       ARRAY[m.external_code]
FROM category_external_mappings m
ORDER BY m.data_source_id, m.external_code, m.id;
ALTER TABLE category_external_mappings
  ADD CONSTRAINT category_external_mappings_external_fk FOREIGN KEY (data_source_id, external_code)
  REFERENCES external_categories (data_source_id, external_code) ON DELETE CASCADE;
CREATE INDEX category_external_mappings_ext_idx ON category_external_mappings (data_source_id, external_code, status);

-- Класс данных категории: demo — демонстрационный источник; system — служебный узел;
-- unconfirmed — реальный источник, но размещение не подтверждено оператором; real — подтверждено.
CREATE VIEW category_data_classes AS
SELECT c.id AS category_id,
       CASE WHEN s.is_demo THEN 'demo'
            WHEN c.is_system THEN 'system'
            WHEN c.placement_status <> 'confirmed' THEN 'unconfirmed'
            ELSE 'real' END AS data_class,
       s.code AS source_code
FROM categories c JOIN data_sources s ON s.id = c.data_source_id;

-- Автоматическое сопоставление внешних категорий источника с внутренним деревом.
-- Создаёт/обновляет только proposed-строки; confirmed и rejected не трогает. Возвращает число предложений.
-- Кандидаты: активные несистемные категории других источников (demo — только при p_include_demo).
-- +goose StatementBegin
CREATE FUNCTION catalog_match_external_categories(
  p_source_id bigint, p_min_similarity real DEFAULT 0.45, p_top int DEFAULT 3, p_include_demo boolean DEFAULT false)
RETURNS integer LANGUAGE plpgsql AS $$
DECLARE v_count integer;
BEGIN
  PERFORM set_config('pg_trgm.similarity_threshold', p_min_similarity::text, true);

  CREATE TEMP TABLE IF NOT EXISTS _match_cand (
    external_code text, category_id bigint, method text, confidence numeric, evidence jsonb) ON COMMIT DROP;
  TRUNCATE _match_cand;

  -- внешние узлы без подтверждённого точного сопоставления
  CREATE TEMP TABLE IF NOT EXISTS _match_ext ON COMMIT DROP AS SELECT * FROM external_categories WITH NO DATA;
  TRUNCATE _match_ext;
  INSERT INTO _match_ext
  SELECT e.* FROM external_categories e
  WHERE e.data_source_id = p_source_id AND e.is_present_in_source
    AND NOT EXISTS (SELECT 1 FROM category_external_mappings m
                    WHERE m.data_source_id = e.data_source_id AND m.external_code = e.external_code
                      AND m.status = 'confirmed' AND m.mapping_type = 'exact');

  -- 1. точный внешний код, уже известный по external_identifiers
  INSERT INTO _match_cand
  SELECT e.external_code, x.entity_id, 'exact_code', 1.0, jsonb_build_object('external_identifier', x.id)
  FROM _match_ext e JOIN external_identifiers x
    ON x.data_source_id = e.data_source_id AND x.entity_type = 'category' AND x.external_id = e.external_code;

  -- 2–4. названия на каждом языке источника
  INSERT INTO _match_cand
  SELECT e.external_code, t.category_id,
         CASE WHEN lower(btrim(t.name)) = lower(btrim(n.value)) THEN 'exact_title'
              WHEN catalog_normalize_title(t.name) = catalog_normalize_title(n.value) THEN 'normalized_title'
              ELSE 'fuzzy_title' END,
         CASE WHEN lower(btrim(t.name)) = lower(btrim(n.value)) THEN 0.90
              WHEN catalog_normalize_title(t.name) = catalog_normalize_title(n.value) THEN 0.85
              ELSE round((0.80 * similarity(catalog_normalize_title(t.name), catalog_normalize_title(n.value)))::numeric, 4) END,
         jsonb_build_object('locale', n.key, 'external', n.value, 'internal', t.name,
                            'similarity', round(similarity(catalog_normalize_title(t.name), catalog_normalize_title(n.value))::numeric, 4))
  FROM _match_ext e
  CROSS JOIN LATERAL jsonb_each_text(e.names) n
  JOIN category_translations t
    ON t.locale = n.key AND catalog_normalize_title(t.name) % catalog_normalize_title(n.value)
  JOIN categories c ON c.id = t.category_id AND c.is_active AND NOT c.is_system AND c.data_source_id <> p_source_id
  JOIN data_sources s ON s.id = c.data_source_id AND (p_include_demo OR NOT s.is_demo);

  -- 5. совпадение пути: родитель внешнего узла уже сопоставлен с родителем (или предком) кандидата
  UPDATE _match_cand mc
  SET method = CASE WHEN mc.method IN ('exact_title','normalized_title') THEN 'parent_path' ELSE mc.method END,
      confidence = least(CASE WHEN mc.method IN ('exact_title','normalized_title') THEN 0.97 ELSE mc.confidence + 0.10 END, 0.99),
      evidence = mc.evidence || jsonb_build_object('parent_match', pm.category_id)
  FROM _match_ext e
  JOIN category_external_mappings pm
    ON pm.data_source_id = e.data_source_id AND pm.external_code = e.parent_code
   AND pm.status = 'confirmed' AND pm.mapping_type = 'exact'
  WHERE mc.external_code = e.external_code AND mc.method <> 'exact_code'
    AND EXISTS (SELECT 1 FROM category_closure cc
                WHERE cc.ancestor_id = pm.category_id AND cc.descendant_id = mc.category_id AND cc.depth >= 1);

  -- лучшие p_top кандидатов на внешний узел
  WITH best AS (
    SELECT DISTINCT ON (external_code, category_id) * FROM _match_cand
    ORDER BY external_code, category_id, confidence DESC
  ), ranked AS (
    SELECT b.*, row_number() OVER (PARTITION BY external_code ORDER BY confidence DESC, category_id) AS rn FROM best b
  ), up AS (
    INSERT INTO category_external_mappings AS m
      (data_source_id, external_code, external_title, external_parent_code, external_path, external_level,
       category_id, mapping_type, status, match_method, confidence, evidence, last_seen_at)
    SELECT p_source_id, r.external_code, coalesce(e.names->>'ru', e.names->>'en'), e.parent_code,
           array_to_string(e.path_codes, ' > '), e.level,
           r.category_id, 'exact', 'proposed', r.method, r.confidence, r.evidence, now()
    FROM ranked r JOIN _match_ext e ON e.external_code = r.external_code
    WHERE r.rn <= p_top
    ON CONFLICT (data_source_id, external_code, category_id) DO UPDATE
      SET match_method = EXCLUDED.match_method, confidence = EXCLUDED.confidence, evidence = EXCLUDED.evidence,
          external_title = EXCLUDED.external_title, external_parent_code = EXCLUDED.external_parent_code,
          external_path = EXCLUDED.external_path, external_level = EXCLUDED.external_level, last_seen_at = now()
      WHERE m.status = 'proposed'
    RETURNING 1
  )
  SELECT count(*) INTO v_count FROM up;
  RETURN v_count;
END $$;
-- +goose StatementEnd
COMMENT ON FUNCTION catalog_match_external_categories(bigint, real, int, boolean) IS
  'Автосопоставление узлов внешнего классификатора с внутренними категориями: создаёт proposed-сопоставления с confidence и evidence';

COMMENT ON TABLE external_categories IS
  'Узлы внешних классификаторов как есть (код, родитель, названия по языкам, путь); основа для сопоставления и принятия во внутреннее дерево';
COMMENT ON COLUMN external_categories.names IS 'Названия по языкам источника: {"ru": "...", "en": "...", "kk": "..."}';
COMMENT ON COLUMN external_categories.path_codes IS 'Коды предков от корня до узла включительно';
COMMENT ON COLUMN external_categories.is_present_in_source IS 'false — узел отсутствует в последней полной выгрузке источника';
COMMENT ON VIEW category_data_classes IS 'Класс данных категории: real / unconfirmed / demo / system';

GRANT SELECT ON external_categories, category_data_classes TO kaspigoods_api;
GRANT SELECT, INSERT, UPDATE ON external_categories TO kaspigoods_importer;
GRANT SELECT ON category_data_classes TO kaspigoods_importer;
GRANT EXECUTE ON FUNCTION catalog_normalize_title(text) TO kaspigoods_api, kaspigoods_importer;
GRANT EXECUTE ON FUNCTION catalog_match_external_categories(bigint, real, int, boolean) TO kaspigoods_importer;
GRANT EXECUTE ON FUNCTION external_categories_cycle_check() TO kaspigoods_importer;

-- +goose Down
REVOKE ALL ON external_categories, category_data_classes FROM kaspigoods_api, kaspigoods_importer;
DROP FUNCTION catalog_match_external_categories(bigint, real, int, boolean);
DROP VIEW category_data_classes;
DROP INDEX category_external_mappings_ext_idx;
ALTER TABLE category_external_mappings DROP CONSTRAINT category_external_mappings_external_fk;
DROP TABLE external_categories;
DROP FUNCTION external_categories_cycle_check();
DROP INDEX category_translations_norm_trgm;
DROP FUNCTION catalog_normalize_title(text);
UPDATE data_sources SET config = config - 'hierarchy' - 'locales' WHERE code = 'kaspi_api';
DELETE FROM data_sources WHERE code IN ('google_product_taxonomy', 'kaspi_fixtures');
