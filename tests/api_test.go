package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/classifier"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/handler"
)

const bootstrap = "bootstrap-token-for-tests-0123456789abcdef"

type apiClient struct {
	t   *testing.T
	srv *httptest.Server
}

func newAPI(t *testing.T, pool *pgxpool.Pool) *apiClient {
	gin.SetMode(gin.TestMode)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := handler.NewRouter(pool, "test", log, handler.Options{BootstrapToken: bootstrap, PublicRead: true})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &apiClient{t: t, srv: srv}
}

func (a *apiClient) do(method, path, token string, body io.Reader, contentType string) (int, map[string]any) {
	a.t.Helper()
	req, err := http.NewRequest(method, a.srv.URL+path, body)
	require.NoError(a.t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(a.t, err)
	defer res.Body.Close()
	var out map[string]any
	b, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(b, &out)
	return res.StatusCode, out
}

func (a *apiClient) get(path, token string) (int, map[string]any) {
	return a.do("GET", path, token, nil, "")
}

func (a *apiClient) postJSON(path, token, body string) (int, map[string]any) {
	return a.do("POST", path, token, strings.NewReader(body), "application/json")
}

func token(t *testing.T, pool *pgxpool.Pool, name string, role domain.Role, exp *time.Time) string {
	t.Helper()
	_, tok, err := apiauth.CreateClient(context.Background(), pool, name, role, nil, "test", exp)
	require.NoError(t, err)
	return tok
}

func TestAPI_CategoryTreeAndLookup(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)
	importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Adopt: true})
	api := newAPI(t, pool)

	code, tree := api.get("/api/v1/categories/tree?class=unconfirmed&lang=en", "")
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 7, tree["total"])
	roots := tree["roots"].([]any)
	require.Len(t, roots, 2)
	home := roots[0].(map[string]any)
	require.Equal(t, "Home & Garden", home["name"])
	require.Equal(t, "en", home["name_locale"])
	require.Equal(t, "unconfirmed", home["data_class"])
	kitchen := home["children"].([]any)[0].(map[string]any)
	require.Len(t, kitchen["children"].([]any), 2)

	// kk is not in the source: the name falls back to ru and says so
	_, tree = api.get("/api/v1/categories/tree?class=unconfirmed&lang=kk&depth=1", "")
	require.EqualValues(t, 2, tree["total"])
	r0 := tree["roots"].([]any)[0].(map[string]any)
	require.Equal(t, "ru", r0["name_locale"])
	require.Equal(t, "Дом и сад", r0["name"])

	// whole tree contains demo + system + unconfirmed classes; class filter isolates demo
	_, all := api.get("/api/v1/categories/tree?active=false", "")
	require.EqualValues(t, 45+2+7, all["total"])
	_, demo := api.get("/api/v1/categories/tree?class=demo", "")
	require.EqualValues(t, 45, demo["total"])
	code, _ = api.get("/api/v1/categories/tree?class=bogus", "")
	require.Equal(t, http.StatusBadRequest, code)

	k1 := catByExt(t, pool, "supplier_a", "K1")
	slug := scalar[string](t, pool, `SELECT slug FROM categories WHERE id = $1`, k1)
	code, d := api.get("/api/v1/categories/"+slug+"?lang=ru", "")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "Посуда", d["name"])
	require.Len(t, d["path"].([]any), 3)
	require.Equal(t, []any{"kk"}, d["missing_locales"])
	require.Len(t, d["external_mappings"].([]any), 1)

	code, sub := api.get("/api/v1/categories/tree?root=supplier_a:H", "")
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 5, sub["total"])
	require.Len(t, sub["roots"].([]any), 1)

	_, list := api.get("/api/v1/categories?q=кухня&class=unconfirmed", "")
	require.Equal(t, "Кухня", list["items"].([]any)[0].(map[string]any)["name"])
	_, ch := api.get("/api/v1/categories/supplier_a:K/children", "")
	require.EqualValues(t, 2, ch["total"])
	_, roots2 := api.get("/api/v1/categories?class=demo", "")
	require.EqualValues(t, 22, roots2["total"], "22 demo top-level sections")

	code, attrs := api.get("/api/v1/categories/demo.phones.smartphones/attributes", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, attrs["items"])

	code, _ = api.get("/api/v1/categories/does-not-exist", "")
	require.Equal(t, http.StatusNotFound, code)
	code, stats := api.get("/api/v1/classifier/stats", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, stats["translation_coverage"])
	code, srcs := api.get("/api/v1/sources", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, srcs["items"])
}

func TestAPI_AdminAuthAndReview(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)
	newSource(t, st, "supplier_b", false)
	importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Adopt: true})
	importJSON(t, st, "supplier_b", `[{"code": "x-home", "names": {"ru": "Дом и сад"}}]`, classifier.ImportOptions{Match: true})
	api := newAPI(t, pool)

	reader := token(t, pool, "reader", domain.RoleReader, nil)
	reviewer := token(t, pool, "reviewer", domain.RoleReviewer, nil)
	importer := token(t, pool, "importer", domain.RoleImporter, nil)
	past := time.Now().Add(-time.Hour)
	expired := token(t, pool, "expired", domain.RoleAdmin, &past)

	code, _ := api.get("/api/v1/admin/mappings", "")
	require.Equal(t, http.StatusUnauthorized, code)
	code, _ = api.get("/api/v1/admin/mappings", "kg_00000000_wrong")
	require.Equal(t, http.StatusUnauthorized, code)
	code, _ = api.get("/api/v1/admin/mappings", expired)
	require.Equal(t, http.StatusUnauthorized, code)
	code, body := api.get("/api/v1/admin/mappings", reader)
	require.Equal(t, http.StatusForbidden, code)
	require.Equal(t, "mapping:read", body["missing_permission"])

	code, body = api.get("/api/v1/admin/mappings?status=proposed&source=supplier_b", reviewer)
	require.Equal(t, http.StatusOK, code)
	items := body["items"].([]any)
	require.Len(t, items, 2, "exact title and a weaker fuzzy candidate")
	m := items[0].(map[string]any) // ordered by confidence
	require.Equal(t, "exact_title", m["match_method"])
	mid := strconv.Itoa(int(m["id"].(float64)))

	code, _ = api.postJSON("/api/v1/admin/mappings/"+mid+"/confirm", importer, `{}`)
	require.Equal(t, http.StatusForbidden, code, "importer cannot confirm mappings")
	code, body = api.postJSON("/api/v1/admin/mappings/"+mid+"/confirm", reviewer, `{"mapping_type":"exact"}`)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "confirmed", body["status"])
	code, _ = api.postJSON("/api/v1/admin/mappings/"+mid+"/confirm", reviewer, `{}`)
	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM catalog_audit_logs WHERE action = 'mapping_confirm' AND actor_type = 'api_client' AND actor_id = 'reviewer'`))

	// moving a category under its own descendant is refused by the database
	h := catByExt(t, pool, "supplier_a", "H")
	k1 := catByExt(t, pool, "supplier_a", "K1")
	code, body = api.postJSON("/api/v1/admin/categories/"+strconv.FormatInt(h, 10)+"/move", bootstrap, `{"parent_id": `+strconv.FormatInt(k1, 10)+`}`)
	require.Equal(t, http.StatusUnprocessableEntity, code)
	require.Equal(t, "categories_no_cycle", body["code"])
	code, body = api.postJSON("/api/v1/admin/categories/"+strconv.FormatInt(h, 10)+"/confirm-placement", bootstrap, `{"subtree": true}`)
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 5, body["confirmed"])
	// a confirmed category of a source with unverified terms of use is license_pending, not real (STAGE 04)
	require.Equal(t, "license_pending", scalar[string](t, pool, `SELECT data_class FROM category_data_classes WHERE category_id = $1`, k1))
	_, err := pool.Exec(context.Background(), `UPDATE data_sources SET license_status = 'verified', usage_scope = 'production' WHERE code = 'supplier_a'`)
	require.NoError(t, err)
	require.Equal(t, "real", scalar[string](t, pool, `SELECT data_class FROM category_data_classes WHERE category_id = $1`, k1))

	// upload: CSV import by the importer role, then the job report
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("source", "supplier_c")
	_ = w.WriteField("create_source", "true")
	_ = w.WriteField("adopt", "true")
	_ = w.WriteField("full", "true")
	fw, _ := w.CreateFormFile("file", "tree.csv")
	_, _ = fw.Write([]byte("code,parent_code,name_ru,name_en\nc1,,Авто,Auto\nc2,c1,Шины,Tyres\nc3,c9,Сирота,Orphan\n"))
	_ = w.Close()
	code, body = api.do("POST", "/api/v1/admin/imports/categories", importer, &buf, w.FormDataContentType())
	require.Equal(t, http.StatusOK, code, body)
	res := body["result"].(map[string]any)
	require.Equal(t, "partially_succeeded", res["status"])
	require.EqualValues(t, 2, res["accepted"])
	require.EqualValues(t, 2, res["adopt"].(map[string]any)["created"])
	job := strconv.Itoa(int(res["job_id"].(float64)))
	code, body = api.get("/api/v1/admin/import-jobs/"+job, importer)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "PARENT_NOT_FOUND", body["issues"].([]any)[0].(map[string]any)["code"])

	code, body = api.get("/api/v1/admin/external-categories?source=supplier_b&state=confirmed", reviewer)
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 1, body["total"])
	code, body = api.get("/api/v1/admin/me", reader)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "reader", body["role"])
}
