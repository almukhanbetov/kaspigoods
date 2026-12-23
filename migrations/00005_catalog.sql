-- KASPIGOODS: карточки товаров, варианты, идентификаторы, типизированный EAV, медиа, документы, поиск.

-- +goose Up
CREATE TABLE products (
  id                        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  sku                       text UNIQUE CHECK (length(btrim(sku)) > 0),
  slug                      text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  brand_id                  bigint REFERENCES brands(id),
  manufacturer_id           bigint REFERENCES manufacturers(id),
  model                     text,
  manufacturer_part_number  text,
  primary_category_id       bigint NOT NULL REFERENCES categories(id),
  country_of_origin         char(2) REFERENCES countries(code),
  status                    text NOT NULL DEFAULT 'draft'
                            CHECK (status IN ('draft','pending_review','published','archived','blocked')),
  data_source_id            bigint NOT NULL REFERENCES data_sources(id),
  extra_attributes          jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(extra_attributes) = 'object'),
  version                   integer NOT NULL DEFAULT 1 CHECK (version > 0),
  published_at              timestamptz,
  created_at                timestamptz NOT NULL DEFAULT now(),
  updated_at                timestamptz NOT NULL DEFAULT now(),
  CHECK (status <> 'published' OR published_at IS NOT NULL)
);
CREATE INDEX products_category_idx ON products (primary_category_id, status, id);
CREATE INDEX products_brand_idx ON products (brand_id, id);
CREATE INDEX products_brand_mpn_idx ON products (brand_id, manufacturer_part_number) WHERE manufacturer_part_number IS NOT NULL;
CREATE INDEX products_manufacturer_idx ON products (manufacturer_id);
CREATE INDEX products_country_idx ON products (country_of_origin);
CREATE INDEX products_source_idx ON products (data_source_id);
CREATE INDEX products_updated_idx ON products (updated_at, id);

CREATE TABLE product_translations (
  product_id            bigint REFERENCES products(id) ON DELETE CASCADE,
  locale                varchar(8) REFERENCES languages(code),
  name                  text NOT NULL CHECK (length(btrim(name)) > 0),
  short_description     text,
  description           text,
  translation_method    text NOT NULL DEFAULT 'source' CHECK (translation_method IN ('source','manual','machine')),
  translation_provider  text,
  translated_from       varchar(8) REFERENCES languages(code),
  review_status         text NOT NULL DEFAULT 'unreviewed' CHECK (review_status IN ('unreviewed','approved','rejected')),
  reviewed_by           text,
  reviewed_at           timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, locale),
  CHECK (translation_method <> 'machine' OR (translation_provider IS NOT NULL AND translated_from IS NOT NULL)),
  CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
  CHECK (translated_from IS DISTINCT FROM locale)
);
CREATE INDEX product_translations_name_trgm ON product_translations USING gin (name gin_trgm_ops);

CREATE TABLE product_categories (
  product_id      bigint REFERENCES products(id) ON DELETE CASCADE,
  category_id     bigint REFERENCES categories(id) ON DELETE RESTRICT,
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, category_id)
);
CREATE INDEX product_categories_category_idx ON product_categories (category_id, product_id);

-- variant_key вычисляется триггером из variant_attribute_values (NULL — ещё не вычислен)
CREATE TABLE product_variants (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id   bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  sku          text UNIQUE CHECK (length(btrim(sku)) > 0),
  variant_key  text,
  is_default   boolean NOT NULL DEFAULT false,
  status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive','archived')),
  sort_order   integer NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT product_variants_key_uq UNIQUE (product_id, variant_key),
  CONSTRAINT product_variants_id_product_uq UNIQUE (id, product_id)
);
CREATE UNIQUE INDEX product_variants_one_default ON product_variants (product_id) WHERE is_default;

CREATE TABLE product_identifiers (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id      bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  variant_id      bigint,
  id_type         text NOT NULL CHECK (id_type IN
                  ('mpn','supplier_sku','kaspi_product_code','external_code','isbn','other')),
  scope           text NOT NULL DEFAULT '',
  value           text NOT NULL CHECK (length(btrim(value)) > 0),
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id) ON DELETE CASCADE,
  UNIQUE (id_type, scope, value)
);
CREATE INDEX product_identifiers_product_idx ON product_identifiers (product_id);
CREATE INDEX product_identifiers_variant_idx ON product_identifiers (variant_id) WHERE variant_id IS NOT NULL;

CREATE TABLE product_barcodes (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id         bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  variant_id         bigint,
  barcode_type       text NOT NULL CHECK (barcode_type IN ('EAN13','EAN8','UPCA','UPCE','GTIN14','ISBN13','OTHER')),
  value              text NOT NULL,
  gtin14             text GENERATED ALWAYS AS (CASE WHEN barcode_type IN ('EAN13','EAN8','UPCA','GTIN14','ISBN13')
                                                    THEN lpad(value, 14, '0') END) STORED,
  check_digit_valid  boolean GENERATED ALWAYS AS (CASE WHEN barcode_type IN ('EAN13','EAN8','UPCA','GTIN14','ISBN13')
                                                    THEN gtin_is_valid(value) END) STORED,
  is_primary         boolean NOT NULL DEFAULT false,
  data_source_id     bigint REFERENCES data_sources(id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id) ON DELETE CASCADE,
  CONSTRAINT product_barcodes_format CHECK (CASE barcode_type
    WHEN 'EAN13'  THEN value ~ '^[0-9]{13}$'
    WHEN 'ISBN13' THEN value ~ '^97[89][0-9]{10}$'
    WHEN 'EAN8'   THEN value ~ '^[0-9]{8}$'
    WHEN 'UPCA'   THEN value ~ '^[0-9]{12}$'
    WHEN 'UPCE'   THEN value ~ '^[0-9]{8}$'
    WHEN 'GTIN14' THEN value ~ '^[0-9]{14}$'
    ELSE length(btrim(value)) > 0 END)
);
CREATE UNIQUE INDEX product_barcodes_gtin_uq ON product_barcodes (gtin14) WHERE gtin14 IS NOT NULL;
CREATE UNIQUE INDEX product_barcodes_other_uq ON product_barcodes (barcode_type, value) WHERE gtin14 IS NULL;
CREATE INDEX product_barcodes_product_idx ON product_barcodes (product_id);
CREATE INDEX product_barcodes_variant_idx ON product_barcodes (variant_id) WHERE variant_id IS NOT NULL;

-- ===== Typed EAV =====
-- value_numeric: integer/decimal, приведённые к единице характеристики (attributes.unit_id). Вычисляет триггер.
-- value_range хранится в единице характеристики.
CREATE TABLE product_attribute_values (
  product_id      bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  id              bigint GENERATED ALWAYS AS IDENTITY,
  attribute_id    bigint NOT NULL,
  data_type       text   NOT NULL,
  locale          varchar(8) REFERENCES languages(code),
  option_id       bigint,
  value_string    text,
  value_integer   bigint,
  value_decimal   numeric,
  value_boolean   boolean,
  value_date      date,
  value_range     numrange,
  unit_id         bigint REFERENCES units(id),
  value_numeric   numeric,
  raw_value       text,
  position        smallint NOT NULL DEFAULT 0 CHECK (position >= 0),
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, id),
  CONSTRAINT pav_attribute_type_fk FOREIGN KEY (attribute_id, data_type) REFERENCES attributes(id, data_type),
  CONSTRAINT pav_option_attribute_fk FOREIGN KEY (option_id, attribute_id) REFERENCES attribute_options(id, attribute_id),
  CONSTRAINT pav_locale_only_string CHECK (locale IS NULL OR data_type = 'string'),
  CONSTRAINT pav_value_matches_type CHECK (CASE data_type
    WHEN 'string'     THEN value_string  IS NOT NULL AND num_nonnulls(option_id, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'integer'    THEN value_integer IS NOT NULL AND num_nonnulls(option_id, value_string,  value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'decimal'    THEN value_decimal IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_boolean, value_date, value_range) = 0
    WHEN 'boolean'    THEN value_boolean IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_decimal, value_date, value_range) = 0
    WHEN 'date'       THEN value_date    IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_decimal, value_boolean, value_range) = 0
    WHEN 'range'      THEN value_range   IS NOT NULL AND NOT isempty(value_range)
                           AND num_nonnulls(option_id, value_string, value_integer, value_decimal, value_boolean, value_date) = 0
    WHEN 'enum'       THEN option_id IS NOT NULL AND num_nonnulls(value_string, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'multi_enum' THEN option_id IS NOT NULL AND num_nonnulls(value_string, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    ELSE false END)
);
CREATE UNIQUE INDEX pav_uq_position ON product_attribute_values (product_id, attribute_id, locale, position) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX pav_uq_option   ON product_attribute_values (product_id, attribute_id, option_id) WHERE option_id IS NOT NULL;
CREATE INDEX pav_f_option  ON product_attribute_values (attribute_id, option_id, product_id)     WHERE option_id IS NOT NULL;
CREATE INDEX pav_f_numeric ON product_attribute_values (attribute_id, value_numeric, product_id) WHERE value_numeric IS NOT NULL;
CREATE INDEX pav_f_bool    ON product_attribute_values (attribute_id, value_boolean, product_id) WHERE value_boolean IS NOT NULL;
CREATE INDEX pav_f_date    ON product_attribute_values (attribute_id, value_date, product_id)    WHERE value_date IS NOT NULL;
CREATE INDEX pav_f_range   ON product_attribute_values USING gist (attribute_id, value_range)    WHERE value_range IS NOT NULL;
CREATE INDEX pav_option_fk_idx ON product_attribute_values (option_id) WHERE option_id IS NOT NULL;

CREATE TABLE variant_attribute_values (
  variant_id      bigint NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
  id              bigint GENERATED ALWAYS AS IDENTITY,
  attribute_id    bigint NOT NULL,
  data_type       text   NOT NULL,
  locale          varchar(8) REFERENCES languages(code),
  option_id       bigint,
  value_string    text,
  value_integer   bigint,
  value_decimal   numeric,
  value_boolean   boolean,
  value_date      date,
  value_range     numrange,
  unit_id         bigint REFERENCES units(id),
  value_numeric   numeric,
  raw_value       text,
  position        smallint NOT NULL DEFAULT 0 CHECK (position >= 0),
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (variant_id, id),
  CONSTRAINT vav_attribute_type_fk FOREIGN KEY (attribute_id, data_type) REFERENCES attributes(id, data_type),
  CONSTRAINT vav_option_attribute_fk FOREIGN KEY (option_id, attribute_id) REFERENCES attribute_options(id, attribute_id),
  CONSTRAINT vav_locale_only_string CHECK (locale IS NULL OR data_type = 'string'),
  CONSTRAINT vav_value_matches_type CHECK (CASE data_type
    WHEN 'string'     THEN value_string  IS NOT NULL AND num_nonnulls(option_id, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'integer'    THEN value_integer IS NOT NULL AND num_nonnulls(option_id, value_string,  value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'decimal'    THEN value_decimal IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_boolean, value_date, value_range) = 0
    WHEN 'boolean'    THEN value_boolean IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_decimal, value_date, value_range) = 0
    WHEN 'date'       THEN value_date    IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_decimal, value_boolean, value_range) = 0
    WHEN 'range'      THEN value_range   IS NOT NULL AND NOT isempty(value_range)
                           AND num_nonnulls(option_id, value_string, value_integer, value_decimal, value_boolean, value_date) = 0
    WHEN 'enum'       THEN option_id IS NOT NULL AND num_nonnulls(value_string, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'multi_enum' THEN option_id IS NOT NULL AND num_nonnulls(value_string, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    ELSE false END)
);
CREATE UNIQUE INDEX vav_uq_position ON variant_attribute_values (variant_id, attribute_id, locale, position) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX vav_uq_option   ON variant_attribute_values (variant_id, attribute_id, option_id) WHERE option_id IS NOT NULL;
CREATE INDEX vav_f_option  ON variant_attribute_values (attribute_id, option_id, variant_id)     WHERE option_id IS NOT NULL;
CREATE INDEX vav_f_numeric ON variant_attribute_values (attribute_id, value_numeric, variant_id) WHERE value_numeric IS NOT NULL;
CREATE INDEX vav_option_fk_idx ON variant_attribute_values (option_id) WHERE option_id IS NOT NULL;

CREATE TABLE product_media (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id        bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  variant_id        bigint,
  media_type        text NOT NULL CHECK (media_type IN ('image','video','image_360','model_3d')),
  source_url        text,
  storage_key       text,
  mime_type         text,
  width             integer CHECK (width  > 0),
  height            integer CHECK (height > 0),
  size_bytes        bigint  CHECK (size_bytes > 0),
  sha256            bytea   CHECK (octet_length(sha256) = 32),
  alt               jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(alt) = 'object'),
  sort_order        integer NOT NULL DEFAULT 0,
  is_primary        boolean NOT NULL DEFAULT false,
  license_type      text NOT NULL DEFAULT 'unknown' CHECK (license_type IN
                    ('own','supplier_granted','manufacturer_granted','public_domain','cc_by','cc_by_sa','unknown')),
  rights_holder     text,
  rights_confirmed  boolean NOT NULL DEFAULT false,
  rights_evidence   text,
  data_source_id    bigint REFERENCES data_sources(id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id) ON DELETE CASCADE,
  CHECK (source_url IS NOT NULL OR storage_key IS NOT NULL),
  CHECK (NOT rights_confirmed OR license_type <> 'unknown')
);
CREATE UNIQUE INDEX product_media_sha_uq ON product_media (product_id, sha256) WHERE sha256 IS NOT NULL;
CREATE UNIQUE INDEX product_media_one_primary ON product_media (product_id) WHERE is_primary;
CREATE INDEX product_media_product_idx ON product_media (product_id, sort_order);
CREATE INDEX product_media_variant_idx ON product_media (variant_id) WHERE variant_id IS NOT NULL;

CREATE TABLE product_documents (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id        bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  doc_type          text NOT NULL CHECK (doc_type IN
                    ('certificate','declaration_of_conformity','manual','warranty','safety_data_sheet','other')),
  title             text,
  document_number   text,
  issued_by         text,
  issued_at         date,
  valid_until       date,
  country_code      char(2) REFERENCES countries(code),
  locale            varchar(8) REFERENCES languages(code),
  file_url          text,
  storage_key       text,
  sha256            bytea CHECK (octet_length(sha256) = 32),
  rights_confirmed  boolean NOT NULL DEFAULT false,
  data_source_id    bigint REFERENCES data_sources(id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CHECK (valid_until IS NULL OR issued_at IS NULL OR valid_until >= issued_at),
  CHECK (file_url IS NOT NULL OR storage_key IS NOT NULL OR document_number IS NOT NULL)
);
CREATE INDEX product_documents_product_idx ON product_documents (product_id);

CREATE TABLE product_relations (
  product_id          bigint REFERENCES products(id) ON DELETE CASCADE,
  related_product_id  bigint REFERENCES products(id) ON DELETE CASCADE,
  relation_type       text NOT NULL CHECK (relation_type IN
                      ('accessory','spare_part','analog','replacement','bundle_item','compatible_with')),
  sort_order          integer NOT NULL DEFAULT 0,
  data_source_id      bigint REFERENCES data_sources(id),
  created_at          timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, related_product_id, relation_type),
  CHECK (product_id <> related_product_id)
);
CREATE INDEX product_relations_related_idx ON product_relations (related_product_id);

CREATE TABLE product_search_documents (
  product_id           bigint PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
  primary_category_id  bigint NOT NULL REFERENCES categories(id),
  category_ids         bigint[] NOT NULL,
  brand_id             bigint REFERENCES brands(id),
  status               text NOT NULL,
  option_ids           bigint[] NOT NULL DEFAULT '{}',
  true_flag_attr_ids   bigint[] NOT NULL DEFAULT '{}',
  search_vector        tsvector NOT NULL,
  name_ru              text,
  min_price            numeric(14,2),
  offers_count         integer NOT NULL DEFAULT 0,
  has_stock            boolean NOT NULL DEFAULT false,
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX psd_category_ids_gin ON product_search_documents USING gin (category_ids);
CREATE INDEX psd_option_ids_gin   ON product_search_documents USING gin (option_ids);
CREATE INDEX psd_flags_gin        ON product_search_documents USING gin (true_flag_attr_ids);
CREATE INDEX psd_fts_gin          ON product_search_documents USING gin (search_vector);
CREATE INDEX psd_name_trgm        ON product_search_documents USING gin (name_ru gin_trgm_ops);
CREATE INDEX psd_category_price   ON product_search_documents (primary_category_id, status, min_price, product_id);
CREATE INDEX psd_brand_idx        ON product_search_documents (brand_id);

-- +goose Down
DROP TABLE product_search_documents;
DROP TABLE product_relations;
DROP TABLE product_documents;
DROP TABLE product_media;
DROP TABLE variant_attribute_values;
DROP TABLE product_attribute_values;
DROP TABLE product_barcodes;
DROP TABLE product_identifiers;
DROP TABLE product_variants;
DROP TABLE product_categories;
DROP TABLE product_translations;
DROP TABLE products;
