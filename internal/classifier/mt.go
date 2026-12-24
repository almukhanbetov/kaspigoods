package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"kaspigoods/internal/translate"
)

// Translatable entities: translation table, key column, entity table.
var translationTables = map[string]struct{ table, fk, entity, ref string }{
	"category":  {"category_translations", "category_id", "categories", "x.code"},
	"attribute": {"attribute_translations", "attribute_id", "attributes", "x.code"},
	"option": {"attribute_option_translations", "option_id", "attribute_options",
		"(SELECT a.code FROM attributes a WHERE a.id = x.attribute_id) || '|' || x.code"},
	"group": {"attribute_group_translations", "group_id", "attribute_groups", "x.code"},
}

// TranslationEntities lists entities supported by machine translation and review.
var TranslationEntities = []string{"category", "attribute", "option", "group"}

func trTable(entity string) (struct{ table, fk, entity, ref string }, error) {
	t, ok := translationTables[entity]
	if !ok {
		return t, fmt.Errorf("%w: entity must be one of %s", ErrInvalidState, strings.Join(TranslationEntities, ", "))
	}
	return t, nil
}

// MTOptions configures MachineTranslate.
type MTOptions struct {
	Entities    []string // default: all
	From        string   // default ru
	To          string   // default kk
	RootID      int64    // categories: only this subtree
	Source      string   // only entities of this data source
	IncludeDemo bool
	Limit       int // per entity, default 1000
	DryRun      bool
	Actor       string
}

// MTCount is the result for one entity type.
type MTCount struct {
	Candidates int `json:"candidates"`
	Requests   int `json:"requests"`
	Inserted   int `json:"inserted"`
	Skipped    int `json:"skipped_existing"`
}

// MTResult summarises a machine translation run.
type MTResult struct {
	JobID    int64              `json:"job_id,omitempty"`
	Provider string             `json:"provider"`
	From     string             `json:"from"`
	To       string             `json:"to"`
	DryRun   bool               `json:"dry_run"`
	Entities map[string]MTCount `json:"entities"`
	Status   string             `json:"status"`
}

// MachineTranslate fills missing translations (default ru → kk) with a machine provider. Results are stored as
// translation_method = machine, translation_provider, translated_from, review_status = unreviewed; existing
// translations of any kind are never overwritten. In dry-run mode only candidates are counted (no provider needed).
func (s *Store) MachineTranslate(ctx context.Context, p translate.Provider, opt MTOptions) (MTResult, error) {
	if opt.From == "" {
		opt.From = "ru"
	}
	if opt.To == "" {
		opt.To = "kk"
	}
	if !IsLocale(opt.From) || !IsLocale(opt.To) || opt.From == opt.To {
		return MTResult{}, fmt.Errorf("%w: from/to must be different locales of ru, kk, en", ErrInvalidState)
	}
	if len(opt.Entities) == 0 {
		opt.Entities = TranslationEntities
	}
	if opt.Limit <= 0 {
		opt.Limit = 1000
	}
	if opt.Actor == "" {
		opt.Actor = "importer"
	}
	res := MTResult{From: opt.From, To: opt.To, DryRun: opt.DryRun, Entities: map[string]MTCount{}, Status: "succeeded"}
	if !opt.DryRun {
		if p == nil {
			return res, translate.ErrNotConfigured
		}
		res.Provider = p.Name()
		params, _ := json.Marshal(map[string]any{"from": opt.From, "to": opt.To, "entities": opt.Entities, "provider": p.Name(),
			"root_id": opt.RootID, "source": opt.Source})
		if err := s.Pool.QueryRow(ctx, `INSERT INTO import_jobs (data_source_id, job_type, status, params, triggered_by, started_at, heartbeat_at)
			SELECT id, 'machine_translation', 'running', $1, $2, now(), now() FROM data_sources WHERE code = 'system' RETURNING id`,
			params, opt.Actor).Scan(&res.JobID); err != nil {
			return res, err
		}
	}
	var runErr error
	for _, e := range opt.Entities {
		c, err := s.translateEntity(ctx, p, e, opt)
		res.Entities[e] = c
		if err != nil {
			runErr = fmt.Errorf("%s: %w", e, err)
			break
		}
	}
	if runErr != nil {
		res.Status = "failed"
	}
	if res.JobID != 0 {
		stats, _ := json.Marshal(res)
		var msg *string
		if runErr != nil {
			m := runErr.Error()
			msg = &m
		}
		_, _ = s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE import_jobs SET status = $2, stats = $3, error_message = $4,
			finished_at = now(), heartbeat_at = now() WHERE id = $1`, res.JobID, res.Status, stats, msg)
	}
	return res, runErr
}

func (s *Store) translateEntity(ctx context.Context, p translate.Provider, entity string, opt MTOptions) (MTCount, error) {
	var c MTCount
	t, err := trTable(entity)
	if err != nil {
		return c, err
	}
	scope := "$5::bigint IS NOT NULL" // keeps $5 typed for every entity
	if entity == "category" {
		scope = "($5::bigint = 0 OR x.id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $5))"
	}
	base := fmt.Sprintf(`SELECT t.%[2]s, t.name FROM %[1]s t JOIN %[3]s x ON x.id = t.%[2]s JOIN data_sources s ON s.id = x.data_source_id
		WHERE t.locale = $1 AND t.review_status <> 'rejected' AND ($3 OR NOT s.is_demo) AND ($4 = '' OR s.code = $4) AND %[4]s
		  AND NOT EXISTS (SELECT 1 FROM %[1]s t2 WHERE t2.%[2]s = t.%[2]s AND t2.locale = $2)`, t.table, t.fk, t.entity, scope)
	if opt.DryRun { // count everything that is missing, not only one batch
		err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM (`+base+`) x`, opt.From, opt.To, opt.IncludeDemo, opt.Source, opt.RootID).Scan(&c.Candidates)
		return c, err
	}
	rows, err := s.Pool.Query(ctx, base+fmt.Sprintf(` ORDER BY t.%s LIMIT $6`, t.fk), opt.From, opt.To, opt.IncludeDemo, opt.Source, opt.RootID, opt.Limit)
	if err != nil {
		return c, err
	}
	type item struct {
		ID   int64
		Text string
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (item, error) {
		var i item
		err := r.Scan(&i.ID, &i.Text)
		return i, err
	})
	if err != nil {
		return c, err
	}
	c.Candidates = len(items)
	if len(items) == 0 {
		return c, nil
	}
	// identical source texts are translated once
	uniq := []string{}
	pos := map[string]int{}
	for _, i := range items {
		if _, ok := pos[i.Text]; !ok {
			pos[i.Text] = len(uniq)
			uniq = append(uniq, i.Text)
		}
	}
	out := make([]string, len(uniq))
	for start := 0; start < len(uniq); start += p.MaxBatch() {
		end := min(start+p.MaxBatch(), len(uniq))
		tr, err := p.Translate(ctx, uniq[start:end], opt.From, opt.To)
		c.Requests++
		if err != nil {
			return c, err
		}
		copy(out[start:end], tr)
	}
	type row struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	payload := make([]row, 0, len(items))
	for _, i := range items {
		if n := strings.TrimSpace(out[pos[i.Text]]); n != "" {
			payload = append(payload, row{i.ID, n})
		}
	}
	b, _ := json.Marshal(payload)
	extraCols, extraVals := "", ""
	if entity == "category" {
		extraCols, extraVals = ", data_source_id", ", (SELECT data_source_id FROM categories WHERE id = r.id)"
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, Actor{Type: "system", ID: "machine_translation:" + p.Name()}); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s (%s, locale, name, translation_method, translation_provider, translated_from%s)
			SELECT r.id, $2, r.name, 'machine', $3, $4%s FROM jsonb_to_recordset($1::jsonb) AS r(id bigint, name text)
			ON CONFLICT DO NOTHING`, t.table, t.fk, extraCols, extraVals), b, opt.To, p.Name(), opt.From)
		c.Inserted = int(tag.RowsAffected())
		return err
	})
	c.Skipped = len(items) - c.Inserted
	return c, err
}

// TranslationItem is a translation in the review queue.
type TranslationItem struct {
	Entity     string     `json:"entity"`
	EntityID   int64      `json:"entity_id"`
	Ref        string     `json:"ref"`
	Locale     string     `json:"locale"`
	Name       string     `json:"name"`
	SourceText *string    `json:"source_text"`
	From       *string    `json:"translated_from"`
	Method     string     `json:"translation_method"`
	Provider   *string    `json:"translation_provider"`
	Review     string     `json:"review_status"`
	ReviewedBy *string    `json:"reviewed_by,omitempty"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
}

// TranslationQuery filters the translation review queue.
type TranslationQuery struct {
	Entity string
	Locale string
	Method string // default: machine
	Review string // default: unreviewed
	Limit  int
	Offset int
}

// Translations lists translations for review (default: unreviewed machine translations).
func (s *Store) Translations(ctx context.Context, q TranslationQuery) ([]TranslationItem, int, error) {
	t, err := trTable(q.Entity)
	if err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	if q.Review == "" {
		q.Review = "unreviewed"
	}
	if q.Method == "" {
		q.Method = "machine"
	}
	where := fmt.Sprintf(` FROM %s t JOIN %s x ON x.id = t.%s
		WHERE ($1 = '' OR t.locale = $1) AND ($2 = 'any' OR t.translation_method = $2) AND ($3 = 'any' OR t.review_status = $3)`,
		t.table, t.entity, t.fk)
	args := []any{q.Locale, q.Method, q.Review}
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*)`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`SELECT t.%[1]s, %[2]s, t.locale, t.name,
		(SELECT f.name FROM %[3]s f WHERE f.%[1]s = t.%[1]s AND f.locale = coalesce(t.translated_from, 'ru') AND f.locale <> t.locale),
		t.translated_from, t.translation_method, t.translation_provider, t.review_status, t.reviewed_by, t.reviewed_at`, t.fk, t.ref, t.table)+
		where+fmt.Sprintf(` ORDER BY t.%s, t.locale LIMIT $4 OFFSET $5`, t.fk), append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TranslationItem, error) {
		i := TranslationItem{Entity: q.Entity}
		err := r.Scan(&i.EntityID, &i.Ref, &i.Locale, &i.Name, &i.SourceText, &i.From, &i.Method, &i.Provider, &i.Review,
			&i.ReviewedBy, &i.ReviewedAt)
		return i, err
	})
	return out, total, err
}

// ReviewTranslation approves or rejects a translation, or replaces it with an operator's text (edit: becomes
// manual and approved).
func (s *Store) ReviewTranslation(ctx context.Context, entity string, id int64, locale, action, name string, a Actor) error {
	t, err := trTable(entity)
	if err != nil {
		return err
	}
	var q string
	args := []any{id, locale, actorName(a)}
	switch action {
	case "approve":
		q = `UPDATE %s SET review_status = 'approved', reviewed_by = $3, reviewed_at = now() WHERE %s = $1 AND locale = $2`
	case "reject":
		q = `UPDATE %s SET review_status = 'rejected', reviewed_by = $3, reviewed_at = now() WHERE %s = $1 AND locale = $2`
	case "edit":
		name = strings.Join(strings.Fields(name), " ")
		if name == "" {
			return fmt.Errorf("%w: name required", ErrInvalidState)
		}
		q = `UPDATE %s SET name = $4, translation_method = 'manual', translation_provider = NULL, review_status = 'approved',
			reviewed_by = $3, reviewed_at = now() WHERE %s = $1 AND locale = $2`
		args = append(args, name)
	default:
		return fmt.Errorf("%w: action must be approve, reject or edit", ErrInvalidState)
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, fmt.Sprintf(q, t.table, t.fk), args...)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// ImportEntityTranslations reads a CSV (ref, name_<locale>) for attributes, options («<attribute>|<option>») or
// groups and stores translations with the same rules as ImportTranslations: names from the source and approved
// translations are never overwritten, a machine translation never replaces a manual one; all stay unreviewed.
func (s *Store) ImportEntityTranslations(ctx context.Context, r io.Reader, entity string, opt TranslationImport) (TranslationResult, error) {
	var res TranslationResult
	t, err := trTable(entity)
	if err != nil {
		return res, err
	}
	if entity == "category" {
		return s.ImportTranslations(ctx, r, opt)
	}
	if !IsLocale(opt.Locale) {
		return res, fmt.Errorf("unsupported locale %q", opt.Locale)
	}
	if opt.From == "" {
		opt.From = "ru"
	}
	if opt.Method != "manual" && opt.Method != "machine" {
		return res, fmt.Errorf("%w: method must be manual or machine", ErrInvalidState)
	}
	if opt.Method == "machine" && strings.TrimSpace(opt.Provider) == "" {
		return res, fmt.Errorf("%w: machine translations require a provider name", ErrInvalidState)
	}
	rows, err := readCSVRows(r)
	if err != nil {
		return res, err
	}
	head := map[string]int{}
	for i, h := range rows[0] {
		head[strings.ToLower(strings.TrimSpace(h))] = i
	}
	refCol, ok := head["ref"]
	nameCol, ok2 := head["name_"+opt.Locale]
	if !ok || !ok2 {
		return res, fmt.Errorf("columns ref and name_%s are required", opt.Locale)
	}
	type row struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	var in []row
	for _, rec := range rows[1:] {
		get := func(i int) string {
			if i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		name := strings.Join(strings.Fields(get(nameCol)), " ")
		if name == "" {
			res.Empty++
			continue
		}
		var id int64
		if entity == "group" {
			err = s.Pool.QueryRow(ctx, `SELECT id FROM attribute_groups WHERE code = $1`, get(refCol)).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				err = ErrNotFound
			}
		} else {
			id, err = resolveSynEntity(ctx, s.Pool, entity, get(refCol))
		}
		if errors.Is(err, ErrNotFound) {
			res.Unknown++
			res.Conflicts = append(res.Conflicts, "unknown "+entity+": "+get(refCol))
			continue
		}
		if err != nil {
			return res, err
		}
		in = append(in, row{id, name})
	}
	b, _ := json.Marshal(in)
	var provider *string
	if opt.Method == "machine" {
		provider = &opt.Provider
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, opt.Actor); err != nil {
			return err
		}
		return tx.QueryRow(ctx, fmt.Sprintf(`
		WITH input AS (SELECT * FROM jsonb_to_recordset($1::jsonb) AS r(id bigint, name text)),
		up AS (
		  INSERT INTO %[1]s AS t (%[2]s, locale, name, translation_method, translation_provider, translated_from)
		  SELECT id, $2, name, $3, $4, $5 FROM input
		  ON CONFLICT (%[2]s, locale) DO UPDATE SET name = EXCLUDED.name, translation_method = EXCLUDED.translation_method,
		    translation_provider = EXCLUDED.translation_provider, translated_from = EXCLUDED.translated_from,
		    review_status = 'unreviewed', reviewed_by = NULL, reviewed_at = NULL
		  WHERE t.translation_method <> 'source' AND t.review_status <> 'approved'
		    AND NOT (t.translation_method = 'manual' AND EXCLUDED.translation_method = 'machine')
		    AND t.name IS DISTINCT FROM EXCLUDED.name
		  RETURNING (xmax = 0) AS inserted
		)
		SELECT (SELECT count(*) FILTER (WHERE inserted) FROM up), (SELECT count(*) FILTER (WHERE NOT inserted) FROM up),
		       (SELECT count(*) FROM input) - (SELECT count(*) FROM up)`, t.table, t.fk),
			b, opt.Locale, opt.Method, provider, opt.From).Scan(&res.Inserted, &res.Updated, &res.Kept)
	})
	return res, err
}
