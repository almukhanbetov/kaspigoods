-- Вспомогательные функции seed-файлов. Создаются в pg_temp (живут только в сессии seed-раннера),
-- поэтому не попадают в схему БД. Все функции идемпотентны: повторный запуск не создаёт дублей.
-- Источник данных берётся из настройки сессии kaspigoods.seed_source (reference | demo).

CREATE OR REPLACE FUNCTION pg_temp.cur_src() RETURNS bigint LANGUAGE sql AS $$
  SELECT id FROM data_sources WHERE code = current_setting('kaspigoods.seed_source')
$$;

-- Перевод: ru — исходный текст источника; kk/en — машинный перевод (для демо-данных), статус unreviewed.
CREATE OR REPLACE FUNCTION pg_temp.tr(tbl text, idcol text, eid bigint, loc text, txt text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  m text := CASE WHEN loc = 'ru' THEN 'source' ELSE 'machine' END;
  prov text := CASE WHEN loc = 'ru' THEN NULL ELSE 'kaspigoods-demo-seed' END;
  src text := CASE WHEN loc = 'ru' THEN NULL ELSE 'ru' END;
BEGIN
  IF txt IS NULL THEN RETURN; END IF;
  EXECUTE format(
    'INSERT INTO %1$I AS t (%2$I, locale, name, translation_method, translation_provider, translated_from)
     VALUES ($1, $2, $3, $4, $5, $6)
     ON CONFLICT (%2$I, locale) DO UPDATE SET name = EXCLUDED.name, translation_method = EXCLUDED.translation_method,
       translation_provider = EXCLUDED.translation_provider, translated_from = EXCLUDED.translated_from
     WHERE (t.name, t.translation_method) IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.translation_method)', tbl, idcol)
  USING eid, loc, txt, m, prov, src;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.tr3(tbl text, idcol text, eid bigint, ru text, kk text, en text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_temp.tr(tbl, idcol, eid, 'ru', ru);
  PERFORM pg_temp.tr(tbl, idcol, eid, 'kk', kk);
  PERFORM pg_temp.tr(tbl, idcol, eid, 'en', en);
END $$;

CREATE OR REPLACE FUNCTION pg_temp.names(ru text, kk text, en text) RETURNS jsonb LANGUAGE sql AS $$
  SELECT jsonb_strip_nulls(jsonb_build_object('ru', ru, 'kk', kk, 'en', en))
$$;

-- ---------- Классификатор ----------
CREATE OR REPLACE FUNCTION pg_temp.cat(p_code text, p_parent text, p_slug text, ru text, kk text, en text, p_sort int DEFAULT 0)
RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint; par bigint;
BEGIN
  IF p_parent IS NOT NULL THEN
    SELECT id INTO STRICT par FROM categories WHERE code = p_parent;
  END IF;
  INSERT INTO categories AS c (code, slug, parent_id, sort_order, data_source_id)
  VALUES (p_code, p_slug, par, p_sort, pg_temp.cur_src())
  ON CONFLICT (code) DO UPDATE SET slug = EXCLUDED.slug, parent_id = EXCLUDED.parent_id, sort_order = EXCLUDED.sort_order
  WHERE (c.slug, c.parent_id, c.sort_order) IS DISTINCT FROM (EXCLUDED.slug, EXCLUDED.parent_id, EXCLUDED.sort_order);
  SELECT id INTO v FROM categories WHERE code = p_code;
  PERFORM pg_temp.tr3('category_translations', 'category_id', v, ru, kk, en);
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.grp(p_code text, ru text, kk text, en text, p_sort int DEFAULT 0) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO attribute_groups AS g (code, names, sort_order, data_source_id)
  VALUES (p_code, pg_temp.names(ru, kk, en), p_sort, pg_temp.cur_src())
  ON CONFLICT (code) DO UPDATE SET names = EXCLUDED.names, sort_order = EXCLUDED.sort_order
  WHERE (g.names, g.sort_order) IS DISTINCT FROM (EXCLUDED.names, EXCLUDED.sort_order);
  SELECT id INTO v FROM attribute_groups WHERE code = p_code;
  PERFORM pg_temp.tr3('attribute_group_translations', 'group_id', v, ru, kk, en);
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.unit_id(p_code text) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  IF p_code IS NULL THEN RETURN NULL; END IF;
  SELECT id INTO STRICT v FROM units WHERE code = p_code;
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.attr(p_code text, p_type text, p_unit text, ru text, kk text, en text,
                                       p_policy text DEFAULT NULL, p_localizable boolean DEFAULT false)
RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
  pol text := coalesce(p_policy, CASE WHEN p_type IN ('enum','multi_enum') THEN 'closed' ELSE 'none' END);
BEGIN
  INSERT INTO attributes AS a (code, data_type, unit_id, options_policy, is_localizable, data_source_id)
  VALUES (p_code, p_type, pg_temp.unit_id(p_unit), pol, p_localizable, pg_temp.cur_src())
  ON CONFLICT (code) DO UPDATE SET unit_id = EXCLUDED.unit_id, options_policy = EXCLUDED.options_policy
  WHERE (a.unit_id, a.options_policy) IS DISTINCT FROM (EXCLUDED.unit_id, EXCLUDED.options_policy);
  SELECT id INTO v FROM attributes WHERE code = p_code;
  PERFORM pg_temp.tr3('attribute_translations', 'attribute_id', v, ru, kk, en);
  RETURN v;
END $$;

-- Значения: каждый элемент 'code|ru|kk|en'
CREATE OR REPLACE FUNCTION pg_temp.opts(p_attr text, VARIADIC items text[]) RETURNS void LANGUAGE plpgsql AS $$
DECLARE a bigint; it text; p text[]; i int := 0; oid_ bigint;
BEGIN
  SELECT id INTO STRICT a FROM attributes WHERE code = p_attr;
  FOREACH it IN ARRAY items LOOP
    i := i + 1;
    p := string_to_array(it, '|');
    INSERT INTO attribute_options AS o (attribute_id, code, sort_order, data_source_id)
    VALUES (a, p[1], i * 10, pg_temp.cur_src())
    ON CONFLICT (attribute_id, category_id, code) DO UPDATE SET sort_order = EXCLUDED.sort_order
    WHERE o.sort_order IS DISTINCT FROM EXCLUDED.sort_order;
    SELECT id INTO oid_ FROM attribute_options WHERE attribute_id = a AND category_id IS NULL AND code = p[1];
    PERFORM pg_temp.tr3('attribute_option_translations', 'option_id', oid_, p[2], p[3], coalesce(p[4], p[2]));
  END LOOP;
END $$;

-- Привязка характеристики к категории. flags: required, filterable, searchable, comparable, variant, multiple,
-- noinherit (applies_to_descendants = false), excluded.
CREATE OR REPLACE FUNCTION pg_temp.cattr(p_cat text, p_attr text, p_group text, p_flags text, p_order int,
                                        p_rules jsonb DEFAULT '{}') RETURNS void LANGUAGE plpgsql AS $$
DECLARE f text[] := string_to_array(replace(coalesce(p_flags, ''), ' ', ''), ',');
  c bigint; a bigint; g bigint;
BEGIN
  SELECT id INTO STRICT c FROM categories WHERE code = p_cat;
  SELECT id INTO STRICT a FROM attributes WHERE code = p_attr;
  IF p_group IS NOT NULL THEN SELECT id INTO STRICT g FROM attribute_groups WHERE code = p_group; END IF;
  INSERT INTO category_attributes AS x (category_id, attribute_id, group_id, is_required, is_filterable, is_searchable,
         is_comparable, is_variant, is_multiple, display_order, validation_rules, applies_to_descendants, is_excluded, data_source_id)
  VALUES (c, a, g, 'required' = ANY (f), 'filterable' = ANY (f), 'searchable' = ANY (f), 'comparable' = ANY (f),
          'variant' = ANY (f), 'multiple' = ANY (f), p_order, p_rules, NOT ('noinherit' = ANY (f)), 'excluded' = ANY (f),
          pg_temp.cur_src())
  ON CONFLICT (category_id, attribute_id) DO UPDATE SET group_id = EXCLUDED.group_id, is_required = EXCLUDED.is_required,
    is_filterable = EXCLUDED.is_filterable, is_searchable = EXCLUDED.is_searchable, is_comparable = EXCLUDED.is_comparable,
    is_variant = EXCLUDED.is_variant, is_multiple = EXCLUDED.is_multiple, display_order = EXCLUDED.display_order,
    validation_rules = EXCLUDED.validation_rules, applies_to_descendants = EXCLUDED.applies_to_descendants,
    is_excluded = EXCLUDED.is_excluded
  WHERE (x.group_id, x.is_required, x.is_filterable, x.is_searchable, x.is_comparable, x.is_variant, x.display_order,
         x.validation_rules, x.applies_to_descendants, x.is_excluded)
     IS DISTINCT FROM (EXCLUDED.group_id, EXCLUDED.is_required, EXCLUDED.is_filterable, EXCLUDED.is_searchable,
         EXCLUDED.is_comparable, EXCLUDED.is_variant, EXCLUDED.display_order, EXCLUDED.validation_rules,
         EXCLUDED.applies_to_descendants, EXCLUDED.is_excluded);
END $$;

-- ---------- Бренды и товары ----------
CREATE OR REPLACE FUNCTION pg_temp.brand(p_name text, p_slug text, p_country text, descr_ru text DEFAULT NULL) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO brands AS b (name, slug, country_code, data_source_id) VALUES (p_name, p_slug, p_country, pg_temp.cur_src())
  ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name, country_code = EXCLUDED.country_code
  WHERE (b.name, b.country_code) IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.country_code);
  SELECT id INTO v FROM brands WHERE slug = p_slug;
  IF descr_ru IS NOT NULL THEN
    INSERT INTO brand_translations (brand_id, locale, description) VALUES (v, 'ru', descr_ru)
    ON CONFLICT (brand_id, locale) DO UPDATE SET description = EXCLUDED.description;
  END IF;
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.product(p_sku text, p_cat text, p_brand text, p_model text, p_mpn text, p_country text,
                                          ru text, kk text, en text, descr_ru text DEFAULT NULL,
                                          p_default_variant boolean DEFAULT true) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint; c bigint; b bigint;
BEGIN
  SELECT id INTO STRICT c FROM categories WHERE code = p_cat;
  IF p_brand IS NOT NULL THEN SELECT id INTO STRICT b FROM brands WHERE slug = p_brand; END IF;
  INSERT INTO products AS p (sku, slug, brand_id, model, manufacturer_part_number, primary_category_id, country_of_origin, data_source_id)
  VALUES (p_sku, lower(p_sku), b, p_model, p_mpn, c, p_country, pg_temp.cur_src())
  ON CONFLICT (sku) DO UPDATE SET brand_id = EXCLUDED.brand_id, model = EXCLUDED.model,
    manufacturer_part_number = EXCLUDED.manufacturer_part_number, primary_category_id = EXCLUDED.primary_category_id,
    country_of_origin = EXCLUDED.country_of_origin
  WHERE (p.brand_id, p.model, p.manufacturer_part_number, p.primary_category_id, p.country_of_origin)
     IS DISTINCT FROM (EXCLUDED.brand_id, EXCLUDED.model, EXCLUDED.manufacturer_part_number, EXCLUDED.primary_category_id, EXCLUDED.country_of_origin);
  SELECT id INTO v FROM products WHERE sku = p_sku;
  PERFORM pg_temp.tr3('product_translations', 'product_id', v, ru, kk, en);
  IF descr_ru IS NOT NULL THEN
    UPDATE product_translations SET description = descr_ru WHERE product_id = v AND locale = 'ru' AND description IS DISTINCT FROM descr_ru;
  END IF;
  IF p_default_variant AND NOT EXISTS (SELECT 1 FROM product_variants WHERE product_id = v) THEN
    INSERT INTO product_variants (product_id, sku, is_default) VALUES (v, p_sku || '-STD', true);
  END IF;
  INSERT INTO product_identifiers (product_id, id_type, scope, value, data_source_id)
  VALUES (v, 'external_code', 'demo', p_sku, pg_temp.cur_src())
  ON CONFLICT (id_type, scope, value) DO NOTHING;
  RETURN v;
END $$;

-- Вставка одного значения характеристики в product_attribute_values или variant_attribute_values.
-- Формат: enum — код опции; multi_enum — коды через запятую; range — 'min..max'; boolean — true/false; date — YYYY-MM-DD.
CREATE OR REPLACE FUNCTION pg_temp.put_value(p_kind text, p_entity bigint, p_attr text, p_value text, p_unit text DEFAULT NULL)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  a attributes%ROWTYPE;
  tbl text := CASE p_kind WHEN 'product' THEN 'product_attribute_values' ELSE 'variant_attribute_values' END;
  col text := CASE p_kind WHEN 'product' THEN 'product_id' ELSE 'variant_id' END;
  parts text[]; item text; pos int := 0;
  o bigint; s text; i bigint; d numeric; b boolean; dt date; rg numrange;
BEGIN
  SELECT * INTO STRICT a FROM attributes WHERE code = p_attr;
  EXECUTE format('DELETE FROM %I WHERE %I = $1 AND attribute_id = $2', tbl, col) USING p_entity, a.id;
  parts := CASE WHEN a.data_type = 'multi_enum' THEN string_to_array(p_value, ',') ELSE ARRAY[p_value] END;
  FOREACH item IN ARRAY parts LOOP
    o := NULL; s := NULL; i := NULL; d := NULL; b := NULL; dt := NULL; rg := NULL;
    item := btrim(item);
    CASE a.data_type
      WHEN 'enum', 'multi_enum' THEN
        SELECT id INTO o FROM attribute_options WHERE attribute_id = a.id AND code = item;
        IF o IS NULL THEN RAISE EXCEPTION 'seed: option "%" not found for attribute "%"', item, p_attr; END IF;
      WHEN 'string'  THEN s := item;
      WHEN 'integer' THEN i := item::bigint;
      WHEN 'decimal' THEN d := item::numeric;
      WHEN 'boolean' THEN b := item::boolean;
      WHEN 'date'    THEN dt := item::date;
      WHEN 'range'   THEN rg := numrange(split_part(item, '..', 1)::numeric, split_part(item, '..', 2)::numeric, '[]');
    END CASE;
    EXECUTE format('INSERT INTO %I (%I, attribute_id, data_type, locale, option_id, value_string, value_integer, value_decimal,
                    value_boolean, value_date, value_range, unit_id, raw_value, position, data_source_id)
                    VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)', tbl, col)
    USING p_entity, a.id, a.data_type, CASE WHEN a.is_localizable THEN 'ru' END, o, s, i, d, b, dt, rg,
          pg_temp.unit_id(p_unit), item || coalesce(' ' || p_unit, ''), pos, pg_temp.cur_src();
    pos := pos + 1;
  END LOOP;
END $$;

-- Значения товара: пары ('код', 'значение'[, 'единица' через '@': '1500@mm'])
CREATE OR REPLACE FUNCTION pg_temp.vals(p_sku text, VARIADIC kv text[]) RETURNS void LANGUAGE plpgsql AS $$
DECLARE pid bigint; k int; v text;
BEGIN
  SELECT id INTO STRICT pid FROM products WHERE sku = p_sku;
  FOR k IN 1 .. array_length(kv, 1) / 2 LOOP
    v := kv[2 * k];
    IF position('@' IN v) > 0 THEN
      PERFORM pg_temp.put_value('product', pid, kv[2 * k - 1], split_part(v, '@', 1), split_part(v, '@', 2));
    ELSE
      PERFORM pg_temp.put_value('product', pid, kv[2 * k - 1], v);
    END IF;
  END LOOP;
END $$;

-- Вариант с осями: axes = '{"attr_code": "value", ...}'
CREATE OR REPLACE FUNCTION pg_temp.variant(p_sku text, p_variant_sku text, p_default boolean, p_axes jsonb, p_sort int DEFAULT 0)
RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE pid bigint; v bigint; k text; val text;
BEGIN
  SELECT id INTO STRICT pid FROM products WHERE sku = p_sku;
  INSERT INTO product_variants AS pv (product_id, sku, is_default, sort_order) VALUES (pid, p_variant_sku, p_default, p_sort)
  ON CONFLICT (sku) DO UPDATE SET is_default = EXCLUDED.is_default, sort_order = EXCLUDED.sort_order
  WHERE (pv.is_default, pv.sort_order) IS DISTINCT FROM (EXCLUDED.is_default, EXCLUDED.sort_order);
  SELECT id INTO v FROM product_variants WHERE sku = p_variant_sku;
  FOR k, val IN SELECT key, value FROM jsonb_each_text(p_axes) LOOP
    PERFORM pg_temp.put_value('variant', v, k, val);
  END LOOP;
  RETURN v;
END $$;

-- Демо-штрихкод EAN-13 в диапазоне GS1 200–299 (внутренняя нумерация, не пересекается с реальными GTIN)
CREATE OR REPLACE FUNCTION pg_temp.demo_ean13(n int) RETURNS text LANGUAGE plpgsql AS $$
DECLARE body text := '200' || lpad(n::text, 9, '0'); s int := 0; i int;
BEGIN
  FOR i IN 1..12 LOOP
    s := s + substr(body, i, 1)::int * CASE WHEN i % 2 = 0 THEN 3 ELSE 1 END;
  END LOOP;
  RETURN body || ((10 - s % 10) % 10)::text;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.barcode(p_sku text, p_variant_sku text, n int) RETURNS void LANGUAGE plpgsql AS $$
DECLARE pid bigint; vid bigint;
BEGIN
  SELECT id INTO STRICT pid FROM products WHERE sku = p_sku;
  SELECT id INTO vid FROM product_variants
  WHERE product_id = pid AND (sku = p_variant_sku OR (p_variant_sku IS NULL AND is_default));
  INSERT INTO product_barcodes (product_id, variant_id, barcode_type, value, is_primary, data_source_id)
  VALUES (pid, vid, 'EAN13', pg_temp.demo_ean13(n), true, pg_temp.cur_src())
  ON CONFLICT (gtin14) WHERE gtin14 IS NOT NULL DO NOTHING;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.publish(p_sku text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE pid bigint;
BEGIN
  UPDATE products SET status = 'published' WHERE sku = p_sku AND status <> 'published' RETURNING id INTO pid;
  SELECT id INTO pid FROM products WHERE sku = p_sku;
  PERFORM refresh_product_search_document(pid);
END $$;

-- ---------- Коммерция ----------
CREATE OR REPLACE FUNCTION pg_temp.region(p_code text, p_country text, ru text, kk text, en text) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO regions AS r (code, country_code, names) VALUES (p_code, p_country, pg_temp.names(ru, kk, en))
  ON CONFLICT (code) DO UPDATE SET names = EXCLUDED.names WHERE r.names IS DISTINCT FROM EXCLUDED.names;
  SELECT id INTO v FROM regions WHERE code = p_code;
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.city(p_code text, p_region text, ru text, kk text, en text, lat numeric, lon numeric) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint; r bigint;
BEGIN
  SELECT id INTO STRICT r FROM regions WHERE code = p_region;
  INSERT INTO cities AS c (code, region_id, names, latitude, longitude) VALUES (p_code, r, pg_temp.names(ru, kk, en), lat, lon)
  ON CONFLICT (code) DO UPDATE SET names = EXCLUDED.names, latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude
  WHERE (c.names, c.latitude, c.longitude) IS DISTINCT FROM (EXCLUDED.names, EXCLUDED.latitude, EXCLUDED.longitude);
  SELECT id INTO v FROM cities WHERE code = p_code;
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.seller(p_code text, p_name text) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO sellers (code, name, data_source_id) VALUES (p_code, p_name, pg_temp.cur_src())
  ON CONFLICT (code) DO NOTHING;
  SELECT id INTO v FROM sellers WHERE code = p_code;
  RETURN v;
END $$;

CREATE OR REPLACE FUNCTION pg_temp.warehouse(p_seller text, p_code text, p_city text, p_address text, p_pickup boolean DEFAULT true)
RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO warehouses (seller_id, code, name, city_id, address, is_pickup_point)
  SELECT s.id, p_code, p_code, c.id, p_address, p_pickup FROM sellers s, cities c WHERE s.code = p_seller AND c.code = p_city
  ON CONFLICT (seller_id, code) DO NOTHING;
  SELECT w.id INTO v FROM warehouses w JOIN sellers s ON s.id = w.seller_id WHERE s.code = p_seller AND w.code = p_code;
  RETURN v;
END $$;

-- Предложение продавца: SKU продавца → вариант товара; цена для всех городов; остаток на складе; доставка курьером.
CREATE OR REPLACE FUNCTION pg_temp.offer(p_seller text, p_seller_sku text, p_product_sku text, p_variant_sku text,
                                        p_price numeric, p_stock int, p_warehouse text, p_delivery_days int DEFAULT 2)
RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE sid bigint; pid bigint; vid bigint; spid bigint; oid_ bigint; wid bigint;
BEGIN
  SELECT id INTO STRICT sid FROM sellers WHERE code = p_seller;
  SELECT id INTO STRICT pid FROM products WHERE sku = p_product_sku;
  SELECT id INTO STRICT vid FROM product_variants
  WHERE product_id = pid AND (sku = p_variant_sku OR (p_variant_sku IS NULL AND is_default));
  INSERT INTO seller_products AS sp (seller_id, seller_sku, product_id, variant_id, match_status, match_method, data_source_id)
  VALUES (sid, p_seller_sku, pid, vid, 'matched', 'source_code', pg_temp.cur_src())
  ON CONFLICT (seller_id, seller_sku) DO UPDATE SET product_id = EXCLUDED.product_id, variant_id = EXCLUDED.variant_id
  WHERE (sp.product_id, sp.variant_id) IS DISTINCT FROM (EXCLUDED.product_id, EXCLUDED.variant_id);
  SELECT id INTO spid FROM seller_products WHERE seller_id = sid AND seller_sku = p_seller_sku;

  INSERT INTO offers (seller_product_id, condition, warranty_months, data_source_id)
  VALUES (spid, 'new', 12, pg_temp.cur_src())
  ON CONFLICT (seller_product_id, condition) DO NOTHING;
  SELECT id INTO oid_ FROM offers WHERE seller_product_id = spid AND condition = 'new';

  UPDATE offer_prices SET amount = p_price
  WHERE offer_id = oid_ AND city_id IS NULL AND price_type = 'regular' AND valid_to IS NULL AND amount <> p_price;
  IF NOT EXISTS (SELECT 1 FROM offer_prices WHERE offer_id = oid_ AND city_id IS NULL AND price_type = 'regular' AND valid_to IS NULL) THEN
    INSERT INTO offer_prices (offer_id, amount, valid_from) VALUES (oid_, p_price, now() - interval '1 day');
  END IF;

  SELECT id INTO STRICT wid FROM warehouses WHERE seller_id = sid AND code = p_warehouse;
  INSERT INTO stock_items AS si (warehouse_id, offer_id, quantity) VALUES (wid, oid_, p_stock)
  ON CONFLICT (warehouse_id, offer_id) DO UPDATE SET quantity = EXCLUDED.quantity WHERE si.quantity <> EXCLUDED.quantity;

  INSERT INTO offer_delivery (offer_id, delivery_method_id, price, min_days, max_days)
  SELECT oid_, id, 0, 1, p_delivery_days FROM delivery_methods WHERE code = 'courier'
  ON CONFLICT (offer_id, delivery_method_id, city_id) DO NOTHING;
  RETURN oid_;
END $$;
