package handler

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/catalog"
	"kaspigoods/internal/classifier"
)

// Manage serves the catalog management API used by the operator UI (overview, reference lists, product cards,
// category/attribute/product editing, import history). Reads are under /api/v1, writes under /api/v1/admin.
type Manage struct {
	Store      *catalog.Store
	Classifier *classifier.Store
	Log        *slog.Logger
}

func (h Manage) listQuery(c *gin.Context) catalog.ListQuery {
	return catalog.ListQuery{Q: c.Query("q"), Locale: c.Query("lang"), Limit: intQuery(c, "limit", 50), Offset: intQuery(c, "offset", 0)}
}

// Overview: GET /api/v1/overview — dashboard counters, confirmation status, recent imports.
func (h Manage) Overview(c *gin.Context) {
	o, err := h.Store.Overview(c)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

// Brands: GET /api/v1/brands?q=&lang=&limit=&offset=
func (h Manage) Brands(c *gin.Context) {
	items, total, err := h.Store.Brands(c, h.listQuery(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// Manufacturers: GET /api/v1/manufacturers?q=
func (h Manage) Manufacturers(c *gin.Context) {
	items, total, err := h.Store.Manufacturers(c, h.listQuery(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// Sellers: GET /api/v1/sellers?q=
func (h Manage) Sellers(c *gin.Context) {
	items, total, err := h.Store.Sellers(c, h.listQuery(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// Countries: GET /api/v1/countries?lang=
func (h Manage) Countries(c *gin.Context) {
	items, err := h.Store.Countries(c, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// DataSources: GET /api/v1/data-sources — sources with usage terms, record counts and the last import.
func (h Manage) DataSources(c *gin.Context) {
	items, err := h.Store.Sources(c)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// AttributeCategories: GET /api/v1/attributes/:ref/categories — where the attribute is bound.
func (h Manage) AttributeCategories(c *gin.Context) {
	id, err := h.Classifier.ResolveAttribute(c, c.Param("ref"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	items, err := h.Store.AttributeBindings(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"attribute_id": id, "items": items})
}

// CategoryStats: GET /api/v1/categories/:ref/stats — product counts of the category and its subtree.
func (h Manage) CategoryStats(c *gin.Context) {
	id, err := h.Classifier.ResolveCategory(c, c.Param("ref"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	direct, subtree, err := h.Store.CategoryProductCount(c, id)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "products": direct, "products_in_subtree": subtree})
}

// ---------- admin: products ----------

// Products: GET /admin/products?q=&category=&brand_id=&status=&source=&demo=&sort=&limit=&offset=&lang=
func (h Manage) Products(c *gin.Context) {
	q := catalog.ProductQuery{Q: c.Query("q"), Locale: c.Query("lang"), Status: c.Query("status"), Source: c.Query("source"),
		Sort: c.Query("sort"), Limit: intQuery(c, "limit", 25), Offset: intQuery(c, "offset", 0)}
	if ref := c.Query("category"); ref != "" {
		id, err := h.Classifier.ResolveCategory(c, ref)
		if err != nil {
			writeErr(c, h.Log, err)
			return
		}
		q.CategoryID = id
	}
	if v, err := strconv.ParseInt(c.Query("brand_id"), 10, 64); err == nil {
		q.BrandID = v
	}
	if v, err := strconv.ParseBool(c.Query("demo")); err == nil {
		q.Demo = &v
	}
	items, total, err := h.Store.Products(c, q)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "limit": q.Limit, "offset": q.Offset})
}

func (h Manage) productID(c *gin.Context) (int64, bool) {
	id, err := h.Store.ResolveProduct(c, c.Param("id"))
	if err != nil {
		writeErr(c, h.Log, err)
		return 0, false
	}
	return id, true
}

// Product: GET /admin/products/:id (id, sku or slug) — the full card.
func (h Manage) Product(c *gin.Context) {
	id, ok := h.productID(c)
	if !ok {
		return
	}
	p, err := h.Store.Product(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

// CreateProduct: POST /admin/products (catalog.ProductInput) — created as draft with a default variant.
func (h Manage) CreateProduct(c *gin.Context) {
	var in catalog.ProductInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	res, err := h.Store.CreateProduct(c, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// UpdateProduct: PUT /admin/products/:id (catalog.ProductInput with "version" for the optimistic lock).
func (h Manage) UpdateProduct(c *gin.Context) {
	id, ok := h.productID(c)
	if !ok {
		return
	}
	var in catalog.ProductInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	res, err := h.Store.UpdateProduct(c, id, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SaveProductValues: PUT /admin/products/:id/attributes {"version": 3, "values": [catalog.ValueInput...]}
// Replaces all attribute values of the product.
func (h Manage) SaveProductValues(c *gin.Context) {
	id, ok := h.productID(c)
	if !ok {
		return
	}
	var body struct {
		Version *int                 `json:"version"`
		Values  []catalog.ValueInput `json:"values"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	res, err := h.Store.SaveValues(c, id, body.Values, body.Version, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// ---------- admin: categories, attributes ----------

// CreateCategory: POST /admin/categories (catalog.CategoryInput) — placement_status proposed.
func (h Manage) CreateCategory(c *gin.Context) {
	var in catalog.CategoryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	id, err := h.Store.CreateCategory(c, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	d, err := h.Classifier.Category(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusCreated, d)
}

// UpdateCategory: PATCH /admin/categories/:id (names, descriptions, slug, sort_order, is_active).
func (h Manage) UpdateCategory(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in catalog.CategoryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	if err := h.Store.UpdateCategory(c, id, in, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	d, err := h.Classifier.Category(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// BindAttribute: POST /admin/categories/:id/attributes (catalog.BindingInput)
func (h Manage) BindAttribute(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in catalog.BindingInput
	if err := c.ShouldBindJSON(&in); err != nil || in.AttributeID <= 0 {
		badRequest(c, "body must contain attribute_id")
		return
	}
	bid, err := h.Store.BindAttribute(c, id, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"binding_id": bid, "category_id": id, "attribute_id": in.AttributeID})
}

// UnbindAttribute: DELETE /admin/categories/:id/attributes/:attr
func (h Manage) UnbindAttribute(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	attr, err := strconv.ParseInt(c.Param("attr"), 10, 64)
	if err != nil || attr <= 0 {
		badRequest(c, "attr must be a positive integer")
		return
	}
	if err := h.Store.UnbindAttribute(c, id, attr, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "attribute_id": attr, "removed": true})
}

// CreateAttribute: POST /admin/attributes (catalog.AttributeInput)
func (h Manage) CreateAttribute(c *gin.Context) {
	var in catalog.AttributeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	id, err := h.Store.CreateAttribute(c, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	d, err := h.Classifier.Attribute(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusCreated, d)
}

// UpdateAttribute: PATCH /admin/attributes/:id (names, descriptions, unit, options_policy)
func (h Manage) UpdateAttribute(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in catalog.AttributeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	if err := h.Store.UpdateAttribute(c, id, in, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	d, err := h.Classifier.Attribute(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// CreateOption: POST /admin/attributes/:id/options (catalog.OptionInput)
func (h Manage) CreateOption(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in catalog.OptionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	oid, err := h.Store.CreateOption(c, id, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": oid, "attribute_id": id})
}

// UpdateOption: PATCH /admin/attribute-options/:id (names, sort_order, is_active)
func (h Manage) UpdateOption(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var in catalog.OptionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	if err := h.Store.UpdateOption(c, id, in, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "updated": true})
}

// CreateGroup: POST /admin/attribute-groups (catalog.GroupInput)
func (h Manage) CreateGroup(c *gin.Context) {
	var in catalog.GroupInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON: "+err.Error())
		return
	}
	id, err := h.Store.CreateGroup(c, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id})
}

// ImportJobs: GET /admin/import-jobs?source=&status=&job_type=&limit=&offset=
func (h Manage) ImportJobs(c *gin.Context) {
	items, total, err := h.Store.ImportJobs(c, catalog.JobQuery{Source: c.Query("source"), Status: c.Query("status"),
		JobType: c.Query("job_type"), Limit: intQuery(c, "limit", 50), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	if items == nil {
		items = []catalog.ImportJob{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}
