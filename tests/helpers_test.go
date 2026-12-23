// Package tests contains integration tests that run against a real PostgreSQL 17 server.
//
// KG_TEST_DATABASE_URL must point to an admin connection (database "postgres").
// TestMain creates a migrated template database; every test clones it into its own
// kg_test_* database and drops it afterwards. The working database is never touched.
package tests

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/config"
	"kaspigoods/internal/db"
	"kaspigoods/internal/seed"
	"kaspigoods/seeds"
)

var (
	adminURL     string
	templateName string
	runID        = fmt.Sprintf("%d_%d", os.Getpid(), time.Now().Unix()%100000)
	dbCounter    int
)

func TestMain(m *testing.M) {
	adminURL = os.Getenv("KG_TEST_DATABASE_URL")
	if adminURL == "" {
		adminURL = "postgres://kaspigoods:kaspigoods@localhost:55432/postgres?sslmode=disable"
	}
	ctx := context.Background()
	templateName = "kg_test_tpl_" + runID
	if err := createDB(ctx, templateName, ""); err != nil {
		fmt.Fprintln(os.Stderr, "cannot create template database (is `make up` running?):", err)
		os.Exit(1)
	}
	pool, err := connect(ctx, templateName)
	if err == nil {
		err = migrateUp(ctx, pool)
		pool.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "template migration failed:", err)
		_ = dropDB(ctx, templateName)
		os.Exit(1)
	}
	code := m.Run()
	_ = dropDB(ctx, templateName)
	os.Exit(code)
}

func dbURL(name string) string {
	u, _ := url.Parse(adminURL)
	u.Path = "/" + name
	return u.String()
}

func adminExec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}

func createDB(ctx context.Context, name, template string) error {
	q := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize()
	if template != "" {
		q += " TEMPLATE " + pgx.Identifier{template}.Sanitize()
	}
	return adminExec(ctx, q)
}

func dropDB(ctx context.Context, name string) error {
	return adminExec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

func connect(ctx context.Context, name string) (*pgxpool.Pool, error) {
	return db.NewPool(ctx, config.DB{URL: dbURL(name), MaxConns: 8, MinConns: 0, ConnectTimeout: 10 * time.Second}, "kaspigoods-tests")
}

func migrateUp(ctx context.Context, pool *pgxpool.Pool) error {
	m, err := db.NewMigrator(pool)
	if err != nil {
		return err
	}
	defer m.Close()
	_, err = m.Up(ctx)
	return err
}

// newDB returns a pool on a fresh migrated database (clone of the template).
func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	dbCounter++
	name := fmt.Sprintf("kg_test_%s_%d", runID, dbCounter)
	require.NoError(t, createDB(ctx, name, templateName))
	pool, err := connect(ctx, name)
	require.NoError(t, err)
	t.Cleanup(func() {
		pool.Close()
		_ = dropDB(context.Background(), name)
	})
	return pool
}

// newEmptyDB returns a pool on an empty database without migrations.
func newEmptyDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	dbCounter++
	name := fmt.Sprintf("kg_test_%s_%d_empty", runID, dbCounter)
	require.NoError(t, createDB(ctx, name, ""))
	pool, err := connect(ctx, name)
	require.NoError(t, err)
	t.Cleanup(func() {
		pool.Close()
		_ = dropDB(context.Background(), name)
	})
	return pool
}

func seedReference(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := seed.Apply(context.Background(), pool, seeds.FS, "reference")
	require.NoError(t, err)
}

func seedAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := seed.Apply(context.Background(), pool, seeds.FS, "all")
	require.NoError(t, err)
}

// ---------- SQL helpers ----------

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	_, err := pool.Exec(context.Background(), sql, args...)
	require.NoError(t, err, sql)
}

func tryExec(pool *pgxpool.Pool, sql string, args ...any) error {
	_, err := pool.Exec(context.Background(), sql, args...)
	return err
}

func id(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	require.NoError(t, pool.QueryRow(context.Background(), sql, args...).Scan(&v), sql)
	return v
}

func scalar[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	require.NoError(t, pool.QueryRow(context.Background(), sql, args...).Scan(&v), sql)
	return v
}

// requireConstraint asserts that err is a PostgreSQL error raised by the named constraint
// (CHECK/FK/UNIQUE/EXCLUDE) or by a catalog rule (catalog_raise sets CONSTRAINT = error code).
func requireConstraint(t *testing.T, err error, constraint string) {
	t.Helper()
	require.Error(t, err, "expected violation of %s", constraint)
	var pgErr *pgconn.PgError
	require.True(t, errors.As(err, &pgErr), "not a PgError: %v", err)
	require.Equal(t, constraint, pgErr.ConstraintName, "unexpected error: %s (%s) %s", pgErr.Message, pgErr.Code, pgErr.Detail)
}

// requireSQLState asserts the SQLSTATE of err.
func requireSQLState(t *testing.T, err error, state string) {
	t.Helper()
	require.Error(t, err)
	var pgErr *pgconn.PgError
	require.True(t, errors.As(err, &pgErr), "not a PgError: %v", err)
	require.Equal(t, state, pgErr.Code, "unexpected error: %s", pgErr.Message)
}

// ---------- catalog fixtures ----------

type fixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	src  int64
}

func newFixture(t *testing.T, pool *pgxpool.Pool) *fixture {
	return &fixture{t: t, pool: pool, src: id(t, pool, `SELECT id FROM data_sources WHERE code = 'demo'`)}
}

func (f *fixture) category(code string, parent int64) int64 {
	f.t.Helper()
	var p any
	if parent > 0 {
		p = parent
	}
	slug := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(code), ".", "-"), "_", "-")
	cid := id(f.t, f.pool, `INSERT INTO categories (code, slug, parent_id, data_source_id) VALUES ($1, $2, $3, $4) RETURNING id`,
		code, slug, p, f.src)
	exec(f.t, f.pool, `INSERT INTO category_translations (category_id, locale, name) VALUES ($1, 'ru', $2)`, cid, code)
	return cid
}

func (f *fixture) attribute(code, dataType string, unit string) int64 {
	f.t.Helper()
	policy := "none"
	if dataType == "enum" || dataType == "multi_enum" {
		policy = "closed"
	}
	var u any
	if unit != "" {
		u = id(f.t, f.pool, `SELECT id FROM units WHERE code = $1`, unit)
	}
	return id(f.t, f.pool, `INSERT INTO attributes (code, data_type, unit_id, options_policy, data_source_id)
	                        VALUES ($1, $2, $3, $4, $5) RETURNING id`, code, dataType, u, policy, f.src)
}

func (f *fixture) option(attr int64, code string) int64 {
	f.t.Helper()
	return id(f.t, f.pool, `INSERT INTO attribute_options (attribute_id, code, data_source_id) VALUES ($1, $2, $3) RETURNING id`,
		attr, code, f.src)
}

type ca struct {
	required, variant, multiple, noInherit, excluded bool
	rules                                            string
}

func (f *fixture) bind(cat, attr int64, o ca) error {
	rules := o.rules
	if rules == "" {
		rules = "{}"
	}
	return tryExec(f.pool, `INSERT INTO category_attributes (category_id, attribute_id, is_required, is_variant, is_multiple,
	    applies_to_descendants, is_excluded, validation_rules, data_source_id)
	  VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)`,
		cat, attr, o.required, o.variant, o.multiple, !o.noInherit, o.excluded, rules, f.src)
}

func (f *fixture) mustBind(cat, attr int64, o ca) {
	f.t.Helper()
	require.NoError(f.t, f.bind(cat, attr, o))
}

func (f *fixture) product(cat int64, sku string) int64 {
	f.t.Helper()
	pid := id(f.t, f.pool, `INSERT INTO products (sku, slug, primary_category_id, data_source_id) VALUES ($1, lower($1), $2, $3) RETURNING id`,
		sku, cat, f.src)
	exec(f.t, f.pool, `INSERT INTO product_translations (product_id, locale, name) VALUES ($1, 'ru', $2)`, pid, "Товар "+sku)
	exec(f.t, f.pool, `INSERT INTO product_variants (product_id, sku, is_default) VALUES ($1, $2, true)`, pid, sku+"-STD")
	return pid
}

// value inserts one product attribute value; col is the value column (value_integer, option_id, ...).
func (f *fixture) value(product, attr int64, dataType, col string, v any) error {
	return tryExec(f.pool, fmt.Sprintf(`INSERT INTO product_attribute_values (product_id, attribute_id, data_type, %s)
	                                   VALUES ($1, $2, $3, $4)`, col), product, attr, dataType, v)
}
