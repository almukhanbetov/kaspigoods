-- KASPIGOODS: классификатор — категории, характеристики, значения, единицы измерения.
-- Колонки перевода (одинаковые во всех *_translations):
--   translation_method   source — получено от источника; manual — переведено человеком; machine — автоматический перевод
--   translation_provider кто перевёл (сервис/модель/оператор); обязателен для machine
--   translated_from      язык оригинала для machine/manual
--   review_status        unreviewed | approved | rejected (+ reviewed_by, reviewed_at)

-- +goose Up
CREATE TABLE categories (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  parent_id         bigint REFERENCES categories(id) ON DELETE RESTRICT,
  code              text NOT NULL UNIQUE CHECK (length(btrim(code)) > 0),
  slug              text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  level             smallint NOT NULL DEFAULT 0 CHECK (level >= 0),
  sort_order        integer  NOT NULL DEFAULT 0,
  is_active         boolean  NOT NULL DEFAULT true,
  is_leaf           boolean  NOT NULL DEFAULT true,
  is_system         boolean  NOT NULL DEFAULT false,
  placement_status  text NOT NULL DEFAULT 'confirmed'
                    CHECK (placement_status IN ('unplaced','proposed','confirmed')),
  data_source_id    bigint NOT NULL REFERENCES data_sources(id),
  metadata          jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT categories_not_self_parent CHECK (parent_id IS DISTINCT FROM id),
  CONSTRAINT categories_level_root CHECK ((parent_id IS NULL) = (level = 0))
);
CREATE INDEX categories_parent_idx ON categories (parent_id, sort_order, id);
CREATE INDEX categories_source_idx ON categories (data_source_id);

CREATE TABLE category_translations (
  category_id           bigint REFERENCES categories(id) ON DELETE CASCADE,
  locale                varchar(8) REFERENCES languages(code),
  name                  text NOT NULL CHECK (length(btrim(name)) > 0),
  description           text,
  seo_title             text,
  seo_description       text,
  translation_method    text NOT NULL DEFAULT 'source' CHECK (translation_method IN ('source','manual','machine')),
  translation_provider  text,
  translated_from       varchar(8) REFERENCES languages(code),
  review_status         text NOT NULL DEFAULT 'unreviewed' CHECK (review_status IN ('unreviewed','approved','rejected')),
  reviewed_by           text,
  reviewed_at           timestamptz,
  data_source_id        bigint REFERENCES data_sources(id),
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (category_id, locale),
  CHECK (translation_method <> 'machine' OR (translation_provider IS NOT NULL AND translated_from IS NOT NULL)),
  CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
  CHECK (translated_from IS DISTINCT FROM locale)
);
CREATE INDEX category_translations_name_trgm ON category_translations USING gin (name gin_trgm_ops);
CREATE INDEX category_translations_review_idx ON category_translations (review_status, translation_method) WHERE review_status = 'unreviewed';

CREATE TABLE category_closure (
  ancestor_id    bigint REFERENCES categories(id) ON DELETE CASCADE,
  descendant_id  bigint REFERENCES categories(id) ON DELETE CASCADE,
  depth          smallint NOT NULL CHECK (depth >= 0),
  PRIMARY KEY (ancestor_id, descendant_id),
  CHECK ((depth = 0) = (ancestor_id = descendant_id))
);
CREATE INDEX category_closure_desc_idx ON category_closure (descendant_id, depth);

-- Сопоставление внешних категорий с внутренним деревом.
-- Автоматический сопоставитель создаёт только proposed; confirmed требует confirmed_by (оператор или правило 1:1).
CREATE TABLE category_external_mappings (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id        bigint NOT NULL REFERENCES data_sources(id),
  external_code         text NOT NULL CHECK (length(external_code) > 0),
  external_title        text,
  external_parent_code  text,
  external_path         text,
  external_level        smallint CHECK (external_level >= 0),
  category_id           bigint REFERENCES categories(id) ON DELETE CASCADE,
  mapping_type          text NOT NULL DEFAULT 'exact'
                        CHECK (mapping_type IN ('exact','broader','narrower','related')),
  status                text NOT NULL DEFAULT 'proposed'
                        CHECK (status IN ('unmapped','proposed','confirmed','rejected')),
  match_method          text CHECK (match_method IN ('one_to_one_import','source_hierarchy','exact_code',
                        'exact_title','normalized_title','fuzzy_title','parent_path','attribute_overlap','manual')),
  confidence            numeric(5,4) CHECK (confidence >= 0 AND confidence <= 1),
  evidence              jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(evidence) = 'object'),
  confirmed_by          text,
  confirmed_at          timestamptz,
  is_present_in_source  boolean NOT NULL DEFAULT true,
  first_seen_at         timestamptz NOT NULL DEFAULT now(),
  last_seen_at          timestamptz NOT NULL DEFAULT now(),
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (data_source_id, external_code, category_id),
  CHECK (status = 'unmapped' OR category_id IS NOT NULL),
  CHECK (status <> 'confirmed' OR (confirmed_at IS NOT NULL AND confirmed_by IS NOT NULL)),
  CHECK (status = 'unmapped' OR match_method IS NOT NULL)
);
CREATE UNIQUE INDEX category_external_mappings_one_exact ON category_external_mappings (data_source_id, external_code)
  WHERE status = 'confirmed' AND mapping_type = 'exact';
CREATE INDEX category_external_mappings_category_idx ON category_external_mappings (category_id);
CREATE INDEX category_external_mappings_queue_idx ON category_external_mappings (status, confidence DESC) WHERE status = 'proposed';

CREATE TABLE attribute_groups (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  names           jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(names) = 'object'),
  sort_order      integer NOT NULL DEFAULT 0,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  metadata        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE units (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code        text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_]+$'),
  quantity    text NOT NULL CHECK (quantity ~ '^[a-z_]+$'),
  is_base     boolean NOT NULL DEFAULT false,
  symbols     jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(symbols) = 'object'),
  names       jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(names) = 'object'),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, quantity)
);
CREATE UNIQUE INDEX units_one_base_per_quantity ON units (quantity) WHERE is_base;

CREATE TABLE unit_conversions (
  from_unit_id  bigint REFERENCES units(id) ON DELETE CASCADE,
  to_unit_id    bigint REFERENCES units(id) ON DELETE CASCADE,
  factor        numeric(38,18) NOT NULL CHECK (factor <> 0),
  "offset"      numeric(38,18) NOT NULL DEFAULT 0,
  PRIMARY KEY (from_unit_id, to_unit_id),
  CHECK (from_unit_id <> to_unit_id)
);

CREATE TABLE attributes (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE CHECK (length(btrim(code)) > 0),
  data_type       text NOT NULL CHECK (data_type IN
                  ('string','integer','decimal','boolean','enum','multi_enum','date','range')),
  unit_id         bigint REFERENCES units(id),
  options_policy  text NOT NULL DEFAULT 'none'
                  CHECK (options_policy IN ('none','closed','recommended','open')),
  is_localizable  boolean NOT NULL DEFAULT false,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  metadata        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT attributes_id_type_uq UNIQUE (id, data_type),
  CHECK ((data_type IN ('enum','multi_enum')) = (options_policy <> 'none')),
  CHECK (unit_id IS NULL OR data_type IN ('integer','decimal','range')),
  CHECK (NOT is_localizable OR data_type = 'string')
);
CREATE INDEX attributes_source_idx ON attributes (data_source_id);

CREATE TABLE attribute_translations (
  attribute_id          bigint REFERENCES attributes(id) ON DELETE CASCADE,
  locale                varchar(8) REFERENCES languages(code),
  name                  text NOT NULL CHECK (length(btrim(name)) > 0),
  description           text,
  hint                  text,
  is_derived            boolean NOT NULL DEFAULT false,
  translation_method    text NOT NULL DEFAULT 'source' CHECK (translation_method IN ('source','manual','machine')),
  translation_provider  text,
  translated_from       varchar(8) REFERENCES languages(code),
  review_status         text NOT NULL DEFAULT 'unreviewed' CHECK (review_status IN ('unreviewed','approved','rejected')),
  reviewed_by           text,
  reviewed_at           timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (attribute_id, locale),
  CHECK (translation_method <> 'machine' OR (translation_provider IS NOT NULL AND translated_from IS NOT NULL)),
  CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
  CHECK (translated_from IS DISTINCT FROM locale)
);

CREATE TABLE category_attributes (
  id                      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  category_id             bigint NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
  attribute_id            bigint NOT NULL REFERENCES attributes(id) ON DELETE RESTRICT,
  group_id                bigint REFERENCES attribute_groups(id),
  is_required             boolean NOT NULL DEFAULT false,
  is_filterable           boolean NOT NULL DEFAULT false,
  is_searchable           boolean NOT NULL DEFAULT false,
  is_comparable           boolean NOT NULL DEFAULT false,
  is_variant              boolean NOT NULL DEFAULT false,
  is_multiple             boolean NOT NULL DEFAULT false,
  display_order           integer NOT NULL DEFAULT 0,
  validation_rules        jsonb NOT NULL DEFAULT '{}' CONSTRAINT category_attributes_rules_valid CHECK (validation_rules_valid(validation_rules)),
  applies_to_descendants  boolean NOT NULL DEFAULT true,
  is_excluded             boolean NOT NULL DEFAULT false,
  data_source_id          bigint NOT NULL REFERENCES data_sources(id),
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  UNIQUE (category_id, attribute_id),
  CHECK (NOT (is_excluded AND is_required)),
  CHECK (NOT (is_variant AND is_multiple))
);
CREATE INDEX category_attributes_attr_idx ON category_attributes (attribute_id);
CREATE INDEX category_attributes_group_idx ON category_attributes (group_id);

CREATE TABLE attribute_options (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  attribute_id    bigint NOT NULL REFERENCES attributes(id) ON DELETE CASCADE,
  category_id     bigint REFERENCES categories(id) ON DELETE CASCADE,
  code            text NOT NULL CHECK (length(code) > 0),
  sort_order      integer NOT NULL DEFAULT 0,
  is_active       boolean NOT NULL DEFAULT true,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  metadata        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (attribute_id, category_id, code),
  CONSTRAINT attribute_options_id_attr_uq UNIQUE (id, attribute_id)
);
CREATE INDEX attribute_options_category_idx ON attribute_options (category_id) WHERE category_id IS NOT NULL;

CREATE TABLE attribute_option_translations (
  option_id             bigint REFERENCES attribute_options(id) ON DELETE CASCADE,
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
  PRIMARY KEY (option_id, locale),
  CHECK (translation_method <> 'machine' OR (translation_provider IS NOT NULL AND translated_from IS NOT NULL)),
  CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
  CHECK (translated_from IS DISTINCT FROM locale)
);

-- +goose Down
DROP TABLE attribute_option_translations;
DROP TABLE attribute_options;
DROP TABLE category_attributes;
DROP TABLE attribute_translations;
DROP TABLE attributes;
DROP TABLE unit_conversions;
DROP TABLE units;
DROP TABLE attribute_groups;
DROP TABLE category_external_mappings;
DROP TABLE category_closure;
DROP TABLE category_translations;
DROP TABLE categories;
