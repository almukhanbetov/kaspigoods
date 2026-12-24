# KASPIGOODS — схема базы данных (проект STAGE 01)

> PostgreSQL 17. Документ задаёт структуру. Окончательный DDL пишется в миграциях Goose на STAGE 02.
> ER-диаграмма: [ER_DIAGRAM.md](ER_DIAGRAM.md). Архитектура: [ARCHITECTURE.md](ARCHITECTURE.md).

## 0. Соглашения

| Правило | Решение |
|---|---|
| Идентификаторы | `BIGINT GENERATED ALWAYS AS IDENTITY` для всех сущностей. Исключения: `languages.code`, `countries.code` (ISO-коды как естественные ключи). |
| Время | `TIMESTAMPTZ`. Запись `TS` ниже означает две колонки: `created_at timestamptz NOT NULL DEFAULT now()` и `updated_at timestamptz NOT NULL DEFAULT now()`. `updated_at` обновляет триггер `set_updated_at()`. |
| Деньги | `NUMERIC(14,2)` + `currency char(3)` (ISO 4217, по умолчанию `KZT`). |
| Статусы и типы | `text` + `CHECK (... IN (...))`. ENUM-типы PostgreSQL не используются: значения проще расширять миграцией. |
| Языки | Таблица `languages` (`ru`, `kk`, `en`). Переводы основных сущностей хранятся в `*_translations` с PK `(entity_id, locale)`. Справочники (единицы, страны, города, группы) хранят имена в `names jsonb` вида `{"ru":..,"kk":..,"en":..}`. |
| Происхождение данных | У каждой импортируемой сущности есть `data_source_id → data_sources`. Демо-данные принадлежат источнику с `is_demo = true`. |
| JSONB | Только для исходных payload, правил валидации, метаданных и неформализованных атрибутов. Основные факты хранятся в реляционных колонках. |
| Удаление | Справочные связи: `ON DELETE RESTRICT`. Зависимые дочерние строки (переводы, значения): `ON DELETE CASCADE`. Товары не удаляются физически, а получают статус `archived`. |
| Расширения | `pg_trgm`, `btree_gist`. |
| NULL в UNIQUE | Где нужно, используется `UNIQUE NULLS NOT DISTINCT` (PostgreSQL 15+). |

Итого: **51 таблица** (47 из ТЗ + 4 дополнительные, обоснование в §8) и 2 представления.

---

## 1. Общие справочники и источники

```sql
CREATE TABLE languages (                       -- [доп.] см. §8
  code        varchar(8) PRIMARY KEY CHECK (code ~ '^[a-z]{2,3}$'),   -- ru, kk, en
  name        text NOT NULL,
  is_active   boolean NOT NULL DEFAULT true,
  sort_order  smallint NOT NULL DEFAULT 0
);

CREATE TABLE data_sources (
  id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code           text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_.-]+$'),  -- kaspi_api, demo, supplier_x
  name           text NOT NULL,
  kind           text NOT NULL CHECK (kind IN ('official_api','file_import','supplier_feed','manual','demo')),
  base_url       text,
  is_demo        boolean NOT NULL DEFAULT false,
  is_authorized  boolean NOT NULL DEFAULT false,   -- подтверждено законное право использования
  license_notes  text,
  config         jsonb NOT NULL DEFAULT '{}',      -- БЕЗ секретов; токены только в env
  is_active      boolean NOT NULL DEFAULT true,
  TS,
  CHECK (kind <> 'demo' OR is_demo)
);
```

---

## 2. Классификатор

```sql
CREATE TABLE categories (
  id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  parent_id         bigint REFERENCES categories(id) ON DELETE RESTRICT,
  code              text NOT NULL UNIQUE,            -- внутренний стабильный код
  slug              text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  level             smallint NOT NULL DEFAULT 0 CHECK (level >= 0),   -- ведёт триггер
  sort_order        integer  NOT NULL DEFAULT 0,
  is_active         boolean  NOT NULL DEFAULT true,
  is_leaf           boolean  NOT NULL DEFAULT true,  -- ведёт триггер
  is_system         boolean  NOT NULL DEFAULT false, -- служебный узел, например «Неразмещённые категории Kaspi»
  placement_status  text NOT NULL DEFAULT 'confirmed'
                    CHECK (placement_status IN ('unplaced','proposed','confirmed')),
  data_source_id    bigint NOT NULL REFERENCES data_sources(id),
  metadata          jsonb NOT NULL DEFAULT '{}',
  TS,
  CHECK (parent_id IS DISTINCT FROM id),
  CHECK ((parent_id IS NULL) = (level = 0))
);
CREATE INDEX ON categories (parent_id, sort_order, id);

CREATE TABLE category_translations (
  category_id            bigint REFERENCES categories(id) ON DELETE CASCADE,
  locale                 varchar(8) REFERENCES languages(code),
  name                   text NOT NULL CHECK (length(btrim(name)) > 0),
  description            text,
  seo_title              text,
  seo_description        text,
  is_machine_translated  boolean NOT NULL DEFAULT false,
  data_source_id         bigint REFERENCES data_sources(id),
  TS,
  PRIMARY KEY (category_id, locale)
);
CREATE INDEX ON category_translations USING gin (name gin_trgm_ops);

CREATE TABLE category_closure (
  ancestor_id    bigint REFERENCES categories(id) ON DELETE CASCADE,
  descendant_id  bigint REFERENCES categories(id) ON DELETE CASCADE,
  depth          smallint NOT NULL CHECK (depth >= 0),
  PRIMARY KEY (ancestor_id, descendant_id),
  CHECK ((depth = 0) = (ancestor_id = descendant_id))
);
CREATE INDEX ON category_closure (descendant_id, depth);

CREATE TABLE category_external_mappings (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id        bigint NOT NULL REFERENCES data_sources(id),
  external_code         text NOT NULL,              -- "Master - Exercise notebooks"
  external_title        text,
  external_parent_code  text,                       -- если источник отдаёт иерархию
  category_id           bigint REFERENCES categories(id) ON DELETE CASCADE,
  mapping_type          text NOT NULL DEFAULT 'exact'
                        CHECK (mapping_type IN ('exact','broader','narrower','related')),
  status                text NOT NULL DEFAULT 'proposed'
                        CHECK (status IN ('unmapped','proposed','confirmed','rejected')),
  evidence              jsonb NOT NULL DEFAULT '{}', -- основание сопоставления
  confirmed_by          text,
  confirmed_at          timestamptz,
  is_present_in_source  boolean NOT NULL DEFAULT true,  -- false = исчезла из последней выгрузки
  first_seen_at         timestamptz NOT NULL DEFAULT now(),
  last_seen_at          timestamptz NOT NULL DEFAULT now(),
  TS,
  UNIQUE NULLS NOT DISTINCT (data_source_id, external_code, category_id),
  CHECK (status = 'unmapped' OR category_id IS NOT NULL),
  CHECK (status <> 'confirmed' OR confirmed_at IS NOT NULL)
);
CREATE UNIQUE INDEX ON category_external_mappings (data_source_id, external_code)
  WHERE status = 'confirmed' AND mapping_type = 'exact';
CREATE INDEX ON category_external_mappings (category_id);

CREATE TABLE attribute_groups (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  names           jsonb NOT NULL DEFAULT '{}',     -- {"ru":"Общие характеристики", ...}
  sort_order      integer NOT NULL DEFAULT 0,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  metadata        jsonb NOT NULL DEFAULT '{}',     -- {"derived_from":"kaspi_attribute_code"}
  TS
);

CREATE TABLE units (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code        text NOT NULL UNIQUE,               -- mm, cm, kg, W, mAh, GB, V
  quantity    text NOT NULL,                      -- length, mass, power, voltage, data_size, ...
  is_base     boolean NOT NULL DEFAULT false,     -- базовая единица величины
  symbols     jsonb NOT NULL DEFAULT '{}',        -- {"ru":"мм","en":"mm"}
  names       jsonb NOT NULL DEFAULT '{}',
  TS
);
CREATE UNIQUE INDEX ON units (quantity) WHERE is_base;

CREATE TABLE unit_conversions (
  from_unit_id  bigint REFERENCES units(id) ON DELETE CASCADE,
  to_unit_id    bigint REFERENCES units(id) ON DELETE CASCADE,
  factor        numeric(38,18) NOT NULL CHECK (factor <> 0),  -- to = from * factor + offset
  "offset"      numeric(38,18) NOT NULL DEFAULT 0,            -- для температур
  PRIMARY KEY (from_unit_id, to_unit_id),
  CHECK (from_unit_id <> to_unit_id)
  -- одинаковая quantity у обеих единиц: проверяет триггер
);

CREATE TABLE attributes (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  data_type       text NOT NULL CHECK (data_type IN
                  ('string','integer','decimal','boolean','enum','multi_enum','date','range')),
  unit_id         bigint REFERENCES units(id),
  options_policy  text NOT NULL DEFAULT 'none'
                  CHECK (options_policy IN ('none','closed','recommended','open')),
  is_localizable  boolean NOT NULL DEFAULT false,  -- строка хранится отдельно на каждом языке
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  metadata        jsonb NOT NULL DEFAULT '{}',     -- исходные флаги источника (type, multiValued, ...)
  TS,
  UNIQUE (id, data_type),                          -- цель составного FK из *_attribute_values
  CHECK ((data_type IN ('enum','multi_enum')) = (options_policy <> 'none')),
  CHECK (unit_id IS NULL OR data_type IN ('integer','decimal','range')),
  CHECK (NOT is_localizable OR data_type = 'string')
);

CREATE TABLE attribute_translations (
  attribute_id           bigint REFERENCES attributes(id) ON DELETE CASCADE,
  locale                 varchar(8) REFERENCES languages(code),
  name                   text NOT NULL,
  description            text,
  hint                   text,
  is_machine_translated  boolean NOT NULL DEFAULT false,
  is_derived             boolean NOT NULL DEFAULT false,  -- имя выведено из кода, а не получено от источника
  TS,
  PRIMARY KEY (attribute_id, locale)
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
  is_variant              boolean NOT NULL DEFAULT false,  -- ось варианта (цвет, размер)
  is_multiple             boolean NOT NULL DEFAULT false,
  display_order           integer NOT NULL DEFAULT 0,
  validation_rules        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(validation_rules) = 'object'),
  applies_to_descendants  boolean NOT NULL DEFAULT true,   -- наследование
  is_excluded             boolean NOT NULL DEFAULT false,  -- отменяет унаследованную характеристику
  data_source_id          bigint NOT NULL REFERENCES data_sources(id),
  TS,
  UNIQUE (category_id, attribute_id),
  CHECK (NOT (is_excluded AND is_required))
  -- триггер: attributes.data_type = 'multi_enum' ⇒ is_multiple = true
);
CREATE INDEX ON category_attributes (attribute_id);

CREATE TABLE attribute_options (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  attribute_id    bigint NOT NULL REFERENCES attributes(id) ON DELETE CASCADE,
  category_id     bigint REFERENCES categories(id) ON DELETE CASCADE, -- NULL = для всех категорий
  code            text NOT NULL,
  sort_order      integer NOT NULL DEFAULT 0,
  is_active       boolean NOT NULL DEFAULT true,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  metadata        jsonb NOT NULL DEFAULT '{}',
  TS,
  UNIQUE NULLS NOT DISTINCT (attribute_id, category_id, code),
  UNIQUE (id, attribute_id)                        -- цель составного FK
);

CREATE TABLE attribute_option_translations (
  option_id              bigint REFERENCES attribute_options(id) ON DELETE CASCADE,
  locale                 varchar(8) REFERENCES languages(code),
  name                   text NOT NULL,
  is_machine_translated  boolean NOT NULL DEFAULT false,
  TS,
  PRIMARY KEY (option_id, locale)
);
```

Формат `validation_rules` (документируется JSON Schema, проверяется в Go и SQL):

```json
{ "min": 0, "max": 100000, "step": 0.01,
  "min_length": 1, "max_length": 255, "pattern": "^[A-Z0-9-]+$",
  "date_min": "1990-01-01", "date_max": "today",
  "min_items": 1, "max_items": 5 }
```

---

## 3. Бренды и производители

```sql
CREATE TABLE countries (
  code          char(2) PRIMARY KEY CHECK (code ~ '^[A-Z]{2}$'),  -- ISO 3166-1 alpha-2
  iso3          char(3) UNIQUE CHECK (iso3 ~ '^[A-Z]{3}$'),
  numeric_code  smallint UNIQUE,
  names         jsonb NOT NULL CHECK (names ? 'ru'),
  TS
);

CREATE TABLE manufacturers (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name             text NOT NULL,
  normalized_name  text GENERATED ALWAYS AS (lower(btrim(name))) STORED,
  legal_name       text,
  country_code     char(2) REFERENCES countries(code),
  website          text,
  data_source_id   bigint NOT NULL REFERENCES data_sources(id),
  metadata         jsonb NOT NULL DEFAULT '{}',
  TS,
  UNIQUE NULLS NOT DISTINCT (normalized_name, country_code)
);

CREATE TABLE brands (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name             text NOT NULL,
  normalized_name  text GENERATED ALWAYS AS (lower(btrim(name))) STORED UNIQUE,
  slug             text NOT NULL UNIQUE,
  manufacturer_id  bigint REFERENCES manufacturers(id),
  country_code     char(2) REFERENCES countries(code),
  logo_url         text,
  website          text,
  is_active        boolean NOT NULL DEFAULT true,
  data_source_id   bigint NOT NULL REFERENCES data_sources(id),
  metadata         jsonb NOT NULL DEFAULT '{}',
  TS
);
CREATE INDEX ON brands USING gin (name gin_trgm_ops);

CREATE TABLE brand_translations (
  brand_id               bigint REFERENCES brands(id) ON DELETE CASCADE,
  locale                 varchar(8) REFERENCES languages(code),
  display_name           text,
  description            text,
  is_machine_translated  boolean NOT NULL DEFAULT false,
  TS,
  PRIMARY KEY (brand_id, locale)
);

CREATE TABLE brand_categories (
  brand_id        bigint REFERENCES brands(id) ON DELETE CASCADE,
  category_id     bigint REFERENCES categories(id) ON DELETE CASCADE,
  is_confirmed    boolean NOT NULL DEFAULT false,  -- явно подтверждено источником, а не выведено из товаров
  data_source_id  bigint REFERENCES data_sources(id),
  TS,
  PRIMARY KEY (brand_id, category_id)
);
CREATE INDEX ON brand_categories (category_id);
```

---

## 4. Товарный каталог

```sql
CREATE TABLE products (
  id                        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  sku                       text UNIQUE,              -- внутренний мастер-SKU
  slug                      text NOT NULL UNIQUE,
  brand_id                  bigint REFERENCES brands(id),
  manufacturer_id           bigint REFERENCES manufacturers(id),
  model                     text,
  manufacturer_part_number  text,                     -- MPN, артикул производителя
  primary_category_id       bigint NOT NULL REFERENCES categories(id),
  country_of_origin         char(2) REFERENCES countries(code),
  status                    text NOT NULL DEFAULT 'draft'
                            CHECK (status IN ('draft','pending_review','published','archived','blocked')),
  data_source_id            bigint NOT NULL REFERENCES data_sources(id),
  extra_attributes          jsonb NOT NULL DEFAULT '{}',  -- нераспознанные характеристики источника (не фильтруются)
  version                   integer NOT NULL DEFAULT 1,   -- оптимистическая блокировка
  published_at              timestamptz,
  TS,
  CHECK (status <> 'published' OR published_at IS NOT NULL)
);
CREATE INDEX ON products (primary_category_id, status, id);
CREATE INDEX ON products (brand_id, id);
CREATE INDEX ON products (brand_id, manufacturer_part_number) WHERE manufacturer_part_number IS NOT NULL;
CREATE INDEX ON products (updated_at, id);   -- инкрементальная синхронизация и переиндексация

CREATE TABLE product_translations (
  product_id             bigint REFERENCES products(id) ON DELETE CASCADE,
  locale                 varchar(8) REFERENCES languages(code),
  name                   text NOT NULL CHECK (length(btrim(name)) > 0),
  short_description      text,
  description            text,
  is_machine_translated  boolean NOT NULL DEFAULT false,
  TS,
  PRIMARY KEY (product_id, locale)
);

CREATE TABLE product_categories (            -- ДОПОЛНИТЕЛЬНЫЕ категории (основная хранится в products)
  product_id      bigint REFERENCES products(id) ON DELETE CASCADE,
  category_id     bigint REFERENCES categories(id) ON DELETE RESTRICT,
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, category_id)
  -- триггер: category_id <> products.primary_category_id
);
CREATE INDEX ON product_categories (category_id, product_id);

CREATE TABLE product_variants (    -- у каждого товара есть минимум один вариант (по умолчанию)
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id   bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  sku          text UNIQUE,
  variant_key  text NOT NULL DEFAULT '',   -- канонизированные значения осей: "a12=o345;a13=o901"
  is_default   boolean NOT NULL DEFAULT false,
  status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive','archived')),
  sort_order   integer NOT NULL DEFAULT 0,
  TS,
  UNIQUE (product_id, variant_key),
  UNIQUE (id, product_id)                  -- цель составного FK
);
CREATE UNIQUE INDEX ON product_variants (product_id) WHERE is_default;

CREATE TABLE product_identifiers (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id      bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  variant_id      bigint,
  id_type         text NOT NULL CHECK (id_type IN
                  ('mpn','supplier_sku','kaspi_product_code','external_code','isbn','other')),
  scope           text NOT NULL DEFAULT '',  -- область уникальности, например код поставщика
  value           text NOT NULL CHECK (length(btrim(value)) > 0),
  data_source_id  bigint REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id) ON DELETE CASCADE,
  UNIQUE (id_type, scope, value)
);
CREATE INDEX ON product_identifiers (product_id);

CREATE TABLE product_barcodes (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id         bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  variant_id         bigint,
  barcode_type       text NOT NULL CHECK (barcode_type IN ('EAN13','EAN8','UPCA','UPCE','GTIN14','ISBN13','OTHER')),
  value              text NOT NULL,
  gtin14             text GENERATED ALWAYS AS
                     (CASE WHEN barcode_type <> 'OTHER' THEN lpad(value, 14, '0') END) STORED,
  check_digit_valid  boolean NOT NULL,     -- вычисляет функция gtin_is_valid()
  is_primary         boolean NOT NULL DEFAULT false,
  data_source_id     bigint REFERENCES data_sources(id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id) ON DELETE CASCADE,
  CHECK (barcode_type = 'OTHER' OR value ~ '^[0-9]{8,14}$')
);
CREATE UNIQUE INDEX ON product_barcodes (gtin14) WHERE gtin14 IS NOT NULL;  -- один GTIN — один товар
CREATE INDEX ON product_barcodes (product_id);

-- ===== Typed EAV =====
CREATE TABLE product_attribute_values (
  product_id          bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  id                  bigint GENERATED ALWAYS AS IDENTITY,
  attribute_id        bigint NOT NULL,
  data_type           text   NOT NULL,             -- копия attributes.data_type для CHECK
  locale              varchar(8) REFERENCES languages(code),  -- только для локализуемых строк
  option_id           bigint,
  value_string        text,
  value_integer       bigint,
  value_decimal       numeric,
  value_boolean       boolean,
  value_date          date,
  value_range         numrange,                    -- в базовой единице
  unit_id             bigint REFERENCES units(id), -- единица исходного значения
  value_numeric_base  numeric,                     -- integer/decimal, приведённые к базовой единице (для фильтров)
  raw_value           text,                        -- значение как в источнике
  position            smallint NOT NULL DEFAULT 0, -- порядок для множественных
  data_source_id      bigint REFERENCES data_sources(id),
  TS,
  PRIMARY KEY (product_id, id),                    -- partition-ready: ключ партиционирования в PK
  FOREIGN KEY (attribute_id, data_type) REFERENCES attributes(id, data_type),
  FOREIGN KEY (option_id, attribute_id) REFERENCES attribute_options(id, attribute_id),
  CHECK (locale IS NULL OR data_type = 'string'),
  CHECK (CASE data_type
    WHEN 'string'     THEN value_string  IS NOT NULL AND num_nonnulls(option_id, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'integer'    THEN value_integer IS NOT NULL AND num_nonnulls(option_id, value_string,  value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'decimal'    THEN value_decimal IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_boolean, value_date, value_range) = 0
    WHEN 'boolean'    THEN value_boolean IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_decimal, value_date, value_range) = 0
    WHEN 'date'       THEN value_date    IS NOT NULL AND num_nonnulls(option_id, value_string,  value_integer, value_decimal, value_boolean, value_range) = 0
    WHEN 'range'      THEN value_range   IS NOT NULL AND NOT isempty(value_range)
                           AND num_nonnulls(option_id, value_string, value_integer, value_decimal, value_boolean, value_date) = 0
    WHEN 'enum'       THEN option_id IS NOT NULL AND num_nonnulls(value_string, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
    WHEN 'multi_enum' THEN option_id IS NOT NULL AND num_nonnulls(value_string, value_integer, value_decimal, value_boolean, value_date, value_range) = 0
  END)
);
CREATE UNIQUE INDEX pav_uq_position ON product_attribute_values (product_id, attribute_id, locale, position) NULLS NOT DISTINCT;
CREATE UNIQUE INDEX pav_uq_option   ON product_attribute_values (product_id, attribute_id, option_id) WHERE option_id IS NOT NULL;
-- индексы фильтрации: attribute_id первым, product_id последним (index-only scan)
CREATE INDEX pav_f_option  ON product_attribute_values (attribute_id, option_id, product_id)          WHERE option_id IS NOT NULL;
CREATE INDEX pav_f_numeric ON product_attribute_values (attribute_id, value_numeric_base, product_id) WHERE value_numeric_base IS NOT NULL;
CREATE INDEX pav_f_bool    ON product_attribute_values (attribute_id, value_boolean, product_id)      WHERE value_boolean IS NOT NULL;
CREATE INDEX pav_f_date    ON product_attribute_values (attribute_id, value_date, product_id)         WHERE value_date IS NOT NULL;
CREATE INDEX pav_f_range   ON product_attribute_values USING gist (attribute_id, value_range)         WHERE value_range IS NOT NULL;

CREATE TABLE variant_attribute_values (
  -- та же структура и те же CHECK/FK, что у product_attribute_values,
  -- но вместо product_id:
  variant_id  bigint NOT NULL REFERENCES product_variants(id) ON DELETE CASCADE,
  id          bigint GENERATED ALWAYS AS IDENTITY,
  -- attribute_id, data_type, locale, option_id, value_* , unit_id, value_numeric_base, raw_value, position, data_source_id, TS
  PRIMARY KEY (variant_id, id)
  -- допускаются только характеристики с category_attributes.is_variant = true
);
-- индексы: uq (variant_id, attribute_id, locale, position), uq (variant_id, attribute_id, option_id),
--          f (attribute_id, option_id, variant_id), f (attribute_id, value_numeric_base, variant_id)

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
  alt               jsonb NOT NULL DEFAULT '{}',
  sort_order        integer NOT NULL DEFAULT 0,
  is_primary        boolean NOT NULL DEFAULT false,
  license_type      text NOT NULL DEFAULT 'unknown' CHECK (license_type IN
                    ('own','supplier_granted','manufacturer_granted','public_domain','cc_by','cc_by_sa','unknown')),
  rights_holder     text,
  rights_confirmed  boolean NOT NULL DEFAULT false,   -- API отдаёт только подтверждённые
  rights_evidence   text,
  data_source_id    bigint REFERENCES data_sources(id),
  TS,
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id) ON DELETE CASCADE,
  CHECK (source_url IS NOT NULL OR storage_key IS NOT NULL),
  CHECK (NOT rights_confirmed OR license_type <> 'unknown')
);
CREATE UNIQUE INDEX ON product_media (product_id, sha256) WHERE sha256 IS NOT NULL;
CREATE UNIQUE INDEX ON product_media (product_id) WHERE is_primary;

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
  sha256            bytea,
  rights_confirmed  boolean NOT NULL DEFAULT false,
  data_source_id    bigint REFERENCES data_sources(id),
  TS,
  CHECK (valid_until IS NULL OR issued_at IS NULL OR valid_until >= issued_at),
  CHECK (file_url IS NOT NULL OR storage_key IS NOT NULL OR document_number IS NOT NULL)
);
CREATE INDEX ON product_documents (product_id);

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
CREATE INDEX ON product_relations (related_product_id);

CREATE TABLE product_search_documents (       -- [доп.] денормализованный индекс поиска и фильтров, см. §8
  product_id           bigint PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
  primary_category_id  bigint NOT NULL REFERENCES categories(id),
  category_ids         bigint[] NOT NULL,  -- все категории товара и все их предки
  brand_id             bigint REFERENCES brands(id),
  status               text NOT NULL,
  option_ids           bigint[] NOT NULL DEFAULT '{}',  -- все enum/multi_enum значения товара и вариантов
  true_flag_attr_ids   bigint[] NOT NULL DEFAULT '{}',  -- boolean-характеристики со значением true
  search_vector        tsvector NOT NULL,  -- ru: 'russian'; kk/en: 'simple'/'english'; веса A/B/C
  name_ru              text,
  min_price            numeric(14,2),
  offers_count         integer NOT NULL DEFAULT 0,
  has_stock            boolean NOT NULL DEFAULT false,
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON product_search_documents USING gin (category_ids);
CREATE INDEX ON product_search_documents USING gin (option_ids);
CREATE INDEX ON product_search_documents USING gin (search_vector);
CREATE INDEX ON product_search_documents USING gin (name_ru gin_trgm_ops);
CREATE INDEX ON product_search_documents (primary_category_id, status, min_price, product_id);
```

---

## 5. Коммерческие данные (карточка отделена от предложений)

```sql
CREATE TABLE regions (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  country_code  char(2) NOT NULL REFERENCES countries(code),
  code          text NOT NULL UNIQUE,
  kato_code     text UNIQUE,                 -- классификатор КАТО (Казахстан)
  names         jsonb NOT NULL CHECK (names ? 'ru'),
  TS
);

CREATE TABLE cities (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  region_id  bigint NOT NULL REFERENCES regions(id),
  code       text NOT NULL UNIQUE,
  kato_code  text UNIQUE,
  names      jsonb NOT NULL CHECK (names ? 'ru'),
  latitude   numeric(9,6),
  longitude  numeric(9,6),
  is_active  boolean NOT NULL DEFAULT true,
  TS
);

CREATE TABLE sellers (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  name            text NOT NULL,
  legal_name      text,
  bin             char(12) UNIQUE CHECK (bin ~ '^[0-9]{12}$'),  -- БИН/ИИН
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','closed')),
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  TS
);

CREATE TABLE seller_products (     -- сопоставление SKU продавца с карточкой каталога
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_id       bigint NOT NULL REFERENCES sellers(id) ON DELETE CASCADE,
  seller_sku      text NOT NULL,
  seller_title    text,
  product_id      bigint REFERENCES products(id),
  variant_id      bigint,
  match_status    text NOT NULL DEFAULT 'pending' CHECK (match_status IN ('pending','matched','rejected')),
  match_method    text CHECK (match_method IN ('gtin','brand_mpn','source_code','manual')),
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  TS,
  UNIQUE (seller_id, seller_sku),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id),
  CHECK (match_status <> 'matched' OR variant_id IS NOT NULL)
);
CREATE INDEX ON seller_products (product_id);
CREATE INDEX ON seller_products (variant_id);

CREATE TABLE offers (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_product_id  bigint NOT NULL REFERENCES seller_products(id) ON DELETE CASCADE,
  condition          text NOT NULL DEFAULT 'new' CHECK (condition IN ('new','used','refurbished')),
  status             text NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','out_of_stock','archived')),
  min_order_qty      integer NOT NULL DEFAULT 1 CHECK (min_order_qty >= 1),
  max_order_qty      integer CHECK (max_order_qty >= min_order_qty),
  warranty_months    smallint CHECK (warranty_months >= 0),
  data_source_id     bigint NOT NULL REFERENCES data_sources(id),
  TS,
  UNIQUE (seller_product_id, condition)
) WITH (fillfactor = 85);

CREATE TABLE offer_prices (        -- текущие цены
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  offer_id    bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  city_id     bigint REFERENCES cities(id),          -- NULL = цена для всех городов
  price_type  text NOT NULL DEFAULT 'regular' CHECK (price_type IN ('regular','sale')),
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  currency    char(3) NOT NULL DEFAULT 'KZT' CHECK (currency ~ '^[A-Z]{3}$'),
  valid_from  timestamptz NOT NULL DEFAULT now(),
  valid_to    timestamptz,
  TS,
  CHECK (valid_to IS NULL OR valid_to > valid_from),
  EXCLUDE USING gist (offer_id WITH =, (coalesce(city_id, 0)) WITH =, price_type WITH =,
                      tstzrange(valid_from, valid_to) WITH &&)   -- нет пересекающихся периодов
) WITH (fillfactor = 80);

CREATE TABLE price_history (       -- журнал, только INSERT; пишет триггер на offer_prices
  id             bigint GENERATED ALWAYS AS IDENTITY,
  recorded_at    timestamptz NOT NULL DEFAULT now(),
  offer_id       bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  city_id        bigint REFERENCES cities(id),
  price_type     text NOT NULL,
  old_amount     numeric(14,2),
  new_amount     numeric(14,2) NOT NULL,
  currency       char(3) NOT NULL,
  import_job_id  bigint REFERENCES import_jobs(id),
  PRIMARY KEY (recorded_at, id)
) PARTITION BY RANGE (recorded_at);   -- помесячно; кандидат №1 на партиционирование
CREATE INDEX ON price_history (offer_id, recorded_at DESC);

CREATE TABLE warehouses (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_id        bigint NOT NULL REFERENCES sellers(id) ON DELETE CASCADE,
  code             text NOT NULL,
  name             text,
  city_id          bigint NOT NULL REFERENCES cities(id),
  address          text,
  is_pickup_point  boolean NOT NULL DEFAULT false,
  is_active        boolean NOT NULL DEFAULT true,
  TS,
  UNIQUE (seller_id, code)
);

CREATE TABLE stock_items (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  warehouse_id  bigint NOT NULL REFERENCES warehouses(id) ON DELETE CASCADE,
  offer_id      bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  quantity      integer NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  reserved      integer NOT NULL DEFAULT 0 CHECK (reserved >= 0 AND reserved <= quantity),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (warehouse_id, offer_id)
  -- триггер: warehouses.seller_id = seller_products.seller_id предложения
) WITH (fillfactor = 80);
CREATE INDEX ON stock_items (offer_id);

CREATE TABLE delivery_methods (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code       text NOT NULL UNIQUE,          -- pickup, courier, postal, ...
  names      jsonb NOT NULL CHECK (names ? 'ru'),
  is_active  boolean NOT NULL DEFAULT true,
  TS
);

CREATE TABLE offer_delivery (
  id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  offer_id            bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  delivery_method_id  bigint NOT NULL REFERENCES delivery_methods(id),
  city_id             bigint REFERENCES cities(id),     -- NULL = все города
  price               numeric(14,2) NOT NULL DEFAULT 0 CHECK (price >= 0),
  currency            char(3) NOT NULL DEFAULT 'KZT',
  min_days            smallint CHECK (min_days >= 0),
  max_days            smallint CHECK (max_days >= min_days),
  is_available        boolean NOT NULL DEFAULT true,
  TS,
  UNIQUE NULLS NOT DISTINCT (offer_id, delivery_method_id, city_id)
);
```

---

## 6. Импорт и синхронизация

```sql
CREATE TABLE import_jobs (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  job_type        text NOT NULL CHECK (job_type IN ('kaspi_classifier','file_json','file_xml','file_csv',
                  'file_xlsx','supplier_feed','reindex_search','coverage_report')),
  status          text NOT NULL DEFAULT 'queued' CHECK (status IN
                  ('queued','running','paused','succeeded','partially_succeeded','failed','cancelled')),
  is_dry_run      boolean NOT NULL DEFAULT false,
  params          jsonb NOT NULL DEFAULT '{}',   -- стадии, файл, лимиты; без секретов
  stats           jsonb NOT NULL DEFAULT '{}',
  triggered_by    text NOT NULL,
  started_at      timestamptz,
  finished_at     timestamptz,
  heartbeat_at    timestamptz,                   -- обнаружение «зависших» заданий
  error_message   text,
  created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ON import_jobs (data_source_id, job_type)
  WHERE status IN ('queued','running') AND NOT is_dry_run;   -- не более одного активного задания

CREATE TABLE import_batches (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  import_job_id      bigint NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
  stage              text NOT NULL CHECK (stage IN ('categories','category_tree','attribute_groups',
                     'attributes','attribute_options','units','brands','products',
                     'product_attribute_values','variants','offers')),
  seq                integer NOT NULL,
  status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','succeeded','failed','skipped')),
  attempt            smallint NOT NULL DEFAULT 0,
  input_ref          text,          -- страница API / код категории / диапазон строк файла
  records_total      integer NOT NULL DEFAULT 0,
  records_inserted   integer NOT NULL DEFAULT 0,
  records_updated    integer NOT NULL DEFAULT 0,
  records_unchanged  integer NOT NULL DEFAULT 0,
  records_failed     integer NOT NULL DEFAULT 0,
  started_at         timestamptz,
  finished_at        timestamptz,
  last_error         text,
  UNIQUE (import_job_id, stage, seq)
);

CREATE TABLE raw_import_records (
  id                  bigint GENERATED ALWAYS AS IDENTITY,
  fetched_at          timestamptz NOT NULL DEFAULT now(),
  data_source_id      bigint NOT NULL REFERENCES data_sources(id),
  import_job_id       bigint REFERENCES import_jobs(id),
  import_batch_id     bigint REFERENCES import_batches(id),
  entity_type         text NOT NULL,
  external_key        text NOT NULL,
  payload             jsonb NOT NULL,
  payload_sha256      bytea NOT NULL CHECK (octet_length(payload_sha256) = 32),
  request_meta        jsonb NOT NULL DEFAULT '{}',   -- url, параметры, HTTP-статус; токен маскируется
  process_status      text NOT NULL DEFAULT 'pending' CHECK (process_status IN
                      ('pending','processed','unchanged','failed')),
  processed_at        timestamptz,
  PRIMARY KEY (id)
);
CREATE UNIQUE INDEX ON raw_import_records (data_source_id, entity_type, external_key, payload_sha256);
CREATE INDEX ON raw_import_records (import_job_id, process_status);

CREATE TABLE import_errors (
  id                     bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  import_job_id          bigint NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
  import_batch_id        bigint REFERENCES import_batches(id) ON DELETE CASCADE,
  raw_import_record_id   bigint REFERENCES raw_import_records(id),
  stage                  text,
  severity               text NOT NULL CHECK (severity IN ('warning','error','fatal')),
  error_code             text NOT NULL,    -- ATTR_TYPE_MISMATCH, OPTION_NOT_ALLOWED, HTTP_429, ...
  message                text NOT NULL,
  entity_type            text,
  external_key           text,
  details                jsonb NOT NULL DEFAULT '{}',
  is_retryable           boolean NOT NULL DEFAULT false,
  created_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON import_errors (import_job_id, severity, error_code);

CREATE TABLE sync_checkpoints (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  stream          text NOT NULL,           -- kaspi.categories, kaspi.attributes, kaspi.attribute_values
  cursor          jsonb NOT NULL DEFAULT '{}',   -- {"last_category_code":"...","completed":1234}
  import_job_id   bigint REFERENCES import_jobs(id),
  last_success_at timestamptz,
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (data_source_id, stream)
);

CREATE TABLE external_identifiers (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id     bigint NOT NULL REFERENCES data_sources(id),
  entity_type        text NOT NULL CHECK (entity_type IN ('category','attribute_group','attribute',
                     'attribute_option','unit','brand','manufacturer','product','variant',
                     'seller','offer','warehouse','city')),
  external_id        text NOT NULL,
  entity_id          bigint NOT NULL,       -- полиморфная ссылка (без FK, контролирует job целостности)
  last_payload_sha256 bytea,
  is_present_in_source boolean NOT NULL DEFAULT true,
  first_seen_at      timestamptz NOT NULL DEFAULT now(),
  last_seen_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (data_source_id, entity_type, external_id)
);
CREATE INDEX ON external_identifiers (entity_type, entity_id);

CREATE TABLE source_volume_snapshots (     -- [доп.] подтверждённый объём источника, см. §8
  id                   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id       bigint NOT NULL REFERENCES data_sources(id),
  entity_type          text NOT NULL,
  scope                text NOT NULL DEFAULT '',   -- '' = весь источник; иначе код категории
  expected_count       bigint NOT NULL CHECK (expected_count >= 0),
  confirmation_method  text NOT NULL CHECK (confirmation_method IN
                       ('api_full_list','api_total_field','provider_statement','file_manifest')),
  evidence             jsonb NOT NULL DEFAULT '{}',
  import_job_id        bigint REFERENCES import_jobs(id),
  observed_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON source_volume_snapshots (data_source_id, entity_type, scope, observed_at DESC);

CREATE TABLE catalog_audit_logs (
  id             bigint GENERATED ALWAYS AS IDENTITY,
  occurred_at    timestamptz NOT NULL DEFAULT now(),
  actor_type     text NOT NULL CHECK (actor_type IN ('user','api_client','import','system')),
  actor_id       text,
  action         text NOT NULL CHECK (action IN ('insert','update','delete','status_change',
                 'mapping_confirm','mapping_reject','tree_move')),
  entity_type    text NOT NULL,
  entity_id      bigint NOT NULL,
  import_job_id  bigint REFERENCES import_jobs(id),
  changes        jsonb NOT NULL DEFAULT '{}',   -- {"field":[old,new]}
  PRIMARY KEY (occurred_at, id)
) PARTITION BY RANGE (occurred_at);
CREATE INDEX ON catalog_audit_logs (entity_type, entity_id, occurred_at DESC);

CREATE TABLE api_clients (                -- [доп.] авторизация административных endpoints, см. §8
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name          text NOT NULL UNIQUE,
  role          text NOT NULL CHECK (role IN ('admin','importer','reader')),
  token_sha256  bytea NOT NULL UNIQUE CHECK (octet_length(token_sha256) = 32),  -- сам токен не хранится
  is_active     boolean NOT NULL DEFAULT true,
  expires_at    timestamptz,
  last_used_at  timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now()
);
```

---

## 7. Логика целостности (функции и триггеры)

### 7.1 Дерево категорий

| Механизм | Реализация |
|---|---|
| Запрет цикла | `BEFORE INSERT OR UPDATE OF parent_id ON categories`: если `EXISTS (SELECT 1 FROM category_closure WHERE ancestor_id = NEW.id AND descendant_id = NEW.parent_id)`, то `RAISE EXCEPTION 'category cycle'`. Самоссылку запрещает `CHECK`. |
| Гонки | Все изменения дерева берут `pg_advisory_xact_lock(hashtext('category_tree'))`: два параллельных перемещения не создадут цикл. |
| Closure | `AFTER INSERT`: строка `(id,id,0)` и пути от предков родителя. `AFTER UPDATE OF parent_id`: удаляются пути «внешние предки → поддерево», вставляется декартово произведение «новые предки × поддерево». |
| `level`, `is_leaf` | Пересчитываются тем же триггером для поддерева и старого и нового родителя. |
| Проверка | Функция `catalog_check_closure()` сравнивает closure с результатом Recursive CTE по `parent_id` и возвращает расхождения. Используется в тестах и аудите (STAGE 10). |

```sql
-- Все потомки (closure — основной путь в API)
SELECT c.* FROM category_closure cc JOIN categories c ON c.id = cc.descendant_id
WHERE cc.ancestor_id = $1 AND cc.depth > 0 ORDER BY cc.depth, c.sort_order;

-- Хлебные крошки (предки)
SELECT c.* FROM category_closure cc JOIN categories c ON c.id = cc.ancestor_id
WHERE cc.descendant_id = $1 ORDER BY cc.depth DESC;

-- То же через Recursive CTE (эталон для проверки closure)
WITH RECURSIVE sub AS (
  SELECT id, parent_id, 0 AS depth FROM categories WHERE id = $1
  UNION ALL
  SELECT c.id, c.parent_id, s.depth + 1 FROM categories c JOIN sub s ON c.parent_id = s.id
) CYCLE id SET is_cycle USING path      -- защита CTE от цикла (PG14+)
SELECT * FROM sub;
```

### 7.2 Наследование характеристик

Для категории `C` действующей считается характеристика `A`, описанная в ближайшей категории-предке `X` (включая саму `C`), если `X = C` или `applies_to_descendants = true`. Строка с `is_excluded = true` отменяет унаследованную характеристику. Более близкая строка переопределяет флаги и `validation_rules`.

```sql
CREATE VIEW category_effective_attributes AS
SELECT * FROM (
  SELECT DISTINCT ON (cc.descendant_id, ca.attribute_id)
         cc.descendant_id AS category_id, ca.category_id AS defined_in_category_id,
         cc.depth AS inherited_depth, ca.attribute_id, ca.group_id, ca.is_required, ca.is_filterable,
         ca.is_searchable, ca.is_comparable, ca.is_variant, ca.is_multiple, ca.display_order,
         ca.validation_rules, ca.is_excluded
  FROM category_closure cc
  JOIN category_attributes ca ON ca.category_id = cc.ancestor_id
  WHERE cc.depth = 0 OR ca.applies_to_descendants
  ORDER BY cc.descendant_id, ca.attribute_id, cc.depth
) t WHERE NOT is_excluded;
```

Если на STAGE 09 представление окажется медленным, его заменит `MATERIALIZED VIEW` с обновлением после изменений классификатора (классификатор меняется редко).

### 7.3 Проверка значений характеристик

| Требование ТЗ | Где проверяется |
|---|---|
| Соответствие значения типу | **Декларативно**: составной FK `(attribute_id, data_type) → attributes(id, data_type)` и `CHECK` по `data_type`. Тип характеристики нельзя сменить, пока есть значения: FK не даст. |
| Допустимые значения enum | **Декларативно**: FK `(option_id, attribute_id) → attribute_options(id, attribute_id)`: опция обязана принадлежать этой характеристике. Ограничение опции категорией (`attribute_options.category_id`) проверяет функция валидации. |
| Характеристика соответствует категории товара | Statement-level `AFTER INSERT OR UPDATE` триггер с transition table (set-based, пригоден для пакетного импорта). Значение допустимо, если атрибут входит в `category_effective_attributes` основной или дополнительной категории товара. |
| Единичные и множественные значения | Тот же триггер: при `is_multiple = false` у товара не больше одной строки на атрибут (и на язык). |
| Числовые диапазоны, длина, шаблон | Функция `validate_attribute_value(attr, rules, row)` вызывается в триггере. Go-валидатор делает ту же проверку до записи и в режиме dry-run. |
| Обязательные характеристики перед публикацией | `BEFORE UPDATE OF status ON products WHEN (NEW.status = 'published')` вызывает `validate_product(id)`. Функция возвращает список нарушений; если он не пуст — `RAISE`. Проверяются обязательные характеристики (для `is_variant` — на каждом активном варианте), листовая основная категория, наличие названия на `ru`. |
| Варианты | `variant_attribute_values` принимает только атрибуты с `is_variant = true`. `variant_key` строится из этих значений и уникален в пределах товара. |

Новая категория с новым набором характеристик создаётся строками в `categories`, `attributes`, `category_attributes`, `attribute_options`. **DDL не меняется.**

---

## 8. Дополнительные таблицы (сверх ТЗ) — обоснование

| Таблица | Зачем нужна | Почему не обойтись существующими |
|---|---|---|
| `languages` | FK для `locale` во всех `*_translations`. | Без справочника язык хранится свободным текстом. ENUM-тип потребовал бы `ALTER TYPE` для нового языка. |
| `product_search_documents` | Одна строка на товар: предки категорий, все опции, tsvector, мин. цена. Фильтр «категория + бренд + 3 характеристики + цена» выполняется одним GIN-запросом без N JOIN к EAV на 300 млн строк. | EAV остаётся источником истины. Без денормализованного слоя фасетный поиск по десяткам миллионов товаров не масштабируется. |
| `source_volume_snapshots` | Хранит **подтверждённый** объём источника (сколько категорий вернул API, сколько строк заявлено в манифесте файла) с методом подтверждения. | Требование ТЗ §14 «% покрытия относительно подтверждённого объёма» невыполнимо без знаменателя с доказательством. |
| `api_clients` | Роли `admin`/`importer`/`reader` для административных endpoints. Хранится только SHA-256 токена. | ТЗ требует отдельной авторизации и роли администратора. Статический токен из env не даёт ролей, отзыва и журнала использования. |

Представления (не таблицы): `category_effective_attributes` (§7.2), `catalog_coverage_v` (агрегаты для отчёта о покрытии, STAGE 10).

---

## 9. Масштабирование

Оценка для 20 млн товаров × ~15 значений = **~300 млн строк** `product_attribute_values` (≈ 35–45 ГБ с индексами).

| Таблица | Решение | Когда |
|---|---|---|
| `product_attribute_values`, `variant_attribute_values` | PK уже содержит `product_id`/`variant_id`, поэтому переход на `PARTITION BY HASH (product_id)` (16–32 секции) не меняет ключи и запросы. | Решение на STAGE 09 по результатам нагрузочного теста и `EXPLAIN (ANALYZE, BUFFERS)`. |
| `price_history`, `catalog_audit_logs` | `PARTITION BY RANGE` помесячно, создаётся сразу. Это журналы только для записи; старые секции архивируются через `DETACH`. | STAGE 02 |
| `raw_import_records` | Кандидат на помесячные секции по `fetched_at`; хранение ограничено политикой (например, 90 дней). | STAGE 09 |
| `offer_prices`, `stock_items`, `offers` | `fillfactor 80–85` для HOT-обновлений, отдельные настройки autovacuum. | STAGE 02 |

Пакетная запись: `pgx.CopyFrom` во временную staging-таблицу, затем `INSERT ... ON CONFLICT DO UPDATE ... WHERE (колонки) IS DISTINCT FROM EXCLUDED.(колонки)`: неизменённые строки не перезаписываются и не раздувают WAL.

---

## 10. Изменения при реализации (STAGE 02)

Окончательный DDL — в `migrations/00001…00014`. Актуальный перечень колонок с описаниями — [DATA_DICTIONARY.md](DATA_DICTIONARY.md) (генерируется `make dict`). Отличия от проекта выше:

| Проект STAGE 01 | Реализация STAGE 02 | Причина |
|---|---|---|
| `value_numeric_base` (значение в базовой единице) | `value_numeric` — в единице **характеристики**; исходные `value_decimal`/`value_integer` + `unit_id` (и `raw_value`) сохраняются, пересчёт триггером через `unit_convert()` | Фильтры по атрибуту сравнивают значения в одной единице без знания базовой |
| `is_machine_translated boolean` во `*_translations` | `translation_method` (source/manual/machine), `translation_provider`, `translated_from`, `review_status` (unreviewed/approved/rejected), `reviewed_by`, `reviewed_at` | Решение №3: машинный перевод с источником и статусом проверки |
| `category_external_mappings` без метода сопоставления | `match_method` (9 значений: one_to_one_import … manual), `confidence 0..1`, `external_path`, `external_level` | Решение №2: автосопоставление с подтверждением оператором |
| `product_variants.variant_key NOT NULL` | nullable; заполняется триггером по осям варианта | Вариант без осей (единственный) допустим |
| `data_sources.kind` без `system` | добавлен `system` (источник системных узлов, напр. `system.unplaced.kaspi`) | Не смешивать системные данные с demo/reference |
| `api_clients` с ролью | + `permissions text[]`, `auth_type` (api_token/oidc), `token_sha256`, `token_prefix`, `oidc_issuer`, `oidc_subject`; функции `role_permissions()`, `api_client_effective_permissions()` | Решение №4 + задел под JWT/OIDC |
| Блокировка дерева в row-триггере | Миграция 00013: advisory lock на уровне оператора (`categories_tree_lock`) до взятия строковых блокировок | Исключает deadlock при конкурентных перемещениях |
| — | Миграция 00014: частичные индексы по `import_job_id` в `price_history`, `source_volume_snapshots`, `sync_checkpoints` | Тест «каждый FK покрыт индексом» |

## 11. Изменения STAGE 03 — внешние классификаторы

| Объект | Назначение |
|---|---|
| `external_categories` (52-я таблица, миграция 00015) | Узлы внешнего классификатора как есть: `(data_source_id, external_code)` уникальны, `parent_code` — составной FK на ту же таблицу (DEFERRABLE), `names` по языкам, `path_codes`, `level`, `is_leaf`, `is_present_in_source`, ссылка на `raw_import_records`. Циклы отклоняются триггером уровня оператора `EXTERNAL_CATEGORY_CYCLE`. |
| FK `category_external_mappings (data_source_id, external_code) → external_categories` | Сопоставление всегда указывает на реальный внешний узел. |
| `category_data_classes` (представление) | `demo` — источник `is_demo`; `system` — служебный узел; `unconfirmed` — реальный источник, размещение не подтверждено; `real` — подтверждено оператором. |
| `catalog_normalize_title(text)` + GIN-триграммный индекс | Нормализованное название: регистр, ё→е, пунктуация, союзы. |
| `catalog_stem_title(text, locale)` + индекс (миграция 00016) | Основы слов по Snowball (ru, en; для kk — `simple`). |
| `catalog_match_external_categories(source, min_similarity, top, include_demo)` | Сопоставитель: `exact_code` (1.0) → `exact_title` (0.90) → `normalized_title` (0.85, по основам слов — 0.82) → `fuzzy_title` (0.8 × similarity) → `parent_path` (0.97 / +0.10, если родитель уже сопоставлен). Пишет только `proposed`, лучшие 3 на узел. |
| Источники `google_product_taxonomy` (file_import) и `kaspi_fixtures` (demo) | Вторые добавлены, чтобы фикстуры Kaspi никогда не смешивались с `kaspi_api`. |

Почему отдельная таблица, а не строки `category_external_mappings` со статусом `unmapped`: сопоставление — это связь многие-ко-многим (один внешний узел, несколько кандидатов). Названия по языкам, родитель, присутствие в источнике и хеш выгрузки относятся к самому узлу. Если хранить их в сопоставлениях, они дублировались бы по всем кандидатам и не давали бы проверить дерево источника (родители и циклы) до сопоставления.

## 12. Изменения STAGE 04 — классификатор характеристик (миграция 00017)

| Объект | Назначение |
|---|---|
| `data_sources.license_status` (`verified` / `not_required` / `not_stated` / `restricted`), `usage_scope` (`production` / `development` / `demo`) | Условия использования источника и допустимая область. CHECK `data_sources_demo_scope`: демо-источник — только `demo`. Google Product Taxonomy: `not_stated` + `development` (внешний классификатор для разработки и сопоставления). |
| Источник `kaspigoods_core` | Редакционные решения KASPIGOODS (базовые характеристики, синонимы). Не данные Kaspi. |
| `category_data_classes` (новая версия) | Добавлен класс `license_pending`: размещение подтверждено, но у источника нет проверенных условий (`usage_scope <> production` или лицензия не `verified`/`not_required`). |
| `category_synonyms`, `attribute_synonyms`, `attribute_option_synonyms` | Синонимы ru/kk/en: `term`, вычисляемый `term_normalized` (уникален для сущности и языка), `kind` (synonym, abbreviation, misspelling, search_term, former_name, supplier_term), метод перевода (machine требует провайдера), статус проверки, источник. Используются поиском и сопоставлением; `rejected` не используются. |
| `attribute_group_translations` | Названия групп характеристик по языкам со статусом проверки (раньше — только jsonb `names`). |
| `attributes.status` (`proposed` / `confirmed` / `deprecated`), `category_attributes.status` (`proposed` / `confirmed`) | Импортированные характеристики и привязки ждут оператора. Подтверждённую привязку импорт не меняет и не удаляет. |
| `attribute_data_classes` (представление) | `demo` / `deprecated` / `confirmed` / `imported`. |
| `catalog_resolve_unit(text)` | Единица по коду, символу или названию с учётом словоформ (ru/kk/en). Неоднозначность → NULL: «г» — грамм, «г.» — год. |
| `external_attributes` | Характеристики внешнего источника как есть: код, названия, группа, исходный и приведённый тип, множественность, исходная и распознанная единица, `extra` (в т.ч. `derived_*` — вычислено из кода), хеш, ссылка на `raw_import_records`, присутствие в источнике. |
| `external_attribute_bindings` | Где действует характеристика источника: категория внешнего классификатора (того же или другого источника, FK на `external_categories`), обязательность, фильтр, ось вариантов, исключение. |
| `external_attribute_values` | Значения справочных характеристик источника и их сопоставление с `attribute_options` (`unmapped` → `proposed`/`confirmed`/`rejected`). |
| `attribute_external_mappings` | Сопоставление характеристик источников с характеристиками KASPIGOODS: `proposed` → `confirmed`/`rejected`, метод, уверенность, обоснование, `value_transform` (пересчёт единиц). Не более одного подтверждённого на внешнюю характеристику; аудит `mapping_confirm`/`mapping_reject`. |
| `catalog_match_category_synonyms(source, include_demo)` | Предложения сопоставления категорий по синонимам (0.88). Вызывается вместе с основным сопоставителем. |
| `catalog_attribute_type_penalty(a, b)` | Совместимость типов: одинаковые 0; enum/multi_enum −0.05; integer/decimal −0.03; число/диапазон −0.10; string↔enum −0.15; иное — несовместимо. |
| `catalog_match_external_attributes(source, min_similarity, top, include_demo)` | Сопоставитель характеристик: `exact_code` (известный внешний ключ, 1.0) → `exact_title` 0.90 → `normalized_title` 0.85 / по основам 0.82 → синонимы 0.88 → `fuzzy_title` (0.8 × similarity) → `code_label` (0.6 × similarity, для Kaspi без названий). Несовместимые типы и единицы другой величины отбрасываются; +0.08, если характеристика уже действует в сопоставленной категории. Пишет только `proposed`. |
| `catalog_match_external_values(source)` | Значения → опции подтверждённой характеристики: код (1.0), точное название (0.95) → `confirmed`; нормализованное / по основам / синоним → `proposed`. |

Порядок работы с характеристиками источника:

1. Импорт: `external_attributes` + значения + привязки.
2. Сопоставление: `proposed`.
3. Принятие несопоставленных: новые `attributes` со статусом `proposed`, переводы из источника, опции из значений, подтверждённое `one_to_one_import`.
4. Синхронизация привязок: строки `category_attributes` со статусом `proposed` создаются через подтверждённое сопоставление характеристики и подтверждённое сопоставление категории.
   - Привязка, которую категория уже наследует от предка с теми же флагами, не дублируется.
   - Предложенные привязки, исчезнувшие из источника, снимаются, если у товаров ещё нет значений.
5. Подтверждение оператором.

Наследование по-прежнему вычисляет `category_effective_attributes`.

## 13. Изменения STAGE 05 — импорт товаров из Excel (миграция 00018)

| Объект | Назначение |
|---|---|
| `product_source_records` | Товар так, как он описан в источнике. Ключ — источник и внешний UUID. `applied` хранит значения, записанные последним импортом: по ним распознаются правки редактора. |
| `supplier_purchase_terms` | Закупочные и минимальные цены. Доступны только с правом `purchase:read`, на витрину не выводятся. |
| `product_import_reviews` | Очередь ручной проверки отсутствующих, неоднозначных и конфликтующих значений. |
| `product_identifiers.id_type`: `supplier_code`, `internal_barcode` | Код поставщика и внутренний штрихкод. Уникальны внутри `scope`, не являются GTIN. |
| Категория `system.unclassified.products` | Служебная неактивная категория импортированных товаров без классификации; публикация из неё невозможна. |
| `refresh_product_search_document` (новая версия) | Минимальная цена считается только по предложениям в KZT. |

Правила импорта — в [PRODUCT_EXCEL_IMPORT.md](PRODUCT_EXCEL_IMPORT.md).

## 14. Изменения STAGE 06 — вход администраторов (миграция 00019)

| Объект | Назначение |
|---|---|
| `admin_users` | Учётные записи `/admin`: логин, имя, роль, дополнительные права, хеш пароля Argon2id. |
| `admin_sessions` | Серверные сессии. Хранится только SHA-256 токена из cookie, срок действия, последняя активность и отзыв. |
| `admin_login_attempts` | Неудачные попытки входа для ограничения подбора. Вместо логина хранится его SHA-256. |
| `admin_auth_events` | Журнал входов, отказов, выходов, отзывов и изменений учётных записей. Паролей и токенов в нём нет. |
| `all_permissions()` | Единый список допустимых прав для `api_clients` и `admin_users`. |
| `role_permissions()` (новая версия) | Добавлены роли `operator`, `viewer` и право `product:write` (входит в `catalog:write`). |

Существующие строки миграция не меняет. Подробности — в [STAGE06_ADMIN_AUTHENTICATION_REPORT.md](STAGE06_ADMIN_AUTHENTICATION_REPORT.md).
