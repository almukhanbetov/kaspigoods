package tests

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestProducts_PublishValidation(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	parent := f.category("p.parent", 0)
	leaf := f.category("p.leaf", parent)
	req := f.attribute("p.req", "integer", "")
	inherited := f.attribute("p.inherited", "boolean", "")
	f.mustBind(leaf, req, ca{required: true})
	f.mustBind(parent, inherited, ca{required: true}) // обязательность наследуется
	p := f.product(leaf, "P-1")

	publish := func() error { return tryExec(pool, `UPDATE products SET status = 'published' WHERE id = $1`, p) }
	requireConstraint(t, publish(), "PRODUCT_NOT_PUBLISHABLE")
	codes := scalar[[]string](t, pool, `SELECT array_agg(error_code ORDER BY error_code) FROM validate_product($1)`, p)
	require.Equal(t, []string{"REQUIRED_MISSING", "REQUIRED_MISSING"}, codes)

	require.NoError(t, f.value(p, req, "integer", "value_integer", 5))
	require.NoError(t, f.value(p, inherited, "boolean", "value_boolean", true))
	require.NoError(t, publish())
	require.True(t, scalar[bool](t, pool, `SELECT published_at IS NOT NULL FROM products WHERE id = $1`, p))

	// товар в нелистовой категории опубликовать нельзя
	p2 := f.product(parent, "P-2")
	require.NoError(t, f.value(p2, inherited, "boolean", "value_boolean", true))
	requireConstraint(t, tryExec(pool, `UPDATE products SET status = 'published' WHERE id = $1`, p2), "PRODUCT_NOT_PUBLISHABLE")
	require.Contains(t, scalar[[]string](t, pool, `SELECT array_agg(error_code) FROM validate_product($1)`, p2), "CATEGORY_NOT_LEAF")

	// без названия на ru — нельзя
	exec(t, pool, `DELETE FROM product_translations WHERE product_id = $1`, p)
	requireConstraint(t, tryExec(pool, `UPDATE products SET model = 'X' WHERE id = $1`, p), "PRODUCT_NOT_PUBLISHABLE")
}

// Импорт: товар вставляется как published, значения — позже в той же транзакции (отложенная проверка).
func TestProducts_DeferredPublishInTransaction(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("d.cat", 0)
	req := f.attribute("d.req", "string", "")
	f.mustBind(cat, req, ca{required: true})
	ctx := context.Background()


	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS products_publish_validate DEFERRED`); err != nil {
			return err
		}
		var pid int64
		if err := tx.QueryRow(ctx, `INSERT INTO products (sku, slug, primary_category_id, status, data_source_id)
		                            VALUES ('D-1', 'd-1', $1, 'published', $2) RETURNING id`, cat, f.src).Scan(&pid); err != nil {
			return err
		}
		for _, q := range []string{
			`INSERT INTO product_translations (product_id, locale, name) VALUES ($1, 'ru', 'Товар D-1')`,
			`INSERT INTO product_variants (product_id, is_default) VALUES ($1, true)`,
		} {
			if _, err := tx.Exec(ctx, q, pid); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_string) VALUES ($1, $2, 'string', 'ok')`, pid, req)
		return err
	})
	require.NoError(t, err)

	// без значения обязательной характеристики коммит отклоняется
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS products_publish_validate DEFERRED`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO products (sku, slug, primary_category_id, status, data_source_id)
		                        VALUES ('D-2', 'd-2', $1, 'published', $2)`, cat, f.src)
		return err
	})
	requireConstraint(t, err, "PRODUCT_NOT_PUBLISHABLE")
}

func TestProducts_VariantsAndAxes(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("var.cat", 0)
	size := f.attribute("var.size", "enum", "")
	material := f.attribute("var.material", "string", "")
	s, m := f.option(size, "s"), f.option(size, "m")
	f.mustBind(cat, size, ca{variant: true, required: true})
	f.mustBind(cat, material, ca{})
	pid := id(t, pool, `INSERT INTO products (sku, slug, primary_category_id, data_source_id) VALUES ('VAR-1', 'var-1', $1, $2) RETURNING id`, cat, f.src)
	exec(t, pool, `INSERT INTO product_translations (product_id, locale, name) VALUES ($1, 'ru', 'Футболка')`, pid)
	v1 := id(t, pool, `INSERT INTO product_variants (product_id, sku, is_default) VALUES ($1, 'VAR-1-S', true) RETURNING id`, pid)
	v2 := id(t, pool, `INSERT INTO product_variants (product_id, sku) VALUES ($1, 'VAR-1-M') RETURNING id`, pid)

	vav := func(v, attr int64, dt, col string, val any) error {
		return tryExec(pool, `INSERT INTO variant_attribute_values (variant_id, attribute_id, data_type, `+col+`) VALUES ($1, $2, $3, $4)`, v, attr, dt, val)
	}
	// ось варианта нельзя хранить на товаре, обычную характеристику — на варианте
	requireConstraint(t, f.value(pid, size, "enum", "option_id", s), "ATTR_VARIANT_AXIS_ON_PRODUCT")
	requireConstraint(t, vav(v1, material, "string", "value_string", "хлопок"), "ATTR_NOT_VARIANT_AXIS")

	require.NoError(t, vav(v1, size, "enum", "option_id", s))
	require.Equal(t, scalar[string](t, pool, `SELECT format('%s=%s', $1::bigint, $2::bigint)`, size, s),
		scalar[string](t, pool, `SELECT variant_key FROM product_variants WHERE id = $1`, v1))
	// одинаковые оси у двух вариантов — дубликат
	requireConstraint(t, vav(v2, size, "enum", "option_id", s), "product_variants_key_uq")
	// пока у второго варианта нет осей, публикация отклоняется
	requireConstraint(t, tryExec(pool, `UPDATE products SET status = 'published' WHERE id = $1`, pid), "PRODUCT_NOT_PUBLISHABLE")
	require.NoError(t, vav(v2, size, "enum", "option_id", m))
	exec(t, pool, `UPDATE products SET status = 'published' WHERE id = $1`, pid)

	// удаление значений пересчитывает ключ
	exec(t, pool, `DELETE FROM variant_attribute_values WHERE variant_id = $1`, v2)
	require.Equal(t, "", scalar[string](t, pool, `SELECT variant_key FROM product_variants WHERE id = $1`, v2))
	// один вариант по умолчанию
	requireConstraint(t, tryExec(pool, `UPDATE product_variants SET is_default = true WHERE id = $1`, v2), "product_variants_one_default")
}

func TestProducts_AdditionalCategories(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	a := f.category("ac.a", 0)
	b := f.category("ac.b", 0)
	p := f.product(a, "AC-1")
	requireConstraint(t, tryExec(pool, `INSERT INTO product_categories (product_id, category_id) VALUES ($1, $2)`, p, a), "PRODUCT_CATEGORY_IS_PRIMARY")
	exec(t, pool, `INSERT INTO product_categories (product_id, category_id) VALUES ($1, $2)`, p, b)
	// смена основной категории на дополнительную убирает дубль
	exec(t, pool, `UPDATE products SET primary_category_id = $1 WHERE id = $2`, b, p)
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM product_categories WHERE product_id = $1`, p))
}

func TestProducts_BarcodesAndIdentifiers(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("bc.cat", 0)
	p1 := f.product(cat, "BC-1")
	p2 := f.product(cat, "BC-2")
	ins := func(p int64, typ, v string) error {
		return tryExec(pool, `INSERT INTO product_barcodes (product_id, barcode_type, value) VALUES ($1, $2, $3)`, p, typ, v)
	}
	require.NoError(t, ins(p1, "EAN13", "4006381333931")) // корректная контрольная цифра
	require.True(t, scalar[bool](t, pool, `SELECT check_digit_valid FROM product_barcodes WHERE value = '4006381333931'`))
	require.NoError(t, ins(p1, "EAN13", "4006381333932"))
	require.False(t, scalar[bool](t, pool, `SELECT check_digit_valid FROM product_barcodes WHERE value = '4006381333932'`))
	requireConstraint(t, ins(p2, "EAN13", "123"), "product_barcodes_format")
	// тот же GTIN в форме GTIN-14 у другого товара — дубликат
	requireConstraint(t, ins(p2, "GTIN14", "04006381333931"), "product_barcodes_gtin_uq")
	require.True(t, scalar[bool](t, pool, `SELECT gtin_is_valid('036000291452') AND gtin_is_valid('96385074') AND NOT gtin_is_valid('96385075')`))

	exec(t, pool, `INSERT INTO product_identifiers (product_id, id_type, scope, value) VALUES ($1, 'supplier_sku', 'supplier-a', 'X-1')`, p1)
	exec(t, pool, `INSERT INTO product_identifiers (product_id, id_type, scope, value) VALUES ($1, 'supplier_sku', 'supplier-b', 'X-1')`, p2)
	requireSQLState(t, tryExec(pool, `INSERT INTO product_identifiers (product_id, id_type, scope, value) VALUES ($1, 'supplier_sku', 'supplier-a', 'X-1')`, p2), "23505")
}

func TestProducts_TranslationStatus(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("tr.cat", 0)
	// машинный перевод без провайдера/исходного языка запрещён
	requireSQLState(t, tryExec(pool, `INSERT INTO category_translations (category_id, locale, name, translation_method) VALUES ($1, 'kk', 'Санат', 'machine')`, cat), "23514")
	exec(t, pool, `INSERT INTO category_translations (category_id, locale, name, translation_method, translation_provider, translated_from)
	               VALUES ($1, 'kk', 'Санат', 'machine', 'test-mt', 'ru')`, cat)
	// одобрение требует reviewer и время
	requireSQLState(t, tryExec(pool, `UPDATE category_translations SET review_status = 'approved' WHERE category_id = $1 AND locale = 'kk'`, cat), "23514")
	exec(t, pool, `UPDATE category_translations SET review_status = 'approved', reviewed_by = 'operator', reviewed_at = now() WHERE category_id = $1 AND locale = 'kk'`, cat)
	// неизвестный язык
	requireSQLState(t, tryExec(pool, `INSERT INTO category_translations (category_id, locale, name) VALUES ($1, 'de', 'Kategorie')`, cat), "23503")
}

func TestCommerce_PricesStockHistory(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	f := newFixture(t, pool)
	p := id(t, pool, `SELECT id FROM products WHERE sku = 'DEMO-LAPTOP-002'`)
	s1 := id(t, pool, `INSERT INTO sellers (code, name, data_source_id) VALUES ('t-s1', 'S1', $1) RETURNING id`, f.src)
	s2 := id(t, pool, `INSERT INTO sellers (code, name, data_source_id) VALUES ('t-s2', 'S2', $1) RETURNING id`, f.src)
	city := id(t, pool, `SELECT id FROM cities WHERE code = 'almaty'`)
	sp := id(t, pool, `INSERT INTO seller_products (seller_id, seller_sku, product_id, match_status, match_method, data_source_id)
	                   VALUES ($1, 'T-1', $2, 'matched', 'manual', $3) RETURNING id`, s1, p, f.src)
	require.True(t, scalar[bool](t, pool, `SELECT variant_id IS NOT NULL FROM seller_products WHERE id = $1`, sp), "default variant assigned")
	o := id(t, pool, `INSERT INTO offers (seller_product_id, data_source_id) VALUES ($1, $2) RETURNING id`, sp, f.src)

	// цена → история; изменение → история с old_amount; та же сумма → без записи
	ctx := context.Background()
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT set_config('kaspigoods.import_job_id', '', true)`)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO offer_prices (offer_id, city_id, amount) VALUES ($1, $2, 100000.50)`, o, city)
		return err
	}))
	exec(t, pool, `UPDATE offer_prices SET amount = 95000 WHERE offer_id = $1`, o)
	exec(t, pool, `UPDATE offer_prices SET amount = 95000 WHERE offer_id = $1`, o)
	require.EqualValues(t, 2, scalar[int64](t, pool, `SELECT count(*) FROM price_history WHERE offer_id = $1`, o))
	require.Equal(t, "100000.50", scalar[string](t, pool, `SELECT old_amount::text FROM price_history WHERE offer_id = $1 AND old_amount IS NOT NULL`, o))

	// пересечение периодов одной цены запрещено
	requireConstraint(t, tryExec(pool, `INSERT INTO offer_prices (offer_id, city_id, amount) VALUES ($1, $2, 90000)`, o, city), "offer_prices_no_overlap")
	// другой город — можно
	exec(t, pool, `INSERT INTO offer_prices (offer_id, city_id, amount) VALUES ($1, NULL, 99000)`, o)
	requireSQLState(t, tryExec(pool, `INSERT INTO offer_prices (offer_id, amount) VALUES ($1, -1)`, o), "23514")

	// остаток только на складе того же продавца; reserved ≤ quantity
	w1 := id(t, pool, `INSERT INTO warehouses (seller_id, code, city_id) VALUES ($1, 'W1', $2) RETURNING id`, s1, city)
	w2 := id(t, pool, `INSERT INTO warehouses (seller_id, code, city_id) VALUES ($1, 'W2', $2) RETURNING id`, s2, city)
	exec(t, pool, `INSERT INTO stock_items (warehouse_id, offer_id, quantity, reserved) VALUES ($1, $2, 10, 2)`, w1, o)
	requireConstraint(t, tryExec(pool, `INSERT INTO stock_items (warehouse_id, offer_id, quantity) VALUES ($1, $2, 5)`, w2, o), "STOCK_SELLER_MISMATCH")
	requireSQLState(t, tryExec(pool, `UPDATE stock_items SET reserved = 11 WHERE offer_id = $1`, o), "23514")

	// карточка и предложения разделены: у товара несколько продавцов с разными ценами
	exec(t, pool, `SELECT refresh_product_search_document($1)`, p)
	require.EqualValues(t, 2, scalar[int32](t, pool, `SELECT offers_count FROM product_search_documents WHERE product_id = $1`, p))
	require.Equal(t, "95000.00", scalar[string](t, pool, `SELECT min_price::text FROM product_search_documents WHERE product_id = $1`, p))
}
