package catalog

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"kaspigoods/internal/productimport"
)

// StatusCount is one confirmation status of an entity.
type StatusCount struct {
	Entity      string `json:"entity"`
	Label       string `json:"label"`
	Confirmed   int    `json:"confirmed"`
	Unconfirmed int    `json:"unconfirmed"`
	Demo        int    `json:"demo"`
	Total       int    `json:"total"`
}

// ImportJob is an import_jobs row in the history list.
type ImportJob struct {
	ID           int64           `json:"id"`
	Source       string          `json:"source"`
	SourceIsDemo bool            `json:"source_is_demo"`
	JobType      string          `json:"job_type"`
	Status       string          `json:"status"`
	DryRun       bool            `json:"is_dry_run"`
	Params       json.RawMessage `json:"params"`
	Stats        json.RawMessage `json:"stats"`
	TriggeredBy  string          `json:"triggered_by"`
	Error        *string         `json:"error_message"`
	Errors       int             `json:"errors"`
	Warnings     int             `json:"warnings"`
	CreatedAt    time.Time       `json:"created_at"`
	StartedAt    *time.Time      `json:"started_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
}

// Overview is the dashboard summary.
type Overview struct {
	Categories      int            `json:"categories"`
	RootCategories  int            `json:"root_categories"`
	Subcategories   int            `json:"subcategories"`
	LeafCategories  int            `json:"leaf_categories"`
	Attributes      int            `json:"attributes"`
	AttributeGroups int            `json:"attribute_groups"`
	Options         int            `json:"attribute_options"`
	Products        int            `json:"products"`
	ProductsStatus  map[string]int `json:"products_by_status"`
	Variants        int            `json:"variants"`
	Brands          int            `json:"brands"`
	Manufacturers   int            `json:"manufacturers"`
	Sellers         int            `json:"sellers"`
	Offers          int            `json:"offers"`
	Sources         int            `json:"sources"`
	Units           int            `json:"units"`
	CategoryClasses map[string]int `json:"categories_by_class"`
	Confirmation    []StatusCount  `json:"confirmation"`
	RecentImports   []ImportJob    `json:"recent_imports"`
}

// Overview counts the catalog (system categories excluded).
func (s *Store) Overview(ctx context.Context) (Overview, error) {
	o := Overview{ProductsStatus: map[string]int{}, CategoryClasses: map[string]int{}}
	err := s.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM categories WHERE NOT is_system),
		(SELECT count(*) FROM categories WHERE NOT is_system AND parent_id IS NULL),
		(SELECT count(*) FROM categories WHERE NOT is_system AND parent_id IS NOT NULL),
		(SELECT count(*) FROM categories WHERE NOT is_system AND is_leaf),
		(SELECT count(*) FROM attributes),
		(SELECT count(*) FROM attribute_groups),
		(SELECT count(*) FROM attribute_options),
		(SELECT count(*) FROM products),
		(SELECT count(*) FROM product_variants),
		(SELECT count(*) FROM brands),
		(SELECT count(*) FROM manufacturers),
		(SELECT count(*) FROM sellers),
		(SELECT count(*) FROM offers),
		(SELECT count(*) FROM data_sources),
		(SELECT count(*) FROM units)`).Scan(&o.Categories, &o.RootCategories, &o.Subcategories, &o.LeafCategories,
		&o.Attributes, &o.AttributeGroups, &o.Options, &o.Products, &o.Variants, &o.Brands, &o.Manufacturers, &o.Sellers,
		&o.Offers, &o.Sources, &o.Units)
	if err != nil {
		return o, err
	}
	if err := collectMap(ctx, s, `SELECT status, count(*) FROM products GROUP BY 1`, o.ProductsStatus); err != nil {
		return o, err
	}
	if err := collectMap(ctx, s, `SELECT data_class, count(*) FROM category_data_classes d JOIN categories c ON c.id = d.category_id
		WHERE NOT c.is_system GROUP BY 1`, o.CategoryClasses); err != nil {
		return o, err
	}
	// confirmed / unconfirmed / demo per entity; demo rows are counted separately and not as confirmed
	rows, err := s.Pool.Query(ctx, `
	SELECT 'categories', 'Категории (размещение)',
	       count(*) FILTER (WHERE NOT s.is_demo AND c.placement_status = 'confirmed'),
	       count(*) FILTER (WHERE NOT s.is_demo AND c.placement_status <> 'confirmed'),
	       count(*) FILTER (WHERE s.is_demo), count(*)
	FROM categories c JOIN data_sources s ON s.id = c.data_source_id WHERE NOT c.is_system
	UNION ALL
	SELECT 'attributes', 'Характеристики',
	       count(*) FILTER (WHERE NOT s.is_demo AND a.status = 'confirmed'),
	       count(*) FILTER (WHERE NOT s.is_demo AND a.status <> 'confirmed'),
	       count(*) FILTER (WHERE s.is_demo), count(*)
	FROM attributes a JOIN data_sources s ON s.id = a.data_source_id
	UNION ALL
	SELECT 'category_attributes', 'Привязки характеристик к категориям',
	       count(*) FILTER (WHERE NOT s.is_demo AND ca.status = 'confirmed'),
	       count(*) FILTER (WHERE NOT s.is_demo AND ca.status <> 'confirmed'),
	       count(*) FILTER (WHERE s.is_demo), count(*)
	FROM category_attributes ca JOIN data_sources s ON s.id = ca.data_source_id
	UNION ALL
	SELECT 'category_mappings', 'Сопоставления категорий',
	       count(*) FILTER (WHERE NOT s.is_demo AND m.status = 'confirmed'),
	       count(*) FILTER (WHERE NOT s.is_demo AND m.status = 'proposed'),
	       count(*) FILTER (WHERE s.is_demo), count(*) FILTER (WHERE m.status IN ('confirmed','proposed'))
	FROM category_external_mappings m JOIN data_sources s ON s.id = m.data_source_id
	UNION ALL
	SELECT 'attribute_mappings', 'Сопоставления характеристик',
	       count(*) FILTER (WHERE NOT s.is_demo AND m.status = 'confirmed'),
	       count(*) FILTER (WHERE NOT s.is_demo AND m.status = 'proposed'),
	       count(*) FILTER (WHERE s.is_demo), count(*) FILTER (WHERE m.status IN ('confirmed','proposed'))
	FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id
	JOIN data_sources s ON s.id = e.data_source_id
	UNION ALL
	SELECT 'translations', 'Переводы категорий (проверены оператором)',
	       count(*) FILTER (WHERE NOT s.is_demo AND t.review_status = 'approved'),
	       count(*) FILTER (WHERE NOT s.is_demo AND t.review_status = 'unreviewed'),
	       count(*) FILTER (WHERE s.is_demo), count(*) FILTER (WHERE t.review_status <> 'rejected')
	FROM category_translations t JOIN categories c ON c.id = t.category_id JOIN data_sources s ON s.id = c.data_source_id
	WHERE NOT c.is_system`)
	if err != nil {
		return o, err
	}
	o.Confirmation, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (StatusCount, error) {
		var x StatusCount
		err := r.Scan(&x.Entity, &x.Label, &x.Confirmed, &x.Unconfirmed, &x.Demo, &x.Total)
		return x, err
	})
	if err != nil {
		return o, err
	}
	o.RecentImports, _, err = s.ImportJobs(ctx, JobQuery{Limit: 10})
	for i := range o.RecentImports {
		o.RecentImports[i].hidePrivate()
	}
	return o, err
}

func collectMap(ctx context.Context, s *Store, q string, m map[string]int) error {
	rows, err := s.Pool.Query(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return err
		}
		m[k] = n
	}
	return rows.Err()
}

// hidePrivate reduces a product import to its public facts. /overview and /data-sources are readable without a token,
// while the parameters and statistics of supplier files (file name, seller, groups) belong to import:read.
func (j *ImportJob) hidePrivate() {
	if j.JobType != productimport.JobType {
		return
	}
	var st struct {
		Read int `json:"read"`
	}
	_ = json.Unmarshal(j.Stats, &st)
	j.Stats, _ = json.Marshal(st)
	j.Params, j.TriggeredBy, j.Error = json.RawMessage(`{"stage": "products"}`), "", nil
}

// JobQuery filters the import history.
type JobQuery struct {
	Source, Status, JobType string
	Limit, Offset           int
}

// ImportJobs lists import jobs, newest first.
func (s *Store) ImportJobs(ctx context.Context, q JobQuery) ([]ImportJob, int, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	var total int
	where := `($1 = '' OR s.code = $1) AND ($2 = '' OR j.status = $2) AND ($3 = '' OR j.job_type = $3)`
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM import_jobs j JOIN data_sources s ON s.id = j.data_source_id WHERE `+where,
		q.Source, q.Status, q.JobType).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT j.id, s.code, s.is_demo, j.job_type, j.status, j.is_dry_run, j.params, j.stats, j.triggered_by,
		j.error_message,
		(SELECT count(*) FROM import_errors e WHERE e.import_job_id = j.id AND e.severity IN ('error','fatal')),
		(SELECT count(*) FROM import_errors e WHERE e.import_job_id = j.id AND e.severity = 'warning'),
		j.created_at, j.started_at, j.finished_at
		FROM import_jobs j JOIN data_sources s ON s.id = j.data_source_id WHERE `+where+`
		ORDER BY j.id DESC LIMIT $4 OFFSET $5`, q.Source, q.Status, q.JobType, q.Limit, q.Offset)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ImportJob, error) {
		var j ImportJob
		err := r.Scan(&j.ID, &j.Source, &j.SourceIsDemo, &j.JobType, &j.Status, &j.DryRun, &j.Params, &j.Stats, &j.TriggeredBy,
			&j.Error, &j.Errors, &j.Warnings, &j.CreatedAt, &j.StartedAt, &j.FinishedAt)
		return j, err
	})
	return items, total, err
}
