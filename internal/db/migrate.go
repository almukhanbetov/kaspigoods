package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"kaspigoods/migrations"
)

// Migrator runs the embedded Goose migrations.
type Migrator struct {
	db       *sql.DB
	provider *goose.Provider
}

// NewMigrator opens a database/sql handle on top of the pool and builds a Goose provider.
func NewMigrator(pool *pgxpool.Pool) (*Migrator, error) {
	sqlDB := stdlib.OpenDBFromPool(pool)
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Migrator{db: sqlDB, provider: p}, nil
}

// Close releases the database/sql handle (the pool stays open).
func (m *Migrator) Close() error { return m.db.Close() }

// Up applies all pending migrations.
func (m *Migrator) Up(ctx context.Context) ([]*goose.MigrationResult, error) {
	return m.provider.Up(ctx)
}

// UpTo applies migrations up to and including version.
func (m *Migrator) UpTo(ctx context.Context, v int64) ([]*goose.MigrationResult, error) {
	return m.provider.UpTo(ctx, v)
}

// Down rolls back the latest migration.
func (m *Migrator) Down(ctx context.Context) (*goose.MigrationResult, error) {
	return m.provider.Down(ctx)
}

// DownTo rolls back to version (0 = everything).
func (m *Migrator) DownTo(ctx context.Context, v int64) ([]*goose.MigrationResult, error) {
	return m.provider.DownTo(ctx, v)
}

// Status lists every migration with its state.
func (m *Migrator) Status(ctx context.Context) ([]*goose.MigrationStatus, error) {
	return m.provider.Status(ctx)
}

// Version returns the current database version.
func (m *Migrator) Version(ctx context.Context) (int64, error) { return m.provider.GetDBVersion(ctx) }

// Sources returns all known migrations.
func (m *Migrator) Sources() []*goose.Source { return m.provider.ListSources() }
