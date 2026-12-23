-- KASPIGOODS: коммерческие данные (отделены от карточки): продавцы, предложения, цены, остатки, доставка.

-- +goose Up
CREATE TABLE regions (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  country_code  char(2) NOT NULL REFERENCES countries(code),
  code          text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_-]+$'),
  kato_code     text UNIQUE CHECK (kato_code ~ '^[0-9]{9}$'),
  names         jsonb NOT NULL CHECK (names ? 'ru'),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX regions_country_idx ON regions (country_code);

CREATE TABLE cities (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  region_id   bigint NOT NULL REFERENCES regions(id),
  code        text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_-]+$'),
  kato_code   text UNIQUE CHECK (kato_code ~ '^[0-9]{9}$'),
  names       jsonb NOT NULL CHECK (names ? 'ru'),
  latitude    numeric(9,6) CHECK (latitude  BETWEEN -90  AND 90),
  longitude   numeric(9,6) CHECK (longitude BETWEEN -180 AND 180),
  is_active   boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cities_region_idx ON cities (region_id);

CREATE TABLE sellers (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  name            text NOT NULL CHECK (length(btrim(name)) > 0),
  legal_name      text,
  bin             char(12) UNIQUE CHECK (bin ~ '^[0-9]{12}$'),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','closed')),
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE seller_products (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_id       bigint NOT NULL REFERENCES sellers(id) ON DELETE CASCADE,
  seller_sku      text NOT NULL CHECK (length(btrim(seller_sku)) > 0),
  seller_title    text,
  product_id      bigint REFERENCES products(id),
  variant_id      bigint,
  match_status    text NOT NULL DEFAULT 'pending' CHECK (match_status IN ('pending','matched','rejected')),
  match_method    text CHECK (match_method IN ('gtin','brand_mpn','source_code','manual')),
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (seller_id, seller_sku),
  FOREIGN KEY (variant_id, product_id) REFERENCES product_variants(id, product_id),
  CHECK (match_status <> 'matched' OR (variant_id IS NOT NULL AND match_method IS NOT NULL)),
  CHECK (variant_id IS NULL OR product_id IS NOT NULL)
);
CREATE INDEX seller_products_product_idx ON seller_products (product_id);
CREATE INDEX seller_products_variant_idx ON seller_products (variant_id);

CREATE TABLE offers (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_product_id  bigint NOT NULL REFERENCES seller_products(id) ON DELETE CASCADE,
  condition          text NOT NULL DEFAULT 'new' CHECK (condition IN ('new','used','refurbished')),
  status             text NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','out_of_stock','archived')),
  min_order_qty      integer NOT NULL DEFAULT 1 CHECK (min_order_qty >= 1),
  max_order_qty      integer CHECK (max_order_qty >= min_order_qty),
  warranty_months    smallint CHECK (warranty_months >= 0),
  data_source_id     bigint NOT NULL REFERENCES data_sources(id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (seller_product_id, condition)
) WITH (fillfactor = 85);

CREATE TABLE offer_prices (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  offer_id    bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  city_id     bigint REFERENCES cities(id),
  price_type  text NOT NULL DEFAULT 'regular' CHECK (price_type IN ('regular','sale')),
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  currency    char(3) NOT NULL DEFAULT 'KZT' CHECK (currency ~ '^[A-Z]{3}$'),
  valid_from  timestamptz NOT NULL DEFAULT now(),
  valid_to    timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  CHECK (valid_to IS NULL OR valid_to > valid_from),
  CONSTRAINT offer_prices_no_overlap EXCLUDE USING gist (
    offer_id WITH =, (coalesce(city_id, 0)) WITH =, price_type WITH =,
    tstzrange(valid_from, valid_to) WITH &&)
) WITH (fillfactor = 80);
CREATE INDEX offer_prices_city_idx ON offer_prices (city_id) WHERE city_id IS NOT NULL;

CREATE TABLE price_history (
  id             bigint GENERATED ALWAYS AS IDENTITY,
  recorded_at    timestamptz NOT NULL DEFAULT now(),
  offer_id       bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  city_id        bigint REFERENCES cities(id),
  price_type     text NOT NULL,
  old_amount     numeric(14,2),
  new_amount     numeric(14,2) NOT NULL,
  currency       char(3) NOT NULL,
  import_job_id  bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  PRIMARY KEY (recorded_at, id)
) PARTITION BY RANGE (recorded_at);
CREATE TABLE price_history_default PARTITION OF price_history DEFAULT;
CREATE INDEX price_history_offer_idx ON price_history (offer_id, recorded_at DESC);
SELECT ensure_monthly_partitions('price_history', (current_date - interval '1 month')::date, 14);

CREATE TABLE warehouses (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  seller_id        bigint NOT NULL REFERENCES sellers(id) ON DELETE CASCADE,
  code             text NOT NULL,
  name             text,
  city_id          bigint NOT NULL REFERENCES cities(id),
  address          text,
  is_pickup_point  boolean NOT NULL DEFAULT false,
  is_active        boolean NOT NULL DEFAULT true,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (seller_id, code)
);
CREATE INDEX warehouses_city_idx ON warehouses (city_id);

CREATE TABLE stock_items (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  warehouse_id  bigint NOT NULL REFERENCES warehouses(id) ON DELETE CASCADE,
  offer_id      bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  quantity      integer NOT NULL DEFAULT 0 CHECK (quantity >= 0),
  reserved      integer NOT NULL DEFAULT 0 CHECK (reserved >= 0),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (warehouse_id, offer_id),
  CHECK (reserved <= quantity)
) WITH (fillfactor = 80);
CREATE INDEX stock_items_offer_idx ON stock_items (offer_id);

CREATE TABLE delivery_methods (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code        text NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_]+$'),
  names       jsonb NOT NULL CHECK (names ? 'ru'),
  is_active   boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE offer_delivery (
  id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  offer_id            bigint NOT NULL REFERENCES offers(id) ON DELETE CASCADE,
  delivery_method_id  bigint NOT NULL REFERENCES delivery_methods(id),
  city_id             bigint REFERENCES cities(id),
  price               numeric(14,2) NOT NULL DEFAULT 0 CHECK (price >= 0),
  currency            char(3) NOT NULL DEFAULT 'KZT' CHECK (currency ~ '^[A-Z]{3}$'),
  min_days            smallint CHECK (min_days >= 0),
  max_days            smallint CHECK (max_days >= min_days),
  is_available        boolean NOT NULL DEFAULT true,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (offer_id, delivery_method_id, city_id)
);
CREATE INDEX offer_delivery_method_idx ON offer_delivery (delivery_method_id);
CREATE INDEX offer_delivery_city_idx ON offer_delivery (city_id) WHERE city_id IS NOT NULL;

-- +goose Down
DROP TABLE offer_delivery;
DROP TABLE delivery_methods;
DROP TABLE stock_items;
DROP TABLE warehouses;
DROP TABLE price_history;
DROP TABLE offer_prices;
DROP TABLE offers;
DROP TABLE seller_products;
DROP TABLE sellers;
DROP TABLE cities;
DROP TABLE regions;
