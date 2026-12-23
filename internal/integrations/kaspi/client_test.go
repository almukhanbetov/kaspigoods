package kaspi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

const token = "test-secret-token-123"

func TestClient_GetHeadersAndRetry(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, token, r.Header.Get("X-Auth-Token"))
		require.Equal(t, "application/json", r.Header.Get("Accept"))
		switch r.URL.Path {
		case pathCategories:
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`[{"code":"Master - Blenders","title":"Блендеры"}]`))
		case pathAttributes:
			require.Equal(t, "Master - Blenders", r.URL.Query().Get("c"))
			_, _ = w.Write([]byte(`[{"code":"a","type":"enum","multiValued":true,"mandatory":false}]`))
		case pathValues:
			require.Equal(t, "a", r.URL.Query().Get("a"))
			_, _ = w.Write([]byte(`[{"code":"x","name":"X"}]`))
		}
	}))
	defer srv.Close()

	c, err := New(Options{BaseURL: srv.URL, Token: token, RPS: 1000, MaxRetries: 2})
	require.NoError(t, err)
	cats, resp, err := c.Categories(context.Background())
	require.NoError(t, err)
	require.Equal(t, int32(2), calls.Load(), "429 is retried")
	require.Equal(t, "Блендеры", cats[0].Title)
	require.NotContains(t, resp.Endpoint, token)
	require.Equal(t, "api", resp.Mode)

	attrs, resp, err := c.Attributes(context.Background(), "Master - Blenders")
	require.NoError(t, err)
	require.True(t, attrs[0].MultiValued)
	require.Contains(t, resp.Endpoint, "c=Master+-+Blenders")
	vals, _, err := c.Values(context.Background(), "Master - Blenders", "a")
	require.NoError(t, err)
	require.Equal(t, "X", vals[0].Name)
}

func TestClient_UnauthorizedStopsWithoutRetry(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, Token: token, RPS: 1000, MaxRetries: 5})
	require.NoError(t, err)
	_, _, err = c.Categories(context.Background())
	require.ErrorIs(t, err, ErrUnauthorized)
	require.Equal(t, int32(1), calls.Load())
	require.NotContains(t, err.Error(), token)
}

func TestClient_ServerErrorsGiveUp(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c, _ := New(Options{BaseURL: srv.URL, Token: token, RPS: 1000, MaxRetries: 2})
	_, _, err := c.Categories(context.Background())
	require.Error(t, err)
	require.Equal(t, int32(3), calls.Load())
}

func TestNew_RequiresToken(t *testing.T) {
	_, err := New(Options{BaseURL: "https://kaspi.kz"})
	require.Error(t, err)
	s, err := Select("auto", "https://kaspi.kz", "", 1, 1, "x")
	require.NoError(t, err)
	require.Equal(t, "fixtures", s.Mode())
	s, err = Select("auto", "https://kaspi.kz", token, 1, 1, "x")
	require.NoError(t, err)
	require.Equal(t, "api", s.Mode())
}

func TestFixtures(t *testing.T) {
	f := Fixtures{Dir: filepath.Join("..", "..", "..", "data", "raw", "kaspi", "fixtures")}
	cats, _, err := f.Categories(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, cats)
	attrs, _, err := f.Attributes(context.Background(), "Master - Exercise notebooks")
	require.NoError(t, err)
	require.Equal(t, "enum", attrs[0].Type)
	vals, _, err := f.Values(context.Background(), "Master - Exercise notebooks", attrs[0].Code)
	require.NoError(t, err)
	require.Len(t, vals, 2)
	_, _, err = f.Attributes(context.Background(), "nope")
	require.True(t, errors.Is(err, ErrFixtureMissing))
}

// The package must never change data in Kaspi: no request method other than GET appears in its code.
func TestOnlyGetRequests(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`Method(Post|Put|Patch|Delete)|"(POST|PUT|PATCH|DELETE)"|http\.Post|\.PostForm\(`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		require.Empty(t, re.FindAllString(string(b), -1), "%s contains a non-GET request", f)
	}
}
