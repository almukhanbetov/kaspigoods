package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/apiauth"
	"kaspigoods/internal/classifier"
	"kaspigoods/internal/domain"
)

// Options configures the router.
type Options struct {
	// BootstrapToken is ADMIN_BOOTSTRAP_TOKEN (>= 32 chars) — admin access before api_clients exist.
	BootstrapToken string
	// PublicRead: catalog read endpoints without a token (default true). When false they need catalog:read.
	PublicRead bool
	// MaxUploadBytes limits import uploads (default 64 MiB).
	MaxUploadBytes int64
}

// NewRouter builds the HTTP router.
//
//	/health, /health/ready
//	/api/v1/sources, /api/v1/categories[/tree|/:ref|/:ref/children|/:ref/attributes], /api/v1/classifier/stats
//	/api/v1/admin/... (Bearer token with role permissions)
func NewRouter(pool *pgxpool.Pool, version string, log *slog.Logger, opt Options) *gin.Engine {
	if opt.MaxUploadBytes <= 0 {
		opt.MaxUploadBytes = 64 << 20
	}
	r := gin.New()
	r.Use(gin.Recovery(), requestLogger(log))
	h := Health{Pool: pool, Version: version}
	r.GET("/health", h.Live)
	r.GET("/health/ready", h.Ready)

	store := &classifier.Store{Pool: pool}
	auth := apiauth.Authenticator{Pool: pool, Bootstrap: opt.BootstrapToken}
	need := func(p domain.Permission) gin.HandlerFunc { return RequirePermission(auth, log, p) }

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
	read.GET("/classifier/stats", cat.Stats)

	adm := Admin{Store: store, Log: log, MaxUploadBytes: opt.MaxUploadBytes}
	a := v1.Group("/admin")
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
