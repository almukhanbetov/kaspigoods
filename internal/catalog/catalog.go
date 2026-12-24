// Package catalog serves the catalog management API used by the operator UI: overview statistics, reference lists
// (brands, manufacturers, sellers, countries), product cards and editing, category and attribute editing.
//
// All writes go through the database rules (triggers, CHECK constraints, catalog_raise): the package does not
// duplicate them, it only prepares rows. Every write transaction records the actor for the audit log.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/classifier"
)

// Store is the catalog management store.
type Store struct {
	Pool *pgxpool.Pool
}

// DefaultSource is the data source of records created by an operator in the UI: editorial decisions of
// KASPIGOODS (not Kaspi data). Demo records may be created with source "demo".
const DefaultSource = "kaspigoods_core"

// Locales are the catalog languages.
var Locales = []string{"ru", "kk", "en"}

// Errors (mapped to HTTP statuses by the handler through the classifier errors).
var (
	ErrNotFound = classifier.ErrNotFound
	ErrInvalid  = classifier.ErrInvalidState
)

func setActor(ctx context.Context, tx pgx.Tx, a classifier.Actor) error {
	if a.Type == "" {
		a.Type = "system"
	}
	_, err := tx.Exec(ctx, `SELECT set_config('kaspigoods.actor_type', $1, true), set_config('kaspigoods.actor_id', $2, true)`, a.Type, a.ID)
	return err
}

func actorName(a classifier.Actor) string {
	if a.ID == "" {
		return a.Type
	}
	return a.Type + ":" + a.ID
}

// sourceID resolves a data source code allowed for operator writes (default kaspigoods_core).
func sourceID(ctx context.Context, q pgx.Tx, code string) (int64, error) {
	if strings.TrimSpace(code) == "" {
		code = DefaultSource
	}
	var id int64
	var kind string
	err := q.QueryRow(ctx, `SELECT id, kind FROM data_sources WHERE code = $1`, code).Scan(&id, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("%w: data source %q", ErrNotFound, code)
	}
	if err != nil {
		return 0, err
	}
	if kind == "system" || kind == "official_api" {
		return 0, fmt.Errorf("%w: records of source %q (%s) cannot be created manually", ErrInvalid, code, kind)
	}
	return id, nil
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func validLocale(l string) bool {
	for _, x := range Locales {
		if x == l {
			return true
		}
	}
	return false
}

// uniqueSlug returns base or base-N that is not used in table.
func uniqueSlug(ctx context.Context, tx pgx.Tx, table, base string, exceptID int64) (string, error) {
	if base == "" {
		base = "item"
	}
	slug := base
	for i := 2; i < 1000; i++ {
		var exists bool
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE slug = $1 AND id <> $2)`, table), slug, exceptID).
			Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return "", fmt.Errorf("%w: cannot find a free slug for %q", ErrInvalid, base)
}
