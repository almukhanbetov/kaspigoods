package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"kaspigoods/internal/classifier"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/productimport"
)

// ProductImport serves the XLSX product import, its reports and the manual review queue.
type ProductImport struct {
	Store      *productimport.Store
	Classifier *classifier.Store
	Log        *slog.Logger
	MaxUpload  int64
	busy       chan struct{} // unpacking a workbook is memory-heavy: at most two at a time
}

const importTimeout = 10 * time.Minute

func (h ProductImport) lang(c *gin.Context) string {
	l := c.Query("lang")
	if !classifier.IsLocale(l) {
		l = "ru"
	}
	return l
}

// open reads the uploaded workbook; it answers the request itself when it returns nil.
func (h ProductImport) open(c *gin.Context) (*productimport.Workbook, string, func()) {
	// uploads and imports may take longer than HTTP_READ_TIMEOUT / HTTP_WRITE_TIMEOUT of ordinary requests
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetReadDeadline(time.Now().Add(importTimeout))
	_ = rc.SetWriteDeadline(time.Now().Add(importTimeout))
	select {
	case h.busy <- struct{}{}:
	default:
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "busy", "message": "other files are being processed, try again in a minute"})
		return nil, "", nil
	}
	release := func() { <-h.busy }
	fail := func(status int, code, msg string) (*productimport.Workbook, string, func()) {
		release()
		c.AbortWithStatusJSON(status, gin.H{"error": code, "message": msg})
		return nil, "", nil
	}
	lim := productimport.DefaultLimits
	if h.MaxUpload > 0 {
		lim.FileBytes = min(lim.FileBytes, h.MaxUpload)
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, lim.FileBytes+1<<20)
	fh, err := c.FormFile("file")
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return fail(http.StatusRequestEntityTooLarge, "file_too_large", "the file is larger than "+strconv.FormatInt(lim.FileBytes>>20, 10)+" MiB")
		}
		return fail(http.StatusBadRequest, "bad_request", "multipart field \"file\" is required")
	}
	if !strings.EqualFold(filepath.Ext(fh.Filename), ".xlsx") {
		return fail(http.StatusUnprocessableEntity, "unreadable_file", "an .xlsx file is required")
	}
	if fh.Size > lim.FileBytes {
		return fail(http.StatusRequestEntityTooLarge, "file_too_large", "the file is larger than "+strconv.FormatInt(lim.FileBytes>>20, 10)+" MiB")
	}
	f, err := fh.Open()
	if err != nil {
		return fail(http.StatusBadRequest, "bad_request", "the uploaded file cannot be read")
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return fail(http.StatusBadRequest, "bad_request", "the uploaded file cannot be read")
	}
	wb, err := productimport.Open(data, lim)
	if err != nil {
		return fail(http.StatusUnprocessableEntity, "unreadable_file", err.Error())
	}
	return wb, filepath.Base(fh.Filename), func() { wb.Close(); release() }
}

func (h ProductImport) fail(c *gin.Context, err error) {
	if errors.Is(err, productimport.ErrFile) {
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"error": "unreadable_file", "message": err.Error()})
		return
	}
	if errors.Is(err, classifier.ErrImportRunning) {
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "import_running", "message": err.Error()})
		return
	}
	writeErr(c, h.Log, err)
}

// Analyze: POST /admin/imports/products/analyze (multipart: file, sheet, header_row) — structure, suggested mapping,
// first rows. Nothing is stored.
func (h ProductImport) Analyze(c *gin.Context) {
	wb, _, done := h.open(c)
	if wb == nil {
		return
	}
	defer done()
	row, _ := strconv.Atoi(c.PostForm("header_row"))
	a, err := wb.Analyze(c.PostForm("sheet"), row)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, a)
}

// Import: POST /admin/imports/products (multipart/form-data)
//
//	file, options (JSON, see productimport.Options), dry_run, confirm_token (from the dry run; required to write)
//
// Creating a seller and overwriting editor changes additionally require catalog:write.
func (h ProductImport) Import(c *gin.Context) {
	wb, name, done := h.open(c)
	if wb == nil {
		return
	}
	defer done()
	var o productimport.Options
	if err := json.Unmarshal([]byte(c.PostForm("options")), &o); err != nil {
		badRequest(c, "field \"options\" must be a JSON object: "+err.Error())
		return
	}
	p := principal(c)
	if (o.CreateSeller || o.OverwriteEdited) && !p.Can(domain.PermCatalogWrite) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden", "missing_permission": domain.PermCatalogWrite})
		return
	}
	dry, err := strconv.ParseBool(c.PostForm("dry_run"))
	if err != nil {
		badRequest(c, "field \"dry_run\" must be true or false")
		return
	}
	o.DryRun, o.Actor, o.FileName, o.Lang = dry, "api_client:"+p.Name, name, h.lang(c)
	if !dry && c.PostForm("confirm_token") != o.ConfirmToken(wb.SHA256) {
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "dry_run_required",
			"message": "run the check (dry run) of this file with the same settings first"})
		return
	}
	res, err := h.Store.Run(c, wb, o)
	status := http.StatusOK
	out := gin.H{}
	if err != nil {
		if res.JobID == 0 || res.Status == "" {
			h.fail(c, err)
			return
		}
		h.Log.Error("product import failed", "job", res.JobID, "error", err)
		status = http.StatusUnprocessableEntity
		out["error"], out["message"] = "import_failed", "the import failed and was rolled back completely, see the import job for details"
	}
	for i := range res.Issues {
		if m := productimport.Message(res.Issues[i].Code, o.Lang); m != "" {
			res.Issues[i].Message = m
		}
	}
	if res.Issues == nil {
		res.Issues = classifier.Issues{}
	}
	out["result"], out["issues"], out["rows"] = res, res.Issues, res.Rows
	c.JSON(status, out)
}

// Report: GET /admin/import-jobs/:id/report.csv — all issues of a job.
func (h ProductImport) Report(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	j, err := h.Classifier.Job(c, id, 1_000_000)
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "import-" + strconv.FormatInt(id, 10) + "-report.csv"}))
	if err := productimport.WriteReport(c.Writer, j.Issues, h.lang(c)); err != nil {
		h.Log.Warn("report interrupted", "job", id, "error", err)
	}
}

// Template: GET /admin/imports/products/template.xlsx — demo workbook with fictional products.
func (h ProductImport) Template(c *gin.Context) {
	f, err := productimport.Template()
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	defer f.Close()
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="products-import-template.xlsx"`)
	_ = f.Write(c.Writer)
}

// Reviews: GET /admin/product-reviews?source=&reason=&status=open|resolved|ignored|all&limit=&offset=&lang=
func (h ProductImport) Reviews(c *gin.Context) {
	items, total, reasons, err := h.Store.Reviews(c, productimport.ReviewQuery{Source: c.Query("source"), Reason: c.Query("reason"),
		Status: c.Query("status"), Lang: h.lang(c), Limit: intQuery(c, "limit", 50), Offset: intQuery(c, "offset", 0)})
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "reasons": reasons})
}

// Resolve: POST /admin/product-reviews/:id/resolve {"status": "resolved|ignored|open", "note": "..."}
func (h ProductImport) Resolve(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "body must be {\"status\": \"resolved|ignored|open\"}")
		return
	}
	a := actor(c)
	if err := h.Store.Resolve(c, id, body.Status, body.Note, a.Type+":"+a.ID); err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": id, "status": body.Status})
}

// MapCategory: POST /admin/external-categories/map
// {"source": "didar", "external_code": "...", "category_id": 1, "mapping_type": "exact", "replace": false}
func (h ProductImport) MapCategory(c *gin.Context) {
	var b struct {
		Source       string `json:"source"`
		ExternalCode string `json:"external_code"`
		CategoryID   int64  `json:"category_id"`
		MappingType  string `json:"mapping_type"`
		Replace      bool   `json:"replace"`
	}
	if err := c.ShouldBindJSON(&b); err != nil || b.Source == "" || b.ExternalCode == "" || b.CategoryID <= 0 {
		badRequest(c, "source, external_code and category_id are required")
		return
	}
	switch b.MappingType {
	case "", "exact", "broader", "narrower", "related":
	default:
		badRequest(c, "mapping_type must be exact, broader, narrower or related")
		return
	}
	d, err := h.Classifier.MapExternalCategory(c, b.Source, b.ExternalCode, b.CategoryID, b.MappingType, b.Replace, actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// Classify: POST /admin/sources/:code/products/classify — apply confirmed group mappings to unclassified products.
func (h ProductImport) Classify(c *gin.Context) {
	n, err := h.Store.Classify(c, c.Param("code"), actor(c))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"source": c.Param("code"), "moved": n})
}

// SourceRecords: GET /admin/products/:id/source-records — supplier fields; purchase terms only with purchase:read.
func (h ProductImport) SourceRecords(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	items, err := h.Store.SourceRecords(c, id, principal(c).Can(domain.PermPurchaseRead))
	if err != nil {
		writeErr(c, h.Log, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}
