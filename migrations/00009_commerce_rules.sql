-- KASPIGOODS: правила коммерческих данных — история цен, согласованность склада и предложения.

-- +goose Up

-- История цен: пишется при вставке и изменении суммы. import_job_id берётся из
-- SET LOCAL kaspigoods.import_job_id = '<id>' (устанавливает импортёр).
-- +goose StatementBegin
CREATE FUNCTION offer_prices_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' AND OLD.amount = NEW.amount AND OLD.currency = NEW.currency THEN
    RETURN NULL;
  END IF;
  INSERT INTO price_history (offer_id, city_id, price_type, old_amount, new_amount, currency, import_job_id)
  VALUES (NEW.offer_id, NEW.city_id, NEW.price_type,
          CASE WHEN TG_OP = 'UPDATE' THEN OLD.amount END, NEW.amount, NEW.currency,
          nullif(current_setting('kaspigoods.import_job_id', true), '')::bigint);
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER offer_prices_history AFTER INSERT OR UPDATE OF amount, currency ON offer_prices
  FOR EACH ROW EXECUTE FUNCTION offer_prices_history();

-- Остаток может храниться только на складе того же продавца, что и предложение.
-- +goose StatementBegin
CREATE FUNCTION stock_items_seller_check() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  wh_seller bigint; offer_seller bigint;
BEGIN
  SELECT seller_id INTO wh_seller FROM warehouses WHERE id = NEW.warehouse_id;
  SELECT sp.seller_id INTO offer_seller FROM offers o JOIN seller_products sp ON sp.id = o.seller_product_id
  WHERE o.id = NEW.offer_id;
  IF wh_seller IS DISTINCT FROM offer_seller THEN
    PERFORM catalog_raise('STOCK_SELLER_MISMATCH',
      format('warehouse %s (seller %s) cannot hold stock of offer %s (seller %s)', NEW.warehouse_id, wh_seller, NEW.offer_id, offer_seller));
  END IF;
  NEW.updated_at := now();
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER stock_items_seller_check BEFORE INSERT OR UPDATE ON stock_items
  FOR EACH ROW EXECUTE FUNCTION stock_items_seller_check();

-- Привязка SKU продавца: если вариант указан, product_id должен совпадать (обеспечивает составной FK),
-- если указан только product_id при match_status = 'matched' — берём вариант по умолчанию.
-- +goose StatementBegin
CREATE FUNCTION seller_products_before() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.product_id IS NOT NULL AND NEW.variant_id IS NULL THEN
    SELECT id INTO NEW.variant_id FROM product_variants WHERE product_id = NEW.product_id AND is_default;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER seller_products_before BEFORE INSERT OR UPDATE ON seller_products
  FOR EACH ROW EXECUTE FUNCTION seller_products_before();

-- +goose Down
DROP TRIGGER seller_products_before ON seller_products;
DROP FUNCTION seller_products_before();
DROP TRIGGER stock_items_seller_check ON stock_items;
DROP FUNCTION stock_items_seller_check();
DROP TRIGGER offer_prices_history ON offer_prices;
DROP FUNCTION offer_prices_history();
