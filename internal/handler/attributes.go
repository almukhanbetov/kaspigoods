package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/classifier"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/translate"
)

// ---------- public: attributes, units, filters, products ----------

func attrClasses(c *gin.Context) ([]string, bool) {
	v := strings.TrimSpace(c.Query("class"))
	if v == "" {
		return nil, true
	}
	var out []string
	for _, x := range strings.Split(v, ",") {
		x = strings.TrimSpace(x)
		ok := false
		for _, k := range classifier.AttributeDataClasses {
			ok = ok || k == x
		}
		if !ok {
			badRequest(c, "class must be a comma list of "+strings.Join(classifier.AttributeDataClasses, ", "))
			return nil, false
		}
		out = append(out, x)
	}
	return out, true
}

// ListAttributes: GET /api/v1/attributes?q=&lang=&class=confirmed,imported,demo&status=&source=&type=&limit=&offset=
func (h Catalog) ListAttributes(c *gin.Context) {
	cl, ok := attrClasses(c)
	if !ok {
		return
	}
	items, total, err := h.Store.ListAttributes(c, classifier.AttributeQuery{Q: c.Query("q"), Locale: c.Query("lang"), Classes: cl,
		Status: c.Query("status"), Source: c.Query("source"), DataType: c.Query("type"),
		Limit: intQuery(c, "limit", 50), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func (h Catalog) resolveAttr(c *gin.Context) (int64, bool) {
	id, err := h.Store.ResolveAttribute(c, c.Param("ref"))
	if err != nil {
		writeErr(c, h.Log, err)
		return 0, false
	}
	return id, true
}

// GetAttribute: GET /api/v1/attributes/:ref (id or code)
func (h Catalog) GetAttribute(c *gin.Context) {
	id, ok := h.resolveAttr(c)
	if !ok {
		return
	}
	d, err := h.Store.Attribute(c, id, c.Query("lang"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// AttributeOptions: GET /api/v1/attributes/:ref/options?lang=
func (h Catalog) AttributeOptions(c *gin.Context) {
	id, ok := h.resolveAttr(c)
	if !ok {
		return
	}
	opts, err := h.Store.Options(c, id, c.Query("lang"), boolQuery(c, "translations", false))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"attribute_id": id, "items": opts})
}

// AttributeGroups: GET /api/v1/attribute-groups?lang=&source=
func (h Catalog) AttributeGroups(c *gin.Context) {
	g, err := h.Store.AttributeGroups(c, c.Query("lang"), c.Query("source"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": g})
}

// Units: GET /api/v1/units?quantity=length
func (h Catalog) Units(c *gin.Context) {
	u, err := h.Store.Units(c, c.Query("quantity"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": u})
}

// ConvertUnit: GET /api/v1/units/convert?value=1.5&from=kg&to=g (codes, symbols or names)
func (h Catalog) ConvertUnit(c *gin.Context) {
	v, err := strconv.ParseFloat(strings.ReplaceAll(c.Query("value"), ",", "."), 64)
	if err != nil {
		badRequest(c, "value must be a number")
		return
	}
	out, from, to, err := h.Store.ConvertUnit(c, v, c.Query("from"), c.Query("to"))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"value": v, "from": from, "to": to, "result": out})
}

// Attributes: GET /api/v1/categories/:ref/attributes?lang=&class=&confirmed_only=&options=&filterable=
// Effective attributes (own + inherited) grouped by attribute group and split into required/optional;
// "items" keeps the flat list.
func (h Catalog) Attributes(c *gin.Context) {
	id, ok := h.resolve(c)
	if !ok {
		return
	}
	cl, ok := attrClasses(c)
	if !ok {
		return
	}
	v, err := h.Store.CategoryAttributes(c, id, classifier.CategoryAttributesQuery{Locale: c.Query("lang"), Classes: cl,
		OnlyConfirmed: boolQuery(c, "confirmed_only", false), WithOptions: boolQuery(c, "options", false),
		OptionsLimit: intQuery(c, "options_limit", 200), FilterableOnly: boolQuery(c, "filterable", false)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	items := []classifier.CategoryAttribute{}
	for _, g := range v.Groups {
		items = append(items, g.Required...)
		items = append(items, g.Optional...)
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "locale": v.Locale, "total": v.Total, "required": v.Required,
		"groups": v.Groups, "items": items})
}

func productQuery(c *gin.Context, categoryID int64) (classifier.ProductQuery, bool) {
	fs, err := classifier.ParseProductFilters(c.Request.URL.Query())
	if err != nil {
		badRequest(c, err.Error())
		return classifier.ProductQuery{}, false
	}
	q := classifier.ProductQuery{CategoryID: categoryID, Locale: c.Query("lang"), Q: strings.TrimSpace(c.Query("q")), Filters: fs,
		InStock: boolQuery(c, "in_stock", false), Sort: c.Query("sort"), Limit: intQuery(c, "limit", 24), Offset: intQuery(c, "offset", 0),
		Facets: boolQuery(c, "facets", true), ExcludeDemo: c.Query("demo") == "false"}
	for k, dst := range map[string]**float64{"price_min": &q.PriceMin, "price_max": &q.PriceMax} {
		if v := c.Query(k); v != "" {
			x, err := strconv.ParseFloat(v, 64)
			if err != nil {
				badRequest(c, k+" must be a number")
				return q, false
			}
			*dst = &x
		}
	}
	return q, true
}

// Products: GET /api/v1/products?category=<ref>&q=&f.<attr>=a,b&b.<attr>=true&min.<attr>=&max.<attr>=&u.<attr>=&s.<attr>=
//
//	&brand=<slug,...>&price_min=&price_max=&in_stock=&sort=relevance|price_asc|price_desc|name|new&facets=true&demo=false&limit=&offset=
func (h Catalog) Products(c *gin.Context) {
	var cat int64
	if ref := c.Query("category"); ref != "" {
		id, err := h.Store.ResolveCategory(c, ref)
		if err != nil {
			writeErr(c, h.Log, err)
			return
		}
		cat = id
	}
	q, ok := productQuery(c, cat)
	if !ok || !h.brandFilter(c, &q) {
		return
	}
	res, err := h.Store.Products(c, q)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// brandFilter applies brand=<slug|id>[,<slug|id>...]; unknown brands → 404.
func (h Catalog) brandFilter(c *gin.Context, q *classifier.ProductQuery) bool {
	v := strings.TrimSpace(c.Query("brand"))
	if v == "" {
		return true
	}
	var refs []string
	for _, r := range strings.Split(v, ",") {
		if r = strings.TrimSpace(r); r != "" {
			refs = append(refs, r)
		}
	}
	ids, err := h.Store.ResolveBrands(c, refs)
	if err != nil {
		writeErr(c, h.Log, err)
		return false
	}
	q.BrandIDs = ids
	return true
}

// Filters: GET /api/v1/categories/:ref/filters?lang=&<same filter params as /products>
func (h Catalog) Filters(c *gin.Context) {
	id, ok := h.resolve(c)
	if !ok {
		return
	}
	q, ok := productQuery(c, id)
	if !ok || !h.brandFilter(c, &q) {
		return
	}
	f, err := h.Store.Facets(c, q)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "facets": f})
}

// ---------- admin: attribute imports and review ----------

// ImportAttributes: POST /admin/imports/attributes (multipart/form-data)
//
//	file (one or more), source (required), category_source (default: from file or source), format (json|csv|xlsx),
//	locale, sheet, create_source, source_name, demo, full, dry_run, strict, match, adopt, bind, options_policy
func (h Admin) ImportAttributes(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.MaxUploadBytes)
	form, err := c.MultipartForm()
	if err != nil {
		badRequest(c, "multipart form with file(s) required: "+err.Error())
		return
	}
	headers := form.File["file"]
	src := strings.TrimSpace(c.PostForm("source"))
	if len(headers) == 0 || src == "" {
		badRequest(c, "fields \"file\" and \"source\" are required")
		return
	}
	if formBool(c, "create_source") {
		if _, err := h.Store.EnsureFileSource(c, src, c.PostForm("source_name"), formBool(c, "demo"), c.PostForm("license_notes")); err != nil {
			writeErr(c, h.Log, err)
			return
		}
	}
	format := classifier.Format(c.PostForm("format"))
	if format == "" {
		if format, err = classifier.DetectFormat(headers[0].Filename); err != nil {
			badRequest(c, err.Error())
			return
		}
	}
	var files []classifier.InputFile
	var names []string
	for _, fh := range headers {
		f, err := fh.Open()
		if err != nil {
			badRequest(c, err.Error())
			return
		}
		defer f.Close()
		files = append(files, classifier.InputFile{Name: fh.Filename, R: io.Reader(f)})
		names = append(names, fh.Filename)
	}
	set, issues, err := classifier.ParseAttributeFiles(format, files, classifier.ParseOptions{DefaultLocale: c.PostForm("locale"), Sheet: c.PostForm("sheet")})
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "unreadable_file", "message": err.Error()})
		return
	}
	res, err := h.Store.ImportAttributes(c, set, issues, classifier.AttrImportOptions{Source: src, CategorySource: c.PostForm("category_source"),
		JobType: jobType(format), InputRef: strings.Join(names, ","), Actor: "api_client:" + principal(c).Name,
		Full: formBool(c, "full"), DryRun: formBool(c, "dry_run"), Strict: formBool(c, "strict"), Match: formBool(c, "match"),
		Adopt: formBool(c, "adopt"), Bind: formBool(c, "bind"), OptionsPolicy: c.PostForm("options_policy")})
	status := http.StatusOK
	if err != nil {
		if res.JobID == 0 {
			writeErr(c, h.Log, err)
			return
		}
		status = http.StatusUnprocessableEntity
	}
	sample := res.Issues
	if len(sample) > 100 {
		sample = sample[:100]
	}
	out := gin.H{"result": res, "issues_sample": sample}
	if err != nil {
		out["error"] = err.Error()
	}
	c.JSON(status, out)
}

// MatchAttributes: POST /admin/sources/:code/attributes/match {"min_similarity": 0.5, "include_demo": false}
func (h Admin) MatchAttributes(c *gin.Context) {
	var body struct {
		MinSimilarity float64 `json:"min_similarity"`
		IncludeDemo   bool    `json:"include_demo"`
	}
	_ = c.ShouldBindJSON(&body)
	n, err := h.Store.MatchAttributes(c, c.Param("code"), body.MinSimilarity, body.IncludeDemo)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"source": c.Param("code"), "proposals": n})
}

// AdoptAttributes: POST /admin/sources/:code/attributes/adopt {"options_policy": "closed"}
func (h Admin) AdoptAttributes(c *gin.Context) {
	var body struct {
		OptionsPolicy string `json:"options_policy"`
	}
	_ = c.ShouldBindJSON(&body)
	res, issues, err := h.Store.AdoptAttributes(c, c.Param("code"), classifier.AttrAdoptOptions{OptionsPolicy: body.OptionsPolicy,
		Actor: "api_client:" + principal(c).Name})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"source": c.Param("code"), "result": res, "issues": issues})
}

// BindAttributes: POST /admin/sources/:code/attributes/bind — synchronise category bindings from the source.
func (h Admin) BindAttributes(c *gin.Context) {
	res, issues, err := h.Store.SyncBindings(c, c.Param("code"), "api_client:"+principal(c).Name)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"source": c.Param("code"), "result": res, "issues": issues})
}

// LoadKaspiAttributes: POST /admin/sources/:code/kaspi-attributes/load {"match": true, "adopt": false}
// Uses only responses already staged by GET requests (raw_import_records); no request to Kaspi is made here.
func (h Admin) LoadKaspiAttributes(c *gin.Context) {
	code := c.Param("code")
	if code != "kaspi_api" && code != "kaspi_fixtures" {
		badRequest(c, "source must be kaspi_api or kaspi_fixtures")
		return
	}
	var body struct {
		Match bool `json:"match"`
		Adopt bool `json:"adopt"`
		Full  bool `json:"full"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := h.Store.LoadKaspiAttributes(c, code, classifier.AttrImportOptions{Actor: "api_client:" + principal(c).Name,
		Match: body.Match, Adopt: body.Adopt, Full: body.Full})
	if err != nil && res.JobID == 0 {
		writeErr(c, h.Log, err)
		return
	}
	out := gin.H{"result": res, "issues_sample": res.Issues}
	if err != nil {
		out["error"] = err.Error()
	}
	c.JSON(http.StatusOK, out)
}

// AttributeMappings: GET /admin/attribute-mappings?status=proposed&source=&attribute_id=&min_confidence=&lang=&limit=&offset=
func (h Admin) AttributeMappings(c *gin.Context) {
	status := c.DefaultQuery("status", "proposed")
	if status == "all" {
		status = ""
	}
	minc, _ := strconv.ParseFloat(c.Query("min_confidence"), 64)
	aid, _ := strconv.ParseInt(c.Query("attribute_id"), 10, 64)
	items, total, err := h.Store.AttributeMappings(c, classifier.AttrMappingQuery{Status: status, Source: c.Query("source"),
		AttributeID: aid, MinConfidence: minc, Locale: c.Query("lang"), Limit: intQuery(c, "limit", 50), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// ConfirmAttributeMapping: POST /admin/attribute-mappings/:id/confirm
func (h Admin) ConfirmAttributeMapping(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	d, err := h.Store.ConfirmAttributeMapping(c, id, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// RejectAttributeMapping: POST /admin/attribute-mappings/:id/reject {"reason": "..."}
func (h Admin) RejectAttributeMapping(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	d, err := h.Store.RejectAttributeMapping(c, id, body.Reason, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// MapExternalAttribute: POST /admin/external-attributes/:id/map {"attribute_id": 123}
func (h Admin) MapExternalAttribute(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		AttributeID int64 `json:"attribute_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.AttributeID <= 0 {
		badRequest(c, "body must be {\"attribute_id\": <id>}")
		return
	}
	d, err := h.Store.MapAttribute(c, id, body.AttributeID, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// ExternalAttributes: GET /admin/external-attributes?source=&state=unmapped|proposed|mapped|absent&limit=&offset=
func (h Admin) ExternalAttributes(c *gin.Context) {
	items, total, err := h.Store.ExternalAttributes(c, c.Query("source"), c.Query("state"), intQuery(c, "limit", 50), intQuery(c, "offset", 0))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// ExternalValues: GET /admin/external-values?source=&status=unmapped|proposed|confirmed|rejected
func (h Admin) ExternalValues(c *gin.Context) {
	items, err := h.Store.ExternalValues(c, c.Query("source"), c.Query("status"), intQuery(c, "limit", 100), intQuery(c, "offset", 0))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// ReviewExternalValue: POST /admin/external-values/:id/review {"action": "confirm|reject|map", "option_id": 1}
func (h Admin) ReviewExternalValue(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Action   string `json:"action"`
		OptionID int64  `json:"option_id"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := h.Store.ReviewValueMapping(c, id, body.Action, body.OptionID, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"value_id": id, "action": body.Action})
}

// SetAttributeStatus: POST /admin/attributes/:id/status {"status": "confirmed|deprecated|proposed"}
func (h Admin) SetAttributeStatus(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := h.Store.SetAttributeStatus(c, id, body.Status, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"attribute_id": id, "status": body.Status})
}

// ConfirmBindings: POST /admin/categories/:id/confirm-bindings {"subtree": false, "attribute_id": 0, "attributes": true}
func (h Admin) ConfirmBindings(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Subtree     bool  `json:"subtree"`
		AttributeID int64 `json:"attribute_id"`
		Attributes  bool  `json:"attributes"`
	}
	_ = c.ShouldBindJSON(&body)
	nb, na, err := h.Store.ConfirmBindings(c, id, body.Subtree, body.AttributeID, body.Attributes, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "bindings_confirmed": nb, "attributes_confirmed": na})
}

// RevokePlacement: POST /admin/categories/:id/revoke-placement {"subtree": true}
func (h Admin) RevokePlacement(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Subtree bool `json:"subtree"`
	}
	_ = c.ShouldBindJSON(&body)
	n, err := h.Store.RevokePlacement(c, id, body.Subtree, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "revoked": n})
}

// SetCategoryActive: POST /admin/categories/:id/active {"active": false, "subtree": true}
func (h Admin) SetCategoryActive(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Active  *bool `json:"active"`
		Subtree bool  `json:"subtree"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Active == nil {
		badRequest(c, "body must be {\"active\": true|false, \"subtree\": bool}")
		return
	}
	n, err := h.Store.SetCategoryActive(c, id, body.Subtree, *body.Active, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "changed": n})
}

// ReviewSummary: GET /admin/categories/:id/review
func (h Admin) ReviewSummary(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	r, err := h.Store.ReviewSummary(c, id)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, r)
}

// ---------- admin: synonyms ----------

// Synonyms: GET /admin/synonyms?entity=category|attribute|option&entity_id=&locale=&review=&source=&q=&limit=&offset=
func (h Admin) Synonyms(c *gin.Context) {
	eid, _ := strconv.ParseInt(c.Query("entity_id"), 10, 64)
	items, total, err := h.Store.ListSynonyms(c, classifier.SynonymQuery{Entity: c.DefaultQuery("entity", "category"), EntityID: eid,
		Locale: c.Query("locale"), Review: c.Query("review"), Source: c.Query("source"), Q: c.Query("q"),
		Limit: intQuery(c, "limit", 100), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// AddSynonym: POST /admin/synonyms {"entity","ref","locale","term","kind","translation_method","translation_provider","source"}
func (h Admin) AddSynonym(c *gin.Context) {
	var in classifier.SynonymInput
	if err := c.ShouldBindJSON(&in); err != nil {
		badRequest(c, "invalid JSON body")
		return
	}
	// creating an approved entry requires the review permission
	if in.Approved && !principal(c).Can(domain.PermTranslationReview) {
		in.Approved = false
	}
	s, err := h.Store.AddSynonym(c, in, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusCreated, s)
}

// ReviewSynonym: POST /admin/synonyms/:entity/:id/review {"action": "approve|reject|edit", "term": "..."}
func (h Admin) ReviewSynonym(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
		Term   string `json:"term"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := h.Store.ReviewSynonym(c, c.Param("entity"), id, body.Action, body.Term, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "action": body.Action})
}

// DeleteSynonym: DELETE /admin/synonyms/:entity/:id
func (h Admin) DeleteSynonym(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.Store.DeleteSynonym(c, c.Param("entity"), id, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ImportSynonyms: POST /admin/synonyms/import (multipart: file, source)
func (h Admin) ImportSynonyms(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.MaxUploadBytes)
	fh, err := c.FormFile("file")
	if err != nil {
		badRequest(c, "field \"file\" (CSV) is required")
		return
	}
	f, err := fh.Open()
	if err != nil {
		badRequest(c, err.Error())
		return
	}
	defer f.Close()
	res, err := h.Store.ImportSynonyms(c, f, c.DefaultPostForm("source", "kaspigoods_core"), actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// ---------- admin: translations ----------

// TranslationQueue: GET /admin/translations?entity=category&locale=kk&method=machine|manual|source|any&review=unreviewed|any
func (h Admin) TranslationQueue(c *gin.Context) {
	items, total, err := h.Store.Translations(c, classifier.TranslationQuery{Entity: c.DefaultQuery("entity", "category"),
		Locale: c.Query("locale"), Method: c.Query("method"), Review: c.Query("review"),
		Limit: intQuery(c, "limit", 100), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// ReviewTranslation: POST /admin/translations/:entity/:id/:locale/review {"action": "approve|reject|edit", "name": "..."}
func (h Admin) ReviewTranslation(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
		Name   string `json:"name"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := h.Store.ReviewTranslation(c, c.Param("entity"), id, c.Param("locale"), body.Action, body.Name, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"entity": c.Param("entity"), "id": id, "locale": c.Param("locale"), "action": body.Action})
}

// MachineTranslate: POST /admin/translations/machine {"entities": ["category"], "from": "ru", "to": "kk", "root_id": 0,
// "source": "", "limit": 1000, "dry_run": true}. Without a configured provider only dry runs are possible.
func (h Admin) MachineTranslate(c *gin.Context) {
	var body struct {
		Entities []string `json:"entities"`
		From     string   `json:"from"`
		To       string   `json:"to"`
		RootID   int64    `json:"root_id"`
		Source   string   `json:"source"`
		Limit    int      `json:"limit"`
		DryRun   bool     `json:"dry_run"`
	}
	_ = c.ShouldBindJSON(&body)
	res, err := h.Store.MachineTranslate(c, h.Translator, classifier.MTOptions{Entities: body.Entities, From: body.From, To: body.To,
		RootID: body.RootID, Source: body.Source, Limit: body.Limit, DryRun: body.DryRun, Actor: "api_client:" + principal(c).Name})
	if errors.Is(err, translate.ErrNotConfigured) {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "translation_not_configured", "message": err.Error()})
		return
	}
	if err != nil && res.JobID == 0 {
		writeErr(c, h.Log, err)
		return
	}
	out := gin.H{"result": res}
	if err != nil {
		out["error"] = err.Error()
	}
	c.JSON(http.StatusOK, out)
}
