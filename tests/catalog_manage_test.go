package tests

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func (a *apiClient) putJSON(path, token, body string) (int, map[string]any) {
	return a.do("PUT", path, token, strings.NewReader(body), "application/json")
}

// TestAPI_CatalogManagement covers the STAGE 04C management endpoints used by the UI:
// overview, product create, values save, and the atomic category change + values update.
func TestAPI_CatalogManagement(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	api := newAPI(t, pool)

	code, ov := api.get("/api/v1/overview", "")
	require.Equal(t, http.StatusOK, code)
	require.Positive(t, ov["categories"])
	require.Positive(t, ov["attributes"])
	require.NotEmpty(t, ov["confirmation"])

	phones := id(t, pool, `SELECT id FROM categories WHERE code = 'demo.phones.smartphones'`)
	laptops := id(t, pool, `SELECT id FROM categories WHERE code = 'demo.computers.laptops'`)
	diag := attrID(t, pool, "demo.screen_diagonal")
	ssd := attrID(t, pool, "demo.ssd_size")

	// writes require a token
	code, _ = api.postJSON("/api/v1/admin/products", "", `{}`)
	require.Equal(t, http.StatusUnauthorized, code)

	code, created := api.postJSON("/api/v1/admin/products", bootstrap, fmt.Sprintf(
		`{"sku": "DEMO-TEST-MANAGE-1", "source": "demo", "primary_category_id": %d, "names": {"ru": "Тестовый смартфон (demo)"}}`, phones))
	require.Equal(t, http.StatusCreated, code, created)
	pid := int64(created["id"].(float64))
	require.Equal(t, "draft", str(t, pool, `SELECT status::text FROM products WHERE id = $1`, pid))

	// values outside the product's categories are refused
	code, _ = api.putJSON(fmt.Sprintf("/api/v1/admin/products/%d/attributes", pid), bootstrap,
		fmt.Sprintf(`{"values": [{"attribute_id": %d, "number": "512"}]}`, ssd))
	require.Equal(t, http.StatusConflict, code)

	code, saved := api.putJSON(fmt.Sprintf("/api/v1/admin/products/%d/attributes", pid), bootstrap,
		fmt.Sprintf(`{"values": [{"attribute_id": %d, "number": "6.5"}]}`, diag))
	require.Equal(t, http.StatusOK, code, saved)

	code, card := api.get(fmt.Sprintf("/api/v1/admin/products/%d", pid), bootstrap)
	require.Equal(t, http.StatusOK, code)
	version := int(card["version"].(float64))

	// category change with values breaking the laptop rule (diagonal ≥ 10) → whole update rolled back
	body := func(v int, d string) string {
		return fmt.Sprintf(`{"version": %d, "primary_category_id": %d, "status": "draft", "names": {"ru": "Тестовый ноутбук (demo)"},
			"values": [{"attribute_id": %d, "number": "%s"}, {"attribute_id": %d, "number": "512"}]}`, v, laptops, diag, d, ssd)
	}
	code, bad := api.putJSON(fmt.Sprintf("/api/v1/admin/products/%d", pid), bootstrap, body(version, "6.5"))
	require.Equal(t, http.StatusUnprocessableEntity, code, bad)
	require.Equal(t, "VALUE_RULE_VIOLATION", bad["code"])
	require.Equal(t, phones, id(t, pool, `SELECT primary_category_id FROM products WHERE id = $1`, pid), "category change rolled back")
	require.Equal(t, "6.5", str(t, pool, `SELECT value_numeric::text FROM product_attribute_values WHERE product_id = $1 AND attribute_id = $2`, pid, diag))

	code, ok := api.putJSON(fmt.Sprintf("/api/v1/admin/products/%d", pid), bootstrap, body(version, "14"))
	require.Equal(t, http.StatusOK, code, ok)
	require.Equal(t, laptops, id(t, pool, `SELECT primary_category_id FROM products WHERE id = $1`, pid))
	require.EqualValues(t, 2, ok["product_values"])

	// stale version → conflict
	code, _ = api.putJSON(fmt.Sprintf("/api/v1/admin/products/%d", pid), bootstrap, body(version, "14"))
	require.Equal(t, http.StatusConflict, code)

	require.Equal(t, "DEMO-TEST-MANAGE-1", str(t, pool, `SELECT coalesce(sku, '') FROM products WHERE id = $1`, pid), "omitted sku is kept")
	code, list := api.get("/api/v1/admin/products?q=DEMO-TEST-MANAGE", bootstrap)
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 1, list["total"])
	// an explicit empty sku clears it
	code, cleared := api.putJSON(fmt.Sprintf("/api/v1/admin/products/%d", pid), bootstrap, fmt.Sprintf(
		`{"sku": "", "primary_category_id": %d, "status": "draft", "names": {"ru": "Тестовый ноутбук (demo)"}}`, laptops))
	require.Equal(t, http.StatusOK, code, cleared)
	require.Equal(t, "", str(t, pool, `SELECT coalesce(sku, '') FROM products WHERE id = $1`, pid))

	code, _ = api.get("/api/v1/admin/import-jobs", bootstrap)
	require.Equal(t, http.StatusOK, code)
	code, stats := api.get("/api/v1/categories/demo.computers.laptops/stats", "")
	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, stats)
}

func str(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) string {
	t.Helper()
	var s string
	require.NoError(t, pool.QueryRow(context.Background(), sql, args...).Scan(&s))
	return s
}
