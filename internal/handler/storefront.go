package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/classifier"
)

// Storefront (public catalog) endpoints. Read only; only published products.

// StoreCategories: GET /api/v1/storefront/categories?parent=<ref>&lang=&nonempty=true&demo=true&depth=1|2&child_limit=
// Children of parent (roots without parent) with the number of published products in each subtree.
func (h Manage) StoreCategories(c *gin.Context) {
	q := classifier.StoreCategoryQuery{Locale: c.Query("lang"), NonEmpty: boolQuery(c, "nonempty", false),
		WithDemo: boolQuery(c, "demo", true), Depth: intQuery(c, "depth", 1), ChildLimit: intQuery(c, "child_limit", 0)}
	if ref := c.Query("parent"); ref != "" {
		id, err := h.Classifier.ResolveCategory(c, ref)
		if err != nil {
			writeErr(c, h.Log, err)
			return
		}
		q.ParentID = id
	}
	items, err := h.Classifier.StoreCategories(c, q)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"parent_id": q.ParentID, "items": items})
}

// PublicProduct: GET /api/v1/products/:ref?lang=&city=<city code>   (id or slug; published products only)
func (h Manage) PublicProduct(c *gin.Context) {
	p, err := h.Store.PublicProductCard(c, c.Param("ref"), c.Query("lang"), strings.TrimSpace(c.Query("city")))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

// Brand: GET /api/v1/brands/:ref
func (h Manage) Brand(c *gin.Context) {
	b, err := h.Store.Brand(c, c.Param("ref"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, b)
}

// Cities: GET /api/v1/cities?lang=
func (h Manage) Cities(c *gin.Context) {
	items, err := h.Store.Cities(c, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}
