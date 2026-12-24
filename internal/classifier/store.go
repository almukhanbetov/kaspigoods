package classifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store writes classifiers to PostgreSQL.
type Store struct {
	Pool *pgxpool.Pool
}

// SourceInfo describes a data source.
type SourceInfo struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	IsDemo    bool   `json:"is_demo"`
	Hierarchy bool   `json:"hierarchy"`
}

// ErrSourceNotFound is returned for an unknown data source code.
var ErrSourceNotFound = errors.New("data source not found")

// Source loads a data source by code.
func (s *Store) Source(ctx context.Context, code string) (SourceInfo, error) {
	var src SourceInfo
	err := s.Pool.QueryRow(ctx, `SELECT id, code, name, kind, is_demo, coalesce((config->>'hierarchy')::boolean, true)
		FROM data_sources WHERE code = $1`, code).
		Scan(&src.ID, &src.Code, &src.Name, &src.Kind, &src.IsDemo, &src.Hierarchy)
	if errors.Is(err, pgx.ErrNoRows) {
		return src, fmt.Errorf("%w: %q", ErrSourceNotFound, code)
	}
	return src, err
}

// EnsureFileSource creates a file_import (or demo) data source if it does not exist.
func (s *Store) EnsureFileSource(ctx context.Context, code, name string, demo bool, notes string) (SourceInfo, error) {
	kind := "file_import"
	if demo {
		kind = "demo"
	}
	if name == "" {
		name = code
	}
	// file sources start as development data with unknown terms (license_status not_stated) until an operator
	// records verified terms; demo sources are demo-only.
	scope, license := "development", "not_stated"
	if demo {
		scope, license = "demo", "not_required"
	}
	_, err := s.Pool.Exec(ctx, `INSERT INTO data_sources (code, name, kind, is_demo, is_authorized, license_notes, config, usage_scope, license_status)
		VALUES ($1, $2, $3, $4, true, nullif($5, ''), '{"hierarchy": true}', $6, $7) ON CONFLICT (code) DO NOTHING`,
		code, name, kind, demo, notes, scope, license)
	if err != nil {
		return SourceInfo{}, err
	}
	return s.Source(ctx, code)
}

// ImportOptions configures ImportNodes.
type ImportOptions struct {
	Source   string
	JobType  string // import_jobs.job_type: category_tree, kaspi_classifier, file_json, …
	InputRef string // file names or endpoint, stored in job params
	Actor    string
	// Full: the input is a complete snapshot — nodes missing from it are marked is_present_in_source = false.
	Full   bool
	DryRun bool
	Strict bool // abort on any error-level issue
	// Match runs automatic matching after the import.
	Match         bool
	MinSimilarity float64
	IncludeDemo   bool
	// Adopt creates internal categories for unmapped external nodes (see Adopt).
	Adopt     bool
	AdoptRoot string // internal category code to attach external roots to (default: tree root)
	BatchSize int
	// Confirmation method for source_volume_snapshots: api_full_list or file_manifest.
	VolumeMethod string
}

// ImportResult summarises an import job.
type ImportResult struct {
	JobID        int64          `json:"job_id"`
	Status       string         `json:"status"`
	DryRun       bool           `json:"dry_run"`
	Source       string         `json:"source"`
	Read         int            `json:"read"`
	Accepted     int            `json:"accepted"`
	Rejected     int            `json:"rejected"`
	Inserted     int            `json:"inserted"`
	Updated      int            `json:"updated"`
	Unchanged    int            `json:"unchanged"`
	MarkedAbsent int            `json:"marked_absent"`
	Proposals    int            `json:"proposals"`
	Adopt        *AdoptResult   `json:"adopt,omitempty"`
	Errors       int            `json:"errors"`
	Warnings     int            `json:"warnings"`
	IssueCodes   map[string]int `json:"issue_codes"`
	DurationMS   int64          `json:"duration_ms"`
	Issues       Issues         `json:"-"`
}

// ErrImportRunning is returned when another non-dry-run import of the same source and type is active.
var ErrImportRunning = errors.New("another import of this source is already running")

// ImportNodes validates nodes and stores them as external_categories of the source, inside one transaction.
// In dry-run mode the transaction is rolled back; the job, its statistics and issues are kept.
func (s *Store) ImportNodes(ctx context.Context, nodes []Node, parseIssues Issues, opt ImportOptions) (ImportResult, error) {
	started := time.Now()
	if opt.BatchSize <= 0 {
		opt.BatchSize = 1000
	}
	if opt.JobType == "" {
		opt.JobType = "category_tree"
	}
	if opt.Actor == "" {
		opt.Actor = "importer"
	}
	if opt.MinSimilarity <= 0 {
		opt.MinSimilarity = 0.45
	}
	res := ImportResult{DryRun: opt.DryRun, Source: opt.Source, Read: len(nodes)}
	src, err := s.Source(ctx, opt.Source)
	if err != nil {
		return res, err
	}

	params, _ := json.Marshal(map[string]any{"input": opt.InputRef, "full": opt.Full, "match": opt.Match,
		"adopt": opt.Adopt, "adopt_root": opt.AdoptRoot, "strict": opt.Strict})
	err = s.Pool.QueryRow(ctx, `INSERT INTO import_jobs (data_source_id, job_type, status, is_dry_run, params, triggered_by, started_at, heartbeat_at)
		VALUES ($1, $2, 'running', $3, $4, $5, now(), now()) RETURNING id`,
		src.ID, opt.JobType, opt.DryRun, params, opt.Actor).Scan(&res.JobID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "import_jobs_one_active" {
		return res, ErrImportRunning
	}
	if err != nil {
		return res, err
	}

	issues := append(Issues{}, parseIssues...)
	runErr := s.runImport(ctx, src, nodes, opt, &res, &issues)
	res.Issues = issues
	res.Errors = issues.Count(Error) + issues.Count(Fatal)
	res.Warnings = issues.Count(Warning)
	res.IssueCodes = issues.ByCode()
	switch {
	case runErr != nil:
		res.Status = "failed"
	case res.Errors > 0:
		res.Status = "partially_succeeded"
	default:
		res.Status = "succeeded"
	}
	res.DurationMS = time.Since(started).Milliseconds()
	if ferr := s.finishJob(context.WithoutCancel(ctx), res, runErr); ferr != nil && runErr == nil {
		runErr = ferr
	}
	return res, runErr
}

func (s *Store) runImport(ctx context.Context, src SourceInfo, nodes []Node, opt ImportOptions, res *ImportResult, issues *Issues) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, `SELECT set_config('kaspigoods.actor_type', 'import', true),
		set_config('kaspigoods.actor_id', $1, true), set_config('kaspigoods.import_job_id', $2, true)`,
		opt.Actor, strconv.FormatInt(res.JobID, 10)); err != nil {
		return err
	}

	known, err := loadKnown(ctx, tx, src.ID)
	if err != nil {
		return err
	}
	accepted, vIssues := Validate(nodes, ValidateOptions{Known: known})
	*issues = append(*issues, vIssues...)
	res.Accepted = len(accepted)
	res.Rejected = len(nodes) - len(accepted)
	if opt.Strict && issues.Count(Error)+issues.Count(Fatal) > 0 {
		return fmt.Errorf("strict mode: %d error(s) in source, nothing imported", issues.Count(Error)+issues.Count(Fatal))
	}
	if len(accepted) == 0 && len(nodes) > 0 {
		return errors.New("no valid categories in source")
	}

	for seq, start := 0, 0; start < len(accepted); seq, start = seq+1, start+opt.BatchSize {
		end := min(start+opt.BatchSize, len(accepted))
		ins, upd, unch, err := upsertBatch(ctx, tx, src.ID, res.JobID, seq, accepted[start:end])
		if err != nil {
			return fmt.Errorf("batch %d: %w", seq, err)
		}
		res.Inserted += ins
		res.Updated += upd
		res.Unchanged += unch
	}

	if err := recomputeExternalTree(ctx, tx, src.ID); err != nil {
		return err
	}

	if opt.Full {
		seen := make([]string, 0, len(nodes))
		for _, n := range nodes { // rejected codes count as seen: they are present in the source
			if n.Code != "" {
				seen = append(seen, n.Code)
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE external_categories SET is_present_in_source = false
			WHERE data_source_id = $1 AND is_present_in_source AND NOT (external_code = ANY($2))`, src.ID, seen)
		if err != nil {
			return err
		}
		res.MarkedAbsent = int(tag.RowsAffected())
		if _, err := tx.Exec(ctx, `UPDATE category_external_mappings m SET is_present_in_source = e.is_present_in_source
			FROM external_categories e
			WHERE e.data_source_id = $1 AND m.data_source_id = e.data_source_id AND m.external_code = e.external_code
			  AND m.is_present_in_source IS DISTINCT FROM e.is_present_in_source`, src.ID); err != nil {
			return err
		}
		method := opt.VolumeMethod
		if method == "" {
			method = "file_manifest"
		}
		ev, _ := json.Marshal(map[string]any{"input": opt.InputRef, "read": len(nodes), "accepted": len(accepted)})
		if _, err := tx.Exec(ctx, `INSERT INTO source_volume_snapshots (data_source_id, entity_type, expected_count, confirmation_method, evidence, import_job_id)
			VALUES ($1, 'category', $2, $3, $4, $5)`, src.ID, len(nodes), method, ev, res.JobID); err != nil {
			return err
		}
	}

	if opt.Match {
		if res.Proposals, err = matchTx(ctx, tx, src.ID, opt.MinSimilarity, opt.IncludeDemo); err != nil {
			return fmt.Errorf("match: %w", err)
		}
	}
	if opt.Adopt {
		ar, aIssues, err := adoptTx(ctx, tx, src, AdoptOptions{Root: opt.AdoptRoot, Actor: "import:job-" + strconv.FormatInt(res.JobID, 10)})
		if err != nil {
			return fmt.Errorf("adopt: %w", err)
		}
		res.Adopt = &ar
		*issues = append(*issues, aIssues...)
	}
	if opt.DryRun {
		return nil // deferred rollback
	}
	return tx.Commit(ctx)
}

func loadKnown(ctx context.Context, tx pgx.Tx, srcID int64) (map[string]KnownNode, error) {
	rows, err := tx.Query(ctx, `SELECT external_code, level, path_codes FROM external_categories WHERE data_source_id = $1`, srcID)
	if err != nil {
		return nil, err
	}
	known := map[string]KnownNode{}
	for rows.Next() {
		var code string
		var k KnownNode
		if err := rows.Scan(&code, &k.Level, &k.PathCodes); err != nil {
			return nil, err
		}
		known[code] = k
	}
	return known, rows.Err()
}

type batchRow struct {
	Code   string            `json:"code"`
	Parent *string           `json:"parent"`
	Names  map[string]string `json:"names"`
	Path   []string          `json:"path"`
	Level  int               `json:"level"`
	Leaf   bool              `json:"is_leaf"`
	Sort   int               `json:"sort"`
	Extra  map[string]any    `json:"extra"`
	SHA    string            `json:"sha"`
}

// payloadHash is the SHA-256 of the canonical node (code, parent, names, sort order, extra).
func payloadHash(n Node) ([]byte, []byte) {
	p := map[string]any{"code": n.Code, "parent_code": n.ParentCode, "names": n.Names, "sort_order": n.SortOrder}
	if len(n.Extra) > 0 {
		p["extra"] = n.Extra
	}
	b, _ := json.Marshal(p) // map keys are sorted: canonical
	h := sha256.Sum256(b)
	return b, h[:]
}

func upsertBatch(ctx context.Context, tx pgx.Tx, srcID, jobID int64, seq int, nodes []Node) (ins, upd, unch int, err error) {
	var batchID int64
	if err = tx.QueryRow(ctx, `INSERT INTO import_batches (import_job_id, stage, seq, status, attempt, records_total, started_at)
		VALUES ($1, 'category_tree', $2, 'running', 1, $3, now()) RETURNING id`, jobID, seq, len(nodes)).Scan(&batchID); err != nil {
		return
	}
	rows := make([]batchRow, len(nodes))
	raw := make([]map[string]any, len(nodes))
	for i, n := range nodes {
		payload, sum := payloadHash(n)
		var parent *string
		if n.ParentCode != "" {
			p := n.ParentCode
			parent = &p
		}
		extra := n.Extra
		if extra == nil {
			extra = map[string]any{}
		}
		rows[i] = batchRow{Code: n.Code, Parent: parent, Names: n.Names, Path: n.PathCodes, Level: n.Level,
			Leaf: n.IsLeaf, Sort: n.SortOrder, Extra: extra, SHA: hex.EncodeToString(sum)}
		raw[i] = map[string]any{"code": n.Code, "payload": json.RawMessage(payload), "sha": hex.EncodeToString(sum)}
	}
	rowsJSON, _ := json.Marshal(rows)
	rawJSON, _ := json.Marshal(raw)

	// raw records (dedup by payload hash: an unchanged record is not stored twice)
	if _, err = tx.Exec(ctx, `INSERT INTO raw_import_records (data_source_id, import_job_id, import_batch_id, entity_type,
			external_key, payload, payload_sha256, process_status, processed_at)
		SELECT $1, $2, $3, 'category', r.code, r.payload, decode(r.sha, 'hex'), 'processed', now()
		FROM jsonb_to_recordset($4::jsonb) AS r(code text, payload jsonb, sha text)
		ON CONFLICT (data_source_id, entity_type, external_key, payload_sha256) DO NOTHING`,
		srcID, jobID, batchID, rawJSON); err != nil {
		return
	}

	err = tx.QueryRow(ctx, `
	WITH input AS (
	  SELECT r.*, x.id AS raw_id
	  FROM jsonb_to_recordset($2::jsonb) AS r(code text, parent text, names jsonb, path text[], level int,
	       is_leaf boolean, sort int, extra jsonb, sha text)
	  LEFT JOIN raw_import_records x ON x.data_source_id = $1 AND x.entity_type = 'category'
	       AND x.external_key = r.code AND x.payload_sha256 = decode(r.sha, 'hex')
	), up AS (
	  INSERT INTO external_categories AS e (data_source_id, external_code, parent_code, names, path_codes, level, is_leaf,
	         sort_order, extra, payload_sha256, raw_import_record_id, last_import_job_id)
	  SELECT $1, code, parent, names, path, level, is_leaf, sort, extra, decode(sha, 'hex'), raw_id, $3 FROM input
	  ON CONFLICT (data_source_id, external_code) DO UPDATE SET
	    parent_code = EXCLUDED.parent_code, names = EXCLUDED.names, path_codes = EXCLUDED.path_codes,
	    level = EXCLUDED.level, is_leaf = EXCLUDED.is_leaf, sort_order = EXCLUDED.sort_order, extra = EXCLUDED.extra,
	    payload_sha256 = EXCLUDED.payload_sha256, raw_import_record_id = EXCLUDED.raw_import_record_id,
	    last_import_job_id = EXCLUDED.last_import_job_id, is_present_in_source = true, last_seen_at = now()
	  WHERE e.payload_sha256 IS DISTINCT FROM EXCLUDED.payload_sha256 OR NOT e.is_present_in_source
	  RETURNING (xmax = 0) AS inserted
	), seen AS (
	  UPDATE external_categories e SET last_seen_at = now(), last_import_job_id = $3
	  FROM input i
	  WHERE e.data_source_id = $1 AND e.external_code = i.code AND e.payload_sha256 = decode(i.sha, 'hex')
	    AND e.is_present_in_source
	  RETURNING 1
	)
	SELECT (SELECT count(*) FILTER (WHERE inserted) FROM up), (SELECT count(*) FILTER (WHERE NOT inserted) FROM up),
	       (SELECT count(*) FROM seen)`, srcID, rowsJSON, jobID).Scan(&ins, &upd, &unch)
	if err != nil {
		return
	}
	_, err = tx.Exec(ctx, `UPDATE import_batches SET status = 'succeeded', finished_at = now(),
		records_inserted = $2, records_updated = $3, records_unchanged = $4 WHERE id = $1`, batchID, ins, upd, unch)
	return
}

// recomputeExternalTree makes level, path_codes and is_leaf of the source authoritative from parent links
// (a partial import may move a node whose descendants are not in the input).
func recomputeExternalTree(ctx context.Context, tx pgx.Tx, srcID int64) error {
	_, err := tx.Exec(ctx, `
	WITH RECURSIVE t AS (
	  SELECT external_code, ARRAY[external_code] AS path, 0 AS lvl
	  FROM external_categories WHERE data_source_id = $1 AND parent_code IS NULL
	  UNION ALL
	  SELECT e.external_code, t.path || e.external_code, t.lvl + 1
	  FROM external_categories e JOIN t ON e.data_source_id = $1 AND e.parent_code = t.external_code
	), calc AS (
	  SELECT t.external_code, t.path, t.lvl,
	         NOT EXISTS (SELECT 1 FROM external_categories ch
	                     WHERE ch.data_source_id = $1 AND ch.parent_code = t.external_code AND ch.is_present_in_source) AS leaf
	  FROM t
	)
	UPDATE external_categories e SET path_codes = c.path, level = c.lvl, is_leaf = c.leaf
	FROM calc c
	WHERE e.data_source_id = $1 AND e.external_code = c.external_code
	  AND (e.path_codes IS DISTINCT FROM c.path OR e.level <> c.lvl OR e.is_leaf <> c.leaf)`, srcID)
	return err
}

// ImportTreeTx stores nodes as external categories of the source inside the caller's transaction and, when match is
// set, proposes mappings to internal categories. Used by importers whose files carry category paths (products).
func ImportTreeTx(ctx context.Context, tx pgx.Tx, srcID, jobID int64, nodes []Node, match bool) (proposals int, issues Issues, err error) {
	known, err := loadKnown(ctx, tx, srcID)
	if err != nil {
		return 0, nil, err
	}
	accepted, issues := Validate(nodes, ValidateOptions{Known: known})
	if len(accepted) == 0 {
		return 0, issues, nil
	}
	if _, _, _, err = upsertBatch(ctx, tx, srcID, jobID, 0, accepted); err != nil {
		return 0, issues, err
	}
	if err = recomputeExternalTree(ctx, tx, srcID); err != nil {
		return 0, issues, err
	}
	if match {
		proposals, err = matchTx(ctx, tx, srcID, 0.45, false)
	}
	return proposals, issues, err
}

// FinishJob stores the final status, statistics and issues of a job started by another importer package.
func (s *Store) FinishJob(ctx context.Context, jobID int64, status string, result any, issues Issues, runErr error, stage, entity string) error {
	return s.finishJobRecord(ctx, jobID, status, result, issues, runErr, stage, entity)
}

func matchTx(ctx context.Context, tx pgx.Tx, srcID int64, minSim float64, includeDemo bool) (int, error) {
	var n, syn int
	if err := tx.QueryRow(ctx, `SELECT catalog_match_external_categories($1, $2::real, 3, $3)`, srcID, minSim, includeDemo).Scan(&n); err != nil {
		return 0, err
	}
	// the synonyms dictionary adds proposals that names alone do not find («Мобильные телефоны» ↔ «Смартфоны»)
	err := tx.QueryRow(ctx, `SELECT catalog_match_category_synonyms($1, $2)`, srcID, includeDemo).Scan(&syn)
	return n + syn, err
}

// Match runs automatic matching for a source in its own transaction.
func (s *Store) Match(ctx context.Context, source string, minSim float64, includeDemo bool) (int, error) {
	src, err := s.Source(ctx, source)
	if err != nil {
		return 0, err
	}
	if minSim <= 0 {
		minSim = 0.45
	}
	var n int
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var e error
		n, e = matchTx(ctx, tx, src.ID, minSim, includeDemo)
		return e
	})
	return n, err
}

func (s *Store) finishJob(ctx context.Context, res ImportResult, runErr error) error {
	return s.finishJobRecord(ctx, res.JobID, res.Status, res, res.Issues, runErr, "category_tree", "category")
}

// finishJobRecord stores the final status, statistics and issues (import_errors) of a job.
func (s *Store) finishJobRecord(ctx context.Context, jobID int64, status string, result any, issues Issues, runErr error, stage, entity string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		stats, _ := json.Marshal(result)
		var msg *string
		if runErr != nil {
			m := runErr.Error()
			msg = &m
		}
		if _, err := tx.Exec(ctx, `UPDATE import_jobs SET status = $2, stats = $3, error_message = $4, finished_at = now(),
			heartbeat_at = now() WHERE id = $1`, jobID, status, stats, msg); err != nil {
			return err
		}
		if len(issues) == 0 {
			return nil
		}
		type row struct {
			Severity string `json:"severity"`
			Code     string `json:"code"`
			Message  string `json:"message"`
			Ext      string `json:"ext"`
			Line     int    `json:"line"`
			Field    string `json:"field"`
			Value    string `json:"value"`
		}
		rows := make([]row, 0, len(issues))
		for _, i := range issues {
			rows = append(rows, row{string(i.Severity), i.Code, i.Message, i.ExternalCode, i.Line, i.Field, i.Value})
		}
		sort.SliceStable(rows, func(a, b int) bool { return rows[a].Line < rows[b].Line })
		b, _ := json.Marshal(rows)
		_, err := tx.Exec(ctx, `INSERT INTO import_errors (import_job_id, stage, severity, error_code, message, entity_type, external_key, details)
			SELECT $1, $3, r.severity, r.code, r.message, $4, nullif(r.ext, ''),
			       jsonb_strip_nulls(jsonb_build_object('line', nullif(r.line, 0), 'field', nullif(r.field, ''), 'value', nullif(r.value, '')))
			FROM jsonb_to_recordset($2::jsonb) AS r(severity text, code text, message text, ext text, line int, field text, value text)`, jobID, b, stage, entity)
		return err
	})
}
