package catalog

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ListQuery is a paged search of a reference list.
type ListQuery struct {
	Q             string
	Locale        string
	Limit, Offset int
}

func (q *ListQuery) norm() {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	q.Q = strings.TrimSpace(q.Q)
	if !validLocale(q.Locale) {
		q.Locale = "ru"
	}
}

// Brand is a brands row with usage counts.
type Brand struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Slug         string  `json:"slug"`
	DisplayName  *string `json:"display_name"`
	Manufacturer *string `json:"manufacturer"`
	Country      *string `json:"country_code"`
	Website      *string `json:"website"`
	IsActive     bool    `json:"is_active"`
	Source       string  `json:"source"`
	IsDemo       bool    `json:"is_demo"`
	Products     int     `json:"products"`
	Categories   int     `json:"categories"`
}

// Brands lists brands.
func (s *Store) Brands(ctx context.Context, q ListQuery) ([]Brand, int, error) {
	q.norm()
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM brands b WHERE $1 = '' OR b.name ILIKE '%'||$1||'%' OR b.slug ILIKE '%'||$1||'%'`, q.Q).
		Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT b.id, b.name, b.slug, t.display_name, m.name, b.country_code, b.website, b.is_active, s.code, s.is_demo,
		(SELECT count(*) FROM products p WHERE p.brand_id = b.id),
		(SELECT count(*) FROM brand_categories bc WHERE bc.brand_id = b.id)
		FROM brands b JOIN data_sources s ON s.id = b.data_source_id
		LEFT JOIN manufacturers m ON m.id = b.manufacturer_id
		LEFT JOIN brand_translations t ON t.brand_id = b.id AND t.locale = $2
		WHERE $1 = '' OR b.name ILIKE '%'||$1||'%' OR b.slug ILIKE '%'||$1||'%'
		ORDER BY b.name LIMIT $3 OFFSET $4`, q.Q, q.Locale, q.Limit, q.Offset)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Brand, error) {
		var b Brand
		err := r.Scan(&b.ID, &b.Name, &b.Slug, &b.DisplayName, &b.Manufacturer, &b.Country, &b.Website, &b.IsActive, &b.Source, &b.IsDemo,
			&b.Products, &b.Categories)
		return b, err
	})
	return items, total, err
}

// Manufacturer is a manufacturers row with usage counts.
type Manufacturer struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	LegalName *string `json:"legal_name"`
	Country   *string `json:"country_code"`
	Website   *string `json:"website"`
	Source    string  `json:"source"`
	IsDemo    bool    `json:"is_demo"`
	Brands    int     `json:"brands"`
	Products  int     `json:"products"`
}

// Manufacturers lists manufacturers.
func (s *Store) Manufacturers(ctx context.Context, q ListQuery) ([]Manufacturer, int, error) {
	q.norm()
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM manufacturers m WHERE $1 = '' OR m.name ILIKE '%'||$1||'%'`, q.Q).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT m.id, m.name, m.legal_name, m.country_code, m.website, s.code, s.is_demo,
		(SELECT count(*) FROM brands b WHERE b.manufacturer_id = m.id),
		(SELECT count(*) FROM products p WHERE p.manufacturer_id = m.id)
		FROM manufacturers m JOIN data_sources s ON s.id = m.data_source_id
		WHERE $1 = '' OR m.name ILIKE '%'||$1||'%'
		ORDER BY m.name LIMIT $2 OFFSET $3`, q.Q, q.Limit, q.Offset)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Manufacturer, error) {
		var m Manufacturer
		err := r.Scan(&m.ID, &m.Name, &m.LegalName, &m.Country, &m.Website, &m.Source, &m.IsDemo, &m.Brands, &m.Products)
		return m, err
	})
	return items, total, err
}

// Seller is a sellers row with usage counts.
type Seller struct {
	ID         int64   `json:"id"`
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	LegalName  *string `json:"legal_name"`
	BIN        *string `json:"bin"`
	Status     string  `json:"status"`
	Source     string  `json:"source"`
	IsDemo     bool    `json:"is_demo"`
	Products   int     `json:"seller_products"`
	Matched    int     `json:"matched_products"`
	Offers     int     `json:"active_offers"`
	Warehouses int     `json:"warehouses"`
}

// Sellers lists sellers.
func (s *Store) Sellers(ctx context.Context, q ListQuery) ([]Seller, int, error) {
	q.norm()
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM sellers x WHERE $1 = '' OR x.name ILIKE '%'||$1||'%' OR x.code ILIKE '%'||$1||'%'`, q.Q).
		Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT x.id, x.code, x.name, x.legal_name, x.bin, x.status, s.code, s.is_demo,
		(SELECT count(*) FROM seller_products sp WHERE sp.seller_id = x.id),
		(SELECT count(*) FROM seller_products sp WHERE sp.seller_id = x.id AND sp.match_status = 'matched'),
		(SELECT count(*) FROM offers o JOIN seller_products sp ON sp.id = o.seller_product_id WHERE sp.seller_id = x.id AND o.status = 'active'),
		(SELECT count(*) FROM warehouses w WHERE w.seller_id = x.id)
		FROM sellers x JOIN data_sources s ON s.id = x.data_source_id
		WHERE $1 = '' OR x.name ILIKE '%'||$1||'%' OR x.code ILIKE '%'||$1||'%'
		ORDER BY x.name LIMIT $2 OFFSET $3`, q.Q, q.Limit, q.Offset)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Seller, error) {
		var x Seller
		err := r.Scan(&x.ID, &x.Code, &x.Name, &x.LegalName, &x.BIN, &x.Status, &x.Source, &x.IsDemo, &x.Products, &x.Matched,
			&x.Offers, &x.Warehouses)
		return x, err
	})
	return items, total, err
}

// Country is an ISO 3166-1 country.
type Country struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Countries lists countries with the name in the locale.
func (s *Store) Countries(ctx context.Context, locale string) ([]Country, error) {
	if !validLocale(locale) {
		locale = "ru"
	}
	rows, err := s.Pool.Query(ctx, `SELECT code, coalesce(names->>$1, names->>'ru') FROM countries ORDER BY 2`, locale)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Country, error) {
		var c Country
		err := r.Scan(&c.Code, &c.Name)
		return c, err
	})
}

// Source is a data source with its usage terms and volume.
type Source struct {
	ID            int64           `json:"id"`
	Code          string          `json:"code"`
	Name          string          `json:"name"`
	Kind          string          `json:"kind"`
	BaseURL       *string         `json:"base_url"`
	IsDemo        bool            `json:"is_demo"`
	IsAuthorized  bool            `json:"is_authorized"`
	IsActive      bool            `json:"is_active"`
	UsageScope    string          `json:"usage_scope"`
	LicenseStatus string          `json:"license_status"`
	LicenseNotes  *string         `json:"license_notes"`
	Config        json.RawMessage `json:"config"`
	Counts        map[string]int  `json:"counts"`
	LastImport    *ImportJob      `json:"last_import"`
}

// Sources lists data sources with the number of records of each kind.
func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.Pool.Query(ctx, `SELECT s.id, s.code, s.name, s.kind, s.base_url, s.is_demo, s.is_authorized, s.is_active,
		s.usage_scope, s.license_status, s.license_notes, s.config,
		jsonb_build_object(
		  'categories', (SELECT count(*) FROM categories x WHERE x.data_source_id = s.id),
		  'external_categories', (SELECT count(*) FROM external_categories x WHERE x.data_source_id = s.id),
		  'attributes', (SELECT count(*) FROM attributes x WHERE x.data_source_id = s.id),
		  'external_attributes', (SELECT count(*) FROM external_attributes x WHERE x.data_source_id = s.id),
		  'attribute_options', (SELECT count(*) FROM attribute_options x WHERE x.data_source_id = s.id),
		  'products', (SELECT count(*) FROM products x WHERE x.data_source_id = s.id),
		  'brands', (SELECT count(*) FROM brands x WHERE x.data_source_id = s.id),
		  'sellers', (SELECT count(*) FROM sellers x WHERE x.data_source_id = s.id),
		  'import_jobs', (SELECT count(*) FROM import_jobs x WHERE x.data_source_id = s.id))
		FROM data_sources s ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Source, error) {
		var x Source
		var counts []byte
		err := r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.BaseURL, &x.IsDemo, &x.IsAuthorized, &x.IsActive, &x.UsageScope,
			&x.LicenseStatus, &x.LicenseNotes, &x.Config, &counts)
		if err == nil {
			err = json.Unmarshal(counts, &x.Counts)
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		jobs, _, err := s.ImportJobs(ctx, JobQuery{Source: out[i].Code, Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(jobs) > 0 {
			jobs[0].hidePrivate()
			out[i].LastImport = &jobs[0]
		}
	}
	return out, nil
}
