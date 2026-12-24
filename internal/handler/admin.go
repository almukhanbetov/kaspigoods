package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/classifier"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/productimport"
	"kaspigoods/internal/translate"
)

const principalKey = "kaspigoods.principal"

// RequirePermission authenticates "Authorization: Bearer <token>" and checks one permission.
func RequirePermission(a apiauth.Authenticator, log *slog.Logger, perm domain.Permission) gin.HandlerFunc {
	return func(c *gin.Context) {
		if v, ok := c.Get(principalKey); ok {
			if !v.(domain.Principal).Can(perm) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden", "missing_permission": perm})
			}
			return
		}
		h := c.GetHeader("Authorization")
		token, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			c.Header("WWW-Authenticate", `Bearer realm="kaspigoods"`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized", "message": "Bearer token required"})
			return
		}
		p, err := a.Authenticate(c, token)
		if errors.Is(err, apiauth.ErrUnauthorized) {
			c.Header("WWW-Authenticate", `Bearer realm="kaspigoods", error="invalid_token"`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized", "message": err.Error()})
			return
		}
		if err != nil {
			writeErr(c, log, err)
			return
		}
		c.Set(principalKey, p)
		if !p.Can(perm) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden", "missing_permission": perm})
		}
	}
}

func principal(c *gin.Context) domain.Principal {
	v, _ := c.Get(principalKey)
	p, _ := v.(domain.Principal)
	return p
}

func actor(c *gin.Context) classifier.Actor {
	p := principal(c)
	return classifier.Actor{Type: "api_client", ID: p.Name}
}

// Admin serves the operator API.
type Admin struct {
	Store          *classifier.Store
	Log            *slog.Logger
	MaxUploadBytes int64
	Translator     translate.Provider // nil when no machine translation provider is configured
}

func pathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		badRequest(c, "id must be a positive integer")
		return 0, false
	}
	return id, true
}

// Me returns the authenticated principal.
func (h Admin) Me(c *gin.Context) {
	p := principal(c)
	c.JSON(http.StatusOK, gin.H{"name": p.Name, "role": p.Role, "permissions": p.Permissions, "auth_type": p.AuthType})
}

// Mappings lists mappings: GET /admin/mappings?status=proposed&source=&min_confidence=&limit=&offset=
func (h Admin) Mappings(c *gin.Context) {
	minc, _ := strconv.ParseFloat(c.Query("min_confidence"), 64)
	items, total, err := h.Store.Mappings(c, classifier.MappingQuery{Status: c.DefaultQuery("status", "proposed"),
		Source: c.Query("source"), MinConfidence: minc, Limit: intQuery(c, "limit", 100), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// ConfirmMapping: POST /admin/mappings/:id/confirm {"mapping_type": "exact|broader|narrower|related"}
func (h Admin) ConfirmMapping(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		MappingType string `json:"mapping_type"`
	}
	_ = c.ShouldBindJSON(&body)
	switch body.MappingType {
	case "", "exact", "broader", "narrower", "related":
	default:
		badRequest(c, "mapping_type must be exact, broader, narrower or related")
		return
	}
	d, err := h.Store.ConfirmMapping(c, id, body.MappingType, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// RejectMapping: POST /admin/mappings/:id/reject {"reason": "..."}
func (h Admin) RejectMapping(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	d, err := h.Store.RejectMapping(c, id, body.Reason, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// ExternalCategories: GET /admin/external-categories?source=&state=confirmed|proposed|unmapped
func (h Admin) ExternalCategories(c *gin.Context) {
	src := c.Query("source")
	if src == "" {
		badRequest(c, "source is required")
		return
	}
	items, total, err := h.Store.ExternalCategories(c, src, c.Query("state"), intQuery(c, "limit", 100), intQuery(c, "offset", 0))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// ConfirmPlacement: POST /admin/categories/:id/confirm-placement {"subtree": true}
func (h Admin) ConfirmPlacement(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Subtree bool `json:"subtree"`
	}
	_ = c.ShouldBindJSON(&body)
	n, err := h.Store.ConfirmPlacement(c, id, body.Subtree, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "confirmed": n})
}

// Move: POST /admin/categories/:id/move {"parent_id": 123 | null}
func (h Admin) Move(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		ParentID *int64 `json:"parent_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "body must be {\"parent_id\": <id or null>}")
		return
	}
	if err := h.Store.MoveCategory(c, id, body.ParentID, actor(c)); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category_id": id, "parent_id": body.ParentID})
}

// Match: POST /admin/sources/:code/match {"min_similarity": 0.45, "include_demo": false}
func (h Admin) Match(c *gin.Context) {
	var body struct {
		MinSimilarity float64 `json:"min_similarity"`
		IncludeDemo   bool    `json:"include_demo"`
	}
	_ = c.ShouldBindJSON(&body)
	n, err := h.Store.Match(c, c.Param("code"), body.MinSimilarity, body.IncludeDemo)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"source": c.Param("code"), "proposals": n})
}

// Adopt: POST /admin/sources/:code/adopt {"root": "<category code>", "duplicate_threshold": 0.85}
func (h Admin) Adopt(c *gin.Context) {
	var body struct {
		Root      string  `json:"root"`
		Threshold float64 `json:"duplicate_threshold"`
	}
	_ = c.ShouldBindJSON(&body)
	res, issues, err := h.Store.Adopt(c, c.Param("code"), classifier.AdoptOptions{Root: body.Root,
		DuplicateThreshold: body.Threshold, Actor: "api_client:" + principal(c).Name})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	if len(issues) > 200 {
		issues = issues[:200]
	}
	c.JSON(http.StatusOK, gin.H{"source": c.Param("code"), "result": res, "issues": issues})
}

// Import: POST /admin/imports/categories (multipart/form-data)
//
//	file (one or more), source (required), format (json|csv|xml|xlsx|google|kaspi; default from file name),
//	locale (default ru), create_source, source_name, full, dry_run, strict, match, adopt, adopt_root
func (h Admin) Import(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.MaxUploadBytes)
	form, err := c.MultipartForm()
	if err != nil {
		badRequest(c, "multipart form with file(s) required: "+err.Error())
		return
	}
	headers := form.File["file"]
	if len(headers) == 0 {
		badRequest(c, "field \"file\" is required")
		return
	}
	src := strings.TrimSpace(c.PostForm("source"))
	if src == "" {
		badRequest(c, "field \"source\" is required (data source code)")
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
	nodes, issues, err := classifier.ParseFiles(format, files, classifier.ParseOptions{DefaultLocale: c.PostForm("locale"), Sheet: c.PostForm("sheet")})
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "unreadable_file", "message": err.Error()})
		return
	}
	res, err := h.Store.ImportNodes(c, nodes, issues, classifier.ImportOptions{
		Source: src, JobType: jobType(format), InputRef: strings.Join(names, ","), Actor: "api_client:" + principal(c).Name,
		Full: formBool(c, "full"), DryRun: formBool(c, "dry_run"), Strict: formBool(c, "strict"),
		Match: formBool(c, "match"), Adopt: formBool(c, "adopt"), AdoptRoot: c.PostForm("adopt_root"),
	})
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

func formBool(c *gin.Context, k string) bool {
	b, _ := strconv.ParseBool(c.PostForm(k))
	return b
}

func jobType(f classifier.Format) string {
	switch f {
	case classifier.FormatJSON:
		return "file_json"
	case classifier.FormatCSV:
		return "file_csv"
	case classifier.FormatXML:
		return "file_xml"
	case classifier.FormatXLSX:
		return "file_xlsx"
	case classifier.FormatKaspi:
		return "kaspi_classifier"
	}
	return "category_tree"
}

// JobType is exported for the CLI.
func JobType(f classifier.Format) string { return jobType(f) }

// Job: GET /admin/import-jobs/:id
func (h Admin) Job(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	j, err := h.Store.Job(c, id, intQuery(c, "issues", 200))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	if j.JobType == productimport.JobType { // stored in the language of the run, shown in the requested one
		for i := range j.Issues {
			if m := productimport.Message(j.Issues[i].Code, c.DefaultQuery("lang", "ru")); m != "" {
				j.Issues[i].Message = m
			}
		}
	}
	c.JSON(http.StatusOK, j)
}
