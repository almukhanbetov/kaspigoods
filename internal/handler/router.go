package handler

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewRouter builds the HTTP router. Catalog endpoints (/api/v1/...) are added in STAGE 08.
func NewRouter(pool *pgxpool.Pool, version string, log *slog.Logger) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), requestLogger(log))
	h := Health{Pool: pool, Version: version}
	r.GET("/health", h.Live)
	r.GET("/health/ready", h.Ready)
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
