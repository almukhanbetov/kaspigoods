// Package kaspi is a read-only client of the Kaspi Shop classification API
// (https://guide.kaspi.kz/partner/ru/shop/api/goods/q3216, q3217, q3218).
//
// Only GET requests exist in this package: it never creates or changes anything in Kaspi.
// The token is taken from the environment (KASPI_API_TOKEN) and is never logged or stored.
// Without a token the Fixtures source reads saved responses from data/raw/kaspi/fixtures (demo data).
package kaspi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Category is an element of GET /shop/api/products/classification/categories.
type Category struct {
	Code  string `json:"code"`
	Title string `json:"title"`
}

// Attribute is an element of GET /shop/api/products/classification/attributes?c=.
type Attribute struct {
	Code        string `json:"code"`
	Type        string `json:"type"`
	MultiValued bool   `json:"multiValued"`
	Mandatory   bool   `json:"mandatory"`
}

// Value is an element of GET /shop/api/products/classification/attribute/values?c=&a=.
type Value struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Response keeps the raw payload and request metadata for raw_import_records (no token inside).
type Response struct {
	Raw      json.RawMessage
	Endpoint string // path and query, without host and token
	Status   int
	Mode     string // api | fixtures
}

// Source is the classifier API (real or fixtures).
type Source interface {
	Mode() string
	Categories(ctx context.Context) ([]Category, Response, error)
	Attributes(ctx context.Context, categoryCode string) ([]Attribute, Response, error)
	Values(ctx context.Context, categoryCode, attributeCode string) ([]Value, Response, error)
}

// Errors.
var (
	ErrUnauthorized   = errors.New("kaspi: token rejected (401/403); check KASPI_API_TOKEN — import stopped, no retries")
	ErrNotFound       = errors.New("kaspi: not found")
	ErrFixtureMissing = errors.New("kaspi: fixture file missing")
)

const (
	pathCategories = "/shop/api/products/classification/categories"
	pathAttributes = "/shop/api/products/classification/attributes"
	pathValues     = "/shop/api/products/classification/attribute/values"
)

// Options configures the HTTP client.
type Options struct {
	BaseURL    string
	Token      string
	RPS        float64
	MaxRetries int
	Timeout    time.Duration
	HTTPClient *http.Client
}

// Client calls the real API.
type Client struct {
	base    *url.URL
	token   string
	http    *http.Client
	retries int

	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

// New returns the API client. It fails without a token.
func New(o Options) (*Client, error) {
	if strings.TrimSpace(o.Token) == "" {
		return nil, errors.New("kaspi: KASPI_API_TOKEN is not set")
	}
	u, err := url.Parse(o.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("kaspi: invalid base URL %q", o.BaseURL)
	}
	if o.RPS <= 0 {
		o.RPS = 1
	}
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	hc := o.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: o.Timeout}
	}
	return &Client{base: u, token: o.Token, http: hc, retries: o.MaxRetries,
		interval: time.Duration(float64(time.Second) / o.RPS)}, nil
}

// Mode implements Source.
func (c *Client) Mode() string { return "api" }

// Categories implements Source.
func (c *Client) Categories(ctx context.Context) ([]Category, Response, error) {
	var out []Category
	r, err := c.get(ctx, pathCategories, nil, &out)
	return out, r, err
}

// Attributes implements Source.
func (c *Client) Attributes(ctx context.Context, cat string) ([]Attribute, Response, error) {
	var out []Attribute
	r, err := c.get(ctx, pathAttributes, url.Values{"c": {cat}}, &out)
	return out, r, err
}

// Values implements Source.
func (c *Client) Values(ctx context.Context, cat, attr string) ([]Value, Response, error) {
	var out []Value
	r, err := c.get(ctx, pathValues, url.Values{"c": {cat}, "a": {attr}}, &out)
	return out, r, err
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.interval)
	c.mu.Unlock()
	if d := time.Until(at); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// get performs a GET with rate limiting and retries (429, 5xx, network errors).
// This is the only request method of the package.
func (c *Client) get(ctx context.Context, path string, q url.Values, dst any) (Response, error) {
	endpoint := path
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	resp := Response{Endpoint: endpoint, Mode: "api"}
	u := c.base.ResolveReference(&url.URL{Path: path, RawQuery: q.Encode()})
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if err := c.wait(ctx); err != nil {
			return resp, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return resp, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Auth-Token", c.token)
		req.Header.Set("User-Agent", "kaspigoods-classifier/1.0")
		res, err := c.http.Do(req)
		var retryAfter time.Duration
		hasRetryAfter := false
		if err == nil {
			body, rerr := io.ReadAll(io.LimitReader(res.Body, 64<<20))
			res.Body.Close()
			resp.Status = res.StatusCode
			switch {
			case rerr != nil:
				err = rerr
			case res.StatusCode == http.StatusOK:
				if jerr := json.Unmarshal(body, dst); jerr != nil {
					return resp, fmt.Errorf("kaspi %s: invalid JSON: %w", endpoint, jerr)
				}
				resp.Raw = body
				return resp, nil
			case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
				return resp, ErrUnauthorized
			case res.StatusCode == http.StatusNotFound:
				return resp, fmt.Errorf("%w: %s", ErrNotFound, endpoint)
			case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
				retryAfter, hasRetryAfter = parseRetryAfter(res.Header.Get("Retry-After"))
				err = fmt.Errorf("kaspi %s: HTTP %d", endpoint, res.StatusCode)
			default:
				return resp, fmt.Errorf("kaspi %s: HTTP %d: %s", endpoint, res.StatusCode, snippet(body))
			}
		}
		lastErr = c.redact(err)
		if attempt == c.retries || ctx.Err() != nil {
			break
		}
		delay := retryAfter
		if !hasRetryAfter {
			delay = time.Duration(1<<attempt) * 500 * time.Millisecond
			delay += time.Duration(rand.Int64N(int64(delay / 2)))
		}
		if delay > time.Minute {
			delay = time.Minute
		}
		select {
		case <-ctx.Done():
			return resp, ctx.Err()
		case <-time.After(delay):
		}
	}
	return resp, fmt.Errorf("kaspi %s: giving up after %d attempts: %w", endpoint, c.retries+1, lastErr)
}

func (c *Client) redact(err error) error {
	if err == nil || c.token == "" || !strings.Contains(err.Error(), c.token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.token, "***"))
}

// parseRetryAfter reads Retry-After (seconds or HTTP date); ok = false when absent or invalid.
func parseRetryAfter(v string) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}

func snippet(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return strings.TrimSpace(string(b))
}

// Fixtures reads saved API responses from a directory:
//
//	categories.json
//	attributes/<url-escaped category code>.json
//	values/<url-escaped category code>__<url-escaped attribute code>.json
type Fixtures struct{ Dir string }

// Mode implements Source.
func (f Fixtures) Mode() string { return "fixtures" }

func (f Fixtures) read(rel, endpoint string, dst any) (Response, error) {
	resp := Response{Endpoint: endpoint, Mode: "fixtures"}
	b, err := os.ReadFile(filepath.Join(f.Dir, rel))
	if errors.Is(err, os.ErrNotExist) {
		return resp, fmt.Errorf("%w: %s", ErrFixtureMissing, rel)
	}
	if err != nil {
		return resp, err
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return resp, fmt.Errorf("fixture %s: %w", rel, err)
	}
	resp.Raw, resp.Status = b, http.StatusOK
	return resp, nil
}

// Categories implements Source.
func (f Fixtures) Categories(context.Context) ([]Category, Response, error) {
	var out []Category
	r, err := f.read("categories.json", pathCategories, &out)
	return out, r, err
}

// Attributes implements Source.
func (f Fixtures) Attributes(_ context.Context, cat string) ([]Attribute, Response, error) {
	var out []Attribute
	r, err := f.read(filepath.Join("attributes", url.PathEscape(cat)+".json"),
		pathAttributes+"?"+url.Values{"c": {cat}}.Encode(), &out)
	return out, r, err
}

// Values implements Source.
func (f Fixtures) Values(_ context.Context, cat, attr string) ([]Value, Response, error) {
	var out []Value
	r, err := f.read(filepath.Join("values", url.PathEscape(cat)+"__"+url.PathEscape(attr)+".json"),
		pathValues+"?"+url.Values{"a": {attr}, "c": {cat}}.Encode(), &out)
	return out, r, err
}

// Select returns the API client when mode is "api" (or "auto" with a token), else fixtures.
func Select(mode, baseURL, token string, rps float64, retries int, fixturesDir string) (Source, error) {
	switch {
	case mode == "api" || (mode == "auto" && token != ""):
		return New(Options{BaseURL: baseURL, Token: token, RPS: rps, MaxRetries: retries})
	case mode == "fixtures" || mode == "auto":
		return Fixtures{Dir: fixturesDir}, nil
	}
	return nil, fmt.Errorf("kaspi: unknown mode %q", mode)
}
