-- KASPIGOODS STAGE 03: сопоставление по основам слов (морфология ru/en через словари Snowball PostgreSQL).
-- Для kk словаря в PostgreSQL нет: используется конфигурация simple (без стемминга).

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION catalog_stem_title(p text, p_locale text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT nullif(array_to_string(tsvector_to_array(to_tsvector(
           CASE p_locale WHEN 'ru' THEN 'pg_catalog.russian' WHEN 'en' THEN 'pg_catalog.english'
                         ELSE 'pg_catalog.simple' END::regconfig,
           translate(lower(p), 'ё', 'е'))), ' '), '')
$$;
-- +goose StatementEnd
COMMENT ON FUNCTION catalog_stem_title(text, text) IS
  'Отсортированные основы слов названия (Snowball ru/en, simple для kk) без стоп-слов: сравнение с учётом словоформ';
CREATE INDEX category_translations_stem_idx ON category_translations (catalog_stem_title(name, locale::text));
GRANT EXECUTE ON FUNCTION catalog_stem_title(text, text) TO kaspigoods_api, kaspigoods_importer;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION catalog_match_external_categories(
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

  -- 4b. совпадение основ слов (Snowball: russian / english): «Корм для собак» = «Корма для собак»
  INSERT INTO _match_cand
  SELECT e.external_code, t.category_id, 'normalized_title', 0.82,
         jsonb_build_object('locale', n.key, 'external', n.value, 'internal', t.name, 'rule', 'stem',
                            'stem', catalog_stem_title(n.value, n.key))
  FROM _match_ext e
  CROSS JOIN LATERAL jsonb_each_text(e.names) n
  JOIN category_translations t
    ON t.locale = n.key AND catalog_stem_title(t.name, t.locale::text) = catalog_stem_title(n.value, n.key)
  JOIN categories c ON c.id = t.category_id AND c.is_active AND NOT c.is_system AND c.data_source_id <> p_source_id
  JOIN data_sources s ON s.id = c.data_source_id AND (p_include_demo OR NOT s.is_demo)
  WHERE catalog_stem_title(n.value, n.key) IS NOT NULL;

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

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION catalog_match_external_categories(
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
DROP INDEX category_translations_stem_idx;
DROP FUNCTION catalog_stem_title(text, text);
