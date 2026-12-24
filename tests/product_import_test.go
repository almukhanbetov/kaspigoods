package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/productimport"
)

// All data below is fictional.

var piHeader = []string{"Группы", "UUID", "Тип", "Код", "Наименование", "Внешний код", "Артикул", "Единица измерения", "Цена: Цена продажи",
	"Валюта (Цена продажи)", "Закупочная цена", "Валюта (Закупочная цена)", "Неснижаемый остаток", "Штрихкод EAN13", "Описание", "Страна",
	"Поставщик", "Архивный", "Минимальная цена", "Валюта (Минимальная цена)", "Изображение"}

type piRow map[string]string

func piUUID(n int) string {
	return "00000000-0000-4000-8000-" + strings.Repeat("0", 12-len(strconv.Itoa(n))) + strconv.Itoa(n)
}

func piProduct(n int, over piRow) piRow {
	s := strconv.Itoa(n)
	r := piRow{"Группы": "Тест группа/Диски", "UUID": piUUID(n), "Тип": "Товар", "Код": "C" + s, "Наименование": "Тестовый диск " + s,
		"Внешний код": "ext-" + s, "Артикул": "ART-" + s, "Единица измерения": "шт", "Цена: Цена продажи": "1000,00",
		"Валюта (Цена продажи)": "тенге", "Закупочная цена": "654,32", "Валюта (Закупочная цена)": "тенге", "Неснижаемый остаток": "10",
		"Штрихкод EAN13": piEAN("20" + strings.Repeat("0", 10-len(s)) + s), "Страна": "Китай", "Поставщик": "Тестовый поставщик",
		"Архивный": "нет", "Минимальная цена": "876,54", "Валюта (Минимальная цена)": "тенге"}
	for k, v := range over {
		r[k] = v
	}
	return r
}

func piEAN(base string) string {
	for d := range 10 {
		if c := base + strconv.Itoa(d); productimport.GTINValid(c) {
			return c
		}
	}
	panic(base)
}

func piBook(t *testing.T, rows ...piRow) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	require.NoError(t, f.SetSheetRow("Sheet1", "A1", &piHeader))
	for i, r := range rows {
		cells := make([]string, len(piHeader))
		for j, h := range piHeader {
			cells[j] = r[h]
		}
		require.NoError(t, f.SetSheetRow("Sheet1", "A"+strconv.Itoa(i+2), &cells))
	}
	var b bytes.Buffer
	require.NoError(t, f.Write(&b))
	return b.Bytes()
}

func piOptions() productimport.Options {
	return productimport.Options{Source: "test_supplier", CreateSource: true, SourceName: "Тестовый источник",
		Seller: "test-seller", CreateSeller: true, SellerName: "Тестовый продавец"}
}

func piRun(t *testing.T, pool *pgxpool.Pool, o productimport.Options, rows ...piRow) (productimport.Result, error) {
	t.Helper()
	wb, err := productimport.Open(piBook(t, rows...), productimport.DefaultLimits)
	require.NoError(t, err)
	defer wb.Close()
	return (&productimport.Store{Pool: pool}).Run(context.Background(), wb, o)
}

func piMust(t *testing.T, pool *pgxpool.Pool, o productimport.Options, rows ...piRow) productimport.Result {
	t.Helper()
	res, err := piRun(t, pool, o, rows...)
	require.NoError(t, err)
	return res
}

const piSnapshot = `SELECT md5(concat_ws('|',
	(SELECT string_agg(x::text, '' ORDER BY id) FROM products x), (SELECT string_agg(x::text, '' ORDER BY id) FROM offers x),
	(SELECT string_agg(x::text, '' ORDER BY id) FROM offer_prices x), (SELECT string_agg(x::text, '' ORDER BY id) FROM sellers x),
	(SELECT string_agg(x::text, '' ORDER BY id) FROM data_sources x), (SELECT string_agg((to_jsonb(x) - '{last_seen_at,updated_at,last_import_job_id}'::text[])::text, '' ORDER BY id) FROM external_categories x),
	(SELECT string_agg(x::text, '' ORDER BY id) FROM product_identifiers x), (SELECT string_agg(x::text, '' ORDER BY id) FROM product_barcodes x),
	(SELECT string_agg(x::text, '' ORDER BY id) FROM external_identifiers x), (SELECT count(*) FROM raw_import_records),
	(SELECT count(*) FROM product_import_reviews), (SELECT string_agg(x::text, '' ORDER BY product_id, locale) FROM product_translations x)))`

func piID(t *testing.T, pool *pgxpool.Pool, n int) int64 {
	return id(t, pool, `SELECT product_id FROM product_source_records WHERE external_id = $1`, piUUID(n))
}

func TestProductImportOneProduct(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	before := scalar[string](t, pool, piSnapshot)

	o := piOptions()
	o.DryRun = true
	res := piMust(t, pool, o, piProduct(1, nil))
	require.Equal(t, 1, res.Inserted)
	require.Zero(t, res.JobID, "the source does not exist yet: a dry run creates neither the source nor a job")
	require.Equal(t, before, scalar[string](t, pool, piSnapshot), "a dry run changes nothing")

	o.DryRun = false
	res = piMust(t, pool, o, piProduct(1, piRow{"Описание": "Описание", "Изображение": "https://img.example/1.jpg"}))
	require.Equal(t, 1, res.Inserted)
	require.Equal(t, "succeeded", res.Status)
	pid := piID(t, pool, 1)
	require.Equal(t, "draft|true|true|CN|system.unclassified.products", scalar[string](t, pool, `SELECT concat_ws('|', p.status, (p.sku IS NULL)::text,
		(p.manufacturer_part_number IS NULL)::text, p.country_of_origin, c.code) FROM products p JOIN categories c ON c.id = p.primary_category_id WHERE p.id = $1`, pid),
		"draft; the article is neither SKU nor MPN")
	require.Equal(t, "file_import supplier_feed false", scalar[string](t, pool, `SELECT 'file_import ' || kind || ' ' || is_demo FROM data_sources WHERE code = 'test_supplier'`))
	require.Equal(t, piUUID(1), scalar[string](t, pool, `SELECT external_id FROM external_identifiers WHERE entity_type = 'product' AND entity_id = $1`, pid))
	require.Equal(t, []string{"external_code=ext-1", "internal_barcode=" + piEAN("200000000001"), "supplier_code=C1", "supplier_sku=ART-1"},
		scalar[[]string](t, pool, `SELECT array_agg(id_type || '=' || value ORDER BY id_type) FROM product_identifiers WHERE product_id = $1`, pid))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*)::int FROM product_barcodes WHERE product_id = $1`, pid), "prefix 2 is not a GTIN")
	require.Equal(t, "1000.00 KZT active", scalar[string](t, pool, `SELECT op.amount || ' ' || op.currency || ' ' || o.status FROM offer_prices op
		JOIN offers o ON o.id = op.offer_id JOIN seller_products sp ON sp.id = o.seller_product_id WHERE sp.product_id = $1`, pid))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*)::int FROM stock_items`), "the minimum stock level is not stock")
	require.Zero(t, scalar[int](t, pool, `SELECT count(*)::int FROM brands`), "groups and suppliers do not become brands")
	require.False(t, scalar[bool](t, pool, `SELECT bool_or(rights_confirmed) FROM product_media WHERE product_id = $1`, pid))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*)::int FROM sellers`), "the supplier does not become a seller")
	err := tryExec(pool, `UPDATE products SET status = 'published' WHERE id = $1`, pid)
	requireConstraint(t, err, "PRODUCT_NOT_PUBLISHABLE")
}

func TestProductImportRepeatAndUpdate(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	o := piOptions()
	piMust(t, pool, o, piProduct(1, nil), piProduct(2, nil))
	snap := scalar[string](t, pool, piSnapshot)
	res := piMust(t, pool, o, piProduct(1, nil), piProduct(2, nil))
	require.Equal(t, []int{0, 0, 2}, []int{res.Inserted, res.Updated, res.Unchanged})
	require.Equal(t, snap, scalar[string](t, pool, piSnapshot), "a repeated import changes nothing")
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*)::int FROM data_sources WHERE code = 'test_supplier'`))

	// price change; product 2 is missing from the file and stays as it is
	res = piMust(t, pool, o, piProduct(1, piRow{"Цена: Цена продажи": "1100,50"}))
	require.Equal(t, []int{0, 1, 0, 1, 1}, []int{res.Inserted, res.Updated, res.Unchanged, res.PricesUpdated, res.Absent})
	require.Equal(t, "1000.00>1100.50", scalar[string](t, pool, `SELECT old_amount || '>' || new_amount FROM price_history WHERE old_amount IS NOT NULL AND import_job_id = $1`, res.JobID))
	require.Equal(t, "draft", scalar[string](t, pool, `SELECT status FROM products WHERE id = $1`, piID(t, pool, 2)))

	// only the purchase price changed
	res = piMust(t, pool, o, piProduct(1, piRow{"Цена: Цена продажи": "1100,50", "Закупочная цена": "700,00"}))
	require.Equal(t, 1, res.Updated)
	require.Equal(t, "700.00", scalar[string](t, pool, `SELECT purchase_price::text FROM supplier_purchase_terms t JOIN product_source_records r ON r.id = t.source_record_id
		WHERE r.external_id = $1`, piUUID(1)))

	// two products exchange articles
	res = piMust(t, pool, o, piProduct(1, piRow{"Артикул": "ART-2"}), piProduct(2, piRow{"Артикул": "ART-1"}))
	require.Zero(t, res.IssueCodes["ARTICLE_DUPLICATE"])
	require.Equal(t, "ART-1", scalar[string](t, pool, `SELECT value FROM product_identifiers WHERE id_type = 'supplier_sku' AND product_id = $1`, piID(t, pool, 2)))

	o.OnExisting = "skip"
	res = piMust(t, pool, o, piProduct(1, piRow{"Цена: Цена продажи": "5,00"}), piProduct(3, nil))
	require.Equal(t, []int{1, 1}, []int{res.Inserted, res.Skipped})
	require.Equal(t, "1000.00", scalar[string](t, pool, `SELECT op.amount::text FROM offer_prices op JOIN offers o ON o.id = op.offer_id
		JOIN seller_products sp ON sp.id = o.seller_product_id WHERE sp.product_id = $1`, piID(t, pool, 1)))
}

func TestProductImportKeepsEditorChanges(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	o := piOptions()
	piMust(t, pool, o, piProduct(1, nil))
	pid := piID(t, pool, 1)
	name := func() string {
		return scalar[string](t, pool, `SELECT name FROM product_translations WHERE product_id = $1 AND locale = 'ru'`, pid)
	}
	exec(t, pool, `UPDATE product_translations SET name = 'Имя редактора', translation_method = 'manual' WHERE product_id = $1`, pid)
	exec(t, pool, `UPDATE products SET status = 'pending_review' WHERE id = $1`, pid)
	res := piMust(t, pool, o, piProduct(1, nil))
	require.Zero(t, res.IssueCodes["EDITOR_CONFLICT"], "the source did not change: no conflict")
	require.Equal(t, 1, res.Unchanged)

	for range 2 { // the conflict stays until it is decided
		res = piMust(t, pool, o, piProduct(1, piRow{"Наименование": "Новое имя из файла"}))
		require.Equal(t, 1, res.IssueCodes["EDITOR_CONFLICT"])
		require.Equal(t, "Имя редактора", name())
	}
	rev := id(t, pool, `SELECT id FROM product_import_reviews WHERE reason_code = 'EDITOR_CONFLICT' AND status = 'open'`)
	st := &productimport.Store{Pool: pool}
	require.NoError(t, st.Resolve(context.Background(), rev, "ignored", "", "test"))
	piMust(t, pool, o, piProduct(1, piRow{"Наименование": "Новое имя из файла"}))
	require.Equal(t, "ignored", scalar[string](t, pool, `SELECT status FROM product_import_reviews WHERE id = $1`, rev), "a decision is kept for the same value")
	piMust(t, pool, o, piProduct(1, piRow{"Наименование": "Ещё одно имя"}))
	require.Equal(t, "open", scalar[string](t, pool, `SELECT status FROM product_import_reviews WHERE id = $1`, rev), "a new value reopens it")

	o.OverwriteEdited = true
	piMust(t, pool, o, piProduct(1, piRow{"Наименование": "Ещё одно имя"}))
	require.Equal(t, "Ещё одно имя", name())
	require.Equal(t, "resolved", scalar[string](t, pool, `SELECT status FROM product_import_reviews WHERE id = $1`, rev))
}

func TestProductImportDuplicatesAndMissingValues(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	gtin := piEAN("460123456789")
	demo := id(t, pool, `SELECT min(id) FROM products`)
	exec(t, pool, `INSERT INTO product_barcodes (product_id, barcode_type, value) VALUES ($1, 'EAN13', $2)`, demo, gtin)
	local := piEAN("200000000077")
	rows := []piRow{
		piProduct(1, piRow{"Артикул": "SAME", "Штрихкод EAN13": local}),
		piProduct(2, piRow{"Артикул": "SAME", "Штрихкод EAN13": local}),
		piProduct(3, piRow{"Штрихкод EAN13": gtin}),
		piProduct(4, piRow{"Штрихкод EAN13": piEAN("460999999999")}),
		piProduct(5, piRow{"Штрихкод EAN13": local + " " + gtin}),
		piProduct(6, piRow{"Артикул": "", "Код": "", "Группы": "", "Единица измерения": "", "Страна": "Нарния"}),
		piProduct(7, piRow{"Цена: Цена продажи": "0,00"}),
		piProduct(8, piRow{"Цена: Цена продажи": "49,00", "Валюта (Цена продажи)": "доллар"}),
		piProduct(9, piRow{"Валюта (Цена продажи)": ""}),
		piProduct(10, piRow{"Архивный": "да"}),
		piProduct(11, nil), piProduct(11, piRow{"Наименование": "Другой товар с тем же UUID"}),
		piProduct(12, piRow{"UUID": ""}),
	}
	products := scalar[int](t, pool, `SELECT count(*)::int FROM products`)
	res := piMust(t, pool, piOptions(), rows...)
	require.Equal(t, "partially_succeeded", res.Status)
	require.Equal(t, []int{13, 10, 3, 1}, []int{res.Read, res.Inserted, res.Rejected, res.Archived})
	for code, n := range map[string]int{"ARTICLE_DUPLICATE": 2, "BARCODE_DUPLICATE": 2, "BARCODE_TAKEN": 1, "BARCODE_MULTIPLE": 1, "ARTICLE_MISSING": 1,
		"CODE_MISSING": 1, "CATEGORY_MISSING": 1, "UNIT_MISSING": 1, "COUNTRY_UNKNOWN": 1, "PRICE_MISSING": 1, "CURRENCY_FOREIGN": 1,
		"CURRENCY_MISSING": 1, "DUPLICATE_UUID": 2, "EMPTY_UUID": 1} {
		require.Equal(t, n, res.IssueCodes[code], code)
	}
	require.Equal(t, products+10, scalar[int](t, pool, `SELECT count(*)::int FROM products`), "products are never merged")
	require.Equal(t, demo, id(t, pool, `SELECT product_id FROM product_barcodes WHERE value = $1`, gtin))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*)::int FROM product_barcodes WHERE product_id = $1`, piID(t, pool, 4)))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*)::int FROM product_identifiers WHERE value IN ('SAME', $1)`, local), "ambiguous identifiers are not assigned")
	require.Equal(t, "SAME", scalar[string](t, pool, `SELECT supplier_article FROM product_source_records WHERE external_id = $1`, piUUID(1)))
	offer := func(n int) string {
		return scalar[string](t, pool, `SELECT o.status || coalesce(' ' || op.amount || ' ' || op.currency, '') FROM offers o JOIN seller_products sp ON sp.id = o.seller_product_id
			LEFT JOIN offer_prices op ON op.offer_id = o.id WHERE sp.product_id = $1`, piID(t, pool, n))
	}
	require.Equal(t, []string{"paused", "active 49.00 USD", "paused", "archived 1000.00 KZT"}, []string{offer(7), offer(8), offer(9), offer(10)})
	require.True(t, scalar[bool](t, pool, `SELECT min_price IS NULL FROM product_search_documents WHERE product_id = $1`, piID(t, pool, 8)), "USD is not compared with KZT")
	require.Equal(t, "archived", scalar[string](t, pool, `SELECT status FROM products WHERE id = $1`, piID(t, pool, 10)))

	o := piOptions()
	o.OnDuplicate, o.Archived = "skip", "skip"
	o.DryRun = true
	res = piMust(t, pool, o, piProduct(21, piRow{"Артикул": "X"}), piProduct(22, piRow{"Артикул": "X"}), piProduct(23, piRow{"Архивный": "да"}), piProduct(24, nil))
	require.Equal(t, []int{1, 3}, []int{res.Inserted, res.Skipped})
}

func TestProductImportRollbackAndLocks(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	o := piOptions()
	piMust(t, pool, o, piProduct(1, nil))
	exec(t, pool, `CREATE FUNCTION boom() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF NEW.seller_title = 'BOOM' THEN RAISE EXCEPTION 'boom'; END IF; RETURN NEW; END $$`)
	exec(t, pool, `CREATE TRIGGER boom BEFORE INSERT ON seller_products FOR EACH ROW EXECUTE FUNCTION boom()`)
	snap := scalar[string](t, pool, piSnapshot)
	res, err := piRun(t, pool, o, piProduct(1, piRow{"Цена: Цена продажи": "9,00"}), piProduct(2, nil), piProduct(3, piRow{"Наименование": "BOOM"}))
	require.ErrorContains(t, err, "row 4")
	require.Equal(t, "failed", res.Status)
	require.Zero(t, res.Inserted)
	require.Equal(t, snap, scalar[string](t, pool, piSnapshot), "everything is rolled back")
	require.Equal(t, "failed", scalar[string](t, pool, `SELECT status FROM import_jobs WHERE id = $1`, res.JobID))

	// an active job of the source blocks the second start; a dead one does not
	exec(t, pool, `INSERT INTO import_jobs (data_source_id, job_type, status, triggered_by, heartbeat_at)
		SELECT id, 'product_xlsx', 'running', 'x', now() FROM data_sources WHERE code = 'test_supplier'`)
	_, err = piRun(t, pool, o, piProduct(1, nil))
	require.ErrorContains(t, err, "already running")
	exec(t, pool, `UPDATE import_jobs SET heartbeat_at = now() - interval '1 hour' WHERE status = 'running'`)
	piMust(t, pool, o, piProduct(1, nil))

	// data locked by another transaction: a clear refusal instead of waiting for the statement timeout
	tx, err := pool.Begin(context.Background())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	_, err = tx.Exec(context.Background(), `INSERT INTO data_sources (code, name, kind) VALUES ('locked_src', 'x', 'supplier_feed')`)
	require.NoError(t, err)
	o.Source = "locked_src"
	res, err = piRun(t, pool, o, piProduct(9, nil))
	require.ErrorContains(t, err, "locked by another import")
	require.Zero(t, res.Inserted)
}

func TestProductImportSourcesAndSellers(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	for _, src := range []string{"demo", "reference", "google_product_taxonomy", "kaspi_fixtures", "system"} {
		o := piOptions()
		o.Source = src
		_, err := piRun(t, pool, o, piProduct(1, nil))
		require.ErrorContains(t, err, "cannot own supplier products", src)
	}
	o := piOptions()
	o.Seller, o.CreateSeller = scalar[string](t, pool, `SELECT min(code) FROM sellers`), false
	_, err := piRun(t, pool, o, piProduct(1, nil))
	require.ErrorContains(t, err, "demo")
	o.Seller = ""
	_, err = piRun(t, pool, o, piProduct(1, nil))
	require.ErrorContains(t, err, "seller")
	o.Seller = "nobody"
	_, err = piRun(t, pool, o, piProduct(1, nil))
	require.ErrorContains(t, err, "nobody")
}

func (a *apiClient) importProducts(token string, o productimport.Options, dry bool, confirm string, file []byte) (int, map[string]any) {
	a.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	p, _ := w.CreateFormFile("file", "test.xlsx")
	_, _ = p.Write(file)
	js, _ := json.Marshal(o)
	_ = w.WriteField("options", string(js))
	_ = w.WriteField("dry_run", strconv.FormatBool(dry))
	_ = w.WriteField("confirm_token", confirm)
	_ = w.Close()
	return a.do("POST", "/api/v1/admin/imports/products?lang=en", token, &b, w.FormDataContentType())
}

func (a *apiClient) raw(path, token string) (int, string) {
	req, _ := http.NewRequest("GET", a.srv.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(a.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestProductImportAPI(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	api := newAPI(t, pool)
	ctx := context.Background()
	token := func(role domain.Role, extra ...domain.Permission) string {
		_, tok, err := apiauth.CreateClient(ctx, pool, "c-"+string(role)+strconv.Itoa(len(extra)), role, extra, "test", nil)
		require.NoError(t, err)
		return tok
	}
	importer, reviewer, reader := token(domain.RoleImporter), token(domain.RoleReviewer), token(domain.RoleReader)
	demoBefore := scalar[string](t, pool, `SELECT md5(string_agg(d::text, '' ORDER BY product_id)) FROM product_search_documents d`)
	file := piBook(t, piProduct(1, nil), piProduct(2, piRow{"Группы": "Без сопоставления", "Архивный": "да"}))

	// permissions
	o := piOptions()
	for tok, want := range map[string]int{"": 401, reader: 403, reviewer: 403, importer: 403} { // importer: create_seller needs catalog:write
		code, _ := api.importProducts(tok, o, true, "", file)
		require.Equal(t, want, code)
	}
	code, out := api.importProducts(bootstrap, o, true, "", file)
	require.Equal(t, 200, code, "%v", out)
	res := out["result"].(map[string]any)
	require.EqualValues(t, 2, res["inserted"])
	confirm := res["confirm_token"].(string)

	// writing requires the dry run of the same file with the same settings
	code, out = api.importProducts(bootstrap, o, false, "", file)
	require.Equal(t, 409, code)
	require.Equal(t, "dry_run_required", out["error"])
	other := o
	other.Archived = "draft"
	code, _ = api.importProducts(bootstrap, other, false, confirm, file)
	require.Equal(t, 409, code)
	code, out = api.importProducts(bootstrap, o, false, confirm, file)
	require.Equal(t, 200, code, "%v", out)
	job := int64(out["result"].(map[string]any)["job_id"].(float64))
	pid := piID(t, pool, 1)

	// an importer may repeat the import for an existing seller
	o2 := o
	o2.CreateSeller, o2.SellerName = false, ""
	code, out = api.importProducts(importer, o2, true, "", file)
	require.Equal(t, 200, code, "%v", out)
	require.EqualValues(t, 2, out["result"].(map[string]any)["unchanged"])
	o2.OverwriteEdited = true
	code, _ = api.importProducts(importer, o2, true, "", file)
	require.Equal(t, 403, code)

	// report
	code, csv := api.raw("/api/v1/admin/import-jobs/"+strconv.FormatInt(job, 10)+"/report.csv?lang=en", reviewer)
	require.Equal(t, 200, code)
	require.Contains(t, csv, "The group is not mapped to a KASPIGOODS category")
	code, _ = api.raw("/api/v1/admin/import-jobs/"+strconv.FormatInt(job, 10)+"/report.csv", reader)
	require.Equal(t, 403, code)

	// manual classification: queue → mapping → products move to the category
	code, out = api.do("GET", "/api/v1/admin/product-reviews?source=test_supplier&reason=CATEGORY_UNMAPPED", reviewer, nil, "")
	require.Equal(t, 200, code)
	require.EqualValues(t, 2, out["total"])
	leaf := id(t, pool, `SELECT id FROM categories WHERE code = 'demo.phones.smartphones'`)
	body := `{"source":"test_supplier","external_code":"Тест группа/Диски","category_id":` + strconv.FormatInt(leaf, 10) + `}`
	code, _ = api.do("POST", "/api/v1/admin/external-categories/map", importer, strings.NewReader(body), "application/json")
	require.Equal(t, 403, code)
	code, out = api.do("POST", "/api/v1/admin/external-categories/map", reviewer, strings.NewReader(body), "application/json")
	require.Equal(t, 200, code, "%v", out)
	code, out = api.do("POST", "/api/v1/admin/sources/test_supplier/products/classify", importer, nil, "")
	require.Equal(t, 200, code)
	require.EqualValues(t, 1, out["moved"])
	require.Equal(t, leaf, id(t, pool, `SELECT primary_category_id FROM products WHERE id = $1`, pid))
	_, out = api.do("GET", "/api/v1/admin/product-reviews?source=test_supplier&reason=CATEGORY_UNMAPPED", reviewer, nil, "")
	require.EqualValues(t, 1, out["total"])

	// purchase terms: only purchase:read
	rec := "/api/v1/admin/products/" + strconv.FormatInt(pid, 10) + "/source-records"
	_, s := api.raw(rec, bootstrap)
	require.Contains(t, s, "654.32")
	_, s = api.raw(rec, token(domain.RoleReader, domain.PermPurchaseRead))
	require.Contains(t, s, "654.32")
	for _, tok := range []string{importer, reviewer, reader} {
		code, s = api.raw(rec, tok)
		require.Equal(t, 200, code)
		require.Contains(t, s, "ART-1")
		require.NotContains(t, s, "purchase")
	}

	// storefront: drafts are invisible; after publication no purchase or minimum price anywhere
	code, _ = api.raw("/api/v1/products/"+strconv.FormatInt(pid, 10), "")
	require.Equal(t, 404, code)
	exec(t, pool, `UPDATE category_attributes SET is_required = false`)
	exec(t, pool, `UPDATE products SET status = 'published' WHERE id = $1`, pid)
	exec(t, pool, `SELECT refresh_product_search_document($1)`, pid)
	for _, p := range []string{"/products/" + strconv.FormatInt(pid, 10), "/products?limit=100&q=Тестовый", "/products?source=test_supplier", "/overview", "/data-sources", "/sellers"} {
		code, s = api.raw("/api/v1"+p, "")
		require.Equal(t, 200, code, p)
		for _, secret := range []string{"654.32", "876.54", "purchase", "Тестовый поставщик", "test.xlsx"} {
			require.NotContains(t, s, secret, p)
		}
	}
	for _, p := range []string{"/admin/import-jobs", "/admin/import-jobs/" + strconv.FormatInt(job, 10), "/admin/products/" + strconv.FormatInt(pid, 10), "/admin/product-reviews?status=all"} {
		code, s = api.raw("/api/v1"+p, reviewer)
		require.Equal(t, 200, code, p)
		require.NotContains(t, s, "654.32", p)
		require.NotContains(t, s, "876.54", p)
	}
	require.False(t, scalar[bool](t, pool, `SELECT bool_or(r::text LIKE '%654%' OR r::text LIKE '%876%') FROM raw_import_records r WHERE entity_type = 'product'`))
	require.False(t, scalar[bool](t, pool, `SELECT coalesce(bool_or(changes::text LIKE '%654.32%'), false) FROM catalog_audit_logs`))

	exec(t, pool, `DELETE FROM product_search_documents WHERE product_id IN (SELECT product_id FROM product_source_records)`)
	require.Equal(t, demoBefore, scalar[string](t, pool, `SELECT md5(string_agg(d::text, '' ORDER BY product_id)) FROM product_search_documents d`), "demo data is untouched")

	// template and analysis
	code, s = api.raw("/api/v1/admin/imports/products/template.xlsx", importer)
	require.Equal(t, 200, code)
	require.True(t, strings.HasPrefix(s, "PK"))
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	p, _ := w.CreateFormFile("file", "a.xlsx")
	_, _ = p.Write(file)
	_ = w.Close()
	code, out = api.do("POST", "/api/v1/admin/imports/products/analyze", importer, &b, w.FormDataContentType())
	require.Equal(t, 200, code, "%v", out)
	require.EqualValues(t, 2, out["rows"])
	require.EqualValues(t, slices.Index(piHeader, "Закупочная цена"), out["mapping"].(map[string]any)["purchase_price"])
	b.Reset()
	w = multipart.NewWriter(&b)
	p, _ = w.CreateFormFile("file", "a.xlsx")
	_, _ = p.Write([]byte("garbage"))
	_ = w.Close()
	code, out = api.do("POST", "/api/v1/admin/imports/products/analyze", importer, &b, w.FormDataContentType())
	require.Equal(t, 422, code)
	require.Equal(t, "unreadable_file", out["error"])
}
