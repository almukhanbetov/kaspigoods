package productimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/classifier"
)

// JobType is import_jobs.job_type of product imports; one non-dry-run job per source may be active.
const JobType = "product_xlsx"

// UnclassifiedCode is the inactive system category of imported products without a confirmed category.
const UnclassifiedCode = "system.unclassified.products"

// staleAfter: a running job without a heartbeat for this long belongs to a dead process.
const staleAfter = "15 minutes"

// Store writes product imports to PostgreSQL.
type Store struct {
	Pool *pgxpool.Pool
}

// Options configures a run. Zero values are the safe defaults.
type Options struct {
	Source       string `json:"source"`
	CreateSource bool   `json:"create_source"`
	SourceName   string `json:"source_name"`
	Seller       string `json:"seller"` // seller code, always chosen explicitly
	CreateSeller bool   `json:"create_seller"`
	SellerName   string `json:"seller_name"`

	Sheet     string         `json:"sheet"`
	HeaderRow int            `json:"header_row"`
	Mapping   map[string]int `json:"mapping"`

	OnExisting      string `json:"on_existing"`  // update (default) | skip
	OnDuplicate     string `json:"on_duplicate"` // review (default): import without the ambiguous identifier | skip the row
	Archived        string `json:"archived"`     // archive (default) | skip | draft
	OverwriteEdited bool   `json:"overwrite_edited"`
	Match           bool   `json:"match"` // propose category mappings (proposals only, never confirmed automatically)

	DryRun   bool   `json:"-"`
	Actor    string `json:"-"`
	FileName string `json:"-"`
	Lang     string `json:"-"`
}

func pick(v *string, name string, allowed ...string) error {
	if *v == "" {
		*v = allowed[0]
	}
	if !slices.Contains(allowed, *v) {
		return fmt.Errorf("%w: %s must be one of %s", classifier.ErrInvalidState, name, strings.Join(allowed, ", "))
	}
	return nil
}

var codeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{1,62}$`)

func (o *Options) normalize() error {
	o.Source, o.Seller = strings.TrimSpace(o.Source), strings.TrimSpace(o.Seller)
	o.SourceName, o.SellerName = strings.TrimSpace(o.SourceName), strings.TrimSpace(o.SellerName)
	if o.Source == "" || o.Seller == "" {
		return fmt.Errorf("%w: source and seller are required", classifier.ErrInvalidState)
	}
	if o.CreateSource && !codeRe.MatchString(o.Source) || o.CreateSeller && !codeRe.MatchString(o.Seller) {
		return fmt.Errorf("%w: a new code may contain a-z, 0-9, dot, dash and underscore (2-63 characters)", classifier.ErrInvalidState)
	}
	if o.CreateSeller && o.SellerName == "" {
		return fmt.Errorf("%w: seller_name is required for a new seller", classifier.ErrInvalidState)
	}
	return errors.Join(pick(&o.OnExisting, "on_existing", "update", "skip"),
		pick(&o.OnDuplicate, "on_duplicate", "review", "skip"), pick(&o.Archived, "archived", "archive", "skip", "draft"))
}

// ConfirmToken binds a confirmed import to the file and settings that were checked by a dry run.
func (o Options) ConfirmToken(fileSHA string) string {
	_ = o.normalize()
	b, _ := json.Marshal(o) // map keys are sorted
	h := sha256.Sum256(append([]byte(fileSHA+"\n"), b...))
	return hex.EncodeToString(h[:])
}

// PlanRow is the outcome of one file row.
type PlanRow struct {
	Line     int      `json:"line"`
	UUID     string   `json:"uuid"`
	Name     string   `json:"name"`
	Action   string   `json:"action"` // create | update | unchanged | skip | error
	Status   string   `json:"status"`
	Article  string   `json:"article"`
	Group    string   `json:"group"`
	Category string   `json:"category"` // "" = manual classification queue
	Price    string   `json:"price"`
	Currency string   `json:"currency"`
	Issues   []string `json:"issues"`
}

// GroupStat is a source group with its mapping state.
type GroupStat struct {
	Code       string `json:"external_code"`
	Products   int    `json:"products"`
	CategoryID *int64 `json:"category_id"`
	Category   string `json:"category"`
}

// Result summarises a run. The names of the common counters match the other importers.
type Result struct {
	JobID           int64             `json:"job_id"` // 0: dry run for a source that does not exist yet (no history record)
	Status          string            `json:"status"`
	DryRun          bool              `json:"dry_run"`
	Source          string            `json:"source"`
	Seller          string            `json:"seller"`
	FileSHA256      string            `json:"file_sha256"`
	ConfirmToken    string            `json:"confirm_token,omitempty"`
	Read            int               `json:"read"`
	Inserted        int               `json:"inserted"`
	Updated         int               `json:"updated"`
	Unchanged       int               `json:"unchanged"`
	Skipped         int               `json:"skipped"`
	Rejected        int               `json:"rejected"`
	Archived        int               `json:"archived"`
	Absent          int               `json:"absent"` // products of the source missing from the file; never changed
	Unclassified    int               `json:"unclassified"`
	OffersCreated   int               `json:"offers_created"`
	PricesCreated   int               `json:"prices_created"`
	PricesUpdated   int               `json:"prices_updated"`
	Currencies      map[string]int    `json:"currencies"`
	Barcodes        map[string]int    `json:"barcodes"` // gtin | internal | problems
	Proposals       int               `json:"proposals"`
	Errors          int               `json:"errors"`
	Warnings        int               `json:"warnings"`
	RowsWithWarning int               `json:"rows_with_warnings"`
	IssueCodes      map[string]int    `json:"issue_codes"`
	Groups          []GroupStat       `json:"groups"`
	DurationMS      int64             `json:"duration_ms"`
	Issues          classifier.Issues `json:"-"`
	Rows            []PlanRow         `json:"-"`
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// reserved sources hold reference, demo or external classifier data and never own supplier products.
var reserved = []string{"system", "reference", "demo", "kaspi_api", "kaspi_fixtures", "google_product_taxonomy", "kaspigoods_core"}

func checkSource(ctx context.Context, q querier, code string) (int64, error) {
	var id int64
	var kind string
	var demo, active bool
	err := q.QueryRow(ctx, `SELECT id, kind, is_demo, is_active FROM data_sources WHERE code = $1`, code).Scan(&id, &kind, &demo, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("%w: %q", classifier.ErrSourceNotFound, code)
	}
	if err != nil {
		return 0, err
	}
	if demo || !active || slices.Contains(reserved, code) || (kind != "file_import" && kind != "supplier_feed") {
		return 0, fmt.Errorf("%w: source %q cannot own supplier products; use a separate supplier source", classifier.ErrInvalidState, code)
	}
	return id, nil
}

func createSource(ctx context.Context, tx pgx.Tx, o Options) error {
	if slices.Contains(reserved, o.Source) {
		return fmt.Errorf("%w: source code %q is reserved", classifier.ErrInvalidState, o.Source)
	}
	name := o.SourceName
	if name == "" {
		name = o.Source
	}
	_, err := tx.Exec(ctx, `INSERT INTO data_sources (code, name, kind, is_demo, is_authorized, license_notes, config, usage_scope, license_status)
		VALUES ($1, $2, 'supplier_feed', false, true, 'Товары поставщика, загруженные администратором из Excel', '{"hierarchy": true}',
		        'development', 'not_stated') ON CONFLICT (code) DO NOTHING`, o.Source, name)
	return err
}

func insertJob(ctx context.Context, q querier, src int64, o Options, fileSHA string) (int64, error) {
	params, _ := json.Marshal(map[string]any{"stage": "products", "input": o.FileName, "file_sha256": fileSHA, "options": o})
	var id int64
	err := q.QueryRow(ctx, `INSERT INTO import_jobs (data_source_id, job_type, status, is_dry_run, params, triggered_by, started_at, heartbeat_at)
		VALUES ($1, $2, 'running', $3, $4, $5, now(), now()) RETURNING id`, src, JobType, o.DryRun, params, o.Actor).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "import_jobs_one_active" {
		return 0, classifier.ErrImportRunning
	}
	return id, err
}

// Run imports the workbook. Everything the run writes to the catalog is one transaction: an unexpected failure
// rolls all of it back, and a dry run rolls it back always. Rows with errors are left out and reported.
func (s *Store) Run(ctx context.Context, wb *Workbook, o Options) (Result, error) {
	started := time.Now()
	res := Result{DryRun: o.DryRun, Source: o.Source, Seller: o.Seller, FileSHA256: wb.SHA256, Currencies: map[string]int{},
		Barcodes: map[string]int{}, IssueCodes: map[string]int{}, Groups: []GroupStat{}, Rows: []PlanRow{}}
	if err := o.normalize(); err != nil {
		return res, err
	}
	token := o.ConfirmToken(wb.SHA256) // of the settings as given, before defaults such as the suggested mapping
	rows, err := wb.Rows(o.Sheet)
	if err != nil {
		return res, err
	}
	h, err := findHeader(rows, o.HeaderRow)
	if err != nil {
		return res, err
	}
	if o.Mapping == nil {
		o.Mapping = SuggestMapping(rows[h].Cells)
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r.Cells))
	}
	if err := CheckMapping(o.Mapping, width); err != nil {
		return res, err
	}
	recs := Parse(rows[h], rows[h+1:], o.Mapping)
	if len(recs) == 0 {
		return res, fileErr("no data rows after the header")
	}
	if o.Actor == "" {
		o.Actor = "importer"
	}

	srcID, err := checkSource(ctx, s.Pool, o.Source)
	missing := errors.Is(err, classifier.ErrSourceNotFound) && o.CreateSource
	if err != nil && !missing {
		return res, err
	}
	if missing && !o.DryRun {
		if err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			return errors.Join(limitLocks(ctx, tx), createSource(ctx, tx, o))
		}); err != nil {
			return res, lockError(err)
		}
		if srcID, err = checkSource(ctx, s.Pool, o.Source); err != nil {
			return res, err
		}
		missing = false
	}
	if !missing {
		if _, err := s.Pool.Exec(ctx, `UPDATE import_jobs SET status = 'failed', finished_at = now(), error_message = 'interrupted: no heartbeat'
			WHERE data_source_id = $1 AND job_type = $2 AND status = 'running' AND heartbeat_at < now() - $3::interval`,
			srcID, JobType, staleAfter); err != nil {
			return res, err
		}
		if res.JobID, err = insertJob(ctx, s.Pool, srcID, o, wb.SHA256); err != nil {
			return res, err
		}
	}

	finished := false
	finish := func(runErr error) error {
		finished = true
		for _, r := range recs {
			res.Issues = append(res.Issues, r.Issues...)
			if r.Issues != nil && !r.rejected {
				res.RowsWithWarning++
			}
		}
		res.Errors = res.Issues.Count(classifier.Error) + res.Issues.Count(classifier.Fatal)
		res.Warnings = res.Issues.Count(classifier.Warning)
		res.IssueCodes = res.Issues.ByCode()
		for _, c := range []string{BarcodeDuplicate, BarcodeInvalid, BarcodeMultiple, BarcodeTaken, BarcodeMissing} {
			res.Barcodes["problems"] += res.IssueCodes[c]
		}
		switch {
		case runErr != nil:
			res.Status = "failed"
		case res.Errors > 0:
			res.Status = "partially_succeeded"
		default:
			res.Status = "succeeded"
		}
		res.DurationMS = time.Since(started).Milliseconds()
		if o.DryRun && runErr == nil {
			res.ConfirmToken = token
		}
		if res.JobID == 0 {
			return runErr
		}
		stored := res
		stored.ConfirmToken = ""
		cs := classifier.Store{Pool: s.Pool}
		if ferr := cs.FinishJob(context.WithoutCancel(ctx), res.JobID, res.Status, stored, res.Issues, runErr, "products", "product"); runErr == nil {
			return ferr
		}
		return runErr
	}
	defer func() { // a panic must not leave the job "running"
		if !finished {
			_ = finish(errors.New("import interrupted"))
		}
	}()

	runErr := func() error {
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(context.WithoutCancel(ctx))
		if err := limitLocks(ctx, tx); err != nil {
			return err
		}
		jobID := res.JobID
		if missing { // dry run for a new source: the source and the job live only inside this transaction
			if err := createSource(ctx, tx, o); err != nil {
				return err
			}
			if srcID, err = checkSource(ctx, tx, o.Source); err != nil {
				return err
			}
			if jobID, err = insertJob(ctx, tx, srcID, o, wb.SHA256); err != nil {
				return err
			}
		}
		r := &run{tx: tx, o: o, src: srcID, job: jobID, recs: recs, res: &res}
		if err := r.execute(ctx); err != nil {
			return err
		}
		if o.DryRun {
			return nil
		}
		return tx.Commit(ctx)
	}()
	if runErr != nil { // rolled back: nothing was written, whatever the counters reached
		res.Inserted, res.Updated, res.OffersCreated, res.PricesCreated, res.PricesUpdated = 0, 0, 0, 0, 0
	}
	return res, finish(lockError(runErr))
}

// limitLocks makes the import fail soon instead of waiting for another import or editor until the statement timeout.
func limitLocks(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '10s'`)
	return err
}

func lockError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "55P03" { // lock_not_available
		return fmt.Errorf("%w: the data is locked by another import or editor, try again later", classifier.ErrImportRunning)
	}
	return err
}

// ---------- one run ----------

type appliedOffer struct {
	Price  string `json:"price"` // "1350.00 KZT"
	Status string `json:"status"`
}

// applied are the values written by the last import. A catalog value that differs was changed by an editor.
type applied struct {
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Country     string                  `json:"country"`
	Status      string                  `json:"status"`
	CategoryID  int64                   `json:"category_id"`
	Offers      map[string]appliedOffer `json:"offers"`
}

type offerState struct {
	id, priceID int64
	price       string
	status      string
}

type productState struct {
	recID, id, variant, category int64
	applied                      applied
	sha                          []byte
	status, name, description    string
	country                      string
	approved, hasValues          bool
	purchase, minPrice           Money
	offer                        *offerState
	media                        map[string]bool
}

type ident struct{ typ, scope, value string }

type run struct {
	tx           pgx.Tx
	o            Options
	src, job     int64
	seller       int64
	unclassified int64
	recs         []*Record
	res          *Result
	state        map[string]*productState
	raw          map[string]int64
	mapped       map[string]GroupStat
	countries    map[string]string
	units        map[string]int64
	idents       map[ident]int64
	gtins        map[string]int64
	skus         map[string]bool
	touched      []int64
}

func (r *run) execute(ctx context.Context) error {
	if _, err := r.tx.Exec(ctx, `SELECT set_config('kaspigoods.actor_type', 'import', true),
		set_config('kaspigoods.actor_id', $1, true), set_config('kaspigoods.import_job_id', $2, true)`,
		r.o.Actor, strconv.FormatInt(r.job, 10)); err != nil {
		return err
	}
	if err := r.findSeller(ctx); err != nil {
		return err
	}
	if err := r.tx.QueryRow(ctx, `SELECT id FROM categories WHERE code = $1`, UnclassifiedCode).Scan(&r.unclassified); err != nil {
		return fmt.Errorf("system category %s: %w", UnclassifiedCode, err)
	}
	r.res.Read = len(r.recs)
	for _, rec := range r.recs {
		if rec.Archived {
			r.res.Archived++
		}
		if rec.rejected || rec.Skip {
			continue
		}
		if len(rec.Ambiguous) > 0 && r.o.OnDuplicate == "skip" {
			rec.Skip = true
			rec.warn(SkippedByDuplicates, "", "")
		}
		if rec.Archived && r.o.Archived == "skip" {
			rec.Skip = true
		}
	}
	for _, f := range []func(context.Context) error{r.importGroups, r.load} {
		if err := f(ctx); err != nil {
			return err
		}
	}
	active := func(rec *Record) bool {
		return !rec.rejected && !rec.Skip && !(r.o.OnExisting == "skip" && r.state[rec.UUID] != nil)
	}
	if err := r.releaseChanged(ctx, active); err != nil {
		return err
	}
	var done []*Record
	for _, rec := range r.recs {
		row := PlanRow{Line: rec.Line, UUID: rec.UUID, Name: rec.Name, Article: rec.Values["article"], Group: rec.GroupCode(),
			Price: rec.Price.Amount, Currency: rec.Price.Currency, Issues: []string{}}
		switch {
		case rec.rejected:
			row.Action = "error"
			r.res.Rejected++
			done = append(done, rec)
		case !active(rec):
			row.Action = "skip"
			r.res.Skipped++
		default:
			if err := r.apply(ctx, rec, &row); err != nil {
				return fmt.Errorf("row %d: %w", rec.Line, err)
			}
			done = append(done, rec)
			if rec.Price.Currency != "" {
				r.res.Currencies[rec.Price.Currency]++
			}
			for _, b := range rec.Barcodes {
				if b.Internal {
					r.res.Barcodes["internal"]++
				} else {
					r.res.Barcodes["gtin"]++
				}
			}
		}
		for _, is := range rec.Issues {
			if !slices.Contains(row.Issues, is.Code) {
				row.Issues = append(row.Issues, is.Code)
			}
		}
		r.res.Rows = append(r.res.Rows, row)
	}
	for part := range slices.Chunk(r.touched, 200) { // in parts: each statement stays far below DB_STATEMENT_TIMEOUT
		if _, err := r.tx.Exec(ctx, `SELECT refresh_product_search_document(x) FROM unnest($1::bigint[]) x`, part); err != nil {
			return err
		}
	}
	return r.saveReviews(ctx, done)
}

func (r *run) findSeller(ctx context.Context) error {
	if r.o.CreateSeller {
		if _, err := r.tx.Exec(ctx, `INSERT INTO sellers (code, name, data_source_id) VALUES ($1, $2, $3) ON CONFLICT (code) DO NOTHING`,
			r.o.Seller, r.o.SellerName, r.src); err != nil {
			return err
		}
	}
	var status string
	var demo bool
	err := r.tx.QueryRow(ctx, `SELECT x.id, x.status, s.is_demo FROM sellers x JOIN data_sources s ON s.id = x.data_source_id WHERE x.code = $1`,
		r.o.Seller).Scan(&r.seller, &status, &demo)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: seller %q", classifier.ErrNotFound, r.o.Seller)
	}
	if err != nil {
		return err
	}
	if demo || status != "active" {
		return fmt.Errorf("%w: seller %q is demo or not active", classifier.ErrInvalidState, r.o.Seller)
	}
	return nil
}

// importGroups stores source groups as the external classifier of the source and loads confirmed mappings.
func (r *run) importGroups(ctx context.Context) error {
	count := map[string]int{}
	var nodes []classifier.Node
	seen := map[string]bool{}
	for _, rec := range r.recs {
		if rec.rejected || rec.Skip || len(rec.Group) == 0 {
			continue
		}
		count[rec.GroupCode()]++
		for i := range rec.Group {
			code, parent := strings.Join(rec.Group[:i+1], "/"), strings.Join(rec.Group[:i], "/")
			if !seen[code] {
				seen[code] = true
				nodes = append(nodes, classifier.Node{Code: code, ParentCode: parent, Names: map[string]string{"ru": rec.Group[i]}, Line: rec.Line})
			}
		}
	}
	if len(nodes) > 0 {
		n, issues, err := classifier.ImportTreeTx(ctx, r.tx, r.src, r.job, nodes, r.o.Match)
		if err != nil {
			return fmt.Errorf("groups: %w", err)
		}
		r.res.Proposals = n
		r.res.Issues = append(r.res.Issues, issues...)
	}
	m, err := confirmedCategories(ctx, r.tx, r.src, r.o.Lang)
	if err != nil {
		return err
	}
	r.mapped = m
	for code, n := range count {
		g := m[code]
		g.Code, g.Products = code, n
		r.res.Groups = append(r.res.Groups, g)
	}
	sort.Slice(r.res.Groups, func(i, j int) bool { return r.res.Groups[i].Code < r.res.Groups[j].Code })
	return nil
}

func confirmedCategories(ctx context.Context, tx pgx.Tx, src int64, lang string) (map[string]GroupStat, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (m.external_code) m.external_code, c.id,
		coalesce((SELECT t.name FROM category_translations t WHERE t.category_id = c.id
		          ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), c.code)
		FROM category_external_mappings m JOIN categories c ON c.id = m.category_id AND c.is_active AND NOT c.is_system
		WHERE m.data_source_id = $1 AND m.status = 'confirmed'
		ORDER BY m.external_code, (m.mapping_type = 'exact') DESC, m.confirmed_at DESC, m.id DESC`, src, lang)
	if err != nil {
		return nil, err
	}
	out := map[string]GroupStat{}
	var g GroupStat
	_, err = pgx.ForEachRow(rows, []any{&g.Code, &g.CategoryID, &g.Category}, func() error {
		id := *g.CategoryID
		out[g.Code] = GroupStat{Code: g.Code, CategoryID: &id, Category: g.Category}
		return nil
	})
	return out, err
}

func priceText(amount, cur string) string {
	if amount == "" {
		return ""
	}
	return amount + " " + cur
}

// load reads everything the rows are compared with, in a few set-based queries, and locks the existing products.
func (r *run) load(ctx context.Context) error {
	uuids, gtins := []string{}, []string{}
	type rawRow struct {
		Key     string            `json:"key"`
		Payload map[string]string `json:"payload"`
		SHA     string            `json:"sha"`
	}
	raws := []rawRow{}
	for _, rec := range r.recs {
		if rec.rejected || rec.Skip {
			continue
		}
		uuids = append(uuids, rec.UUID)
		sha := rec.hash()
		raws = append(raws, rawRow{rec.UUID, rec.Raw, hex.EncodeToString(sha)})
		for _, b := range rec.Barcodes {
			if !b.Internal {
				gtins = append(gtins, strings.Repeat("0", 14-len(b.Value))+b.Value)
			}
		}
	}

	rawJSON, _ := json.Marshal(raws)
	if _, err := r.tx.Exec(ctx, `INSERT INTO raw_import_records (data_source_id, import_job_id, entity_type, external_key, payload,
			payload_sha256, process_status, processed_at)
		SELECT $1, $2, 'product', x.key, x.payload, decode(x.sha, 'hex'), 'processed', now()
		FROM jsonb_to_recordset($3::jsonb) AS x(key text, payload jsonb, sha text)
		ON CONFLICT (data_source_id, entity_type, external_key, payload_sha256) DO NOTHING`, r.src, r.job, rawJSON); err != nil {
		return err
	}
	r.raw = map[string]int64{}
	rows, err := r.tx.Query(ctx, `SELECT w.external_key || ' ' || x.sha, w.id FROM jsonb_to_recordset($2::jsonb) AS x(key text, sha text)
		JOIN raw_import_records w ON w.data_source_id = $1 AND w.entity_type = 'product' AND w.external_key = x.key
		 AND w.payload_sha256 = decode(x.sha, 'hex')`, r.src, rawJSON)
	if err != nil {
		return err
	}
	var s1, s2, s3 string
	var id, id2 int64
	if _, err = pgx.ForEachRow(rows, []any{&s1, &id}, func() error { r.raw[s1] = id; return nil }); err != nil {
		return err
	}

	r.state = map[string]*productState{}
	byProduct := map[int64]*productState{}
	rows, err = r.tx.Query(ctx, `SELECT sr.external_id, sr.id, p.id, v.id, p.primary_category_id, sr.applied, sr.record_sha256, p.status,
		coalesce(t.name, ''), coalesce(t.description, ''), coalesce(p.country_of_origin, ''), coalesce(t.review_status = 'approved', false),
		EXISTS (SELECT 1 FROM product_attribute_values a WHERE a.product_id = p.id)
		  OR EXISTS (SELECT 1 FROM variant_attribute_values a JOIN product_variants pv ON pv.id = a.variant_id WHERE pv.product_id = p.id),
		coalesce(pt.purchase_price::text, ''), coalesce(pt.purchase_currency, ''), coalesce(pt.min_price::text, ''), coalesce(pt.min_currency, '')
		FROM product_source_records sr JOIN products p ON p.id = sr.product_id
		LEFT JOIN product_variants v ON v.product_id = p.id AND v.is_default
		LEFT JOIN product_translations t ON t.product_id = p.id AND t.locale = 'ru'
		LEFT JOIN supplier_purchase_terms pt ON pt.source_record_id = sr.id
		WHERE sr.data_source_id = $1 AND sr.external_id = ANY($2) ORDER BY p.id FOR UPDATE OF p, sr`, r.src, uuids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		p := &productState{media: map[string]bool{}}
		var ext string
		var ap []byte
		var variant *int64
		if err := rows.Scan(&ext, &p.recID, &p.id, &variant, &p.category, &ap, &p.sha, &p.status, &p.name, &p.description, &p.country,
			&p.approved, &p.hasValues, &p.purchase.Amount, &p.purchase.Currency, &p.minPrice.Amount, &p.minPrice.Currency); err != nil {
			return err
		}
		if err := json.Unmarshal(ap, &p.applied); err != nil {
			return err
		}
		if variant != nil {
			p.variant = *variant
		}
		r.state[ext], byProduct[p.id] = p, p
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := r.tx.QueryRow(ctx, `SELECT count(*) FROM product_source_records WHERE data_source_id = $1 AND NOT (external_id = ANY($2))`,
		r.src, r.allUUIDs()).Scan(&r.res.Absent); err != nil {
		return err
	}
	ids := make([]int64, 0, len(byProduct))
	for id := range byProduct {
		ids = append(ids, id)
	}

	rows, err = r.tx.Query(ctx, `SELECT sp.product_id, o.id, coalesce(op.id, 0), coalesce(op.amount::text || ' ' || op.currency, ''), o.status
		FROM seller_products sp JOIN offers o ON o.seller_product_id = sp.id AND o.condition = 'new'
		LEFT JOIN offer_prices op ON op.offer_id = o.id AND op.city_id IS NULL AND op.price_type = 'regular'
		 AND op.valid_from <= now() AND (op.valid_to IS NULL OR op.valid_to > now())
		WHERE sp.seller_id = $1 AND sp.data_source_id = $2 AND sp.product_id = ANY($3) ORDER BY sp.id DESC`, r.seller, r.src, ids)
	if err != nil {
		return err
	}
	var priceID int64
	if _, err = pgx.ForEachRow(rows, []any{&id, &id2, &priceID, &s1, &s2}, func() error {
		byProduct[id].offer = &offerState{id: id2, priceID: priceID, price: s1, status: s2}
		return nil
	}); err != nil {
		return err
	}
	rows, err = r.tx.Query(ctx, `SELECT product_id, source_url FROM product_media WHERE product_id = ANY($1) AND source_url IS NOT NULL`, ids)
	if err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&id, &s1}, func() error { byProduct[id].media[s1] = true; return nil }); err != nil {
		return err
	}

	r.idents, r.gtins, r.skus = map[ident]int64{}, map[string]int64{}, map[string]bool{}
	rows, err = r.tx.Query(ctx, `SELECT id_type, scope, value, product_id FROM product_identifiers
		WHERE scope = $1 OR starts_with(scope, $1 || ':')`, r.o.Source)
	if err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&s1, &s2, &s3, &id}, func() error { r.idents[ident{s1, s2, s3}] = id; return nil }); err != nil {
		return err
	}
	rows, err = r.tx.Query(ctx, `SELECT gtin14, product_id FROM product_barcodes WHERE gtin14 = ANY($1)`, gtins)
	if err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&s1, &id}, func() error { r.gtins[s1] = id; return nil }); err != nil {
		return err
	}
	rows, err = r.tx.Query(ctx, `SELECT seller_sku FROM seller_products WHERE seller_id = $1`, r.seller)
	if err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&s1}, func() error { r.skus[s1] = true; return nil }); err != nil {
		return err
	}

	r.countries, r.units = map[string]string{}, map[string]int64{}
	rows, err = r.tx.Query(ctx, `SELECT lower(n.value), c.code FROM countries c, jsonb_each_text(c.names) n
		UNION SELECT lower(code), code FROM countries`)
	if err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&s1, &s2}, func() error { r.countries[s1] = s2; return nil }); err != nil {
		return err
	}
	rows, err = r.tx.Query(ctx, `SELECT DISTINCT rtrim(lower(x), '.'), id FROM units, LATERAL (
		SELECT value FROM jsonb_each_text(symbols) UNION SELECT value FROM jsonb_each_text(names) UNION SELECT code) t(x)`)
	if err != nil {
		return err
	}
	ambiguous := map[string]bool{}
	if _, err = pgx.ForEachRow(rows, []any{&s1, &id}, func() error {
		if _, dup := r.units[s1]; dup {
			ambiguous[s1] = true
		}
		r.units[s1] = id
		return nil
	}); err != nil {
		return err
	}
	for u := range ambiguous {
		delete(r.units, u)
	}
	return nil
}

func (r *run) allUUIDs() []string {
	out := []string{}
	for _, rec := range r.recs {
		if rec.UUID != "" {
			out = append(out, rec.UUID)
		}
	}
	return out
}

func (r *Record) hash() []byte {
	b, _ := json.Marshal(r.Raw) // sorted keys; restricted columns are not part of Raw
	h := sha256.Sum256(b)
	return h[:]
}

// identifiers lists the source-scoped identifiers of the record that are unique inside the file.
func (r *run) identifiers(rec *Record) []ident {
	var out []ident
	add := func(fld, typ, scope, v string) {
		if v != "" && !rec.Ambiguous[fld] {
			out = append(out, ident{typ, scope, v})
		}
	}
	add("article", "supplier_sku", r.o.Source, rec.Values["article"])
	add("code", "supplier_code", r.o.Source, rec.Values["code"])
	add("external_code", "external_code", r.o.Source, rec.Values["external_code"])
	for _, b := range rec.Barcodes {
		if b.Internal {
			add(b.Column, "internal_barcode", r.o.Source+":"+b.Column, b.Value)
		}
	}
	return out
}

// releaseChanged removes identifiers of this source whose value changed in the file, before the new values are
// written, so that two products may exchange values. A value that is merely missing in the file is kept.
func (r *run) releaseChanged(ctx context.Context, active func(*Record) bool) error {
	type del struct {
		Product int64  `json:"p"`
		Type    string `json:"t"`
		Scope   string `json:"s"`
		Value   string `json:"v"`
	}
	ids, codes := []del{}, []del{}
	for _, rec := range r.recs {
		p := r.state[rec.UUID]
		if p == nil || !active(rec) {
			continue
		}
		for _, x := range r.identifiers(rec) {
			ids = append(ids, del{p.id, x.typ, x.scope, x.value})
		}
		for _, b := range rec.Barcodes {
			if !b.Internal && !rec.Ambiguous[b.Column] {
				codes = append(codes, del{p.id, b.Type, "", b.Value})
			}
		}
	}
	j, _ := json.Marshal(ids)
	rows, err := r.tx.Query(ctx, `DELETE FROM product_identifiers i USING jsonb_to_recordset($1::jsonb) AS x(p bigint, t text, s text, v text)
		WHERE i.product_id = x.p AND i.id_type = x.t AND i.scope = x.s AND i.value <> x.v AND i.data_source_id = $2
		RETURNING i.id_type, i.scope, i.value`, j, r.src)
	if err != nil {
		return err
	}
	var a, b, c string
	if _, err = pgx.ForEachRow(rows, []any{&a, &b, &c}, func() error { delete(r.idents, ident{a, b, c}); return nil }); err != nil {
		return err
	}
	j, _ = json.Marshal(codes)
	rows, err = r.tx.Query(ctx, `DELETE FROM product_barcodes b USING jsonb_to_recordset($1::jsonb) AS x(p bigint, t text, v text)
		WHERE b.product_id = x.p AND b.barcode_type = x.t AND b.value <> x.v AND b.data_source_id = $2 RETURNING b.gtin14`, j, r.src)
	if err != nil {
		return err
	}
	_, err = pgx.ForEachRow(rows, []any{&a}, func() error { delete(r.gtins, a); return nil })
	return err
}

// merge decides what to do with one value: cur is in the catalog, last was written by the previous import, want is
// in the file. A value changed by an editor is kept; when the source changed it too, that is a conflict.
func (r *run) merge(rec *Record, fld, cur, last, want string, locked bool) bool {
	if want == cur || want == "" {
		return false
	}
	if r.o.OverwriteEdited || (cur == last && !locked) {
		return true
	}
	if want != last {
		rec.warn(EditorConflict, fld, want)
	}
	return false
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *run) apply(ctx context.Context, rec *Record, row *PlanRow) error {
	country, unit := "", (*int64)(nil)
	if v := rec.Values["country"]; v != "" {
		if country = r.countries[strings.ToLower(v)]; country == "" {
			rec.warn(CountryUnknown, "country", v)
		}
	}
	if v := rec.Values["unit"]; v != "" {
		if id, ok := r.units[strings.TrimSuffix(strings.ToLower(v), ".")]; ok {
			unit = &id
		} else {
			rec.warn(UnitUnknown, "unit", v)
		}
	}
	status := "draft"
	if rec.Archived && r.o.Archived == "archive" {
		status = "archived"
	}
	category, group := r.unclassified, r.mapped[rec.GroupCode()]
	if group.CategoryID != nil {
		category = *group.CategoryID
	}

	p, created, changed := r.state[rec.UUID], false, false
	if p == nil {
		var err error
		if p, err = r.create(ctx, rec, status, category, country); err != nil {
			return err
		}
		created = true
	} else {
		var err error
		if changed, err = r.update(ctx, rec, p, status, category, country); err != nil {
			return err
		}
	}
	if p.category == r.unclassified {
		r.res.Unclassified++
		if len(rec.Group) > 0 {
			rec.warn(CategoryUnmapped, "group", rec.GroupCode())
		}
	} else { // classified by a mapping or by an editor
		rec.Issues = slices.DeleteFunc(rec.Issues, func(i classifier.Issue) bool { return i.Code == CategoryMissing })
		row.Category = "#" + strconv.FormatInt(p.category, 10)
		if group.CategoryID != nil && *group.CategoryID == p.category {
			row.Category = group.Category
		}
	}
	row.Status = p.status

	for _, f := range []func(context.Context, *Record, *productState) (bool, error){r.saveIdentifiers, r.saveMedia, r.saveOffer} {
		ch, err := f(ctx, rec, p)
		if err != nil {
			return err
		}
		changed = changed || ch
	}
	ch, err := r.saveSourceRecord(ctx, rec, p, unit)
	if err != nil {
		return err
	}
	changed = changed || ch

	switch {
	case created:
		row.Action = "create"
		r.res.Inserted++
	case changed:
		row.Action = "update"
		r.res.Updated++
	default:
		row.Action = "unchanged"
		r.res.Unchanged++
		return nil
	}
	r.touched = append(r.touched, p.id)
	return nil
}

func (r *run) create(ctx context.Context, rec *Record, status string, category int64, country string) (*productState, error) {
	slug := classifier.Slugify(rec.Name)
	if len(slug) > 80 {
		slug = strings.Trim(slug[:80], "-")
	}
	if slug == "" {
		slug = "product"
	}
	// the whole UUID keeps slugs unique without probing: names repeat, UUIDs do not
	slug += "-" + strings.ReplaceAll(rec.UUID, "-", "")
	d := rec.Values["description"]
	p := &productState{status: status, category: category, name: rec.Name, description: d, country: country, media: map[string]bool{},
		applied: applied{Name: rec.Name, Description: d, Country: country, Status: status, CategoryID: category}}
	// sku and manufacturer_part_number stay empty: the supplier article, code and UUID are neither
	if err := r.tx.QueryRow(ctx, `INSERT INTO products (slug, primary_category_id, country_of_origin, status, data_source_id)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, slug, category, nullable(country), status, r.src).Scan(&p.id); err != nil {
		return nil, err
	}
	b := &pgx.Batch{}
	b.Queue(`INSERT INTO product_translations (product_id, locale, name, description) VALUES ($1, 'ru', $2, $3)`, p.id, rec.Name, nullable(d))
	b.Queue(`INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id) VALUES ($1, 'product', $2, $3)
		ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE SET entity_id = EXCLUDED.entity_id, last_seen_at = now()`,
		r.src, rec.UUID, p.id)
	if err := r.tx.SendBatch(ctx, b).Close(); err != nil {
		return nil, err
	}
	err := r.tx.QueryRow(ctx, `INSERT INTO product_variants (product_id, is_default) VALUES ($1, true) RETURNING id`, p.id).Scan(&p.variant)
	return p, err
}

func (r *run) update(ctx context.Context, rec *Record, p *productState, status string, category int64, country string) (bool, error) {
	changed := false
	if r.merge(rec, "name", p.name, p.applied.Name, rec.Name, p.approved) {
		p.name, changed = rec.Name, true
	}
	if r.merge(rec, "description", p.description, p.applied.Description, rec.Values["description"], p.approved) {
		p.description, changed = rec.Values["description"], true
	}
	if changed {
		if _, err := r.tx.Exec(ctx, `INSERT INTO product_translations (product_id, locale, name, description) VALUES ($1, 'ru', $2, $3)
			ON CONFLICT (product_id, locale) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description,
			  translation_method = 'source', translation_provider = NULL, translated_from = NULL,
			  review_status = 'unreviewed', reviewed_by = NULL, reviewed_at = NULL`, p.id, p.name, nullable(p.description)); err != nil {
			return false, err
		}
	}
	product := false
	if r.merge(rec, "country", p.country, p.applied.Country, country, false) {
		p.country, product = country, true
	}
	if r.merge(rec, "archived", p.status, p.applied.Status, status, false) {
		p.status, product = status, true
	}
	switch {
	case category == r.unclassified || category == p.category: // a product never loses its category
	case p.category == r.unclassified:
		p.category, product = category, true
	case p.applied.CategoryID == r.unclassified && !r.o.OverwriteEdited: // classified manually: the operator's choice wins silently
	case p.hasValues || p.status == "published": // the new category may not allow the attribute values
		if category != p.applied.CategoryID {
			rec.warn(EditorConflict, "group", rec.GroupCode())
		}
	default:
		f := func(id int64) string { return strconv.FormatInt(id, 10) }
		if r.merge(rec, "group", f(p.category), f(p.applied.CategoryID), f(category), false) {
			p.category, product = category, true
		}
	}
	if changed || product {
		if _, err := r.tx.Exec(ctx, `UPDATE products SET country_of_origin = $2, status = $3, primary_category_id = $4, version = version + 1
			WHERE id = $1`, p.id, nullable(p.country), p.status, p.category); err != nil {
			return false, err
		}
	}
	// a value equal to the file is considered imported again; an edited one keeps the previous mark
	mark := func(last *string, cur, want string) {
		if cur == want {
			*last = want
		}
	}
	mark(&p.applied.Name, p.name, rec.Name)
	mark(&p.applied.Description, p.description, rec.Values["description"])
	mark(&p.applied.Country, p.country, country)
	mark(&p.applied.Status, p.status, status)
	if p.category == category {
		p.applied.CategoryID = category
	}
	return changed || product, nil
}

func (r *run) saveIdentifiers(ctx context.Context, rec *Record, p *productState) (bool, error) {
	changed := false
	fields := map[string]struct{ code, field string }{"supplier_sku": {ArticleDuplicate, "article"}, "supplier_code": {CodeDuplicate, "code"},
		"external_code": {ExternalCodeDup, "external_code"}}
	for _, x := range r.identifiers(rec) {
		owner, ok := r.idents[x]
		if ok && owner == p.id {
			continue
		}
		if ok {
			f, known := fields[x.typ]
			if !known {
				f.code, f.field = BarcodeTaken, strings.TrimPrefix(x.scope, r.o.Source+":")
			}
			rec.warn(f.code, f.field, fmt.Sprintf("%s (id %d)", x.value, owner))
			continue
		}
		if _, err := r.tx.Exec(ctx, `INSERT INTO product_identifiers (product_id, variant_id, id_type, scope, value, data_source_id)
			VALUES ($1, $2, $3, $4, $5, $6)`, p.id, nullID(p.variant), x.typ, x.scope, x.value, r.src); err != nil {
			return false, err
		}
		r.idents[x], changed = p.id, true
	}
	for _, b := range rec.Barcodes {
		if b.Internal || rec.Ambiguous[b.Column] {
			continue
		}
		g := strings.Repeat("0", 14-len(b.Value)) + b.Value
		owner, ok := r.gtins[g]
		if ok && owner == p.id {
			continue
		}
		if ok { // possibly the same goods from another source: an operator decides, products are not merged
			rec.warn(BarcodeTaken, b.Column, fmt.Sprintf("%s (id %d)", b.Value, owner))
			continue
		}
		if _, err := r.tx.Exec(ctx, `INSERT INTO product_barcodes (product_id, variant_id, barcode_type, value, is_primary, data_source_id)
			VALUES ($1, $2, $3, $4, NOT EXISTS (SELECT 1 FROM product_barcodes WHERE product_id = $1 AND is_primary), $5)`,
			p.id, nullID(p.variant), b.Type, b.Value, r.src); err != nil {
			return false, err
		}
		r.gtins[g], changed = p.id, true
	}
	return changed, nil
}

func nullID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// saveMedia stores image links only: files are not downloaded and usage rights stay unconfirmed.
func (r *run) saveMedia(ctx context.Context, rec *Record, p *productState) (bool, error) {
	changed := false
	for _, u := range rec.Images {
		if p.media[u] {
			continue
		}
		if _, err := r.tx.Exec(ctx, `INSERT INTO product_media (product_id, media_type, source_url, is_primary, sort_order, data_source_id)
			VALUES ($1, 'image', $2, NOT EXISTS (SELECT 1 FROM product_media WHERE product_id = $1 AND is_primary),
			        (SELECT coalesce(max(sort_order) + 1, 0) FROM product_media WHERE product_id = $1), $3)`, p.id, u, r.src); err != nil {
			return false, err
		}
		p.media[u], changed = true, true
	}
	return changed, nil
}

// saveOffer writes the seller's offer and its price. The price belongs to the offer, not to the product. No stock is
// created: the file has only the minimum stock level. Without a usable price the offer is paused.
func (r *run) saveOffer(ctx context.Context, rec *Record, p *productState) (bool, error) {
	status := "active"
	if rec.Price.Amount == "" {
		status = "paused"
	}
	if p.status == "archived" || rec.Archived && r.o.Archived == "archive" {
		status = "archived"
	}
	price := priceText(rec.Price.Amount, rec.Price.Currency)
	key := strconv.FormatInt(r.seller, 10)
	if p.applied.Offers == nil {
		p.applied.Offers = map[string]appliedOffer{}
	}
	last, changed := p.applied.Offers[key], false
	if p.offer == nil {
		sku := rec.Values["article"]
		if sku == "" || rec.Ambiguous["article"] || r.skus[sku] {
			sku = "uid:" + rec.UUID // technical key: seller_sku is mandatory and unique, the article is missing or ambiguous
		}
		o := &offerState{status: status}
		if err := r.tx.QueryRow(ctx, `WITH sp AS (
			  INSERT INTO seller_products (seller_id, seller_sku, seller_title, product_id, variant_id, match_status, match_method, data_source_id)
			  VALUES ($1, $2, $3, $4, $5, 'matched', 'source_code', $6) RETURNING id)
			INSERT INTO offers (seller_product_id, status, data_source_id) SELECT id, $7, $6 FROM sp RETURNING id`,
			r.seller, sku, rec.Name, p.id, nullID(p.variant), r.src, status).Scan(&o.id); err != nil {
			return false, err
		}
		r.skus[sku] = true
		p.offer, changed = o, true
		r.res.OffersCreated++
	} else if r.merge(rec, "archived", p.offer.status, last.Status, status, false) {
		if _, err := r.tx.Exec(ctx, `UPDATE offers SET status = $2 WHERE id = $1`, p.offer.id, status); err != nil {
			return false, err
		}
		p.offer.status, changed = status, true
	}
	o := p.offer
	switch {
	case price == "" || price == o.price:
	case o.priceID == 0:
		if _, err := r.tx.Exec(ctx, `INSERT INTO offer_prices (offer_id, amount, currency) VALUES ($1, $2::text::numeric, $3)`,
			o.id, rec.Price.Amount, rec.Price.Currency); err != nil {
			return false, err
		}
		o.price, changed = price, true
		r.res.PricesCreated++
	case r.merge(rec, "price", o.price, last.Price, price, false):
		if _, err := r.tx.Exec(ctx, `UPDATE offer_prices SET amount = $2::text::numeric, currency = $3 WHERE id = $1`,
			o.priceID, rec.Price.Amount, rec.Price.Currency); err != nil {
			return false, err
		}
		o.price, changed = price, true
		r.res.PricesUpdated++
	}
	if o.price == price {
		last.Price = price
	}
	if o.status == status {
		last.Status = status
	}
	p.applied.Offers[key] = last
	return changed, nil
}

func (r *run) saveSourceRecord(ctx context.Context, rec *Record, p *productState, unit *int64) (bool, error) {
	sha := rec.hash()
	codes := map[string]string{}
	for _, c := range []string{"ean13", "ean8", "code128", "upc", "gtin"} {
		if v := rec.Values[c]; v != "" {
			codes[c] = v
		}
	}
	barcodes, _ := json.Marshal(codes)
	ap, _ := json.Marshal(p.applied)
	v := func(k string) *string { return nullable(rec.Values[k]) }
	if err := r.tx.QueryRow(ctx, `INSERT INTO product_source_records AS t (data_source_id, external_id, product_id, external_category_code,
			record_type, supplier_code, supplier_article, external_code, supplier_name, unit_id, unit_raw, vat_raw, tnved_code, weight, volume,
			barcodes_raw, is_archived, applied, record_sha256, raw_import_record_id, first_import_job_id, last_import_job_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::text::numeric, $15::text::numeric, $16, $17, $18, $19, $20, $21, $21)
		ON CONFLICT (data_source_id, external_id) DO UPDATE SET product_id = EXCLUDED.product_id,
		  external_category_code = EXCLUDED.external_category_code, record_type = EXCLUDED.record_type,
		  supplier_code = EXCLUDED.supplier_code, supplier_article = EXCLUDED.supplier_article, external_code = EXCLUDED.external_code,
		  supplier_name = EXCLUDED.supplier_name, unit_id = EXCLUDED.unit_id, unit_raw = EXCLUDED.unit_raw, vat_raw = EXCLUDED.vat_raw,
		  tnved_code = EXCLUDED.tnved_code, weight = EXCLUDED.weight, volume = EXCLUDED.volume, barcodes_raw = EXCLUDED.barcodes_raw,
		  is_archived = EXCLUDED.is_archived, applied = EXCLUDED.applied, record_sha256 = EXCLUDED.record_sha256,
		  raw_import_record_id = EXCLUDED.raw_import_record_id, last_import_job_id = EXCLUDED.last_import_job_id, last_seen_at = now()
		RETURNING t.id`,
		r.src, rec.UUID, p.id, nullable(rec.GroupCode()), v("type"), v("code"), v("article"), v("external_code"), v("supplier"), unit, v("unit"),
		v("vat"), v("tnved"), nullable(rec.Weight), nullable(rec.Volume), barcodes, rec.Archived, ap, sha, r.raw[rec.UUID+" "+hex.EncodeToString(sha)],
		r.job).Scan(&p.recID); err != nil {
		return false, err
	}
	changed := !bytes.Equal(sha, p.sha)

	// a column that is not mapped says nothing about the stored terms
	want, wantMin := p.purchase, p.minPrice
	if _, ok := r.o.Mapping["purchase_price"]; ok {
		want = rec.Purchase
	}
	if _, ok := r.o.Mapping["min_price"]; ok {
		wantMin = rec.MinPrice
	}
	if want == p.purchase && wantMin == p.minPrice {
		return changed, nil
	}
	_, err := r.tx.Exec(ctx, `INSERT INTO supplier_purchase_terms (source_record_id, purchase_price, purchase_currency, min_price, min_currency)
		VALUES ($1, $2::text::numeric, $3, $4::text::numeric, $5) ON CONFLICT (source_record_id) DO UPDATE SET
		  purchase_price = EXCLUDED.purchase_price, purchase_currency = EXCLUDED.purchase_currency,
		  min_price = EXCLUDED.min_price, min_currency = EXCLUDED.min_currency`,
		p.recID, nullable(want.Amount), nullable(want.Currency), nullable(wantMin.Amount), nullable(wantMin.Currency))
	return true, err
}

// saveReviews puts the issues of processed rows into the manual review queue. An entry decided by an operator is
// reopened only when the source value changes; entries whose problem disappeared are closed.
func (r *run) saveReviews(ctx context.Context, recs []*Record) error {
	type item struct {
		Ext   string `json:"ext"`
		Code  string `json:"code"`
		Field string `json:"field"`
		Value string `json:"value"`
		Line  int    `json:"line"`
	}
	items, uuids, seen := []item{}, []string{}, map[string]bool{}
	for _, rec := range recs {
		if rec.UUID == "" {
			continue
		}
		uuids = append(uuids, rec.UUID)
		for _, i := range rec.Issues {
			if k := rec.UUID + "|" + i.Code + "|" + i.Field; !seen[k] {
				seen[k] = true
				items = append(items, item{rec.UUID, i.Code, i.Field, i.Value, i.Line})
			}
		}
	}
	j, _ := json.Marshal(items)
	if _, err := r.tx.Exec(ctx, `INSERT INTO product_import_reviews AS q (data_source_id, external_id, product_id, reason_code, field,
			source_value, source_line, last_import_job_id)
		SELECT $1, x.ext, sr.product_id, x.code, x.field, x.value, x.line, $2
		FROM jsonb_to_recordset($3::jsonb) AS x(ext text, code text, field text, value text, line int)
		LEFT JOIN product_source_records sr ON sr.data_source_id = $1 AND sr.external_id = x.ext
		ON CONFLICT (data_source_id, external_id, reason_code, field) DO UPDATE SET
		  product_id = EXCLUDED.product_id, source_line = EXCLUDED.source_line, last_import_job_id = EXCLUDED.last_import_job_id,
		  source_value = EXCLUDED.source_value,
		  status = CASE WHEN q.source_value IS DISTINCT FROM EXCLUDED.source_value OR q.resolved_by = 'import' THEN 'open' ELSE q.status END,
		  resolved_by = CASE WHEN q.source_value IS DISTINCT FROM EXCLUDED.source_value OR q.resolved_by = 'import' THEN NULL ELSE q.resolved_by END,
		  resolved_at = CASE WHEN q.source_value IS DISTINCT FROM EXCLUDED.source_value OR q.resolved_by = 'import' THEN NULL ELSE q.resolved_at END`,
		r.src, r.job, j); err != nil {
		return err
	}
	_, err := r.tx.Exec(ctx, `UPDATE product_import_reviews q SET status = 'resolved', resolved_by = 'import', resolved_at = now(), last_import_job_id = $2
		WHERE q.data_source_id = $1 AND q.status = 'open' AND q.external_id = ANY($4) AND NOT EXISTS (
		  SELECT 1 FROM jsonb_to_recordset($3::jsonb) AS x(ext text, code text, field text)
		  WHERE x.ext = q.external_id AND x.code = q.reason_code AND x.field = q.field)`, r.src, r.job, j, uuids)
	return err
}
