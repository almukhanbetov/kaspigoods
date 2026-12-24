package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/adminauth"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/handler"
)

const goodPassword = "correct horse battery 7"

// browser is a client with a cookie, a CSRF token and its own address.
type browser struct {
	t      *testing.T
	srv    *httptest.Server
	ip     string
	cookie *http.Cookie // last cookie set by the server
	csrf   string
	header map[string]string
}

type reply struct {
	code   int
	body   map[string]any
	raw    string
	header http.Header
}

func (b *browser) do(method, path string, body any) reply {
	b.t.Helper()
	var r io.Reader
	ct := ""
	switch v := body.(type) {
	case nil:
	case string:
		r, ct = strings.NewReader(v), "application/json"
	default:
		j, _ := json.Marshal(v)
		r, ct = bytes.NewReader(j), "application/json"
	}
	req, err := http.NewRequest(method, b.srv.URL+path, r)
	require.NoError(b.t, err)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if b.ip != "" {
		req.Header.Set("X-Forwarded-For", b.ip)
	}
	if b.cookie != nil && b.cookie.MaxAge >= 0 {
		req.AddCookie(&http.Cookie{Name: b.cookie.Name, Value: b.cookie.Value})
	}
	if b.csrf != "" {
		req.Header.Set("X-CSRF-Token", b.csrf)
	}
	for k, v := range b.header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(b.t, err)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := reply{code: res.StatusCode, raw: string(raw), header: res.Header}
	_ = json.Unmarshal(raw, &out.body)
	for _, c := range res.Cookies() {
		b.cookie = c
	}
	if s, ok := out.body["csrf_token"].(string); ok {
		b.csrf = s
	}
	return out
}

func (b *browser) login(login, password string) reply {
	b.t.Helper()
	return b.do("POST", "/api/v1/auth/login", map[string]string{"login": login, "password": password})
}

func newAuth(t *testing.T) (*pgxpool.Pool, *adminauth.Store, *apiClient, func(ip string) *browser) {
	pool := newDB(t)
	seedAll(t, pool)
	api := newAPI(t, pool)
	return pool, &adminauth.Store{Pool: pool}, api, func(ip string) *browser { return &browser{t: t, srv: api.srv, ip: ip} }
}

func addUser(t *testing.T, s *adminauth.Store, login string, role domain.Role, perms ...string) int64 {
	t.Helper()
	id, err := s.CreateUser(context.Background(), login, "Тест "+login, string(role), perms, goodPassword, "test")
	require.NoError(t, err)
	return id
}

func TestAuth_LoginMeLogout(t *testing.T) {
	pool, users, _, open := newAuth(t)
	addUser(t, users, "aidana", domain.RoleAdmin)
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM admin_users WHERE password_hash LIKE '%' || $1 || '%'`, goodPassword))

	b := open("203.0.113.1")
	require.Equal(t, 401, b.do("GET", "/api/v1/auth/me", nil).code)

	r := b.login("  AIDANA ", goodPassword)
	require.Equal(t, 200, r.code, r.raw)
	require.Equal(t, "aidana", r.body["login"])
	require.Equal(t, "Тест aidana", r.body["name"])
	require.Equal(t, "admin", r.body["role"])
	require.True(t, b.cookie.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, b.cookie.SameSite)
	require.Equal(t, "/", b.cookie.Path)
	require.Empty(t, b.cookie.Domain)
	require.InDelta(t, 12*3600, b.cookie.MaxAge, 5)
	require.NotContains(t, r.raw, b.cookie.Value, "the session token is only in the cookie")
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM admin_sessions WHERE encode(token_sha256, 'escape') LIKE '%' || $1 || '%'`, b.cookie.Value))

	r = b.do("GET", "/api/v1/auth/me", nil)
	require.Equal(t, 200, r.code)
	require.Equal(t, "session", r.body["auth_type"])
	require.Contains(t, r.header.Get("Cache-Control"), "no-store")
	require.Equal(t, 200, b.do("GET", "/api/v1/admin/products", nil).code, "no API token is needed")

	stolen := *b
	require.Equal(t, 200, b.do("POST", "/api/v1/auth/logout", nil).code)
	require.Negative(t, b.cookie.MaxAge, "the cookie is removed")
	require.Equal(t, 401, stolen.do("GET", "/api/v1/auth/me", nil).code, "the session is ended on the server, not only in the browser")
	require.Equal(t, 200, b.do("POST", "/api/v1/auth/logout", nil).code, "repeated logout is harmless")
	require.Equal(t, []string{"user_created", "login_success", "logout"}, scalar[[]string](t, pool, `SELECT array_agg(event ORDER BY id) FROM admin_auth_events`))
	require.Equal(t, "203.0.113.1", scalar[string](t, pool, `SELECT ip FROM admin_auth_events WHERE event = 'logout'`))
}

func TestAuth_WrongPasswordAndThrottling(t *testing.T) {
	pool, users, _, open := newAuth(t)
	addUser(t, users, "aidana", domain.RoleAdmin)
	addUser(t, users, "sleeping", domain.RoleAdmin)
	require.NoError(t, users.SetActive(context.Background(), "sleeping", false, "test"))

	b := open("203.0.113.1")
	wrong := b.login("aidana", "wrong password 123")
	require.Equal(t, 401, wrong.code)
	require.Nil(t, b.cookie)
	for _, x := range [][2]string{{"nobody-here", goodPassword}, {"sleeping", goodPassword}, {"aidana", strings.Repeat("x", 1000)}} {
		r := open("203.0.113.9").login(x[0], x[1])
		require.Equal(t, wrong.code, r.code)
		require.Equal(t, wrong.raw, r.raw, "the answer does not reveal whether %q exists", x[0])
	}
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM admin_auth_events e WHERE e::text LIKE '%nobody-here%' OR e::text LIKE '%wrong password%'`))
	require.Equal(t, 400, b.do("POST", "/api/v1/auth/login", `{"login":"aidana"}`).code)
	require.Equal(t, 400, b.do("POST", "/api/v1/auth/login", `{"login":"a","password":"`+strings.Repeat("x", 9000)+`"}`).code)

	// parallel guesses cannot pass the limit: 1 failure above + 4 more
	var mu sync.Mutex
	var wg sync.WaitGroup
	codes := map[int]int{}
	for range 12 {
		wg.Go(func() {
			r := open("203.0.113.1").login("aidana", "wrong password 123")
			mu.Lock()
			codes[r.code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	require.Equal(t, map[int]int{401: 4, 429: 8}, codes)
	r := b.login("aidana", goodPassword)
	require.Equal(t, 429, r.code, "even the right password waits")
	require.NotEmpty(t, r.header.Get("Retry-After"))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM admin_auth_events WHERE event = 'login_blocked'`), "blocked attempts do not flood the log")
	require.Equal(t, 200, open("198.51.100.5").login("aidana", goodPassword).code, "the owner is not locked out from another address")

	// one address, many logins
	for i := range 20 {
		open("203.0.113.77").login("user"+string(rune('a'+i)), "wrong password 123")
	}
	require.Equal(t, 429, open("203.0.113.77").login("aidana", goodPassword).code)

	exec(t, pool, `UPDATE admin_login_attempts SET created_at = created_at - interval '16 minutes' WHERE ip_key = '203.0.113.77'`)
	require.Equal(t, 200, open("203.0.113.77").login("aidana", goodPassword).code, "the limit expires")
	require.NoError(t, users.Unlock(context.Background(), "aidana", "test"))
	require.Equal(t, 200, b.login("aidana", goodPassword).code)
}

func TestAuth_SessionExpiryAndRevocation(t *testing.T) {
	pool, users, _, open := newAuth(t)
	uid := addUser(t, users, "aidana", domain.RoleAdmin)
	addUser(t, users, "other", domain.RoleAdmin)
	in := func() *browser {
		b := open("203.0.113.1")
		require.Equal(t, 200, b.login("aidana", goodPassword).code)
		return b
	}
	ok := func(b *browser) bool { return b.do("GET", "/api/v1/admin/products", nil).code == 200 }

	b := in()
	exec(t, pool, `UPDATE admin_sessions SET created_at = now() - interval '13 hours', expires_at = now() - interval '1 second'`)
	r := b.do("GET", "/api/v1/admin/products", nil)
	require.Equal(t, 401, r.code, "absolute lifetime")
	require.Negative(t, b.cookie.MaxAge)

	b = in()
	exec(t, pool, `UPDATE admin_sessions SET last_seen_at = now() - interval '119 minutes'`)
	require.True(t, ok(b), "activity prolongs the idle time")
	require.True(t, scalar[bool](t, pool, `SELECT max(last_seen_at) > now() - interval '1 minute' FROM admin_sessions`))
	exec(t, pool, `UPDATE admin_sessions SET last_seen_at = now() - interval '121 minutes'`)
	require.False(t, ok(b), "idle time")

	// revocation: own sessions only
	b1, b2, foreign := in(), in(), open("203.0.113.2")
	require.Equal(t, 200, foreign.login("other", goodPassword).code)
	list := b1.do("GET", "/api/v1/auth/sessions", nil).body["items"].([]any)
	require.Len(t, list, 2)
	var second string
	for _, x := range list {
		if m := x.(map[string]any); m["current"] == false {
			second = jsonID(m["id"])
		}
	}
	require.Equal(t, 404, foreign.do("DELETE", "/api/v1/auth/sessions/"+second, nil).code, "a session of another account")
	require.True(t, ok(b2))
	require.Equal(t, 200, b1.do("DELETE", "/api/v1/auth/sessions/"+second, nil).code)
	require.False(t, ok(b2))
	b3 := in()
	require.EqualValues(t, 1, b1.do("DELETE", "/api/v1/auth/sessions", nil).body["revoked"])
	require.True(t, ok(b1), "the current session stays")
	require.False(t, ok(b3))

	// operator of the CLI, disabled account
	n, err := users.RevokeSessions(context.Background(), uid, 0, 0, "cli:test", adminauth.Origin{})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.False(t, ok(b1))
	b4 := in()
	require.NoError(t, users.SetActive(context.Background(), "aidana", false, "test"))
	require.False(t, ok(b4))
	require.True(t, ok(foreign))
}

func TestAuth_FixationAndCSRF(t *testing.T) {
	pool, users, _, open := newAuth(t)
	addUser(t, users, "aidana", domain.RoleAdmin)

	// a planted cookie is never adopted; the previous session of the browser ends at login
	b := open("203.0.113.1")
	b.cookie = &http.Cookie{Name: "kg_admin", Value: strings.Repeat("A", 43)}
	require.Equal(t, 200, b.login("aidana", goodPassword).code)
	require.NotEqual(t, strings.Repeat("A", 43), b.cookie.Value)
	old := *b
	require.Equal(t, 200, b.login("aidana", goodPassword).code)
	require.NotEqual(t, old.cookie.Value, b.cookie.Value)
	require.Equal(t, 401, old.do("GET", "/api/v1/auth/me", nil).code)

	body := `{"code":"csrf.test","names":{"ru":"Тест"}}`
	before := scalar[int](t, pool, `SELECT count(*) FROM categories`)
	good := b.csrf
	for _, bad := range []string{"", "x", adminauth.CSRF("other")} {
		b.csrf = bad
		for _, c := range [][2]string{{"POST", "/api/v1/admin/categories"}, {"DELETE", "/api/v1/auth/sessions"}, {"POST", "/api/v1/auth/password"}, {"POST", "/api/v1/auth/logout"}} {
			r := b.do(c[0], c[1], body)
			require.Equal(t, 403, r.code, "%s %s", c[0], c[1])
			require.Equal(t, "csrf_failed", r.body["error"])
		}
	}
	b.csrf = good
	b.header = map[string]string{"Sec-Fetch-Site": "cross-site"}
	require.Equal(t, 403, b.do("POST", "/api/v1/admin/categories", body).code)
	require.Equal(t, before, scalar[int](t, pool, `SELECT count(*) FROM categories`))
	require.Equal(t, 403, b.login("aidana", goodPassword).code, "login started by another site")
	b.header = map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	require.Equal(t, 403, b.login("aidana", goodPassword).code)
	b.header = map[string]string{"Sec-Fetch-Site": "same-origin"}
	require.NotEqual(t, 403, b.do("POST", "/api/v1/admin/categories", body).code)
}

func TestAuth_SecureCookie(t *testing.T) {
	pool := newDB(t)
	users := &adminauth.Store{Pool: pool}
	addUser(t, users, "aidana", domain.RoleViewer)
	srv := httptest.NewServer(handler.NewRouter(pool, "test", slog.New(slog.NewTextHandler(io.Discard, nil)), handler.Options{PublicRead: true, SecureCookies: true}))
	defer srv.Close()
	b := &browser{t: t, srv: srv}
	require.Equal(t, 200, b.login("aidana", goodPassword).code)
	require.Equal(t, "__Host-kg_admin", b.cookie.Name)
	require.True(t, b.cookie.Secure && b.cookie.HttpOnly)
}

func TestAuth_Password(t *testing.T) {
	pool, users, api, open := newAuth(t)
	addUser(t, users, "aidana", domain.RoleAdmin)
	b, other := open("203.0.113.1"), open("203.0.113.2")
	require.Equal(t, 200, b.login("aidana", goodPassword).code)
	require.Equal(t, 200, other.login("aidana", goodPassword).code)
	change := func(cur, next string) reply {
		return b.do("POST", "/api/v1/auth/password", map[string]string{"current_password": cur, "new_password": next})
	}
	const next = "another long phrase 9"
	r := change("wrong password 123", next)
	require.Equal(t, 422, r.code)
	require.Equal(t, "wrong_password", r.body["error"])
	require.Equal(t, "weak_password", change(goodPassword, "short").body["error"])
	require.Equal(t, "weak_password", change(goodPassword, goodPassword).body["error"])
	was := b.cookie.Value
	require.Equal(t, 200, change(goodPassword, next).code)
	require.NotEqual(t, was, b.cookie.Value, "the session is renewed")
	require.Equal(t, 200, b.do("GET", "/api/v1/auth/me", nil).code)
	require.Equal(t, 401, other.do("GET", "/api/v1/auth/me", nil).code, "old sessions end")
	require.Equal(t, 401, open("203.0.113.3").login("aidana", goodPassword).code)
	require.Equal(t, 200, open("203.0.113.3").login("aidana", next).code)

	// reset by the CLI ends everything
	require.ErrorIs(t, users.SetPassword(context.Background(), "aidana", "short", "cli:test"), adminauth.ErrWeakPassword)
	require.NoError(t, users.SetPassword(context.Background(), "aidana", goodPassword, "cli:test"))
	require.Equal(t, 401, b.do("GET", "/api/v1/auth/me", nil).code)
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM admin_sessions WHERE revoked_at IS NULL`))

	// token clients have no password
	code, out := api.postJSON("/api/v1/auth/password", token(t, pool, "bot", domain.RoleAdmin, nil), `{"current_password":"a","new_password":"b"}`)
	require.Equal(t, 409, code, out)
}

func TestAuth_RolesAndPurchasePrices(t *testing.T) {
	pool, users, _, open := newAuth(t)
	addUser(t, users, "boss", domain.RoleAdmin)
	addUser(t, users, "oper", domain.RoleOperator)
	addUser(t, users, "look", domain.RoleViewer)
	for _, bad := range [][]string{{"importer"}, {"root"}, {""}, {"viewer", "no:such"}} {
		_, err := users.CreateUser(context.Background(), "bad", "", bad[0], bad[1:], goodPassword, "test")
		require.ErrorIs(t, err, adminauth.ErrInvalid)
	}
	_, err := users.CreateUser(context.Background(), "BOSS", "", "admin", nil, goodPassword, "test")
	require.ErrorIs(t, err, adminauth.ErrInvalid, "logins are case-insensitive")

	in := func(login string) *browser {
		b := open("203.0.113.1")
		require.Equal(t, 200, b.login(login, goodPassword).code)
		return b
	}
	boss, oper, look := in("boss"), in("oper"), in("look")

	pid := piMust(t, pool, piOptions(), piProduct(1, nil)).JobID
	require.NotZero(t, pid)
	product := jsonID(scalar[int](t, pool, `SELECT product_id FROM product_source_records LIMIT 1`))
	src := "/api/v1/admin/products/" + product + "/source-records"

	type access struct {
		method, path      string
		boss, oper, looks bool
	}
	for _, x := range []access{
		{"GET", "/api/v1/admin/products", true, true, true},
		{"GET", "/api/v1/admin/import-jobs", true, true, true},
		{"GET", src, true, true, true},
		{"POST", "/api/v1/admin/products", true, true, false},
		{"PUT", "/api/v1/admin/products/" + product, true, true, false},
		{"POST", "/api/v1/admin/imports/products", true, true, false},
		{"POST", "/api/v1/admin/categories", true, false, false},
		{"POST", "/api/v1/admin/attributes", true, false, false},
		{"POST", "/api/v1/admin/external-categories/map", true, false, false},
		{"GET", "/api/v1/admin/auth-events", true, false, false},
	} {
		for b, want := range map[*browser]bool{boss: x.boss, oper: x.oper, look: x.looks} {
			r := b.do(x.method, x.path, map[bool]any{true: nil, false: "{}"}[x.method == "GET"])
			require.Equal(t, want, r.code != 403, "%s %s: HTTP %d %s", x.method, x.path, r.code, r.raw)
			require.NotEqual(t, 401, r.code)
		}
	}

	// purchase prices: only with purchase:read, and only when it is granted explicitly
	require.Contains(t, boss.do("GET", src, nil).raw, "purchase_terms")
	require.NotContains(t, oper.do("GET", src, nil).raw, "purchase_terms")
	require.NotContains(t, look.do("GET", src, nil).raw, "purchase_terms")
	require.NoError(t, users.SetAccess(context.Background(), "oper", "operator", []string{"purchase:read"}, "test"))
	require.Contains(t, oper.do("GET", src, nil).raw, "purchase_terms", "applies to the open session")
	require.NoError(t, users.SetAccess(context.Background(), "oper", "viewer", nil, "test"))
	require.Equal(t, 403, oper.do("POST", "/api/v1/admin/products", "{}").code)

	// changes are attributed to the person
	require.Equal(t, 201, boss.do("POST", "/api/v1/admin/categories", `{"code":"auth.test","names":{"ru":"Проверка авторства"}}`).code)
	require.Equal(t, "user:boss", scalar[string](t, pool, `SELECT actor_type || ':' || actor_id FROM catalog_audit_logs WHERE entity_type = 'categories' ORDER BY id DESC LIMIT 1`))
}

// Every route under /admin and the account part of /auth refuses anonymous callers.
func TestAuth_EveryAdminRouteIsProtected(t *testing.T) {
	pool := newDB(t)
	r := handler.NewRouter(pool, "test", slog.New(slog.NewTextHandler(io.Discard, nil)), handler.Options{PublicRead: true})
	srv := httptest.NewServer(r)
	defer srv.Close()
	b := &browser{t: t, srv: srv}
	param := regexp.MustCompile(`:[a-z]+`)
	n := 0
	for _, x := range r.Routes() {
		private := strings.HasPrefix(x.Path, "/api/v1/admin") ||
			strings.HasPrefix(x.Path, "/api/v1/auth") && !strings.HasSuffix(x.Path, "/login") && !strings.HasSuffix(x.Path, "/logout")
		if !private {
			require.Contains(t, []string{"GET", "POST"}, x.Method)
			if x.Method == "POST" {
				require.True(t, strings.HasPrefix(x.Path, "/api/v1/auth/"), "public changing route %s", x.Path)
			}
			continue
		}
		n++
		path := param.ReplaceAllString(x.Path, "1")
		require.Equal(t, 401, b.do(x.Method, path, nil).code, "%s %s", x.Method, x.Path)
		b.header = map[string]string{"Authorization": "Bearer kg_00000000_wrong"}
		require.Equal(t, 401, b.do(x.Method, path, nil).code, "%s %s", x.Method, x.Path)
		b.header = nil
	}
	require.Greater(t, n, 60)
}

// API tokens of integrations work as before, without CSRF and sessions.
func TestAuth_TokensStillWork(t *testing.T) {
	pool, users, api, open := newAuth(t)
	addUser(t, users, "aidana", domain.RoleViewer)
	tok := token(t, pool, "erp", domain.RoleAdmin, nil)
	code, me := api.get("/api/v1/auth/me", tok)
	require.Equal(t, 200, code)
	require.Equal(t, "api_token", me["auth_type"])
	require.NotContains(t, me, "csrf_token")
	code, _ = api.get("/api/v1/admin/me", tok)
	require.Equal(t, 200, code)
	code, out := api.postJSON("/api/v1/admin/categories", tok, `{"code":"token.test","names":{"ru":"Через токен"}}`)
	require.Equal(t, 201, code, out)
	require.Equal(t, "api_client:erp", scalar[string](t, pool, `SELECT actor_type || ':' || actor_id FROM catalog_audit_logs WHERE entity_type = 'categories' ORDER BY id DESC LIMIT 1`))

	// an explicit token decides alone: a wrong one does not fall back to the cookie, a right one is not limited by it
	b := open("203.0.113.1")
	require.Equal(t, 200, b.login("aidana", goodPassword).code)
	b.header = map[string]string{"Authorization": "Bearer kg_00000000_wrong"}
	require.Equal(t, 401, b.do("GET", "/api/v1/auth/me", nil).code)
	b.header = map[string]string{"Authorization": "Bearer " + tok}
	require.Equal(t, "erp", b.do("GET", "/api/v1/auth/me", nil).body["login"])

	for _, role := range []string{"operator", "viewer"} {
		_, err := pool.Exec(context.Background(), `INSERT INTO api_clients (name, role, token_sha256) VALUES ('x', $1, sha256('x'))`, role)
		require.Error(t, err, "account roles are not client roles")
	}
}

func jsonID(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
