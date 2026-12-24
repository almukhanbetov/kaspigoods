package classifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// AttrImportOptions configures ImportAttributes.
type AttrImportOptions struct {
	Source string
	// CategorySource: data source of the categories the bindings refer to (default: AttributeSet.CategorySource,
	// then Source).
	CategorySource string
	JobType        string
	InputRef       string
	Actor          string
	// Full: the input is the complete attribute list of the source; attributes, values and bindings
	// missing from it are marked is_present_in_source = false (proposed category bindings are withdrawn).
	Full          bool
	DryRun        bool
	Strict        bool
	Match         bool
	MinSimilarity float64
	IncludeDemo   bool
	// Adopt creates internal attributes (status proposed) for external attributes without a good match.
	Adopt bool
	// OptionsPolicy of adopted reference attributes: closed (default for files) or recommended (Kaspi).
	OptionsPolicy string
	// Bind synchronises category_attributes from bindings (status proposed); implied by Adopt.
	Bind bool
}

// AttrImportResult summarises an attribute import job.
type AttrImportResult struct {
	JobID           int64            `json:"job_id"`
	Status          string           `json:"status"`
	DryRun          bool             `json:"dry_run"`
	Source          string           `json:"source"`
	CategorySource  string           `json:"category_source"`
	Read            int              `json:"read"`
	Accepted        int              `json:"accepted"`
	Rejected        int              `json:"rejected"`
	Inserted        int              `json:"inserted"`
	Updated         int              `json:"updated"`
	Unchanged       int              `json:"unchanged"`
	MarkedAbsent    int              `json:"marked_absent"`
	Values          int              `json:"values"`
	ValuesAbsent    int              `json:"values_marked_absent"`
	Bindings        int              `json:"bindings"`
	BindingsAbsent  int              `json:"bindings_marked_absent"`
	UnitsResolved   int              `json:"units_resolved"`
	UnitsUnresolved int              `json:"units_unresolved"`
	Proposals       int              `json:"proposals"`
	ValueMatches    int              `json:"value_matches"`
	Adopt           *AttrAdoptResult `json:"adopt,omitempty"`
	Bind            *BindResult      `json:"bind,omitempty"`
	Errors          int              `json:"errors"`
	Warnings        int              `json:"warnings"`
	IssueCodes      map[string]int   `json:"issue_codes"`
	DurationMS      int64            `json:"duration_ms"`
	Issues          Issues           `json:"-"`
}

// ImportAttributes validates an attribute set and stores it as external_attributes, external_attribute_values
// and external_attribute_bindings of the source in one transaction; optionally matches, adopts and binds.
func (s *Store) ImportAttributes(ctx context.Context, set AttributeSet, parseIssues Issues, opt AttrImportOptions) (AttrImportResult, error) {
	started := time.Now()
	if opt.JobType == "" {
		opt.JobType = "file_json"
	}
	if opt.Actor == "" {
		opt.Actor = "importer"
	}
	if opt.MinSimilarity <= 0 {
		opt.MinSimilarity = 0.5
	}
	res := AttrImportResult{DryRun: opt.DryRun, Source: opt.Source, Read: len(set.Attributes)}
	src, err := s.Source(ctx, opt.Source)
	if err != nil {
		return res, err
	}
	if opt.CategorySource == "" {
		opt.CategorySource = set.CategorySource
	}
	if opt.CategorySource == "" {
		opt.CategorySource = opt.Source
	}
	res.CategorySource = opt.CategorySource
	catSrc, err := s.Source(ctx, opt.CategorySource)
	if err != nil {
		return res, fmt.Errorf("category source: %w", err)
	}
	if catSrc.IsDemo && !src.IsDemo {
		return res, errors.New("a non-demo attribute source cannot bind to demo categories")
	}

	params, _ := json.Marshal(map[string]any{"stage": "attributes", "input": opt.InputRef, "category_source": opt.CategorySource,
		"full": opt.Full, "match": opt.Match, "adopt": opt.Adopt, "bind": opt.Bind || opt.Adopt, "strict": opt.Strict})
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
	runErr := s.runAttrImport(ctx, src, catSrc, set, opt, &res, &issues)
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
	if ferr := s.finishJobRecord(context.WithoutCancel(ctx), res.JobID, res.Status, res, res.Issues, runErr, "attributes", "attribute"); ferr != nil && runErr == nil {
		runErr = ferr
	}
	return res, runErr
}

type extAttrRow struct {
	Code       string            `json:"code"`
	Names      map[string]string `json:"names"`
	Desc       map[string]string `json:"descriptions"`
	Group      string            `json:"group"`
	GroupNames map[string]string `json:"group_names"`
	TypeRaw    string            `json:"type_raw"`
	DataType   string            `json:"data_type"`
	Multiple   bool              `json:"multiple"`
	Unit       string            `json:"unit"`
	Sort       int               `json:"sort"`
	Extra      map[string]any    `json:"extra"`
	SHA        string            `json:"sha"`
	Payload    json.RawMessage   `json:"payload"`
	RawID      int64             `json:"raw_id"`
	HasValues  bool              `json:"has_values"`
}

func (s *Store) runAttrImport(ctx context.Context, src, catSrc SourceInfo, set AttributeSet, opt AttrImportOptions,
	res *AttrImportResult, issues *Issues) error {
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

	accepted, vIssues := ValidateAttributes(set)
	*issues = append(*issues, vIssues...)
	res.Accepted = len(accepted.Attributes)
	res.Rejected = len(set.Attributes) - len(accepted.Attributes)
	for _, i := range vIssues { // repeated identical attributes are not rejections
		if i.Code == IssueAttrDuplicate || i.Code == IssueAttrDuplicateConflict {
			res.Rejected--
		}
	}
	res.Rejected = max(res.Rejected, 0)

	// bindings must refer to existing categories of the category source
	if len(accepted.Bindings) > 0 {
		codes := make([]string, 0, len(accepted.Bindings))
		for _, b := range accepted.Bindings {
			codes = append(codes, b.Category)
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT c FROM unnest($2::text[]) c
			WHERE NOT EXISTS (SELECT 1 FROM external_categories e WHERE e.data_source_id = $1 AND e.external_code = c)`, catSrc.ID, codes)
		if err != nil {
			return err
		}
		missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			miss := map[string]bool{}
			for _, m := range missing {
				miss[m] = true
			}
			kept := accepted.Bindings[:0]
			for _, b := range accepted.Bindings {
				if miss[b.Category] {
					*issues = append(*issues, Issue{Severity: Error, Code: IssueBindingCategory, ExternalCode: b.Attribute, Line: b.Line,
						Message: fmt.Sprintf("category %q not found in source %s: import the category classifier first", b.Category, catSrc.Code)})
					continue
				}
				kept = append(kept, b)
			}
			accepted.Bindings = kept
		}
	}
	if opt.Strict && issues.Count(Error)+issues.Count(Fatal) > 0 {
		return fmt.Errorf("strict mode: %d error(s) in source, nothing imported", issues.Count(Error)+issues.Count(Fatal))
	}
	if len(accepted.Attributes) == 0 && len(set.Attributes) > 0 {
		return errors.New("no valid attributes in source")
	}

	if err := upsertExtAttributes(ctx, tx, src.ID, res.JobID, accepted, res); err != nil {
		return err
	}
	if err := upsertExtBindings(ctx, tx, src.ID, catSrc.ID, res.JobID, accepted.Bindings, opt.Full, res); err != nil {
		return err
	}
	if opt.Full {
		seen := make([]string, 0, len(set.Attributes))
		for _, a := range set.Attributes {
			if a.Code != "" {
				seen = append(seen, a.Code)
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE external_attributes SET is_present_in_source = false
			WHERE data_source_id = $1 AND is_present_in_source AND NOT (external_code = ANY($2))`, src.ID, seen)
		if err != nil {
			return err
		}
		res.MarkedAbsent = int(tag.RowsAffected())
		ev, _ := json.Marshal(map[string]any{"input": opt.InputRef, "read": len(set.Attributes), "accepted": res.Accepted})
		if _, err := tx.Exec(ctx, `INSERT INTO source_volume_snapshots (data_source_id, entity_type, expected_count, confirmation_method, evidence, import_job_id)
			VALUES ($1, 'attribute', $2, 'file_manifest', $3, $4)`, src.ID, len(set.Attributes), ev, res.JobID); err != nil {
			return err
		}
	}

	// unit resolution report
	rows, err := tx.Query(ctx, `SELECT external_code, unit_raw FROM external_attributes
		WHERE data_source_id = $1 AND last_import_job_id = $2 AND unit_raw IS NOT NULL AND unit_id IS NULL`, src.ID, res.JobID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var code, unit string
		if err := rows.Scan(&code, &unit); err != nil {
			rows.Close()
			return err
		}
		res.UnitsUnresolved++
		*issues = append(*issues, Issue{Severity: Warning, Code: IssueUnitUnresolved, ExternalCode: code,
			Message: fmt.Sprintf("unit %q is not in the units dictionary or is ambiguous; values cannot be converted until it is set", unit)})
	}
	rows.Close()
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM external_attributes WHERE data_source_id = $1 AND last_import_job_id = $2 AND unit_id IS NOT NULL`,
		src.ID, res.JobID).Scan(&res.UnitsResolved); err != nil {
		return err
	}

	if opt.Match {
		if res.Proposals, err = matchAttrTx(ctx, tx, src.ID, opt.MinSimilarity, opt.IncludeDemo || src.IsDemo); err != nil {
			return fmt.Errorf("match: %w", err)
		}
	}
	if opt.Adopt {
		policy := opt.OptionsPolicy
		ar, aIssues, err := adoptAttributesTx(ctx, tx, src, AttrAdoptOptions{OptionsPolicy: policy, Actor: "import:job-" + strconv.FormatInt(res.JobID, 10)})
		if err != nil {
			return fmt.Errorf("adopt: %w", err)
		}
		res.Adopt = &ar
		*issues = append(*issues, aIssues...)
	}
	if err := tx.QueryRow(ctx, `SELECT catalog_match_external_values($1)`, src.ID).Scan(&res.ValueMatches); err != nil {
		return fmt.Errorf("match values: %w", err)
	}
	if opt.Bind || opt.Adopt {
		br, bIssues, err := syncBindingsTx(ctx, tx, src.ID)
		if err != nil {
			return fmt.Errorf("bind: %w", err)
		}
		res.Bind = &br
		*issues = append(*issues, bIssues...)
	}
	if opt.DryRun {
		return nil
	}
	return tx.Commit(ctx)
}

func attrPayload(a ExtAttribute, g ExtGroup) ([]byte, []byte) {
	p := map[string]any{"code": a.Code, "names": a.Names, "type": a.TypeRaw, "data_type": a.DataType, "multiple": a.Multiple}
	if len(a.Descriptions) > 0 {
		p["descriptions"] = a.Descriptions
	}
	if a.Group != "" {
		p["group"] = map[string]any{"code": a.Group, "names": g.Names, "sort_order": g.SortOrder}
	}
	if a.Unit != "" {
		p["unit"] = a.Unit
	}
	if a.SortOrder != 0 {
		p["sort_order"] = a.SortOrder
	}
	if len(a.Values) > 0 {
		p["values"] = a.Values
	}
	if len(a.Extra) > 0 {
		p["extra"] = a.Extra
	}
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	return b, h[:]
}

func upsertExtAttributes(ctx context.Context, tx pgx.Tx, srcID, jobID int64, set AttributeSet, res *AttrImportResult) error {
	groups := map[string]ExtGroup{}
	for _, g := range set.Groups {
		groups[g.Code] = g
	}
	var batchID int64
	if err := tx.QueryRow(ctx, `INSERT INTO import_batches (import_job_id, stage, seq, status, attempt, records_total, started_at)
		VALUES ($1, 'attributes', 0, 'running', 1, $2, now()) RETURNING id`, jobID, len(set.Attributes)).Scan(&batchID); err != nil {
		return err
	}
	rows := make([]extAttrRow, 0, len(set.Attributes))
	type valRow struct {
		Attr  string            `json:"attr"`
		Code  string            `json:"code"`
		Names map[string]string `json:"names"`
		Sort  int               `json:"sort"`
	}
	vals := []valRow{}
	for _, a := range set.Attributes {
		g := groups[a.Group]
		payload, sum := attrPayload(a, g)
		extra := a.Extra
		if extra == nil {
			extra = map[string]any{}
		}
		if a.Group != "" {
			extra["group_sort_order"] = g.SortOrder
		}
		gn := g.Names
		if gn == nil {
			gn = map[string]string{}
		}
		rows = append(rows, extAttrRow{Code: a.Code, Names: a.Names, Desc: a.Descriptions, Group: a.Group, GroupNames: gn,
			TypeRaw: a.TypeRaw, DataType: a.DataType, Multiple: a.Multiple, Unit: a.Unit, Sort: a.SortOrder, Extra: extra,
			SHA: hex.EncodeToString(sum), Payload: payload, RawID: a.RawRecordID, HasValues: len(a.Values) > 0})
		for _, v := range a.Values {
			vals = append(vals, valRow{Attr: a.Code, Code: v.Code, Names: v.Names, Sort: v.SortOrder})
		}
	}
	rowsJSON, _ := json.Marshal(rows)

	// raw records for file sources (Kaspi rows already point to the staged API response)
	if _, err := tx.Exec(ctx, `INSERT INTO raw_import_records (data_source_id, import_job_id, import_batch_id, entity_type,
			external_key, payload, payload_sha256, process_status, processed_at)
		SELECT $1, $2, $3, 'attribute', r.code, r.payload, decode(r.sha, 'hex'), 'processed', now()
		FROM jsonb_to_recordset($4::jsonb) AS r(code text, payload jsonb, sha text, raw_id bigint)
		WHERE coalesce(r.raw_id, 0) = 0
		ON CONFLICT (data_source_id, entity_type, external_key, payload_sha256) DO NOTHING`,
		srcID, jobID, batchID, rowsJSON); err != nil {
		return err
	}
	var ins, upd, unch int
	err := tx.QueryRow(ctx, `
	WITH input AS (
	  SELECT r.*, coalesce(nullif(r.raw_id, 0), x.id) AS raw_ref
	  FROM jsonb_to_recordset($2::jsonb) AS r(code text, names jsonb, descriptions jsonb, "group" text, group_names jsonb,
	       type_raw text, data_type text, multiple boolean, unit text, sort int, extra jsonb, sha text, raw_id bigint)
	  LEFT JOIN raw_import_records x ON x.data_source_id = $1 AND x.entity_type = 'attribute'
	       AND x.external_key = r.code AND x.payload_sha256 = decode(r.sha, 'hex')
	), up AS (
	  INSERT INTO external_attributes AS e (data_source_id, external_code, names, descriptions, group_code, group_names,
	         data_type_raw, data_type, is_multiple, unit_raw, unit_id, sort_order, extra, payload_sha256, raw_import_record_id,
	         last_import_job_id)
	  SELECT $1, code, names, descriptions, nullif("group", ''), group_names, type_raw, data_type, multiple, nullif(unit, ''),
	         catalog_resolve_unit(nullif(unit, '')), sort, extra, decode(sha, 'hex'), raw_ref, $3 FROM input
	  ON CONFLICT (data_source_id, external_code) DO UPDATE SET
	    names = EXCLUDED.names, descriptions = EXCLUDED.descriptions, group_code = EXCLUDED.group_code,
	    group_names = EXCLUDED.group_names, data_type_raw = EXCLUDED.data_type_raw, data_type = EXCLUDED.data_type,
	    is_multiple = EXCLUDED.is_multiple, unit_raw = EXCLUDED.unit_raw, unit_id = EXCLUDED.unit_id,
	    sort_order = EXCLUDED.sort_order, extra = EXCLUDED.extra, payload_sha256 = EXCLUDED.payload_sha256,
	    raw_import_record_id = EXCLUDED.raw_import_record_id, last_import_job_id = EXCLUDED.last_import_job_id,
	    is_present_in_source = true, last_seen_at = now()
	  WHERE e.payload_sha256 IS DISTINCT FROM EXCLUDED.payload_sha256 OR NOT e.is_present_in_source
	  RETURNING (xmax = 0) AS inserted
	), seen AS (
	  UPDATE external_attributes e SET last_seen_at = now(), last_import_job_id = $3
	  FROM input i
	  WHERE e.data_source_id = $1 AND e.external_code = i.code AND e.payload_sha256 = decode(i.sha, 'hex') AND e.is_present_in_source
	  RETURNING 1
	)
	SELECT (SELECT count(*) FILTER (WHERE inserted) FROM up), (SELECT count(*) FILTER (WHERE NOT inserted) FROM up),
	       (SELECT count(*) FROM seen)`, srcID, rowsJSON, jobID).Scan(&ins, &upd, &unch)
	if err != nil {
		return err
	}
	res.Inserted, res.Updated, res.Unchanged = ins, upd, unch

	// values: upsert listed values; values of re-listed attributes that disappeared are marked absent
	valsJSON, _ := json.Marshal(vals)
	if _, err := tx.Exec(ctx, `
	WITH input AS (
	  SELECT e.id AS attr_id, v.code, v.names, v.sort
	  FROM jsonb_to_recordset($2::jsonb) AS v(attr text, code text, names jsonb, sort int)
	  JOIN external_attributes e ON e.data_source_id = $1 AND e.external_code = v.attr
	)
	INSERT INTO external_attribute_values AS ev (external_attribute_id, external_code, names, sort_order)
	SELECT attr_id, code, names, sort FROM input
	ON CONFLICT (external_attribute_id, external_code) DO UPDATE SET names = EXCLUDED.names, sort_order = EXCLUDED.sort_order,
	  is_present_in_source = true
	WHERE ev.names IS DISTINCT FROM EXCLUDED.names OR ev.sort_order <> EXCLUDED.sort_order OR NOT ev.is_present_in_source`,
		srcID, valsJSON); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM external_attribute_values ev JOIN external_attributes e ON e.id = ev.external_attribute_id
		WHERE e.data_source_id = $1 AND e.last_import_job_id = $2 AND ev.is_present_in_source`, srcID, jobID).Scan(&res.Values); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
	UPDATE external_attribute_values ev SET is_present_in_source = false
	FROM external_attributes e, jsonb_to_recordset($2::jsonb) AS r(code text, has_values boolean)
	WHERE e.data_source_id = $1 AND e.external_code = r.code AND r.has_values AND ev.external_attribute_id = e.id
	  AND ev.is_present_in_source
	  AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($3::jsonb) AS v(attr text, code text)
	                  WHERE v.attr = e.external_code AND v.code = ev.external_code)`, srcID, rowsJSON, valsJSON)
	if err != nil {
		return err
	}
	res.ValuesAbsent = int(tag.RowsAffected())
	_, err = tx.Exec(ctx, `UPDATE import_batches SET status = 'succeeded', finished_at = now(),
		records_inserted = $2, records_updated = $3, records_unchanged = $4 WHERE id = $1`, batchID, ins, upd, unch)
	return err
}

func upsertExtBindings(ctx context.Context, tx pgx.Tx, srcID, catSrcID, jobID int64, bindings []ExtBinding, full bool, res *AttrImportResult) error {
	type row struct {
		Cat        string `json:"cat"`
		Attr       string `json:"attr"`
		Required   bool   `json:"required"`
		Filterable *bool  `json:"filterable"`
		Variant    bool   `json:"variant"`
		Excluded   bool   `json:"excluded"`
		Sort       int    `json:"sort"`
	}
	rows := make([]row, 0, len(bindings))
	for _, b := range bindings {
		rows = append(rows, row{b.Category, b.Attribute, b.Required, b.Filterable, b.Variant, b.Excluded, b.SortOrder})
	}
	js, _ := json.Marshal(rows)
	if err := tx.QueryRow(ctx, `
	WITH input AS (
	  SELECT e.id AS attr_id, r.* FROM jsonb_to_recordset($2::jsonb) AS r(cat text, attr text, required boolean,
	         filterable boolean, variant boolean, excluded boolean, sort int)
	  JOIN external_attributes e ON e.data_source_id = $1 AND e.external_code = r.attr
	), up AS (
	  INSERT INTO external_attribute_bindings AS b (external_attribute_id, category_source_id, external_category_code,
	         is_required, is_filterable, is_variant, is_excluded, sort_order, last_import_job_id)
	  SELECT attr_id, $3, cat, required, filterable, variant, excluded, sort, $4 FROM input
	  ON CONFLICT (external_attribute_id, category_source_id, external_category_code) DO UPDATE SET
	    is_required = EXCLUDED.is_required, is_filterable = EXCLUDED.is_filterable, is_variant = EXCLUDED.is_variant,
	    is_excluded = EXCLUDED.is_excluded, sort_order = EXCLUDED.sort_order, last_import_job_id = EXCLUDED.last_import_job_id,
	    is_present_in_source = true
	  RETURNING 1
	)
	SELECT count(*) FROM up`, srcID, js, catSrcID, jobID).Scan(&res.Bindings); err != nil {
		return err
	}
	if !full {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE external_attribute_bindings b SET is_present_in_source = false
		FROM external_attributes e
		WHERE e.id = b.external_attribute_id AND e.data_source_id = $1 AND b.is_present_in_source
		  AND (b.last_import_job_id IS DISTINCT FROM $2)`, srcID, jobID)
	if err != nil {
		return err
	}
	res.BindingsAbsent = int(tag.RowsAffected())
	return nil
}

func matchAttrTx(ctx context.Context, tx pgx.Tx, srcID int64, minSim float64, includeDemo bool) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT catalog_match_external_attributes($1, $2::real, 3, $3)`, srcID, minSim, includeDemo).Scan(&n)
	return n, err
}

// MatchAttributes runs automatic attribute matching for a source in its own transaction.
func (s *Store) MatchAttributes(ctx context.Context, source string, minSim float64, includeDemo bool) (int, error) {
	src, err := s.Source(ctx, source)
	if err != nil {
		return 0, err
	}
	if minSim <= 0 {
		minSim = 0.5
	}
	var n int
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var e error
		if n, e = matchAttrTx(ctx, tx, src.ID, minSim, includeDemo || src.IsDemo); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `SELECT catalog_match_external_values($1)`, src.ID)
		return e
	})
	return n, err
}
