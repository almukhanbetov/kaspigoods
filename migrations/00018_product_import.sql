-- KASPIGOODS STAGE 05: импорт товаров из Excel.
--
-- product_source_records  — товар так, как он описан в источнике: ключ (источник, внешний UUID), поля поставщика,
--                           последние записанные импортом значения (applied) — основа для защиты правок редактора;
-- supplier_purchase_terms — закупочные и минимальные цены: отдельная таблица с ограниченным доступом (purchase:read);
-- product_import_reviews  — очередь ручной проверки отсутствующих, неоднозначных и конфликтующих значений.

-- +goose Up
ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_job_type_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_job_type_check CHECK (job_type IN ('kaspi_classifier','category_tree','file_json','file_xml','file_csv','file_xlsx','supplier_feed','machine_translation','reindex_search','coverage_report','seed','product_xlsx'));

-- supplier_code — код товара у поставщика; internal_barcode — штрихкод внутреннего обращения (GS1 02, 04, 20–29) или
-- Code128: уникален только внутри scope источника и не является GTIN.
ALTER TABLE product_identifiers DROP CONSTRAINT product_identifiers_id_type_check;
ALTER TABLE product_identifiers ADD CONSTRAINT product_identifiers_id_type_check
  CHECK (id_type IN ('mpn','supplier_sku','kaspi_product_code','external_code','isbn','other','supplier_code','internal_barcode'));

ALTER TABLE api_clients DROP CONSTRAINT api_clients_permissions_check;
ALTER TABLE api_clients ADD CONSTRAINT api_clients_permissions_check CHECK (permissions <@ ARRAY[
  'catalog:read','catalog:write','import:read','import:run','import:cancel',
  'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read','purchase:read']::text[]);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION role_permissions(p_role text) RETURNS text[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE p_role
    WHEN 'admin'    THEN ARRAY['catalog:read','catalog:write','import:read','import:run','import:cancel',
                               'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read','purchase:read']
    WHEN 'importer' THEN ARRAY['catalog:read','import:read','import:run','import:cancel','mapping:read']
    WHEN 'reviewer' THEN ARRAY['catalog:read','import:read','mapping:read','mapping:confirm','translation:review','audit:read']
    WHEN 'reader'   THEN ARRAY['catalog:read']
    ELSE ARRAY[]::text[] END
$$;
-- +goose StatementEnd

CREATE TABLE product_source_records (
  id                      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id          bigint NOT NULL REFERENCES data_sources(id),
  external_id             text NOT NULL CHECK (length(btrim(external_id)) > 0),
  product_id              bigint NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  external_category_code  text,
  record_type             text,
  supplier_code           text,
  supplier_article        text,
  external_code           text,
  supplier_name           text,
  unit_id                 bigint REFERENCES units(id),
  unit_raw                text,
  vat_raw                 text,
  tnved_code              text,
  weight                  numeric CHECK (weight > 0),
  volume                  numeric CHECK (volume > 0),
  barcodes_raw            jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(barcodes_raw) = 'object'),
  is_archived             boolean NOT NULL DEFAULT false,
  applied                 jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(applied) = 'object'),
  record_sha256           bytea NOT NULL CHECK (octet_length(record_sha256) = 32),
  raw_import_record_id    bigint REFERENCES raw_import_records(id) ON DELETE SET NULL,
  first_import_job_id     bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  last_import_job_id      bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  last_seen_at            timestamptz NOT NULL DEFAULT now(),
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  UNIQUE (data_source_id, external_id)
);
CREATE INDEX product_source_records_product_idx ON product_source_records (product_id);
CREATE INDEX product_source_records_category_idx ON product_source_records (data_source_id, external_category_code);
CREATE INDEX product_source_records_unit_idx ON product_source_records (unit_id) WHERE unit_id IS NOT NULL;
CREATE INDEX product_source_records_raw_idx ON product_source_records (raw_import_record_id) WHERE raw_import_record_id IS NOT NULL;
CREATE INDEX product_source_records_first_job_idx ON product_source_records (first_import_job_id) WHERE first_import_job_id IS NOT NULL;
CREATE INDEX product_source_records_last_job_idx ON product_source_records (last_import_job_id) WHERE last_import_job_id IS NOT NULL;
CREATE TRIGGER product_source_records_set_updated_at BEFORE UPDATE ON product_source_records
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE supplier_purchase_terms (
  source_record_id   bigint PRIMARY KEY REFERENCES product_source_records(id) ON DELETE CASCADE,
  purchase_price     numeric(14,2) CHECK (purchase_price > 0),
  purchase_currency  char(3) CHECK (purchase_currency ~ '^[A-Z]{3}$'),
  min_price          numeric(14,2) CHECK (min_price > 0),
  min_currency       char(3) CHECK (min_currency ~ '^[A-Z]{3}$'),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  CHECK (purchase_price IS NULL OR purchase_currency IS NOT NULL),
  CHECK (min_price IS NULL OR min_currency IS NOT NULL)
);
CREATE TRIGGER supplier_purchase_terms_set_updated_at BEFORE UPDATE ON supplier_purchase_terms
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE product_import_reviews (
  id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id      bigint NOT NULL REFERENCES data_sources(id),
  external_id         text NOT NULL,
  product_id          bigint REFERENCES products(id) ON DELETE CASCADE,
  reason_code         text NOT NULL CHECK (reason_code ~ '^[A-Z0-9_]+$'),
  field               text NOT NULL DEFAULT '',
  source_value        text NOT NULL DEFAULT '',
  source_line         integer CHECK (source_line > 0),
  status              text NOT NULL DEFAULT 'open' CHECK (status IN ('open','resolved','ignored')),
  note                text,
  resolved_by         text,
  resolved_at         timestamptz,
  last_import_job_id  bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (data_source_id, external_id, reason_code, field),
  CHECK (status = 'open' OR (resolved_by IS NOT NULL AND resolved_at IS NOT NULL))
);
CREATE INDEX product_import_reviews_queue_idx ON product_import_reviews (data_source_id, reason_code) WHERE status = 'open';
CREATE INDEX product_import_reviews_product_idx ON product_import_reviews (product_id) WHERE product_id IS NOT NULL;
CREATE INDEX product_import_reviews_job_idx ON product_import_reviews (last_import_job_id) WHERE last_import_job_id IS NOT NULL;
CREATE TRIGGER product_import_reviews_set_updated_at BEFORE UPDATE ON product_import_reviews
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Служебная категория импортированных товаров без подтверждённой категории. Неактивна, поэтому validate_product()
-- не даёт опубликовать такой товар (CATEGORY_INACTIVE).
INSERT INTO categories (code, slug, is_active, is_system, placement_status, sort_order, data_source_id)
SELECT 'system.unclassified.products', 'unclassified-products', false, true, 'confirmed', 100001, id
FROM data_sources WHERE code = 'system';
INSERT INTO category_translations (category_id, locale, name, translation_method, translation_provider, translated_from, data_source_id)
SELECT c.id, t.locale, t.name, t.method, t.provider, t.src, c.data_source_id
FROM categories c,
     (VALUES ('ru', 'Товары без категории',     'source',  NULL,             NULL),
             ('kk', 'Санаты жоқ тауарлар',      'machine', 'kaspigoods-dev', 'ru'),
             ('en', 'Unclassified products',    'machine', 'kaspigoods-dev', 'ru')) AS t(locale, name, method, provider, src)
WHERE c.code = 'system.unclassified.products';

-- min_price поискового документа сравнивается и сортируется как число, поэтому учитывает только цены в KZT:
-- 49 USD не должны выглядеть дешевле 390 KZT. Цена в другой валюте видна на карточке вместе с валютой.
-- Характеристики собираются только у товаров, где они есть: представление product_effective_attributes дорогое
-- (~35 мс на товар), а импортированные товары характеристик ещё не имеют.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refresh_product_search_document(p_product_id bigint) RETURNS void LANGUAGE sql AS $$
  INSERT INTO product_search_documents AS d (product_id, primary_category_id, category_ids, brand_id, status,
         option_ids, true_flag_attr_ids, search_vector, name_ru, min_price, offers_count, has_stock, updated_at)
  SELECT p.id, p.primary_category_id,
    ARRAY(SELECT DISTINCT cc.ancestor_id FROM category_closure cc
          WHERE cc.descendant_id = p.primary_category_id
             OR cc.descendant_id IN (SELECT category_id FROM product_categories WHERE product_id = p.id)
          ORDER BY 1),
    p.brand_id, p.status,
    ARRAY(SELECT o FROM (
            SELECT v.option_id AS o FROM product_attribute_values v WHERE v.product_id = p.id AND v.option_id IS NOT NULL
            UNION
            SELECT v.option_id FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id
            WHERE pv.product_id = p.id AND pv.status = 'active' AND v.option_id IS NOT NULL) s ORDER BY 1),
    ARRAY(SELECT DISTINCT v.attribute_id FROM product_attribute_values v
          WHERE v.product_id = p.id AND v.value_boolean ORDER BY 1),
    setweight(to_tsvector('russian', coalesce(ru.name, '')), 'A')
      || setweight(to_tsvector('simple',  coalesce(kk.name, '')), 'A')
      || setweight(to_tsvector('english', coalesce(en.name, '')), 'A')
      || setweight(to_tsvector('simple', concat_ws(' ', b.name, p.model, p.manufacturer_part_number, p.sku)), 'A')
      || setweight(to_tsvector('russian', coalesce(CASE WHEN EXISTS (SELECT 1 FROM product_attribute_values x WHERE x.product_id = p.id) THEN (
           SELECT string_agg(coalesce(v.value_string, ot.name), ' ')
           FROM product_attribute_values v
           JOIN product_effective_attributes e ON e.product_id = v.product_id AND e.attribute_id = v.attribute_id AND e.is_searchable
           LEFT JOIN attribute_option_translations ot ON ot.option_id = v.option_id AND ot.locale = 'ru'
           WHERE v.product_id = p.id) END, '')), 'B')
      || setweight(to_tsvector('russian', coalesce(ru.description, '')), 'C'),
    ru.name,
    (SELECT min(op.amount) FROM offer_prices op
       JOIN offers o ON o.id = op.offer_id AND o.status = 'active'
       JOIN seller_products sp ON sp.id = o.seller_product_id
     WHERE sp.product_id = p.id AND op.currency = 'KZT' AND op.valid_from <= now() AND (op.valid_to IS NULL OR op.valid_to > now())),
    (SELECT count(*) FROM offers o JOIN seller_products sp ON sp.id = o.seller_product_id
     WHERE sp.product_id = p.id AND o.status = 'active'),
    EXISTS (SELECT 1 FROM stock_items si JOIN offers o ON o.id = si.offer_id AND o.status = 'active'
            JOIN seller_products sp ON sp.id = o.seller_product_id
            WHERE sp.product_id = p.id AND si.quantity > si.reserved),
    now()
  FROM products p
  LEFT JOIN brands b ON b.id = p.brand_id
  LEFT JOIN product_translations ru ON ru.product_id = p.id AND ru.locale = 'ru'
  LEFT JOIN product_translations kk ON kk.product_id = p.id AND kk.locale = 'kk'
  LEFT JOIN product_translations en ON en.product_id = p.id AND en.locale = 'en'
  WHERE p.id = p_product_id
  ON CONFLICT (product_id) DO UPDATE SET
    primary_category_id = EXCLUDED.primary_category_id, category_ids = EXCLUDED.category_ids,
    brand_id = EXCLUDED.brand_id, status = EXCLUDED.status, option_ids = EXCLUDED.option_ids,
    true_flag_attr_ids = EXCLUDED.true_flag_attr_ids, search_vector = EXCLUDED.search_vector,
    name_ru = EXCLUDED.name_ru, min_price = EXCLUDED.min_price, offers_count = EXCLUDED.offers_count,
    has_stock = EXCLUDED.has_stock, updated_at = EXCLUDED.updated_at
$$;
-- +goose StatementEnd

COMMENT ON TABLE product_source_records IS 'Товар в источнике импорта: внешний UUID, поля поставщика, последние записанные импортом значения (applied)';
COMMENT ON COLUMN product_source_records.applied IS 'Значения, записанные импортом последними: если текущее значение каталога отличается — его изменил редактор';
COMMENT ON COLUMN product_source_records.supplier_name IS 'Поставщик из исходного файла; не продавец (sellers)';
COMMENT ON TABLE supplier_purchase_terms IS 'ОГРАНИЧЕННЫЙ ДОСТУП: закупочные и минимальные цены поставщика; выдаются только с правом purchase:read';
COMMENT ON TABLE product_import_reviews IS 'Очередь ручной проверки импорта товаров: отсутствующие, неоднозначные и конфликтующие значения';

GRANT SELECT ON product_source_records, supplier_purchase_terms TO kaspigoods_api;
GRANT SELECT, UPDATE ON product_import_reviews TO kaspigoods_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON product_source_records, supplier_purchase_terms, product_import_reviews TO kaspigoods_importer;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO kaspigoods_importer;

-- +goose Down
-- Если импортированные товары ещё лежат в служебной категории, откат остановится на внешнем ключе и ничего не изменит.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refresh_product_search_document(p_product_id bigint) RETURNS void LANGUAGE sql AS $$
  INSERT INTO product_search_documents AS d (product_id, primary_category_id, category_ids, brand_id, status,
         option_ids, true_flag_attr_ids, search_vector, name_ru, min_price, offers_count, has_stock, updated_at)
  SELECT p.id, p.primary_category_id,
    ARRAY(SELECT DISTINCT cc.ancestor_id FROM category_closure cc
          WHERE cc.descendant_id = p.primary_category_id
             OR cc.descendant_id IN (SELECT category_id FROM product_categories WHERE product_id = p.id)
          ORDER BY 1),
    p.brand_id, p.status,
    ARRAY(SELECT o FROM (
            SELECT v.option_id AS o FROM product_attribute_values v WHERE v.product_id = p.id AND v.option_id IS NOT NULL
            UNION
            SELECT v.option_id FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id
            WHERE pv.product_id = p.id AND pv.status = 'active' AND v.option_id IS NOT NULL) s ORDER BY 1),
    ARRAY(SELECT DISTINCT v.attribute_id FROM product_attribute_values v
          WHERE v.product_id = p.id AND v.value_boolean ORDER BY 1),
    setweight(to_tsvector('russian', coalesce(ru.name, '')), 'A')
      || setweight(to_tsvector('simple',  coalesce(kk.name, '')), 'A')
      || setweight(to_tsvector('english', coalesce(en.name, '')), 'A')
      || setweight(to_tsvector('simple', concat_ws(' ', b.name, p.model, p.manufacturer_part_number, p.sku)), 'A')
      || setweight(to_tsvector('russian', coalesce((
           SELECT string_agg(coalesce(v.value_string, ot.name), ' ')
           FROM product_attribute_values v
           JOIN product_effective_attributes e ON e.product_id = v.product_id AND e.attribute_id = v.attribute_id AND e.is_searchable
           LEFT JOIN attribute_option_translations ot ON ot.option_id = v.option_id AND ot.locale = 'ru'
           WHERE v.product_id = p.id), '')), 'B')
      || setweight(to_tsvector('russian', coalesce(ru.description, '')), 'C'),
    ru.name,
    (SELECT min(op.amount) FROM offer_prices op
       JOIN offers o ON o.id = op.offer_id AND o.status = 'active'
       JOIN seller_products sp ON sp.id = o.seller_product_id
     WHERE sp.product_id = p.id AND op.valid_from <= now() AND (op.valid_to IS NULL OR op.valid_to > now())),
    (SELECT count(*) FROM offers o JOIN seller_products sp ON sp.id = o.seller_product_id
     WHERE sp.product_id = p.id AND o.status = 'active'),
    EXISTS (SELECT 1 FROM stock_items si JOIN offers o ON o.id = si.offer_id AND o.status = 'active'
            JOIN seller_products sp ON sp.id = o.seller_product_id
            WHERE sp.product_id = p.id AND si.quantity > si.reserved),
    now()
  FROM products p
  LEFT JOIN brands b ON b.id = p.brand_id
  LEFT JOIN product_translations ru ON ru.product_id = p.id AND ru.locale = 'ru'
  LEFT JOIN product_translations kk ON kk.product_id = p.id AND kk.locale = 'kk'
  LEFT JOIN product_translations en ON en.product_id = p.id AND en.locale = 'en'
  WHERE p.id = p_product_id
  ON CONFLICT (product_id) DO UPDATE SET
    primary_category_id = EXCLUDED.primary_category_id, category_ids = EXCLUDED.category_ids,
    brand_id = EXCLUDED.brand_id, status = EXCLUDED.status, option_ids = EXCLUDED.option_ids,
    true_flag_attr_ids = EXCLUDED.true_flag_attr_ids, search_vector = EXCLUDED.search_vector,
    name_ru = EXCLUDED.name_ru, min_price = EXCLUDED.min_price, offers_count = EXCLUDED.offers_count,
    has_stock = EXCLUDED.has_stock, updated_at = EXCLUDED.updated_at
$$;
-- +goose StatementEnd

DELETE FROM categories WHERE code = 'system.unclassified.products';
DROP TABLE product_import_reviews;
DROP TABLE supplier_purchase_terms;
DROP TABLE product_source_records;
UPDATE api_clients SET permissions = array_remove(permissions, 'purchase:read') WHERE 'purchase:read' = ANY(permissions);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION role_permissions(p_role text) RETURNS text[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE p_role
    WHEN 'admin'    THEN ARRAY['catalog:read','catalog:write','import:read','import:run','import:cancel',
                               'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read']
    WHEN 'importer' THEN ARRAY['catalog:read','import:read','import:run','import:cancel','mapping:read']
    WHEN 'reviewer' THEN ARRAY['catalog:read','import:read','mapping:read','mapping:confirm','translation:review','audit:read']
    WHEN 'reader'   THEN ARRAY['catalog:read']
    ELSE ARRAY[]::text[] END
$$;
-- +goose StatementEnd
ALTER TABLE api_clients DROP CONSTRAINT api_clients_permissions_check;
ALTER TABLE api_clients ADD CONSTRAINT api_clients_permissions_check CHECK (permissions <@ ARRAY[
  'catalog:read','catalog:write','import:read','import:run','import:cancel',
  'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read']::text[]);
UPDATE product_identifiers SET scope = id_type || ':' || scope, id_type = 'other' WHERE id_type IN ('supplier_code','internal_barcode');
ALTER TABLE product_identifiers DROP CONSTRAINT product_identifiers_id_type_check;
ALTER TABLE product_identifiers ADD CONSTRAINT product_identifiers_id_type_check CHECK (id_type IN ('mpn','supplier_sku','kaspi_product_code','external_code','isbn','other'));
UPDATE import_jobs SET job_type = 'file_xlsx' WHERE job_type = 'product_xlsx';
ALTER TABLE import_jobs DROP CONSTRAINT import_jobs_job_type_check;
ALTER TABLE import_jobs ADD CONSTRAINT import_jobs_job_type_check CHECK (job_type IN ('kaspi_classifier','category_tree','file_json','file_xml','file_csv','file_xlsx','supplier_feed','machine_translation','reindex_search','coverage_report','seed'));
