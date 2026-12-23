-- KASPIGOODS: страны, производители, бренды.

-- +goose Up
CREATE TABLE countries (
  code          char(2) PRIMARY KEY CHECK (code ~ '^[A-Z]{2}$'),
  iso3          char(3) UNIQUE CHECK (iso3 ~ '^[A-Z]{3}$'),
  numeric_code  smallint UNIQUE CHECK (numeric_code BETWEEN 1 AND 999),
  names         jsonb NOT NULL CHECK (names ? 'ru'),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE manufacturers (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name             text NOT NULL CHECK (length(btrim(name)) > 0),
  normalized_name  text GENERATED ALWAYS AS (lower(btrim(name))) STORED,
  legal_name       text,
  country_code     char(2) REFERENCES countries(code),
  website          text,
  data_source_id   bigint NOT NULL REFERENCES data_sources(id),
  metadata         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (normalized_name, country_code)
);
CREATE INDEX manufacturers_country_idx ON manufacturers (country_code);

CREATE TABLE brands (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name             text NOT NULL CHECK (length(btrim(name)) > 0),
  normalized_name  text GENERATED ALWAYS AS (lower(btrim(name))) STORED UNIQUE,
  slug             text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  manufacturer_id  bigint REFERENCES manufacturers(id),
  country_code     char(2) REFERENCES countries(code),
  logo_url         text,
  website          text,
  is_active        boolean NOT NULL DEFAULT true,
  data_source_id   bigint NOT NULL REFERENCES data_sources(id),
  metadata         jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata) = 'object'),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX brands_name_trgm ON brands USING gin (name gin_trgm_ops);
CREATE INDEX brands_manufacturer_idx ON brands (manufacturer_id);
CREATE INDEX brands_country_idx ON brands (country_code);

CREATE TABLE brand_translations (
  brand_id              bigint REFERENCES brands(id) ON DELETE CASCADE,
  locale                varchar(8) REFERENCES languages(code),
  display_name          text,
  description           text,
  translation_method    text NOT NULL DEFAULT 'source' CHECK (translation_method IN ('source','manual','machine')),
  translation_provider  text,
  translated_from       varchar(8) REFERENCES languages(code),
  review_status         text NOT NULL DEFAULT 'unreviewed' CHECK (review_status IN ('unreviewed','approved','rejected')),
  reviewed_by           text,
  reviewed_at           timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (brand_id, locale),
  CHECK (display_name IS NOT NULL OR description IS NOT NULL),
  CHECK (translation_method <> 'machine' OR (translation_provider IS NOT NULL AND translated_from IS NOT NULL)),
  CHECK (review_status = 'unreviewed' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
  CHECK (translated_from IS DISTINCT FROM locale)
);

CREATE TABLE brand_categories (
  brand_id        bigint REFERENCES brands(id) ON DELETE CASCADE,
  category_id     bigint REFERENCES categories(id) ON DELETE CASCADE,
  is_confirmed    boolean NOT NULL DEFAULT false,
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (brand_id, category_id)
);
CREATE INDEX brand_categories_category_idx ON brand_categories (category_id);

-- +goose Down
DROP TABLE brand_categories;
DROP TABLE brand_translations;
DROP TABLE brands;
DROP TABLE manufacturers;
DROP TABLE countries;
