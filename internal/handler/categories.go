package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/classifier"
)

// Catalog serves the public (read-only) classifier API.
type Catalog struct {
	Store *classifier.Store
	Pool  *pgxpool.Pool
	Log   *slog.Logger
}

func classes(c *gin.Context) ([]string, bool) {
	v := strings.TrimSpace(c.Query("class"))
	if v == "" {
		return nil, true
	}
	var out []string
	for _, x := range strings.Split(v, ",") {
		x = strings.TrimSpace(x)
		ok := false
		for _, k := range classifier.DataClasses {
			ok = ok || k == x
		}
		if !ok {
			badRequest(c, "class must be a comma list of real, unconfirmed, demo, system")
			return nil, false
		}
		out = append(out, x)
	}
	return out, true
}

func boolQuery(c *gin.Context, key string, def bool) bool {
	v := c.Query(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	return err == nil && b
}

func intQuery(c *gin.Context, key string, def int) int {
	if v, err := strconv.Atoi(c.Query(key)); err == nil {
		return v
	}
	return def
}

func badRequest(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "bad_request", "message": msg})
}

// writeErr maps domain and database errors to HTTP statuses.
func writeErr(c *gin.Context, log *slog.Logger, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, classifier.ErrNotFound), errors.Is(err, classifier.ErrSourceNotFound):
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "not_found", "message": err.Error()})
	case errors.Is(err, classifier.ErrInvalidState), errors.Is(err, classifier.ErrAlreadyMapped),
		errors.Is(err, classifier.ErrImportRunning):
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "conflict", "message": err.Error()})
	case errors.As(err, &pgErr) && (pgErr.Code == "23514" || pgErr.Code == "23505" || pgErr.Code == "23503"):
		// catalog_raise() puts the rule code into CONSTRAINT (e.g. categories_no_cycle)
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "constraint_violation",
			"code": pgErr.ConstraintName, "message": pgErr.Message})
	case errors.Is(err, context.DeadlineExceeded):
		c.AbortWithStatusJSON(http.StatusGatewayTimeout, gin.H{"error": "timeout"})
	default:
		log.Error("request failed", "path", c.FullPath(), "error", err)
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal"})
	}
}

// Sources lists data sources with their demo/authorization flags.
func (h Catalog) Sources(c *gin.Context) {
	rows, err := h.Pool.Query(c, `SELECT code, name, kind, is_demo, is_authorized, coalesce(license_notes, ''), config,
		(SELECT count(*) FROM external_categories e WHERE e.data_source_id = s.id),
		(SELECT count(*) FROM categories k WHERE k.data_source_id = s.id)
		FROM data_sources s ORDER BY id`)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	defer rows.Close()
	type src struct {
		Code       string          `json:"code"`
		Name       string          `json:"name"`
		Kind       string          `json:"kind"`
		IsDemo     bool            `json:"is_demo"`
		Authorized bool            `json:"is_authorized"`
		License    string          `json:"license_notes"`
		Config     json.RawMessage `json:"config"`
		External   int             `json:"external_categories"`
		Categories int             `json:"categories"`
	}
	out := []src{}
	for rows.Next() {
		var s src
		if err := rows.Scan(&s.Code, &s.Name, &s.Kind, &s.IsDemo, &s.Authorized, &s.License, &s.Config, &s.External, &s.Categories); err != nil {
			writeErr(c, h.Log, err)
			return
		}
		out = append(out, s)
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

// Tree returns the nested category tree.
//
//	GET /api/v1/categories/tree?lang=ru|kk|en&root=<id|code|slug>&depth=N&class=real,unconfirmed&source=<code>&active=true
func (h Catalog) Tree(c *gin.Context) {
	cl, ok := classes(c)
	if !ok {
		return
	}
	t, err := h.Store.Tree(c, classifier.TreeQuery{Locale: c.Query("lang"), Root: c.Query("root"),
		MaxDepth: intQuery(c, "depth", 0), Classes: cl, Source: c.Query("source"), ActiveOnly: boolQuery(c, "active", true)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, t)
}

// List returns a flat page: roots (default), children of ?parent=, or a name search ?q=.
func (h Catalog) List(c *gin.Context) {
	cl, ok := classes(c)
	if !ok {
		return
	}
	q := classifier.ListQuery{Locale: c.Query("lang"), Search: strings.TrimSpace(c.Query("q")), Classes: cl,
		Source: c.Query("source"), Active: boolQuery(c, "active", true),
		Limit: intQuery(c, "limit", 100), Offset: intQuery(c, "offset", 0)}
	if p := c.Query("parent"); p != "" {
		id, err := h.Store.ResolveCategory(c, p)
		if err != nil {
			writeErr(c, h.Log, err)
			return
		}
		q.ParentID = &id
	} else if q.Search == "" {
		q.Roots = true
	}
	items, total, err := h.Store.List(c, q)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	if items == nil {
		items = []*classifier.CategoryNode{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "limit": q.Limit, "offset": q.Offset})
}

func (h Catalog) resolve(c *gin.Context) (int64, bool) {
	id, err := h.Store.ResolveCategory(c, c.Param("ref"))
	if err != nil {
		writeErr(c, h.Log, err)
		return 0, false
	}
	return id, true
}

// Get returns one category with translations, breadcrumbs and mappings.
func (h Catalog) Get(c *gin.Context) {
	id, ok := h.resolve(c)
	if !ok {
		return
	}
	d, err := h.Store.Category(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// Children returns direct children of a category.
func (h Catalog) Children(c *gin.Context) {
	id, ok := h.resolve(c)
	if !ok {
		return
	}
	cl, ok := classes(c)
	if !ok {
		return
	}
	items, total, err := h.Store.List(c, classifier.ListQuery{Locale: c.Query("lang"), ParentID: &id, Classes: cl,
		Active: boolQuery(c, "active", true), Limit: intQuery(c, "limit", 500), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	if items == nil {
		items = []*classifier.CategoryNode{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// Attributes returns the effective (inherited) attributes of a category.
func (h Catalog) Attributes(c *gin.Context) {
	id, ok := h.resolve(c)
	if !ok {
		return
	}
	loc := classifier.NormLocale(c.Query("lang"))
	rows, err := h.Pool.Query(c, `
	SELECT a.code, a.data_type, coalesce(u.code, ''),
	       coalesce((SELECT t.name FROM attribute_translations t WHERE t.attribute_id = a.id
	                 ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), a.code),
	       e.defined_in_category_id, e.inherited_depth, e.is_required, e.is_filterable, e.is_variant, e.is_multiple,
	       e.validation_rules, s.code, s.is_demo
	FROM category_effective_attributes e
	JOIN attributes a ON a.id = e.attribute_id
	JOIN data_sources s ON s.id = a.data_source_id
	LEFT JOIN units u ON u.id = a.unit_id
	WHERE e.category_id = $1 ORDER BY e.display_order, a.code`, id, loc)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	defer rows.Close()
	type attr struct {
		Code        string          `json:"code"`
		DataType    string          `json:"data_type"`
		Unit        string          `json:"unit,omitempty"`
		Name        string          `json:"name"`
		DefinedIn   int64           `json:"defined_in_category_id"`
		Depth       int             `json:"inherited_depth"`
		Required    bool            `json:"is_required"`
		Filterable  bool            `json:"is_filterable"`
		Variant     bool            `json:"is_variant"`
		Multiple    bool            `json:"is_multiple"`
		Rules       json.RawMessage `json:"validation_rules"`
		Source      string          `json:"source"`
		SourceIsDem bool            `json:"source_is_demo"`
	}
	out := []attr{}
	for rows.Next() {
		var a attr
		if err := rows.Scan(&a.Code, &a.DataType, &a.Unit, &a.Name, &a.DefinedIn, &a.Depth, &a.Required, &a.Filterable,
			&a.Variant, &a.Multiple, &a.Rules, &a.Source, &a.SourceIsDem); err != nil {
			writeErr(c, h.Log, err)
			return
		}
		out = append(out, a)
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "items": out})
}

// Stats returns the classifier coverage report.
func (h Catalog) Stats(c *gin.Context) {
	st, err := h.Store.Stats(c)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, st)
}
