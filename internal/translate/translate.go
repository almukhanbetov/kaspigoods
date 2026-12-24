// Package translate provides machine translation providers. Machine translations are always stored as
// translation_method = machine, review_status = unreviewed: an operator approves, edits or rejects them.
package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider translates batches of texts.
type Provider interface {
	// Name is stored in translation_provider.
	Name() string
	// Translate returns one translation per input text, in order.
	Translate(ctx context.Context, texts []string, from, to string) ([]string, error)
	// MaxBatch is the largest number of texts per call.
	MaxBatch() int
}

// ErrNotConfigured is returned when no provider is configured (no API key).
var ErrNotConfigured = errors.New("machine translation provider is not configured: set TRANSLATE_PROVIDER and its API key")

// GoogleV2 is the Google Cloud Translation API v2 (Basic) provider. The API key is read from the
// environment by the caller and is never logged or returned in errors.
type GoogleV2 struct {
	APIKey  string
	BaseURL string // default https://translation.googleapis.com/language/translate/v2
	HTTP    *http.Client
}

// Name implements Provider.
func (g *GoogleV2) Name() string { return "google_cloud_translation_v2" }

// MaxBatch implements Provider (the API accepts up to 128 segments per request).
func (g *GoogleV2) MaxBatch() int { return 100 }

// Translate implements Provider.
func (g *GoogleV2) Translate(ctx context.Context, texts []string, from, to string) ([]string, error) {
	if g.APIKey == "" {
		return nil, ErrNotConfigured
	}
	if len(texts) == 0 {
		return nil, nil
	}
	base := g.BaseURL
	if base == "" {
		base = "https://translation.googleapis.com/language/translate/v2"
	}
	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	body, _ := json.Marshal(map[string]any{"q": texts, "source": from, "target": to, "format": "text"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"?key="+url.QueryEscape(g.APIKey), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("translate: cannot build request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("translate: request failed: %s", redact(err.Error(), g.APIKey))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("translate: HTTP %d: %s", resp.StatusCode, redact(snippet(raw), g.APIKey))
	}
	var out struct {
		Data struct {
			Translations []struct {
				TranslatedText string `json:"translatedText"`
			} `json:"translations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("translate: bad response: %w", err)
	}
	if len(out.Data.Translations) != len(texts) {
		return nil, fmt.Errorf("translate: %d translations for %d texts", len(out.Data.Translations), len(texts))
	}
	res := make([]string, len(texts))
	for i, t := range out.Data.Translations {
		res[i] = strings.TrimSpace(html.UnescapeString(t.TranslatedText))
	}
	return res, nil
}

// FromEnv builds the configured provider: name "google_v2" with key; "" or "none" means not configured.
func FromEnv(name, key, baseURL string) (Provider, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "none":
		return nil, ErrNotConfigured
	case "google_v2", "google":
		if key == "" {
			return nil, fmt.Errorf("%w (GOOGLE_TRANSLATE_API_KEY is empty)", ErrNotConfigured)
		}
		return &GoogleV2{APIKey: key, BaseURL: baseURL}, nil
	}
	return nil, fmt.Errorf("unknown translation provider %q (supported: google_v2)", name)
}

func redact(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, secret, "***"), url.QueryEscape(secret), "***")
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
