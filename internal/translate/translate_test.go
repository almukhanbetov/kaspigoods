package translate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGoogleV2(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Query().Get("key") != "secret-key" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error": "bad key secret-key"}`)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = io.WriteString(w, `{"data": {"translations": [{"translatedText": "Ас үй &amp; асхана"}, {"translatedText": "Ноутбуктер"}]}}`)
	}))
	defer srv.Close()

	g := &GoogleV2{APIKey: "secret-key", BaseURL: srv.URL}
	out, err := g.Translate(context.Background(), []string{"Кухня", "Ноутбуки"}, "ru", "kk")
	if err != nil {
		t.Fatal(err)
	}
	if out[0] != "Ас үй & асхана" || out[1] != "Ноутбуктер" {
		t.Fatalf("%q", out)
	}
	if got["source"] != "ru" || got["target"] != "kk" || got["format"] != "text" {
		t.Fatalf("request: %+v", got)
	}

	bad := &GoogleV2{APIKey: "wrong", BaseURL: srv.URL}
	_, err = bad.Translate(context.Background(), []string{"x"}, "ru", "kk")
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected HTTP 403, got %v", err)
	}
	g2 := &GoogleV2{APIKey: "secret-key", BaseURL: srv.URL + "/missing"}
	_, err = g2.Translate(context.Background(), []string{"x"}, "ru", "kk")
	if err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("the key must never appear in errors: %v", err)
	}
}

func TestFromEnv(t *testing.T) {
	if _, err := FromEnv("", "", ""); err == nil {
		t.Fatal("no provider → not configured")
	}
	if _, err := FromEnv("google_v2", "", ""); err == nil {
		t.Fatal("google_v2 without key → not configured")
	}
	if p, err := FromEnv("google_v2", "k", ""); err != nil || p.Name() != "google_cloud_translation_v2" {
		t.Fatal(p, err)
	}
	if _, err := FromEnv("deepl", "k", ""); err == nil {
		t.Fatal("unknown provider")
	}
}
