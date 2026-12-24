package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/adminauth"
	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/catalog"
	"kaspigoods/internal/classifier"
	"kaspigoods/internal/domain"
	"kaspigoods/internal/productimport"
	"kaspigoods/internal/translate"
)

// Options configures the router.
type Options struct {
	// BootstrapToken is ADMIN_BOOTSTRAP_TOKEN (>= 32 chars) — admin access before api_clients exist.
	BootstrapToken string
	// PublicRead: catalog read endpoints without a token (default true). When false they need catalog:read.
	PublicRead bool
	// MaxUploadBytes limits import uploads (default 64 MiB).
	MaxUploadBytes int64
	// SessionTTL and SessionIdle limit administrator sessions (defaults 12h and 2h).
	SessionTTL, SessionIdle time.Duration
	// SecureCookies: the session cookie is sent over HTTPS only (always on in production).
	SecureCookies bool
	// Translator is the machine translation provider (nil: only dry runs of /admin/translations/machine).
	Translator translate.Provider
}

// NewRouter builds the HTTP router.
//
//	/health, /health/ready
//	/api/v1/sources, /api/v1/categories[/tree|/:ref|/:ref/children|/:ref/attributes|/:ref/filters], /api/v1/classifier/stats
//	/api/v1/attributes[/:ref|/:ref/options], /api/v1/attribute-groups, /api/v1/units[/convert], /api/v1/products
//	/api/v1/overview, /api/v1/brands, /manufacturers, /sellers, /countries, /data-sources (catalog management UI)
//	/api/v1/auth/login, /logout, /me, /password, /sessions (administrator accounts)
//	/api/v1/admin/... (session cookie or Bearer token, role permissions)
func NewRouter(pool *pgxpool.Pool, version string, log *slog.Logger, opt Options) *gin.Engine {
	if opt.MaxUploadBytes <= 0 {
		opt.MaxUploadBytes = 64 << 20
	}
	r := gin.New()
	// client addresses (login throttling, log) are taken from X-Forwarded-For only when a local proxy sent it
	_ = r.SetTrustedProxies([]string{"127.0.0.0/8", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"})
	r.Use(gin.Recovery(), requestLogger(log))
	h := Health{Pool: pool, Version: version}
	r.GET("/health", h.Live)
	r.GET("/health/ready", h.Ready)

	store := &classifier.Store{Pool: pool}
	auth := Auth{Tokens: apiauth.Authenticator{Pool: pool, Bootstrap: opt.BootstrapToken},
		Users: &adminauth.Store{Pool: pool, TTL: opt.SessionTTL, Idle: opt.SessionIdle}, Log: log, Secure: opt.SecureCookies}
	need := auth.Require

	v1 := r.Group("/api/v1")
	v1.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store") })
	read := v1.Group("")
	if !opt.PublicRead {
		read.Use(need(domain.PermCatalogRead))
	}
	cat := Catalog{Store: store, Pool: pool, Log: log}
	read.GET("/sources", cat.Sources)
	read.GET("/categories", cat.List)
	read.GET("/categories/tree", cat.Tree)
	read.GET("/categories/:ref", cat.Get)
	read.GET("/categories/:ref/children", cat.Children)
	read.GET("/categories/:ref/attributes", cat.Attributes)
	read.GET("/categories/:ref/filters", cat.Filters)
	read.GET("/classifier/stats", cat.Stats)
	read.GET("/attributes", cat.ListAttributes)
	read.GET("/attributes/:ref", cat.GetAttribute)
	read.GET("/attributes/:ref/options", cat.AttributeOptions)
	read.GET("/attribute-groups", cat.AttributeGroups)
	read.GET("/units", cat.Units)
	read.GET("/units/convert", cat.ConvertUnit)
	read.GET("/products", cat.Products)
	// catalog management UI: overview and reference lists
	mg := Manage{Store: &catalog.Store{Pool: pool}, Classifier: store, Log: log}
	read.GET("/overview", mg.Overview)
	read.GET("/brands", mg.Brands)
	read.GET("/brands/:ref", mg.Brand)
	read.GET("/products/:ref", mg.PublicProduct)
	read.GET("/cities", mg.Cities)
	read.GET("/storefront/categories", mg.StoreCategories)
	read.GET("/manufacturers", mg.Manufacturers)
	read.GET("/sellers", mg.Sellers)
	read.GET("/countries", mg.Countries)
	read.GET("/data-sources", mg.DataSources)
	read.GET("/attributes/:ref/categories", mg.AttributeCategories)
	read.GET("/categories/:ref/stats", mg.CategoryStats)

	adm := Admin{Store: store, Log: log, MaxUploadBytes: opt.MaxUploadBytes, Translator: opt.Translator}

	// administrator accounts: login, password and sessions
	au := v1.Group("/auth")
	au.POST("/login", auth.Login)
	au.POST("/logout", auth.Logout)
	au.GET("/me", auth.Authenticated, auth.Me)
	au.POST("/password", auth.Authenticated, auth.ChangePassword)
	au.GET("/sessions", auth.Authenticated, auth.Sessions)
	au.DELETE("/sessions", auth.Authenticated, auth.RevokeSessions)
	au.DELETE("/sessions/:id", auth.Authenticated, auth.RevokeSessions)

	a := v1.Group("/admin", auth.Authenticated) // a route without need() still requires a caller
	a.GET("/auth-events", need(domain.PermAuditRead), auth.Events)
	a.GET("/me", need(domain.PermCatalogRead), adm.Me)
	a.GET("/mappings", need(domain.PermMappingRead), adm.Mappings)
	a.POST("/mappings/:id/confirm", need(domain.PermMappingConfirm), adm.ConfirmMapping)
	a.POST("/mappings/:id/reject", need(domain.PermMappingConfirm), adm.RejectMapping)
	a.GET("/external-categories", need(domain.PermMappingRead), adm.ExternalCategories)
	a.POST("/categories/:id/confirm-placement", need(domain.PermCatalogWrite), adm.ConfirmPlacement)
	a.POST("/categories/:id/move", need(domain.PermCatalogWrite), adm.Move)
	a.POST("/sources/:code/match", need(domain.PermImportRun), adm.Match)
	a.POST("/sources/:code/adopt", need(domain.PermImportRun), adm.Adopt)
	a.POST("/imports/categories", need(domain.PermImportRun), adm.Import)
	a.GET("/import-jobs/:id", need(domain.PermImportRead), adm.Job)
	// category review: branches and single categories
	a.POST("/categories/:id/revoke-placement", need(domain.PermCatalogWrite), adm.RevokePlacement)
	a.POST("/categories/:id/active", need(domain.PermCatalogWrite), adm.SetCategoryActive)
	a.GET("/categories/:id/review", need(domain.PermMappingRead), adm.ReviewSummary)
	a.POST("/categories/:id/confirm-bindings", need(domain.PermMappingConfirm), adm.ConfirmBindings)
	// attributes
	a.POST("/imports/attributes", need(domain.PermImportRun), adm.ImportAttributes)
	a.POST("/sources/:code/attributes/match", need(domain.PermImportRun), adm.MatchAttributes)
	a.POST("/sources/:code/attributes/adopt", need(domain.PermImportRun), adm.AdoptAttributes)
	a.POST("/sources/:code/attributes/bind", need(domain.PermImportRun), adm.BindAttributes)
	a.POST("/sources/:code/kaspi-attributes/load", need(domain.PermImportRun), adm.LoadKaspiAttributes)
	a.GET("/attribute-mappings", need(domain.PermMappingRead), adm.AttributeMappings)
	a.POST("/attribute-mappings/:id/confirm", need(domain.PermMappingConfirm), adm.ConfirmAttributeMapping)
	a.POST("/attribute-mappings/:id/reject", need(domain.PermMappingConfirm), adm.RejectAttributeMapping)
	a.GET("/external-attributes", need(domain.PermMappingRead), adm.ExternalAttributes)
	a.POST("/external-attributes/:id/map", need(domain.PermMappingConfirm), adm.MapExternalAttribute)
	a.GET("/external-values", need(domain.PermMappingRead), adm.ExternalValues)
	a.POST("/external-values/:id/review", need(domain.PermMappingConfirm), adm.ReviewExternalValue)
	a.POST("/attributes/:id/status", need(domain.PermCatalogWrite), adm.SetAttributeStatus)
	// synonyms (ru/kk/en) and translations
	a.GET("/synonyms", need(domain.PermMappingRead), adm.Synonyms)
	a.POST("/synonyms", need(domain.PermCatalogWrite), adm.AddSynonym)
	a.POST("/synonyms/import", need(domain.PermCatalogWrite), adm.ImportSynonyms)
	a.POST("/synonyms/:entity/:id/review", need(domain.PermTranslationReview), adm.ReviewSynonym)
	a.DELETE("/synonyms/:entity/:id", need(domain.PermCatalogWrite), adm.DeleteSynonym)
	a.GET("/translations", need(domain.PermTranslationReview), adm.TranslationQueue)
	a.POST("/translations/machine", need(domain.PermImportRun), adm.MachineTranslate)
	a.POST("/translations/:entity/:id/:locale/review", need(domain.PermTranslationReview), adm.ReviewTranslation)

	// catalog management: products (all statuses), editing of categories, attributes, options, bindings
	a.GET("/products", need(domain.PermCatalogRead), mg.Products)
	a.GET("/products/:id", need(domain.PermCatalogRead), mg.Product)
	a.POST("/products", need(domain.PermProductWrite), mg.CreateProduct)
	a.PUT("/products/:id", need(domain.PermProductWrite), mg.UpdateProduct)
	a.PUT("/products/:id/attributes", need(domain.PermProductWrite), mg.SaveProductValues)
	a.POST("/categories", need(domain.PermCatalogWrite), mg.CreateCategory)
	a.PATCH("/categories/:id", need(domain.PermCatalogWrite), mg.UpdateCategory)
	a.POST("/categories/:id/attributes", need(domain.PermCatalogWrite), mg.BindAttribute)
	a.DELETE("/categories/:id/attributes/:attr", need(domain.PermCatalogWrite), mg.UnbindAttribute)
	a.POST("/attributes", need(domain.PermCatalogWrite), mg.CreateAttribute)
	a.PATCH("/attributes/:id", need(domain.PermCatalogWrite), mg.UpdateAttribute)
	a.POST("/attributes/:id/options", need(domain.PermCatalogWrite), mg.CreateOption)
	a.PATCH("/attribute-options/:id", need(domain.PermCatalogWrite), mg.UpdateOption)
	a.POST("/attribute-groups", need(domain.PermCatalogWrite), mg.CreateGroup)
	a.GET("/import-jobs", need(domain.PermImportRead), mg.ImportJobs)

	// products from XLSX: structure, dry run / import, report, manual review queue
	pi := ProductImport{Store: &productimport.Store{Pool: pool}, Classifier: store, Log: log, MaxUpload: opt.MaxUploadBytes, busy: make(chan struct{}, 2)}
	a.POST("/imports/products/analyze", need(domain.PermImportRun), pi.Analyze)
	a.POST("/imports/products", need(domain.PermImportRun), pi.Import)
	a.GET("/imports/products/template.xlsx", need(domain.PermImportRead), pi.Template)
	a.GET("/import-jobs/:id/report.csv", need(domain.PermImportRead), pi.Report)
	a.GET("/product-reviews", need(domain.PermImportRead), pi.Reviews)
	a.POST("/product-reviews/:id/resolve", need(domain.PermMappingConfirm), pi.Resolve)
	a.POST("/external-categories/map", need(domain.PermMappingConfirm), pi.MapCategory)
	a.POST("/sources/:code/products/classify", need(domain.PermImportRun), pi.Classify)
	a.GET("/products/:id/source-records", need(domain.PermCatalogRead), pi.SourceRecords)

	r.NoRoute(func(c *gin.Context) { c.JSON(http.StatusNotFound, gin.H{"error": "not_found"}) })
	return r
}

func requestLogger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("http", "method", c.Request.Method, "path", c.FullPath(), "status", c.Writer.Status(),
			"duration_ms", time.Since(start).Milliseconds())
	}
}
