package tests

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAPI_Storefront covers the public catalog endpoints of STAGE 04D.
func TestAPI_Storefront(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	api := newAPI(t, pool)

	// roots with product counts; nonempty hides categories without published products
	code, all := api.get("/api/v1/storefront/categories", "")
	require.Equal(t, http.StatusOK, code)
	code, ne := api.get("/api/v1/storefront/categories?nonempty=true", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, ne["items"])
	require.LessOrEqual(t, len(ne["items"].([]any)), len(all["items"].([]any)))
	for _, it := range ne["items"].([]any) {
		require.Positive(t, it.(map[string]any)["product_count"])
	}
	code, kids := api.get("/api/v1/storefront/categories?parent=demo.phones", "")
	require.Equal(t, http.StatusOK, code)
	phones := kids["items"].([]any)[0].(map[string]any)
	require.Equal(t, "demo.phones.smartphones", phones["code"])
	published := int(id(t, pool, `SELECT count(*) FROM products p JOIN categories c ON c.id = p.primary_category_id
		WHERE c.code = 'demo.phones.smartphones' AND p.status = 'published'`))
	require.EqualValues(t, published, phones["product_count"])

	// brand filter and facet, price range, key specs
	code, res := api.get("/api/v1/products?category=demo.phones.smartphones&brand=demomobile", "")
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, published, res["total"])
	require.NotEmpty(t, res["brands"])
	pr := res["price_range"].(map[string]any)
	require.LessOrEqual(t, pr["min"].(float64), pr["max"].(float64))
	item := res["items"].([]any)[0].(map[string]any)
	require.NotEmpty(t, item["key_specs"])
	require.Equal(t, "demomobile", item["brand_slug"])
	code, _ = api.get("/api/v1/products?brand=no-such-brand", "")
	require.Equal(t, http.StatusNotFound, code)
	code, none := api.get("/api/v1/products?category=demo.phones.smartphones&brand=demotools", "")
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 0, none["total"])

	// public product card: published only, grouped specs, offers, variants
	code, p := api.get("/api/v1/products/demo-phone-001?city=almaty", "")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, true, p["is_demo"])
	require.Equal(t, "almaty", p["city"].(map[string]any)["code"])
	require.NotEmpty(t, p["spec_groups"])
	require.NotEmpty(t, p["offers"])
	require.Len(t, p["variants"], 3)
	require.Len(t, p["path"], 2)
	var ram string
	for _, g := range p["spec_groups"].([]any) {
		for _, it := range g.(map[string]any)["items"].([]any) {
			if m := it.(map[string]any); m["code"] == "demo.ram_size" {
				ram = m["value"].(string)
			}
		}
	}
	require.Equal(t, "8 ГБ", ram)
	code, en := api.get("/api/v1/products/demo-phone-001?lang=en", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEqual(t, p["name"], en["name"])

	draft := str(t, pool, `SELECT slug FROM products WHERE status = 'draft' ORDER BY id LIMIT 1`)
	code, _ = api.get("/api/v1/products/"+draft, "")
	require.Equal(t, http.StatusNotFound, code, "drafts are not public")

	code, b := api.get("/api/v1/brands/demomobile", "")
	require.Equal(t, http.StatusOK, code)
	require.Positive(t, b["products"])
	code, cities := api.get("/api/v1/cities?lang=kk", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, cities["items"])
}
