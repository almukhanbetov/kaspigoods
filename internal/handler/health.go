// Package handler contains Gin HTTP handlers.
package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Health serves liveness and readiness probes.
type Health struct {
	Pool    *pgxpool.Pool
	Version string
}

// Live always answers 200 while the process runs.
func (h Health) Live(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok", "version": h.Version})
}

// Ready checks the database and the applied schema version.
func (h Health) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	var version int64
	err := h.Pool.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&version)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "error": "database not reachable or not migrated"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready", "schema_version": version})
}
