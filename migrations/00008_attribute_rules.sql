-- KASPIGOODS: наследование характеристик, нормализация единиц, проверка значений, варианты, публикация, поисковый документ.
-- Все ошибки бизнес-правил: SQLSTATE 23514 (check_violation), CONSTRAINT = код ошибки, MESSAGE = 'КОД: описание'.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION catalog_raise(p_code text, p_message text, p_detail text DEFAULT NULL) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION USING ERRCODE = 'check_violation', CONSTRAINT = p_code,
    MESSAGE = p_code || ': ' || p_message, DETAIL = coalesce(p_detail, '');
END $$;
-- +goose StatementEnd

-- ---------- Наследование ----------
-- Для категории C действует характеристика A, описанная в ближайшем предке X (включая C),
-- если X = C или applies_to_descendants. Ближайшая строка переопределяет флаги; is_excluded отменяет наследование.
CREATE VIEW category_effective_attributes AS
SELECT category_id, defined_in_category_id, inherited_depth, attribute_id, group_id,
       is_required, is_filterable, is_searchable, is_comparable, is_variant, is_multiple,
       display_order, validation_rules
FROM (
  SELECT DISTINCT ON (cc.descendant_id, ca.attribute_id)
         cc.descendant_id AS category_id, ca.category_id AS defined_in_category_id, cc.depth AS inherited_depth,
         ca.attribute_id, ca.group_id, ca.is_required, ca.is_filterable, ca.is_searchable, ca.is_comparable,
         ca.is_variant, ca.is_multiple, ca.display_order, ca.validation_rules, ca.is_excluded
  FROM category_closure cc
  JOIN category_attributes ca ON ca.category_id = cc.ancestor_id
  WHERE cc.depth = 0 OR ca.applies_to_descendants
  ORDER BY cc.descendant_id, ca.attribute_id, cc.depth
) t
WHERE NOT is_excluded;

-- Характеристики товара: объединение по основной и дополнительным категориям.
-- Флаги берутся из основной категории, если характеристика там есть.
CREATE VIEW product_effective_attributes AS
SELECT DISTINCT ON (pc.product_id, e.attribute_id)
       pc.product_id, pc.category_id AS via_category_id, pc.is_primary,
       e.defined_in_category_id, e.attribute_id, e.group_id, e.is_required, e.is_filterable, e.is_searchable,
       e.is_comparable, e.is_variant, e.is_multiple, e.display_order, e.validation_rules
FROM (
  SELECT id AS product_id, primary_category_id AS category_id, true AS is_primary FROM products
  UNION ALL
  SELECT product_id, category_id, false FROM product_categories
) pc
JOIN category_effective_attributes e ON e.category_id = pc.category_id
ORDER BY pc.product_id, e.attribute_id, pc.is_primary DESC, e.inherited_depth, pc.category_id;

-- ---------- Единицы измерения ----------
-- +goose StatementBegin
CREATE FUNCTION unit_convert(v numeric, from_unit bigint, to_unit bigint) RETURNS numeric
LANGUAGE plpgsql STABLE AS $$
DECLARE
  f numeric; o numeric; q1 text; q2 text; base bigint;
BEGIN
  IF v IS NULL THEN RETURN NULL; END IF;
  IF from_unit IS NULL OR to_unit IS NULL OR from_unit = to_unit THEN RETURN v; END IF;

  SELECT factor, "offset" INTO f, o FROM unit_conversions WHERE from_unit_id = from_unit AND to_unit_id = to_unit;
  IF FOUND THEN RETURN v * f + o; END IF;
  SELECT factor, "offset" INTO f, o FROM unit_conversions WHERE from_unit_id = to_unit AND to_unit_id = from_unit;
  IF FOUND THEN RETURN (v - o) / f; END IF;

  SELECT quantity INTO q1 FROM units WHERE id = from_unit;
  SELECT quantity INTO q2 FROM units WHERE id = to_unit;
  IF q1 IS DISTINCT FROM q2 THEN
    PERFORM catalog_raise('UNIT_QUANTITY_MISMATCH', format('cannot convert unit %s (%s) to %s (%s)', from_unit, q1, to_unit, q2));
  END IF;

  SELECT id INTO base FROM units WHERE quantity = q1 AND is_base;
  IF base IS NOT NULL AND base <> from_unit AND base <> to_unit THEN
    RETURN unit_convert(unit_convert(v, from_unit, base), base, to_unit);
  END IF;

  PERFORM catalog_raise('UNIT_CONVERSION_MISSING', format('no conversion from unit %s to %s', from_unit, to_unit));
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION unit_conversions_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (SELECT quantity FROM units WHERE id = NEW.from_unit_id) IS DISTINCT FROM
     (SELECT quantity FROM units WHERE id = NEW.to_unit_id) THEN
    PERFORM catalog_raise('UNIT_QUANTITY_MISMATCH', format('conversion %s -> %s joins different quantities', NEW.from_unit_id, NEW.to_unit_id));
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER unit_conversions_check BEFORE INSERT OR UPDATE ON unit_conversions
  FOR EACH ROW EXECUTE FUNCTION unit_conversions_check();

-- ---------- Характеристики и привязка к категориям ----------
-- +goose StatementBegin
CREATE FUNCTION attributes_before_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.data_type <> OLD.data_type THEN
    IF NEW.data_type NOT IN ('enum','multi_enum') AND EXISTS (SELECT 1 FROM attribute_options WHERE attribute_id = NEW.id) THEN
      PERFORM catalog_raise('ATTR_TYPE_HAS_OPTIONS', format('attribute %s has options; cannot change type to %s', NEW.code, NEW.data_type));
    END IF;
    IF NEW.data_type = 'enum' AND EXISTS (SELECT 1 FROM category_attributes WHERE attribute_id = NEW.id AND is_multiple) THEN
      PERFORM catalog_raise('ENUM_SINGLE_VALUE', format('attribute %s is multiple in some categories; use multi_enum', NEW.code));
    END IF;
  END IF;
  IF NEW.unit_id IS DISTINCT FROM OLD.unit_id AND (
       EXISTS (SELECT 1 FROM product_attribute_values WHERE attribute_id = NEW.id) OR
       EXISTS (SELECT 1 FROM variant_attribute_values WHERE attribute_id = NEW.id)) THEN
    PERFORM catalog_raise('ATTR_UNIT_CHANGE_WITH_VALUES', format('attribute %s has values; unit change requires data migration', NEW.code));
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER attributes_before_update BEFORE UPDATE ON attributes
  FOR EACH ROW EXECUTE FUNCTION attributes_before_update();

-- +goose StatementBegin
CREATE FUNCTION attributes_after_type_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.data_type = 'multi_enum' THEN
    UPDATE category_attributes SET is_multiple = true WHERE attribute_id = NEW.id AND NOT is_multiple;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER attributes_after_type_change AFTER UPDATE OF data_type ON attributes
  FOR EACH ROW WHEN (OLD.data_type IS DISTINCT FROM NEW.data_type)
  EXECUTE FUNCTION attributes_after_type_change();

-- +goose StatementBegin
CREATE FUNCTION category_attributes_before() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  dt text; r jsonb := NEW.validation_rules;
BEGIN
  SELECT data_type INTO dt FROM attributes WHERE id = NEW.attribute_id;
  IF NOT FOUND THEN RETURN NEW; END IF;  -- FK отклонит

  IF dt = 'multi_enum' THEN
    IF NEW.is_variant THEN
      PERFORM catalog_raise('VARIANT_AXIS_MULTIPLE', 'multi_enum attribute cannot be a variant axis');
    END IF;
    NEW.is_multiple := true;
  ELSIF dt = 'enum' AND NEW.is_multiple THEN
    PERFORM catalog_raise('ENUM_SINGLE_VALUE', 'enum attribute cannot be multiple; use data_type multi_enum');
  END IF;

  IF NEW.is_variant AND dt NOT IN ('enum','string','integer','decimal','boolean') THEN
    PERFORM catalog_raise('VARIANT_AXIS_TYPE', format('data_type %s cannot be a variant axis', dt));
  END IF;

  IF (r ? 'min' OR r ? 'max' OR r ? 'step') AND dt NOT IN ('integer','decimal','range') THEN
    PERFORM catalog_raise('RULE_NOT_APPLICABLE', format('min/max/step are not applicable to %s', dt));
  END IF;
  IF (r ? 'min_length' OR r ? 'max_length' OR r ? 'pattern') AND dt <> 'string' THEN
    PERFORM catalog_raise('RULE_NOT_APPLICABLE', format('min_length/max_length/pattern are not applicable to %s', dt));
  END IF;
  IF (r ? 'date_min' OR r ? 'date_max') AND dt <> 'date' THEN
    PERFORM catalog_raise('RULE_NOT_APPLICABLE', format('date_min/date_max are not applicable to %s', dt));
  END IF;
  IF (r ? 'min_items' OR r ? 'max_items') AND NOT NEW.is_multiple THEN
    PERFORM catalog_raise('RULE_NOT_APPLICABLE', 'min_items/max_items require is_multiple');
  END IF;
  IF r ? 'pattern' THEN
    BEGIN
      PERFORM '' ~ (r->>'pattern');
    EXCEPTION WHEN invalid_regular_expression THEN
      PERFORM catalog_raise('RULE_INVALID_PATTERN', format('invalid regular expression: %s', r->>'pattern'));
    END;
  END IF;
  IF r ? 'date_min' AND r->>'date_min' <> 'today' THEN PERFORM (r->>'date_min')::date; END IF;
  IF r ? 'date_max' AND r->>'date_max' <> 'today' THEN PERFORM (r->>'date_max')::date; END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER category_attributes_before BEFORE INSERT OR UPDATE ON category_attributes
  FOR EACH ROW EXECUTE FUNCTION category_attributes_before();

-- ---------- Значения: нормализация (строка) ----------
-- +goose StatementBegin
CREATE FUNCTION attribute_value_normalize() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  a_unit bigint; a_loc boolean; a_code text;
BEGIN
  SELECT unit_id, is_localizable, code INTO a_unit, a_loc, a_code FROM attributes WHERE id = NEW.attribute_id;
  IF NOT FOUND THEN RETURN NEW; END IF;  -- FK отклонит

  IF a_loc AND NEW.locale IS NULL THEN
    PERFORM catalog_raise('LOCALE_REQUIRED', format('attribute "%s" is localizable: locale is required', a_code));
  ELSIF NOT a_loc AND NEW.locale IS NOT NULL THEN
    PERFORM catalog_raise('LOCALE_NOT_ALLOWED', format('attribute "%s" is not localizable', a_code));
  END IF;

  IF NEW.data_type IN ('integer','decimal') THEN
    IF NEW.unit_id IS NOT NULL AND a_unit IS NULL THEN
      PERFORM catalog_raise('UNIT_NOT_ALLOWED', format('attribute "%s" has no unit', a_code));
    END IF;
    NEW.value_numeric := unit_convert(coalesce(NEW.value_decimal, NEW.value_integer::numeric), coalesce(NEW.unit_id, a_unit), a_unit);
  ELSIF NEW.data_type = 'range' THEN
    IF NEW.unit_id IS NOT NULL AND NEW.unit_id IS DISTINCT FROM a_unit THEN
      PERFORM catalog_raise('RANGE_UNIT_MISMATCH', format('range of "%s" must be given in the attribute unit', a_code));
    END IF;
    NEW.value_numeric := NULL;
  ELSE
    IF NEW.unit_id IS NOT NULL THEN
      PERFORM catalog_raise('UNIT_NOT_ALLOWED', format('attribute "%s" of type %s has no unit', a_code, NEW.data_type));
    END IF;
    NEW.value_numeric := NULL;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER pav_normalize BEFORE INSERT OR UPDATE ON product_attribute_values
  FOR EACH ROW EXECUTE FUNCTION attribute_value_normalize();
CREATE TRIGGER vav_normalize BEFORE INSERT OR UPDATE ON variant_attribute_values
  FOR EACH ROW EXECUTE FUNCTION attribute_value_normalize();

-- ---------- Значения: правила validation_rules ----------
-- +goose StatementBegin
CREATE FUNCTION attribute_value_rule_violation(rules jsonb, dt text, s text, n numeric, d date, rg numrange)
RETURNS text LANGUAGE plpgsql STABLE AS $$
DECLARE
  dmin date; dmax date;
BEGIN
  IF rules IS NULL OR rules = '{}'::jsonb THEN RETURN NULL; END IF;

  IF dt IN ('integer','decimal') AND n IS NOT NULL THEN
    IF rules ? 'min' AND n < (rules->>'min')::numeric THEN RETURN format('value %s is less than min %s', n, rules->>'min'); END IF;
    IF rules ? 'max' AND n > (rules->>'max')::numeric THEN RETURN format('value %s is greater than max %s', n, rules->>'max'); END IF;
    IF rules ? 'step' AND mod(n - coalesce((rules->>'min')::numeric, 0), (rules->>'step')::numeric) <> 0 THEN
      RETURN format('value %s is not a multiple of step %s', n, rules->>'step');
    END IF;
  ELSIF dt = 'range' AND rg IS NOT NULL THEN
    IF rules ? 'min' AND (lower(rg) IS NULL OR lower(rg) < (rules->>'min')::numeric) THEN
      RETURN format('range %s starts below min %s', rg, rules->>'min');
    END IF;
    IF rules ? 'max' AND (upper(rg) IS NULL OR upper(rg) > (rules->>'max')::numeric) THEN
      RETURN format('range %s ends above max %s', rg, rules->>'max');
    END IF;
  ELSIF dt = 'string' AND s IS NOT NULL THEN
    IF rules ? 'min_length' AND char_length(s) < (rules->>'min_length')::int THEN RETURN format('length %s is less than min_length %s', char_length(s), rules->>'min_length'); END IF;
    IF rules ? 'max_length' AND char_length(s) > (rules->>'max_length')::int THEN RETURN format('length %s is greater than max_length %s', char_length(s), rules->>'max_length'); END IF;
    IF rules ? 'pattern' AND s !~ (rules->>'pattern') THEN RETURN format('value does not match pattern %s', rules->>'pattern'); END IF;
  ELSIF dt = 'date' AND d IS NOT NULL THEN
    dmin := CASE WHEN rules->>'date_min' = 'today' THEN current_date ELSE (rules->>'date_min')::date END;
    dmax := CASE WHEN rules->>'date_max' = 'today' THEN current_date ELSE (rules->>'date_max')::date END;
    IF dmin IS NOT NULL AND d < dmin THEN RETURN format('date %s is before %s', d, dmin); END IF;
    IF dmax IS NOT NULL AND d > dmax THEN RETURN format('date %s is after %s', d, dmax); END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- ---------- Значения: проверка набора строк (set-based) ----------
-- p_kind: 'product' | 'variant'. p_rows: jsonb-массив строк значений + entity_id, product_id.
-- +goose StatementBegin
CREATE FUNCTION validate_attribute_values(p_kind text, p_rows jsonb)
RETURNS TABLE (error_code text, entity_id bigint, attribute_id bigint, message text)
LANGUAGE sql STABLE AS $$
  WITH r AS (
    SELECT x.* FROM jsonb_to_recordset(coalesce(p_rows, '[]'::jsonb)) AS x(
      entity_id bigint, product_id bigint, attribute_id bigint, data_type text, locale text,
      option_id bigint, value_string text, value_numeric numeric, value_date date, value_range numrange)
  ),
  ra AS (
    SELECT r.*, a.code AS attr_code, (e.attribute_id IS NOT NULL) AS in_category,
           e.is_variant, e.is_multiple, e.validation_rules AS rules
    FROM r
    JOIN attributes a ON a.id = r.attribute_id
    LEFT JOIN product_effective_attributes e ON e.product_id = r.product_id AND e.attribute_id = r.attribute_id
  ),
  cnt AS (
    SELECT DISTINCT ra.entity_id, ra.attribute_id, ra.locale, ra.attr_code, ra.is_multiple, ra.rules,
      CASE p_kind
        WHEN 'product' THEN (SELECT count(*) FROM product_attribute_values v
                             WHERE v.product_id = ra.entity_id AND v.attribute_id = ra.attribute_id
                               AND v.locale IS NOT DISTINCT FROM ra.locale)
        ELSE (SELECT count(*) FROM variant_attribute_values v
              WHERE v.variant_id = ra.entity_id AND v.attribute_id = ra.attribute_id
                AND v.locale IS NOT DISTINCT FROM ra.locale)
      END AS n
    FROM ra WHERE ra.in_category
  )
  SELECT 'ATTR_NOT_IN_CATEGORY', ra.entity_id, ra.attribute_id,
         format('attribute "%s" is not defined for the categories of product %s', ra.attr_code, ra.product_id)
  FROM ra WHERE NOT ra.in_category
  UNION ALL
  SELECT 'ATTR_VARIANT_AXIS_ON_PRODUCT', ra.entity_id, ra.attribute_id,
         format('attribute "%s" is a variant axis: store it on product_variants', ra.attr_code)
  FROM ra WHERE p_kind = 'product' AND ra.in_category AND ra.is_variant
  UNION ALL
  SELECT 'ATTR_NOT_VARIANT_AXIS', ra.entity_id, ra.attribute_id,
         format('attribute "%s" is not a variant axis: store it on the product', ra.attr_code)
  FROM ra WHERE p_kind = 'variant' AND ra.in_category AND NOT ra.is_variant
  UNION ALL
  SELECT 'OPTION_INACTIVE', ra.entity_id, ra.attribute_id,
         format('option "%s" of attribute "%s" is inactive', o.code, ra.attr_code)
  FROM ra JOIN attribute_options o ON o.id = ra.option_id
  WHERE NOT o.is_active
  UNION ALL
  SELECT 'OPTION_NOT_IN_CATEGORY', ra.entity_id, ra.attribute_id,
         format('option "%s" of attribute "%s" belongs to category %s, not to the product categories', o.code, ra.attr_code, o.category_id)
  FROM ra JOIN attribute_options o ON o.id = ra.option_id
  WHERE o.category_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM category_closure cc
    WHERE cc.ancestor_id = o.category_id
      AND cc.descendant_id IN (SELECT p.primary_category_id FROM products p WHERE p.id = ra.product_id
                               UNION ALL
                               SELECT pc.category_id FROM product_categories pc WHERE pc.product_id = ra.product_id))
  UNION ALL
  SELECT 'ATTR_NOT_MULTIPLE', cnt.entity_id, cnt.attribute_id,
         format('attribute "%s" accepts a single value, got %s', cnt.attr_code, cnt.n)
  FROM cnt WHERE NOT cnt.is_multiple AND cnt.n > 1
  UNION ALL
  SELECT 'TOO_MANY_VALUES', cnt.entity_id, cnt.attribute_id,
         format('attribute "%s" accepts at most %s values, got %s', cnt.attr_code, cnt.rules->>'max_items', cnt.n)
  FROM cnt WHERE cnt.rules ? 'max_items' AND cnt.n > (cnt.rules->>'max_items')::numeric
  UNION ALL
  SELECT 'VALUE_RULE_VIOLATION', ra.entity_id, ra.attribute_id, format('attribute "%s": %s', ra.attr_code, v.msg)
  FROM ra
  CROSS JOIN LATERAL (SELECT attribute_value_rule_violation(ra.rules, ra.data_type, ra.value_string,
                                                            ra.value_numeric, ra.value_date, ra.value_range) AS msg) v
  WHERE ra.in_category AND v.msg IS NOT NULL
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION raise_first_violation(p_errors jsonb) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF p_errors IS NOT NULL AND jsonb_array_length(p_errors) > 0 THEN
    PERFORM catalog_raise(p_errors->0->>'error_code', p_errors->0->>'message',
      format('%s violation(s): %s', jsonb_array_length(p_errors),
             (SELECT jsonb_agg(e) FROM (SELECT e FROM jsonb_array_elements(p_errors) e LIMIT 20) s)::text));
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pav_check_statement() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  rows jsonb; errs jsonb;
BEGIN
  SELECT jsonb_agg(to_jsonb(n) || jsonb_build_object('entity_id', n.product_id)) INTO rows FROM new_rows n;
  IF rows IS NULL THEN RETURN NULL; END IF;
  SELECT jsonb_agg(to_jsonb(v)) INTO errs FROM validate_attribute_values('product', rows) v;
  PERFORM raise_first_violation(errs);
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION vav_check_statement() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  rows jsonb; errs jsonb;
BEGIN
  SELECT jsonb_agg(to_jsonb(n) || jsonb_build_object('entity_id', n.variant_id, 'product_id', pv.product_id))
  INTO rows FROM new_rows n JOIN product_variants pv ON pv.id = n.variant_id;
  IF rows IS NULL THEN RETURN NULL; END IF;
  SELECT jsonb_agg(to_jsonb(v)) INTO errs FROM validate_attribute_values('variant', rows) v;
  PERFORM raise_first_violation(errs);
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER pav_check_insert AFTER INSERT ON product_attribute_values
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION pav_check_statement();
CREATE TRIGGER pav_check_update AFTER UPDATE ON product_attribute_values
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION pav_check_statement();
CREATE TRIGGER vav_check_insert AFTER INSERT ON variant_attribute_values
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION vav_check_statement();
CREATE TRIGGER vav_check_update AFTER UPDATE ON variant_attribute_values
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION vav_check_statement();

-- ---------- Ключ варианта ----------
-- +goose StatementBegin
CREATE FUNCTION variant_keys_refresh(p_variant_ids bigint[]) RETURNS void LANGUAGE sql AS $$
  UPDATE product_variants pv SET variant_key = k.key
  FROM (
    SELECT v.id,
           coalesce((SELECT string_agg(format('%s=%s', x.attribute_id,
                                coalesce(x.option_id::text, x.value_string, trim_scale(x.value_numeric)::text,
                                         x.value_boolean::text, x.value_date::text, x.value_range::text)),
                             ';' ORDER BY x.attribute_id, x.locale NULLS FIRST, x.position)
                     FROM variant_attribute_values x WHERE x.variant_id = v.id), '') AS key
    FROM product_variants v WHERE v.id = ANY (p_variant_ids)
  ) k
  WHERE pv.id = k.id AND pv.variant_key IS DISTINCT FROM k.key
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION vav_refresh_keys_new() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM variant_keys_refresh(ARRAY(SELECT DISTINCT variant_id FROM new_rows));
  RETURN NULL;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION vav_refresh_keys_old() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM variant_keys_refresh(ARRAY(SELECT DISTINCT variant_id FROM old_rows));
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER vav_keys_insert AFTER INSERT ON variant_attribute_values
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION vav_refresh_keys_new();
CREATE TRIGGER vav_keys_update AFTER UPDATE ON variant_attribute_values
  REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION vav_refresh_keys_new();
CREATE TRIGGER vav_keys_delete AFTER DELETE ON variant_attribute_values
  REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION vav_refresh_keys_old();

-- ---------- Дополнительные категории ----------
-- +goose StatementBegin
CREATE FUNCTION product_categories_before() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM products WHERE id = NEW.product_id AND primary_category_id = NEW.category_id) THEN
    PERFORM catalog_raise('PRODUCT_CATEGORY_IS_PRIMARY',
      format('category %s is already the primary category of product %s', NEW.category_id, NEW.product_id));
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER product_categories_before BEFORE INSERT OR UPDATE ON product_categories
  FOR EACH ROW EXECUTE FUNCTION product_categories_before();

-- +goose StatementBegin
CREATE FUNCTION products_after_primary_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM product_categories WHERE product_id = NEW.id AND category_id = NEW.primary_category_id;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER products_after_primary_change AFTER UPDATE OF primary_category_id ON products
  FOR EACH ROW WHEN (OLD.primary_category_id IS DISTINCT FROM NEW.primary_category_id)
  EXECUTE FUNCTION products_after_primary_change();

-- ---------- Проверка карточки перед публикацией ----------
-- +goose StatementBegin
CREATE FUNCTION validate_product(p_product_id bigint)
RETURNS TABLE (error_code text, attribute_id bigint, variant_id bigint, message text)
LANGUAGE plpgsql STABLE AS $$
DECLARE
  p products%ROWTYPE; c categories%ROWTYPE; active_variants int;
BEGIN
  SELECT * INTO p FROM products WHERE id = p_product_id;
  IF NOT FOUND THEN
    RETURN QUERY SELECT 'PRODUCT_NOT_FOUND'::text, NULL::bigint, NULL::bigint, format('product %s not found', p_product_id);
    RETURN;
  END IF;
  SELECT * INTO c FROM categories WHERE id = p.primary_category_id;

  IF NOT c.is_leaf THEN
    RETURN QUERY SELECT 'CATEGORY_NOT_LEAF'::text, NULL::bigint, NULL::bigint,
      format('primary category %s (%s) is not a leaf category', c.id, c.code);
  END IF;
  IF NOT c.is_active THEN
    RETURN QUERY SELECT 'CATEGORY_INACTIVE'::text, NULL::bigint, NULL::bigint,
      format('primary category %s (%s) is inactive', c.id, c.code);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM product_translations t WHERE t.product_id = p.id AND t.locale = 'ru') THEN
    RETURN QUERY SELECT 'NAME_RU_MISSING'::text, NULL::bigint, NULL::bigint, 'product has no name in ru';
  END IF;

  SELECT count(*) INTO active_variants FROM product_variants v WHERE v.product_id = p.id AND v.status = 'active';
  IF active_variants = 0 THEN
    RETURN QUERY SELECT 'NO_ACTIVE_VARIANT'::text, NULL::bigint, NULL::bigint, 'product has no active variant';
  ELSIF NOT EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id = p.id AND v.is_default AND v.status = 'active') THEN
    RETURN QUERY SELECT 'NO_DEFAULT_VARIANT'::text, NULL::bigint, NULL::bigint, 'product has no active default variant';
  END IF;
  IF active_variants > 1 THEN
    RETURN QUERY SELECT 'VARIANT_AXES_MISSING'::text, NULL::bigint, v.id,
      format('variant %s has no variant-axis values, but the product has %s variants', v.id, active_variants)
    FROM product_variants v WHERE v.product_id = p.id AND v.status = 'active' AND coalesce(v.variant_key, '') = '';
  END IF;

  -- обязательные характеристики товара
  RETURN QUERY
  SELECT 'REQUIRED_MISSING'::text, e.attribute_id, NULL::bigint, format('required attribute "%s" has no value', a.code)
  FROM product_effective_attributes e JOIN attributes a ON a.id = e.attribute_id
  WHERE e.product_id = p.id AND e.is_required AND NOT e.is_variant
    AND NOT EXISTS (SELECT 1 FROM product_attribute_values v WHERE v.product_id = p.id AND v.attribute_id = e.attribute_id);

  -- обязательные оси вариантов — на каждом активном варианте
  RETURN QUERY
  SELECT 'REQUIRED_VARIANT_MISSING'::text, e.attribute_id, pv.id,
         format('variant %s: required attribute "%s" has no value', pv.id, a.code)
  FROM product_effective_attributes e
  JOIN attributes a ON a.id = e.attribute_id
  JOIN product_variants pv ON pv.product_id = p.id AND pv.status = 'active'
  WHERE e.product_id = p.id AND e.is_required AND e.is_variant
    AND NOT EXISTS (SELECT 1 FROM variant_attribute_values v WHERE v.variant_id = pv.id AND v.attribute_id = e.attribute_id);

  -- минимальное число значений
  RETURN QUERY
  SELECT 'TOO_FEW_VALUES'::text, e.attribute_id, NULL::bigint,
         format('attribute "%s" requires at least %s values', a.code, e.validation_rules->>'min_items')
  FROM product_effective_attributes e JOIN attributes a ON a.id = e.attribute_id
  WHERE e.product_id = p.id AND e.validation_rules ? 'min_items' AND NOT e.is_variant
    AND (SELECT count(*) FROM product_attribute_values v WHERE v.product_id = p.id AND v.attribute_id = e.attribute_id)
        BETWEEN 1 AND (e.validation_rules->>'min_items')::numeric - 1;

  -- повторная проверка всех сохранённых значений (категория могла измениться)
  RETURN QUERY
  SELECT x.error_code, x.attribute_id, NULL::bigint, x.message
  FROM validate_attribute_values('product',
         (SELECT jsonb_agg(to_jsonb(v) || jsonb_build_object('entity_id', v.product_id))
          FROM product_attribute_values v WHERE v.product_id = p.id)) x;

  RETURN QUERY
  SELECT x.error_code, x.attribute_id, x.entity_id, x.message
  FROM validate_attribute_values('variant',
         (SELECT jsonb_agg(to_jsonb(v) || jsonb_build_object('entity_id', v.variant_id, 'product_id', pv.product_id))
          FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id
          WHERE pv.product_id = p.id)) x;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION products_before_status() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status = 'published' AND (TG_OP = 'INSERT' OR OLD.status IS DISTINCT FROM 'published') THEN
    NEW.published_at := coalesce(NEW.published_at, now());
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER products_before_status BEFORE INSERT OR UPDATE OF status ON products
  FOR EACH ROW EXECUTE FUNCTION products_before_status();

-- Отложенная проверка: импорт может вставить товар как published, а затем значения — в той же транзакции
-- (SET CONSTRAINTS products_publish_validate DEFERRED).
-- +goose StatementBegin
CREATE FUNCTION products_publish_validate() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  errs jsonb;
BEGIN
  IF (SELECT status FROM products WHERE id = NEW.id) IS DISTINCT FROM 'published' THEN
    RETURN NULL;  -- статус успел смениться в той же транзакции
  END IF;
  SELECT jsonb_agg(to_jsonb(e)) INTO errs FROM validate_product(NEW.id) e;
  IF errs IS NOT NULL THEN
    PERFORM catalog_raise('PRODUCT_NOT_PUBLISHABLE',
      format('product %s cannot be published: %s', NEW.id, errs->0->>'message'), errs::text);
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER products_publish_validate
  AFTER INSERT OR UPDATE ON products
  DEFERRABLE INITIALLY IMMEDIATE
  FOR EACH ROW WHEN (NEW.status = 'published')
  EXECUTE FUNCTION products_publish_validate();

-- ---------- Поисковый документ ----------
-- +goose StatementBegin
CREATE FUNCTION refresh_product_search_document(p_product_id bigint) RETURNS void LANGUAGE sql AS $$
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

-- +goose Down
DROP FUNCTION refresh_product_search_document(bigint);
DROP TRIGGER products_publish_validate ON products;
DROP FUNCTION products_publish_validate();
DROP TRIGGER products_before_status ON products;
DROP FUNCTION products_before_status();
DROP FUNCTION validate_product(bigint);
DROP TRIGGER products_after_primary_change ON products;
DROP FUNCTION products_after_primary_change();
DROP TRIGGER product_categories_before ON product_categories;
DROP FUNCTION product_categories_before();
DROP TRIGGER vav_keys_delete ON variant_attribute_values;
DROP TRIGGER vav_keys_update ON variant_attribute_values;
DROP TRIGGER vav_keys_insert ON variant_attribute_values;
DROP FUNCTION vav_refresh_keys_old();
DROP FUNCTION vav_refresh_keys_new();
DROP FUNCTION variant_keys_refresh(bigint[]);
DROP TRIGGER vav_check_update ON variant_attribute_values;
DROP TRIGGER vav_check_insert ON variant_attribute_values;
DROP TRIGGER pav_check_update ON product_attribute_values;
DROP TRIGGER pav_check_insert ON product_attribute_values;
DROP FUNCTION vav_check_statement();
DROP FUNCTION pav_check_statement();
DROP FUNCTION raise_first_violation(jsonb);
DROP FUNCTION validate_attribute_values(text, jsonb);
DROP FUNCTION attribute_value_rule_violation(jsonb, text, text, numeric, date, numrange);
DROP TRIGGER vav_normalize ON variant_attribute_values;
DROP TRIGGER pav_normalize ON product_attribute_values;
DROP FUNCTION attribute_value_normalize();
DROP TRIGGER category_attributes_before ON category_attributes;
DROP FUNCTION category_attributes_before();
DROP TRIGGER attributes_after_type_change ON attributes;
DROP FUNCTION attributes_after_type_change();
DROP TRIGGER attributes_before_update ON attributes;
DROP FUNCTION attributes_before_update();
DROP TRIGGER unit_conversions_check ON unit_conversions;
DROP FUNCTION unit_conversions_check();
DROP FUNCTION unit_convert(numeric, bigint, bigint);
DROP VIEW product_effective_attributes;
DROP VIEW category_effective_attributes;
DROP FUNCTION catalog_raise(text, text, text);
