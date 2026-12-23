-- KASPIGOODS: общие расширения, функции и справочники языков и источников данных.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- updated_at ведётся триггером (см. 00010)
-- +goose StatementBegin
CREATE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- Контрольная цифра GTIN (EAN-8, UPC-A, EAN-13, GTIN-14) по модулю 10.
-- NULL — проверка невозможна (например, UPC-E без развёртки).
-- +goose StatementBegin
CREATE FUNCTION gtin_is_valid(code text) RETURNS boolean
LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE AS $$
DECLARE
  s int := 0; d int; i int; n int;
BEGIN
  IF code IS NULL OR code !~ '^[0-9]+$' OR length(code) NOT IN (8, 12, 13, 14) THEN
    RETURN NULL;
  END IF;
  n := length(code);
  -- справа налево: первая после контрольной цифра имеет вес 3
  FOR i IN 1..n-1 LOOP
    d := substr(code, n - i, 1)::int;
    s := s + CASE WHEN i % 2 = 1 THEN d * 3 ELSE d END;
  END LOOP;
  RETURN (10 - s % 10) % 10 = substr(code, n, 1)::int;
END $$;
-- +goose StatementEnd

-- Допустимые ключи validation_rules
-- +goose StatementBegin
CREATE FUNCTION validation_rules_valid(rules jsonb) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT jsonb_typeof(rules) = 'object'
     AND NOT EXISTS (
       SELECT 1 FROM jsonb_object_keys(rules) k
       WHERE k NOT IN ('min','max','step','min_length','max_length','pattern',
                       'date_min','date_max','min_items','max_items'))
     AND (NOT rules ? 'min'        OR jsonb_typeof(rules->'min')        = 'number')
     AND (NOT rules ? 'max'        OR jsonb_typeof(rules->'max')        = 'number')
     AND (NOT rules ? 'step'       OR (jsonb_typeof(rules->'step') = 'number' AND (rules->>'step')::numeric > 0))
     AND (NOT rules ? 'min_length' OR jsonb_typeof(rules->'min_length') = 'number')
     AND (NOT rules ? 'max_length' OR jsonb_typeof(rules->'max_length') = 'number')
     AND (NOT rules ? 'min_items'  OR jsonb_typeof(rules->'min_items')  = 'number')
     AND (NOT rules ? 'max_items'  OR jsonb_typeof(rules->'max_items')  = 'number')
     AND (NOT rules ? 'pattern'    OR jsonb_typeof(rules->'pattern')    = 'string')
     AND (NOT (rules ? 'min' AND rules ? 'max') OR (rules->>'min')::numeric <= (rules->>'max')::numeric)
$$;
-- +goose StatementEnd

-- Создание помесячных партиций (идемпотентно). Границы — в UTC.
-- +goose StatementBegin
CREATE FUNCTION ensure_monthly_partitions(parent regclass, from_month date, months int)
RETURNS int LANGUAGE plpgsql AS $$
DECLARE
  i int; created int := 0; s timestamptz; e timestamptz; pname text;
  base text := (SELECT relname FROM pg_class WHERE oid = parent);
BEGIN
  FOR i IN 0..months - 1 LOOP
    s := (date_trunc('month', from_month::timestamp) + make_interval(months => i)) AT TIME ZONE 'UTC';
    e := (date_trunc('month', from_month::timestamp) + make_interval(months => i + 1)) AT TIME ZONE 'UTC';
    pname := format('%s_p%s', base, to_char(s AT TIME ZONE 'UTC', 'YYYYMM'));
    IF to_regclass(pname) IS NULL THEN
      EXECUTE format('CREATE TABLE %I PARTITION OF %s FOR VALUES FROM (%L) TO (%L)', pname, parent, s, e);
      created := created + 1;
    END IF;
  END LOOP;
  RETURN created;
END $$;
-- +goose StatementEnd

CREATE TABLE languages (
  code        varchar(8) PRIMARY KEY CHECK (code ~ '^[a-z]{2,3}$'),
  name        text NOT NULL,
  is_active   boolean NOT NULL DEFAULT true,
  sort_order  smallint NOT NULL DEFAULT 0
);

CREATE TABLE data_sources (
  id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code           text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_.-]+$'),
  name           text NOT NULL,
  kind           text NOT NULL CHECK (kind IN ('official_api','file_import','supplier_feed','manual','demo','system')),
  base_url       text,
  is_demo        boolean NOT NULL DEFAULT false,
  is_authorized  boolean NOT NULL DEFAULT false,
  license_notes  text,
  config         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(config) = 'object'),
  is_active      boolean NOT NULL DEFAULT true,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'demo') = is_demo)
);

INSERT INTO languages (code, name, sort_order) VALUES
  ('ru', 'Русский', 1), ('kk', 'Қазақша', 2), ('en', 'English', 3);

INSERT INTO data_sources (code, name, kind, base_url, is_demo, is_authorized, license_notes) VALUES
  ('system',    'KASPIGOODS (служебные записи)',            'system',       NULL, false, true,  'Служебные узлы и записи, создаваемые миграциями'),
  ('reference', 'Справочники (ISO 3166, СИ и др.)',         'manual',       NULL, false, true,  'Общедоступные стандарты: ISO 3166-1, единицы СИ'),
  ('demo',      'Демонстрационные данные (НЕ данные Kaspi)', 'demo',         NULL, true,  true,  'Вымышленные данные для демонстрации и тестов'),
  ('kaspi_api', 'Kaspi Магазин — API классификатора',        'official_api', 'https://kaspi.kz', false, false,
                'Требуется X-Auth-Token продавца (env KASPI_API_TOKEN). is_authorized=true после подключения токена');

-- +goose Down
DROP TABLE data_sources;
DROP TABLE languages;
DROP FUNCTION ensure_monthly_partitions(regclass, date, int);
DROP FUNCTION validation_rules_valid(jsonb);
DROP FUNCTION gtin_is_valid(text);
DROP FUNCTION set_updated_at();
DROP EXTENSION IF EXISTS btree_gist;
DROP EXTENSION IF EXISTS pg_trgm;
