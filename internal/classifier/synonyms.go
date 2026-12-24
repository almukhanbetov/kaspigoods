package classifier

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Synonym entities and their tables.
var synonymTables = map[string]struct{ table, fk string }{
	"category":  {"category_synonyms", "category_id"},
	"attribute": {"attribute_synonyms", "attribute_id"},
	"option":    {"attribute_option_synonyms", "option_id"},
}

// SynonymKinds are the allowed kinds of synonyms.
var SynonymKinds = []string{"synonym", "abbreviation", "misspelling", "search_term", "former_name", "supplier_term"}

func synTable(entity string) (string, string, error) {
	t, ok := synonymTables[entity]
	if !ok {
		return "", "", fmt.Errorf("%w: entity must be category, attribute or option", ErrInvalidState)
	}
	return t.table, t.fk, nil
}

// SynonymQuery filters ListSynonyms.
type SynonymQuery struct {
	Entity   string
	EntityID int64
	Locale   string
	Review   string
	Source   string
	Q        string
	Limit    int
	Offset   int
}

// SynonymRow is a synonym with the reference of its entity.
type SynonymRow struct {
	Synonym
	Entity string `json:"entity"`
	Ref    string `json:"ref"`
}

// Synonyms lists synonyms of one entity.
func (s *Store) Synonyms(ctx context.Context, entity string, id int64, locale string) ([]Synonym, error) {
	rows, _, err := s.ListSynonyms(ctx, SynonymQuery{Entity: entity, EntityID: id, Locale: locale, Limit: 500})
	if err != nil {
		return nil, err
	}
	out := make([]Synonym, len(rows))
	for i, r := range rows {
		out[i] = r.Synonym
	}
	return out, nil
}

func synRefSQL(entity string) string {
	switch entity {
	case "category":
		return `(SELECT code FROM categories WHERE id = x.category_id)`
	case "attribute":
		return `(SELECT code FROM attributes WHERE id = x.attribute_id)`
	}
	return `(SELECT a.code || '|' || o.code FROM attribute_options o JOIN attributes a ON a.id = o.attribute_id WHERE o.id = x.option_id)`
}

// ListSynonyms lists synonyms of an entity type with filters.
func (s *Store) ListSynonyms(ctx context.Context, q SynonymQuery) ([]SynonymRow, int, error) {
	table, fk, err := synTable(q.Entity)
	if err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	where := fmt.Sprintf(` FROM %s x JOIN data_sources s ON s.id = x.data_source_id
	  WHERE ($1::bigint = 0 OR x.%s = $1) AND ($2 = '' OR x.locale = $2) AND ($3 = '' OR x.review_status = $3)
	    AND ($4 = '' OR s.code = $4) AND ($5 = '' OR x.term_normalized LIKE '%%' || catalog_normalize_title($5) || '%%')`, table, fk)
	args := []any{q.EntityID, q.Locale, q.Review, q.Source, strings.TrimSpace(q.Q)}
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`SELECT x.id, x.%s, x.locale, x.term, x.kind, x.translation_method, x.translation_provider,
		x.review_status, s.code, %s`, fk, synRefSQL(q.Entity))+where+` ORDER BY x.id LIMIT $6 OFFSET $7`, append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SynonymRow, error) {
		x := SynonymRow{Entity: q.Entity}
		err := r.Scan(&x.ID, &x.EntityID, &x.Locale, &x.Term, &x.Kind, &x.Method, &x.Provider, &x.Review, &x.Source, &x.Ref)
		return x, err
	})
	return out, total, err
}

// SynonymInput describes a new synonym.
type SynonymInput struct {
	Entity   string `json:"entity"`
	Ref      string `json:"ref"` // category code|id, attribute code|id, "<attribute code>|<option code>" or option id
	Locale   string `json:"locale"`
	Term     string `json:"term"`
	Kind     string `json:"kind"`
	Method   string `json:"translation_method"`   // manual (default) | machine | source
	Provider string `json:"translation_provider"` // required for machine
	Source   string `json:"source"`               // data source code (default kaspigoods_core)
	Approved bool   `json:"approved"`             // reviewed and approved at creation (manual entries by a reviewer)
}

// ErrDuplicateSynonym is returned when the normalized term already exists for the entity and locale.
var ErrDuplicateSynonym = errors.New("synonym already exists for this entity and locale")

// ResolveSynonymEntity finds the id of the entity a synonym refers to.
func (s *Store) ResolveSynonymEntity(ctx context.Context, entity, ref string) (int64, error) {
	return resolveSynEntity(ctx, s.Pool, entity, ref)
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func resolveSynEntity(ctx context.Context, q querier, entity, ref string) (int64, error) {
	ref = strings.TrimSpace(ref)
	n, convErr := strconv.ParseInt(ref, 10, 64)
	var id int64
	var err error
	switch entity {
	case "category":
		err = q.QueryRow(ctx, `SELECT id FROM categories WHERE code = $1 OR ($2 AND id = $3) ORDER BY code = $1 DESC LIMIT 1`,
			ref, convErr == nil, n).Scan(&id)
	case "attribute":
		err = q.QueryRow(ctx, `SELECT id FROM attributes WHERE code = $1 OR ($2 AND id = $3) ORDER BY code = $1 DESC LIMIT 1`,
			ref, convErr == nil, n).Scan(&id)
	case "option":
		if convErr == nil {
			err = q.QueryRow(ctx, `SELECT id FROM attribute_options WHERE id = $1`, n).Scan(&id)
			break
		}
		i := strings.Index(ref, "|")
		if i <= 0 {
			return 0, fmt.Errorf("%w: option reference must be <attribute code>|<option code> or an option id", ErrInvalidState)
		}
		err = q.QueryRow(ctx, `SELECT o.id FROM attribute_options o JOIN attributes a ON a.id = o.attribute_id
			WHERE a.code = $1 AND o.code = $2 ORDER BY o.category_id NULLS FIRST LIMIT 1`, ref[:i], ref[i+1:]).Scan(&id)
	default:
		_, _, err = synTable(entity)
		return 0, err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("%w: %s %q", ErrNotFound, entity, ref)
	}
	return id, err
}

// AddSynonym adds a synonym. Machine-made synonyms (e.g. kk drafts) need a provider and stay unreviewed.
func (s *Store) AddSynonym(ctx context.Context, in SynonymInput, a Actor) (Synonym, error) {
	var out Synonym
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var e error
		out, e = addSynonymTx(ctx, tx, in, a)
		return e
	})
	return out, err
}

func addSynonymTx(ctx context.Context, tx pgx.Tx, in SynonymInput, a Actor) (Synonym, error) {
	var out Synonym
	table, fk, err := synTable(in.Entity)
	if err != nil {
		return out, err
	}
	in.Term = strings.TrimSpace(in.Term)
	in.Locale = strings.ToLower(strings.TrimSpace(in.Locale))
	if in.Term == "" || !IsLocale(in.Locale) {
		return out, fmt.Errorf("%w: term and locale (ru, kk, en) are required", ErrInvalidState)
	}
	if in.Kind == "" {
		in.Kind = "synonym"
	}
	if in.Method == "" {
		in.Method = "manual"
	}
	if in.Method == "machine" && in.Provider == "" {
		return out, fmt.Errorf("%w: machine synonyms need translation_provider", ErrInvalidState)
	}
	if in.Method == "machine" && in.Approved {
		return out, fmt.Errorf("%w: machine synonyms are approved by review, not at creation", ErrInvalidState)
	}
	if in.Source == "" {
		in.Source = "kaspigoods_core"
	}
	id, err := resolveSynEntity(ctx, tx, in.Entity, in.Ref)
	if err != nil {
		return out, err
	}
	review := "unreviewed"
	if in.Approved {
		review = "approved"
	}
	err = tx.QueryRow(ctx, fmt.Sprintf(`INSERT INTO %s (%s, locale, term, kind, translation_method, translation_provider, review_status,
		reviewed_by, reviewed_at, data_source_id, created_by)
		SELECT $1, $2, $3, $4, $5, nullif($6, ''), $7, CASE WHEN $7 = 'approved' THEN $9 END, CASE WHEN $7 = 'approved' THEN now() END,
		       s.id, $9 FROM data_sources s WHERE s.code = $8
		RETURNING id, %s, locale, term, kind, translation_method, translation_provider, review_status`, table, fk, fk),
		id, in.Locale, in.Term, in.Kind, in.Method, in.Provider, review, in.Source, actorName(a)).
		Scan(&out.ID, &out.EntityID, &out.Locale, &out.Term, &out.Kind, &out.Method, &out.Provider, &out.Review)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return out, ErrDuplicateSynonym
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return out, fmt.Errorf("%w: data source %q", ErrSourceNotFound, in.Source)
	}
	out.Source = in.Source
	return out, err
}

// ReviewSynonym approves or rejects a synonym; edit changes the term (becomes manual and approved).
func (s *Store) ReviewSynonym(ctx context.Context, entity string, id int64, action, term string, a Actor) error {
	table, _, err := synTable(entity)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var q string
		args := []any{id, actorName(a)}
		switch action {
		case "approve":
			q = `UPDATE %s SET review_status = 'approved', reviewed_by = $2, reviewed_at = now() WHERE id = $1`
		case "reject":
			q = `UPDATE %s SET review_status = 'rejected', reviewed_by = $2, reviewed_at = now() WHERE id = $1`
		case "edit":
			if strings.TrimSpace(term) == "" {
				return fmt.Errorf("%w: term required", ErrInvalidState)
			}
			q = `UPDATE %s SET term = $3, translation_method = 'manual', translation_provider = NULL, review_status = 'approved',
				reviewed_by = $2, reviewed_at = now() WHERE id = $1`
			args = append(args, strings.TrimSpace(term))
		default:
			return fmt.Errorf("%w: action must be approve, reject or edit", ErrInvalidState)
		}
		tag, err := tx.Exec(ctx, fmt.Sprintf(q, table), args...)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrDuplicateSynonym
		}
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// DeleteSynonym removes a synonym.
func (s *Store) DeleteSynonym(ctx context.Context, entity string, id int64, a Actor) error {
	table, _, err := synTable(entity)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id = $1`, table), id)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// SynonymImportResult summarises ImportSynonyms.
type SynonymImportResult struct {
	Read      int    `json:"read"`
	Inserted  int    `json:"inserted"`
	Duplicate int    `json:"duplicate"`
	Errors    int    `json:"errors"`
	Issues    Issues `json:"issues,omitempty"`
}

// ImportSynonyms reads a CSV with columns entity, ref, locale, term[, kind, translation_method, translation_provider]
// (entity: category | attribute | option). Existing synonyms are kept (duplicates counted). One transaction.
func (s *Store) ImportSynonyms(ctx context.Context, r io.Reader, source string, a Actor) (SynonymImportResult, error) {
	var res SynonymImportResult
	rows, err := readCSVRows(r)
	if err != nil {
		return res, err
	}
	head := map[string]int{}
	for i, h := range rows[0] {
		head[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, c := range []string{"entity", "ref", "locale", "term"} {
		if _, ok := head[c]; !ok {
			return res, fmt.Errorf("synonyms csv: column %q is required", c)
		}
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		for n, row := range rows[1:] {
			get := func(c string) string {
				if i, ok := head[c]; ok && i < len(row) {
					return strings.TrimSpace(row[i])
				}
				return ""
			}
			if strings.Join(row, "") == "" {
				continue
			}
			res.Read++
			in := SynonymInput{Entity: get("entity"), Ref: get("ref"), Locale: get("locale"), Term: get("term"), Kind: get("kind"),
				Method: get("translation_method"), Provider: get("translation_provider"), Source: source}
			// savepoint: a bad row does not abort the file
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			_, err = addSynonymTx(ctx, sp, in, a)
			switch {
			case err == nil:
				res.Inserted++
				if err := sp.Commit(ctx); err != nil {
					return err
				}
				continue
			case errors.Is(err, ErrDuplicateSynonym):
				res.Duplicate++
			default:
				res.Errors++
				res.Issues = append(res.Issues, Issue{Severity: Error, Code: "SYNONYM_INVALID", Line: n + 2, ExternalCode: in.Ref, Message: err.Error()})
			}
			if err := sp.Rollback(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// ExportSynonyms writes synonyms of an entity type as CSV (the ImportSynonyms format plus review_status).
func (s *Store) ExportSynonyms(ctx context.Context, w io.Writer, entity, locale, source string) (int, error) {
	rows, _, err := s.ListSynonyms(ctx, SynonymQuery{Entity: entity, Locale: locale, Source: source, Limit: 1000})
	if err != nil {
		return 0, err
	}
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"entity", "ref", "locale", "term", "kind", "translation_method", "translation_provider", "review_status", "source"})
	for _, r := range rows {
		_ = cw.Write([]string{entity, r.Ref, r.Locale, r.Term, r.Kind, r.Method, deref(r.Provider), r.Review, r.Source})
	}
	cw.Flush()
	return len(rows), cw.Error()
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
