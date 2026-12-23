// Package seed applies SQL seed sets in a single transaction on one connection,
// so that session-local helper functions (pg_temp) from 00_helpers.sql are visible to later files.
package seed

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Sets are applied in this order; "all" = every set.
var Sets = []string{"reference", "demo"}

// Result describes an applied file.
type Result struct {
	Set  string
	File string
}

// Apply executes the given seed sets from fsys. Seeds are idempotent: re-running does not duplicate data.
func Apply(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, sets ...string) ([]Result, error) {
	if len(sets) == 0 || (len(sets) == 1 && sets[0] == "all") {
		sets = Sets
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	var out []Result
	err = pgx.BeginFunc(ctx, conn.Conn(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL kaspigoods.actor_type = 'system'; SET LOCAL kaspigoods.actor_id = 'seed'"); err != nil {
			return err
		}
		helpers, err := fs.ReadFile(fsys, "reference/00_helpers.sql")
		if err != nil {
			return fmt.Errorf("seed: helpers: %w", err)
		}
		if _, err := tx.Exec(ctx, string(helpers)); err != nil {
			return fmt.Errorf("seed: reference/00_helpers.sql: %w", err)
		}
		for _, set := range sets {
			files, err := fs.Glob(fsys, path.Join(set, "*.sql"))
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return fmt.Errorf("seed: unknown or empty set %q", set)
			}
			sort.Strings(files)
			for _, f := range files {
				if strings.HasSuffix(f, "/00_helpers.sql") {
					continue
				}
				b, err := fs.ReadFile(fsys, f)
				if err != nil {
					return err
				}
				// simple protocol: a file may contain many statements
				if _, err := tx.Exec(ctx, string(b), pgx.QueryExecModeSimpleProtocol); err != nil {
					return fmt.Errorf("seed: %s: %w", f, err)
				}
				out = append(out, Result{Set: set, File: f})
			}
		}
		return nil
	})
	return out, err
}
