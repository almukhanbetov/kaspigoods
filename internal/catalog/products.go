package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"kaspigoods/internal/classifier"
)

// ---------- list ----------

// ProductQuery filters the product management list (all statuses, unlike the public search).
type ProductQuery struct {
	Q          string
	Locale     string
	CategoryID int64 // with descendants
	BrandID    int64
	Status     string
	Source     string
	Demo       *bool
	Sort       string // updated (default) | name | sku | id
	Limit      int
	Offset     int
}

// ProductListItem is a product in the management list.
type ProductListItem struct {
	ID           int64     `json:"id"`
	SKU          *string   `json:"sku"`
	Slug         string    `json:"slug"`
	Name         *string   `json:"name"`
	Brand        *string   `json:"brand"`
	Model        *string   `json:"model"`
	CategoryID   int64     `json:"primary_category_id"`
	CategoryCode string    `json:"primary_category_code"`
	CategoryName string    `json:"primary_category_name"`
	Status       string    `json:"status"`
	Variants     int       `json:"variants"`
	Values       int       `json:"attribute_values"`
	MinPrice     *float64  `json:"min_price"`
	Offers       int       `json:"offers"`
	Source       string    `json:"source"`
	IsDemo       bool      `json:"is_demo"`
	UpdatedAt    time.Time `json:"updated_at"`
}

const sqlCatName = `coalesce((SELECT t.name FROM category_translations t WHERE t.category_id = %[1]s.id AND t.review_status <> 'rejected'
	ORDER BY array_position(ARRAY[%[2]s::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), %[1]s.code)`

const sqlProductName = `(SELECT t.name FROM product_translations t WHERE t.product_id = %[1]s.id
	ORDER BY array_position(ARRAY[%[2]s::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1)`

func catName(alias, loc string) string  { return fmt.Sprintf(sqlCatName, alias, loc) }
func prodName(alias, loc string) string { return fmt.Sprintf(sqlProductName, alias, loc) }

// Products lists products for the operator.
func (s *Store) Products(ctx context.Context, q ProductQuery) ([]ProductListItem, int, error) {
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 25
	}
	if !validLocale(q.Locale) {
		q.Locale = "ru"
	}
	q.Q = strings.TrimSpace(q.Q)
	where := `($1 = '' OR p.sku ILIKE '%'||$1||'%' OR p.model ILIKE '%'||$1||'%' OR p.slug ILIKE '%'||$1||'%'
	           OR p.manufacturer_part_number ILIKE '%'||$1||'%'
	           OR EXISTS (SELECT 1 FROM product_translations t WHERE t.product_id = p.id AND t.name ILIKE '%'||$1||'%')
	           OR EXISTS (SELECT 1 FROM product_barcodes b WHERE b.product_id = p.id AND b.value = $1))
	  AND ($2 = 0 OR p.primary_category_id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $2)
	           OR p.id IN (SELECT pc.product_id FROM product_categories pc JOIN category_closure cc ON cc.descendant_id = pc.category_id
	                       WHERE cc.ancestor_id = $2))
	  AND ($3 = 0 OR p.brand_id = $3)
	  AND ($4 = '' OR p.status = $4)
	  AND ($5 = '' OR s.code = $5)
	  AND ($6::boolean IS NULL OR s.is_demo = $6)`
	args := []any{q.Q, q.CategoryID, q.BrandID, q.Status, q.Source, q.Demo}
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM products p JOIN data_sources s ON s.id = p.data_source_id WHERE `+where, args...).
		Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "p.updated_at DESC, p.id DESC"
	switch q.Sort {
	case "name":
		order = "4 NULLS LAST, p.id"
	case "sku":
		order = "p.sku NULLS LAST, p.id"
	case "id":
		order = "p.id"
	}
	rows, err := s.Pool.Query(ctx, `SELECT p.id, p.sku, p.slug, `+prodName("p", "$7")+`, b.name, p.model, c.id, c.code, `+catName("c", "$7")+`,
		p.status,
		(SELECT count(*) FROM product_variants v WHERE v.product_id = p.id),
		(SELECT count(*) FROM product_attribute_values v WHERE v.product_id = p.id)
		  + (SELECT count(*) FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id WHERE pv.product_id = p.id),
		d.min_price::float8, coalesce(d.offers_count, 0), s.code, s.is_demo, p.updated_at
		FROM products p JOIN data_sources s ON s.id = p.data_source_id
		JOIN categories c ON c.id = p.primary_category_id
		LEFT JOIN brands b ON b.id = p.brand_id
		LEFT JOIN product_search_documents d ON d.product_id = p.id
		WHERE `+where+` ORDER BY `+order+` LIMIT $8 OFFSET $9`, append(args, q.Locale, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProductListItem, error) {
		var x ProductListItem
		err := r.Scan(&x.ID, &x.SKU, &x.Slug, &x.Name, &x.Brand, &x.Model, &x.CategoryID, &x.CategoryCode, &x.CategoryName, &x.Status,
			&x.Variants, &x.Values, &x.MinPrice, &x.Offers, &x.Source, &x.IsDemo, &x.UpdatedAt)
		return x, err
	})
	return items, total, err
}

// ResolveProduct accepts an id, SKU or slug.
func (s *Store) ResolveProduct(ctx context.Context, ref string) (int64, error) {
	var id int64
	n, nerr := strconv.ParseInt(ref, 10, 64)
	err := s.Pool.QueryRow(ctx, `SELECT id FROM products WHERE ($1::bigint IS NOT NULL AND id = $1) OR sku = $2 OR slug = $2
		ORDER BY (id = coalesce($1, 0)) DESC LIMIT 1`, func() *int64 {
		if nerr == nil {
			return &n
		}
		return nil
	}(), ref).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("%w: product %q", ErrNotFound, ref)
	}
	return id, err
}

// ---------- card ----------

// CategoryRef is a category in a product card.
type CategoryRef struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsLeaf    bool   `json:"is_leaf"`
	IsActive  bool   `json:"is_active"`
	IsPrimary bool   `json:"is_primary"`
	DataClass string `json:"data_class"`
	Source    string `json:"source"`
}

// ProductTranslation is a product name/description in one locale.
type ProductTranslation struct {
	Locale           string  `json:"locale"`
	Name             string  `json:"name"`
	ShortDescription *string `json:"short_description"`
	Description      *string `json:"description"`
	Method           string  `json:"translation_method"`
	Provider         *string `json:"translation_provider"`
	ReviewStatus     string  `json:"review_status"`
}

// AttrValue is one stored attribute value (product or variant level).
type AttrValue struct {
	ID          int64    `json:"id"`
	AttributeID int64    `json:"attribute_id"`
	Code        string   `json:"attribute_code"`
	Name        string   `json:"attribute_name"`
	DataType    string   `json:"data_type"`
	Locale      *string  `json:"locale"`
	OptionID    *int64   `json:"option_id"`
	OptionCode  *string  `json:"option_code"`
	String      *string  `json:"value_string"`
	Integer     *int64   `json:"value_integer"`
	Decimal     *string  `json:"value_decimal"`
	Boolean     *bool    `json:"value_boolean"`
	Date        *string  `json:"value_date"`
	Range       *string  `json:"value_range"`
	Unit        *string  `json:"unit"`
	Normalized  *string  `json:"value_normalized"`
	BaseUnit    *string  `json:"attribute_unit"`
	Display     string   `json:"display"`
	Position    int      `json:"position"`
	Source      *string  `json:"source"`
	InCategory  bool     `json:"in_category"`
	GroupName   *string  `json:"group_name"`
	SortOrder   *float64 `json:"-"`
}

// Variant is a product variant with its axis values.
type Variant struct {
	ID         int64       `json:"id"`
	SKU        *string     `json:"sku"`
	VariantKey *string     `json:"variant_key"`
	IsDefault  bool        `json:"is_default"`
	Status     string      `json:"status"`
	SortOrder  int         `json:"sort_order"`
	Values     []AttrValue `json:"values"`
	Barcodes   []string    `json:"barcodes"`
}

// Media is a product image or other media.
type Media struct {
	ID              int64           `json:"id"`
	VariantID       *int64          `json:"variant_id"`
	Type            string          `json:"media_type"`
	URL             *string         `json:"source_url"`
	StorageKey      *string         `json:"storage_key"`
	MimeType        *string         `json:"mime_type"`
	Width           *int            `json:"width"`
	Height          *int            `json:"height"`
	Alt             json.RawMessage `json:"alt"`
	IsPrimary       bool            `json:"is_primary"`
	SortOrder       int             `json:"sort_order"`
	LicenseType     string          `json:"license_type"`
	RightsHolder    *string         `json:"rights_holder"`
	RightsConfirmed bool            `json:"rights_confirmed"`
	Source          *string         `json:"source"`
}

// Identifier is a product identifier or barcode.
type Identifier struct {
	ID         int64   `json:"id"`
	Kind       string  `json:"kind"` // identifier | barcode
	Type       string  `json:"type"`
	Scope      string  `json:"scope"`
	Value      string  `json:"value"`
	GTIN14     *string `json:"gtin14,omitempty"`
	CheckValid *bool   `json:"check_digit_valid,omitempty"`
	IsPrimary  bool    `json:"is_primary"`
	VariantID  *int64  `json:"variant_id"`
	VariantSKU *string `json:"variant_sku"`
	Source     *string `json:"source"`
}

// Price is an offer price.
type Price struct {
	City      *string    `json:"city"`
	Type      string     `json:"price_type"`
	Amount    float64    `json:"amount"`
	Currency  string     `json:"currency"`
	ValidFrom time.Time  `json:"valid_from"`
	ValidTo   *time.Time `json:"valid_to"`
	IsCurrent bool       `json:"is_current"`
}

// Offer is a seller offer of the product.
type Offer struct {
	SellerID     int64   `json:"seller_id"`
	SellerCode   string  `json:"seller_code"`
	Seller       string  `json:"seller"`
	SellerSKU    string  `json:"seller_sku"`
	SellerTitle  *string `json:"seller_title"`
	MatchStatus  string  `json:"match_status"`
	MatchMethod  *string `json:"match_method"`
	VariantSKU   *string `json:"variant_sku"`
	OfferID      *int64  `json:"offer_id"`
	Condition    *string `json:"condition"`
	Status       *string `json:"status"`
	Warranty     *int    `json:"warranty_months"`
	Stock        int     `json:"stock_available"`
	Prices       []Price `json:"prices"`
	Source       string  `json:"source"`
	SourceIsDemo bool    `json:"source_is_demo"`
}

// SourceUse is a data source contributing to a product card.
type SourceUse struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	IsDemo bool   `json:"is_demo"`
	Entity string `json:"entity"`
	Count  int    `json:"count"`
}

// Violation is a validate_product() finding.
type Violation struct {
	Code        string `json:"error_code"`
	AttributeID *int64 `json:"attribute_id"`
	VariantID   *int64 `json:"variant_id"`
	Message     string `json:"message"`
}

// ProductCard is the full product card.
type ProductCard struct {
	ID              int64                `json:"id"`
	SKU             *string              `json:"sku"`
	Slug            string               `json:"slug"`
	BrandID         *int64               `json:"brand_id"`
	Brand           *string              `json:"brand"`
	ManufacturerID  *int64               `json:"manufacturer_id"`
	Manufacturer    *string              `json:"manufacturer"`
	Model           *string              `json:"model"`
	MPN             *string              `json:"manufacturer_part_number"`
	Country         *string              `json:"country_of_origin"`
	Status          string               `json:"status"`
	Version         int                  `json:"version"`
	Source          string               `json:"source"`
	SourceName      string               `json:"source_name"`
	IsDemo          bool                 `json:"is_demo"`
	ExtraAttributes json.RawMessage      `json:"extra_attributes"`
	PublishedAt     *time.Time           `json:"published_at"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
	Name            *string              `json:"name"`
	PrimaryCategory CategoryRef          `json:"primary_category"`
	Categories      []CategoryRef        `json:"categories"`
	Translations    []ProductTranslation `json:"translations"`
	Values          []AttrValue          `json:"values"`
	Variants        []Variant            `json:"variants"`
	Media           []Media              `json:"media"`
	Identifiers     []Identifier         `json:"identifiers"`
	Offers          []Offer              `json:"offers"`
	Sources         []SourceUse          `json:"sources"`
	Validation      []Violation          `json:"validation"`
}

func valuesSQL(kind string) string {
	tbl, col, filter := "product_attribute_values", "v.product_id", "v.product_id = $1"
	inCat := `EXISTS (SELECT 1 FROM product_effective_attributes e WHERE e.product_id = v.product_id AND e.attribute_id = v.attribute_id)`
	group := `(SELECT ` + groupName("g", "$2") + ` FROM product_effective_attributes e JOIN attribute_groups g ON g.id = e.group_id
	           WHERE e.product_id = v.product_id AND e.attribute_id = v.attribute_id)`
	if kind == "variant" {
		tbl, col, filter = "variant_attribute_values", "v.variant_id", "v.variant_id IN (SELECT id FROM product_variants WHERE product_id = $1)"
		inCat = `EXISTS (SELECT 1 FROM product_effective_attributes e WHERE e.product_id = $1 AND e.attribute_id = v.attribute_id)`
		group = `NULL::text`
	}
	return `SELECT ` + col + `, v.id, a.id, a.code, coalesce((SELECT t.name FROM attribute_translations t WHERE t.attribute_id = a.id
	         AND t.review_status <> 'rejected' ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), a.code),
	       v.data_type, v.locale, v.option_id, o.code, v.value_string, v.value_integer, trim_scale(v.value_decimal)::text, v.value_boolean,
	       v.value_date::text, v.value_range::text, coalesce(vu.code, au.code), trim_scale(v.value_numeric)::text, au.code,
	       CASE v.data_type
	         WHEN 'boolean' THEN CASE WHEN v.value_boolean THEN 'да' ELSE 'нет' END
	         WHEN 'enum' THEN coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
	                          ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code)
	         WHEN 'multi_enum' THEN coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
	                          ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code)
	         WHEN 'integer' THEN v.value_integer::text
	         WHEN 'decimal' THEN trim_scale(v.value_decimal)::text
	         WHEN 'date' THEN v.value_date::text
	         WHEN 'range' THEN v.value_range::text
	         ELSE v.value_string END
	         || coalesce(' ' || coalesce(vu.symbols->>$2, vu.symbols->>'ru', vu.code, au.symbols->>$2, au.symbols->>'ru', au.code), ''),
	       v.position, s.code, ` + inCat + `, ` + group + `
	FROM ` + tbl + ` v JOIN attributes a ON a.id = v.attribute_id
	LEFT JOIN attribute_options o ON o.id = v.option_id
	LEFT JOIN units vu ON vu.id = v.unit_id
	LEFT JOIN units au ON au.id = a.unit_id
	LEFT JOIN data_sources s ON s.id = v.data_source_id
	WHERE ` + filter + ` ORDER BY a.code, v.locale NULLS FIRST, v.position`
}

func groupName(alias, loc string) string {
	return fmt.Sprintf(`coalesce((SELECT t.name FROM attribute_group_translations t WHERE t.group_id = %[1]s.id AND t.review_status <> 'rejected'
	  ORDER BY array_position(ARRAY[%[2]s::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), %[1]s.names->>%[2]s, %[1]s.names->>'ru', %[1]s.code)`, alias, loc)
}

func scanValues(rows pgx.Rows) (map[int64][]AttrValue, error) {
	out := map[int64][]AttrValue{}
	defer rows.Close()
	for rows.Next() {
		var owner int64
		var v AttrValue
		if err := rows.Scan(&owner, &v.ID, &v.AttributeID, &v.Code, &v.Name, &v.DataType, &v.Locale, &v.OptionID, &v.OptionCode,
			&v.String, &v.Integer, &v.Decimal, &v.Boolean, &v.Date, &v.Range, &v.Unit, &v.Normalized, &v.BaseUnit, &v.Display,
			&v.Position, &v.Source, &v.InCategory, &v.GroupName); err != nil {
			return nil, err
		}
		out[owner] = append(out[owner], v)
	}
	return out, rows.Err()
}

func categoryRefSQL(loc string) string {
	return `SELECT c.id, c.code, ` + catName("c", loc) + `,
	  (SELECT string_agg(` + catName("a", loc) + `, ' › ' ORDER BY cc.depth DESC) FROM category_closure cc JOIN categories a ON a.id = cc.ancestor_id
	   WHERE cc.descendant_id = c.id AND NOT a.is_system),
	  c.is_leaf, c.is_active, dc.data_class, s.code
	FROM categories c JOIN data_sources s ON s.id = c.data_source_id JOIN category_data_classes dc ON dc.category_id = c.id`
}

// Product returns the full card.
func (s *Store) Product(ctx context.Context, id int64, locale string) (ProductCard, error) {
	if !validLocale(locale) {
		locale = "ru"
	}
	var p ProductCard
	err := s.Pool.QueryRow(ctx, `SELECT p.id, p.sku, p.slug, p.brand_id, b.name, p.manufacturer_id, m.name, p.model, p.manufacturer_part_number,
		p.country_of_origin, p.status, p.version, s.code, s.name, s.is_demo, p.extra_attributes, p.published_at, p.created_at, p.updated_at,
		`+prodName("p", "$2")+`, p.primary_category_id
		FROM products p JOIN data_sources s ON s.id = p.data_source_id
		LEFT JOIN brands b ON b.id = p.brand_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
		WHERE p.id = $1`, id, locale).Scan(&p.ID, &p.SKU, &p.Slug, &p.BrandID, &p.Brand, &p.ManufacturerID, &p.Manufacturer, &p.Model, &p.MPN,
		&p.Country, &p.Status, &p.Version, &p.Source, &p.SourceName, &p.IsDemo, &p.ExtraAttributes, &p.PublishedAt, &p.CreatedAt, &p.UpdatedAt,
		&p.Name, &p.PrimaryCategory.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, fmt.Errorf("%w: product %d", ErrNotFound, id)
	}
	if err != nil {
		return p, err
	}

	// categories: primary + additional
	rows, err := s.Pool.Query(ctx, categoryRefSQL("$2")+`
		JOIN (SELECT primary_category_id AS cid, true AS prim FROM products WHERE id = $1
		      UNION ALL SELECT category_id, false FROM product_categories WHERE product_id = $1) x ON x.cid = c.id
		ORDER BY x.prim DESC, c.id`, id, locale)
	if err != nil {
		return p, err
	}
	p.Categories, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CategoryRef, error) {
		var c CategoryRef
		var path *string
		err := r.Scan(&c.ID, &c.Code, &c.Name, &path, &c.IsLeaf, &c.IsActive, &c.DataClass, &c.Source)
		if path != nil {
			c.Path = *path
		}
		return c, err
	})
	if err != nil {
		return p, err
	}
	for i := range p.Categories {
		if p.Categories[i].ID == p.PrimaryCategory.ID {
			p.Categories[i].IsPrimary = true
			p.PrimaryCategory = p.Categories[i]
			break
		}
	}

	rows, err = s.Pool.Query(ctx, `SELECT locale, name, short_description, description, translation_method, translation_provider, review_status
		FROM product_translations WHERE product_id = $1 ORDER BY array_position(ARRAY['ru','kk','en'], locale::text)`, id)
	if err != nil {
		return p, err
	}
	p.Translations, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProductTranslation, error) {
		var t ProductTranslation
		err := r.Scan(&t.Locale, &t.Name, &t.ShortDescription, &t.Description, &t.Method, &t.Provider, &t.ReviewStatus)
		return t, err
	})
	if err != nil {
		return p, err
	}

	rows, err = s.Pool.Query(ctx, valuesSQL("product"), id, locale)
	if err != nil {
		return p, err
	}
	pv, err := scanValues(rows)
	if err != nil {
		return p, err
	}
	p.Values = pv[id]
	if p.Values == nil {
		p.Values = []AttrValue{}
	}

	rows, err = s.Pool.Query(ctx, `SELECT v.id, v.sku, v.variant_key, v.is_default, v.status, v.sort_order,
		coalesce((SELECT array_agg(b.value ORDER BY b.is_primary DESC, b.id) FROM product_barcodes b WHERE b.variant_id = v.id), '{}')
		FROM product_variants v WHERE v.product_id = $1 ORDER BY v.sort_order, v.id`, id)
	if err != nil {
		return p, err
	}
	p.Variants, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Variant, error) {
		var v Variant
		err := r.Scan(&v.ID, &v.SKU, &v.VariantKey, &v.IsDefault, &v.Status, &v.SortOrder, &v.Barcodes)
		return v, err
	})
	if err != nil {
		return p, err
	}
	rows, err = s.Pool.Query(ctx, valuesSQL("variant"), id, locale)
	if err != nil {
		return p, err
	}
	vv, err := scanValues(rows)
	if err != nil {
		return p, err
	}
	for i := range p.Variants {
		p.Variants[i].Values = vv[p.Variants[i].ID]
		if p.Variants[i].Values == nil {
			p.Variants[i].Values = []AttrValue{}
		}
	}

	rows, err = s.Pool.Query(ctx, `SELECT m.id, m.variant_id, m.media_type, m.source_url, m.storage_key, m.mime_type, m.width, m.height, m.alt,
		m.is_primary, m.sort_order, m.license_type, m.rights_holder, m.rights_confirmed, s.code
		FROM product_media m LEFT JOIN data_sources s ON s.id = m.data_source_id WHERE m.product_id = $1
		ORDER BY m.is_primary DESC, m.sort_order, m.id`, id)
	if err != nil {
		return p, err
	}
	p.Media, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Media, error) {
		var m Media
		err := r.Scan(&m.ID, &m.VariantID, &m.Type, &m.URL, &m.StorageKey, &m.MimeType, &m.Width, &m.Height, &m.Alt, &m.IsPrimary,
			&m.SortOrder, &m.LicenseType, &m.RightsHolder, &m.RightsConfirmed, &m.Source)
		return m, err
	})
	if err != nil {
		return p, err
	}

	rows, err = s.Pool.Query(ctx, `
		SELECT i.id, 'identifier', i.id_type, i.scope, i.value, NULL::text, NULL::boolean, false, i.variant_id, v.sku, s.code
		FROM product_identifiers i LEFT JOIN product_variants v ON v.id = i.variant_id LEFT JOIN data_sources s ON s.id = i.data_source_id
		WHERE i.product_id = $1
		UNION ALL
		SELECT b.id, 'barcode', b.barcode_type, '', b.value, b.gtin14, b.check_digit_valid, b.is_primary, b.variant_id, v.sku, s.code
		FROM product_barcodes b LEFT JOIN product_variants v ON v.id = b.variant_id LEFT JOIN data_sources s ON s.id = b.data_source_id
		WHERE b.product_id = $1
		ORDER BY 2 DESC, 1`, id)
	if err != nil {
		return p, err
	}
	p.Identifiers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Identifier, error) {
		var x Identifier
		err := r.Scan(&x.ID, &x.Kind, &x.Type, &x.Scope, &x.Value, &x.GTIN14, &x.CheckValid, &x.IsPrimary, &x.VariantID, &x.VariantSKU, &x.Source)
		return x, err
	})
	if err != nil {
		return p, err
	}

	if p.Offers, err = s.offers(ctx, id, locale); err != nil {
		return p, err
	}

	rows, err = s.Pool.Query(ctx, `SELECT s.code, s.name, s.kind, s.is_demo, x.entity, count(*)::int FROM (
		  SELECT data_source_id AS sid, 'product' AS entity FROM products WHERE id = $1
		  UNION ALL SELECT data_source_id, 'attribute_values' FROM product_attribute_values WHERE product_id = $1 AND data_source_id IS NOT NULL
		  UNION ALL SELECT v.data_source_id, 'variant_values' FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id
		            WHERE pv.product_id = $1 AND v.data_source_id IS NOT NULL
		  UNION ALL SELECT data_source_id, 'identifiers' FROM product_identifiers WHERE product_id = $1 AND data_source_id IS NOT NULL
		  UNION ALL SELECT data_source_id, 'barcodes' FROM product_barcodes WHERE product_id = $1 AND data_source_id IS NOT NULL
		  UNION ALL SELECT data_source_id, 'media' FROM product_media WHERE product_id = $1 AND data_source_id IS NOT NULL
		  UNION ALL SELECT data_source_id, 'categories' FROM product_categories WHERE product_id = $1 AND data_source_id IS NOT NULL
		  UNION ALL SELECT sp.data_source_id, 'seller_products' FROM seller_products sp WHERE sp.product_id = $1
		  UNION ALL SELECT e.data_source_id, 'external_identifiers' FROM external_identifiers e
		            WHERE e.entity_type = 'product' AND e.entity_id = $1
		) x JOIN data_sources s ON s.id = x.sid GROUP BY 1, 2, 3, 4, 5 ORDER BY 1, 5`, id)
	if err != nil {
		return p, err
	}
	p.Sources, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SourceUse, error) {
		var x SourceUse
		err := r.Scan(&x.Source, &x.Name, &x.Kind, &x.IsDemo, &x.Entity, &x.Count)
		return x, err
	})
	if err != nil {
		return p, err
	}

	rows, err = s.Pool.Query(ctx, `SELECT error_code, attribute_id, variant_id, message FROM validate_product($1)`, id)
	if err != nil {
		return p, err
	}
	p.Validation, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Violation, error) {
		var v Violation
		err := r.Scan(&v.Code, &v.AttributeID, &v.VariantID, &v.Message)
		return v, err
	})
	return p, err
}

func (s *Store) offers(ctx context.Context, productID int64, locale string) ([]Offer, error) {
	rows, err := s.Pool.Query(ctx, `SELECT x.id, x.code, x.name, sp.seller_sku, sp.seller_title, sp.match_status, sp.match_method, v.sku,
		o.id, o.condition, o.status, o.warranty_months,
		coalesce((SELECT sum(greatest(si.quantity - si.reserved, 0)) FROM stock_items si WHERE si.offer_id = o.id), 0)::int,
		s.code, s.is_demo
		FROM seller_products sp JOIN sellers x ON x.id = sp.seller_id JOIN data_sources s ON s.id = sp.data_source_id
		LEFT JOIN product_variants v ON v.id = sp.variant_id
		LEFT JOIN offers o ON o.seller_product_id = sp.id
		WHERE sp.product_id = $1 ORDER BY x.name, sp.seller_sku, o.id`, productID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Offer, error) {
		var o Offer
		err := r.Scan(&o.SellerID, &o.SellerCode, &o.Seller, &o.SellerSKU, &o.SellerTitle, &o.MatchStatus, &o.MatchMethod, &o.VariantSKU,
			&o.OfferID, &o.Condition, &o.Status, &o.Warranty, &o.Stock, &o.Source, &o.SourceIsDemo)
		return o, err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Prices = []Price{}
		if out[i].OfferID == nil {
			continue
		}
		rows, err := s.Pool.Query(ctx, `SELECT coalesce(c.names->>$2, c.names->>'ru'), op.price_type, op.amount::float8, op.currency,
			op.valid_from, op.valid_to, (op.valid_from <= now() AND (op.valid_to IS NULL OR op.valid_to > now()))
			FROM offer_prices op LEFT JOIN cities c ON c.id = op.city_id WHERE op.offer_id = $1 ORDER BY op.valid_from DESC, op.id`,
			*out[i].OfferID, locale)
		if err != nil {
			return nil, err
		}
		out[i].Prices, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Price, error) {
			var p Price
			err := r.Scan(&p.City, &p.Type, &p.Amount, &p.Currency, &p.ValidFrom, &p.ValidTo, &p.IsCurrent)
			return p, err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---------- create / update ----------

// ProductInput is the editable general part of a product.
type ProductInput struct {
	SKU               *string           `json:"sku"`
	Slug              *string           `json:"slug"`
	BrandID           *int64            `json:"brand_id"`
	ManufacturerID    *int64            `json:"manufacturer_id"`
	Model             *string           `json:"model"`
	MPN               *string           `json:"manufacturer_part_number"`
	Country           *string           `json:"country_of_origin"`
	PrimaryCategoryID int64             `json:"primary_category_id"`
	ExtraCategoryIDs  []int64           `json:"extra_category_ids"`
	Status            string            `json:"status"`
	Source            string            `json:"source"` // create only; default kaspigoods_core
	Names             map[string]string `json:"names"`
	ShortDescriptions map[string]string `json:"short_descriptions"`
	Descriptions      map[string]string `json:"descriptions"`
	Version           *int              `json:"version"` // optimistic lock on update
	// Values (update only): when present, the attribute values are replaced in the same transaction, after the
	// category change, so a category change and values that break the new category rules are rejected together.
	Values *[]ValueInput `json:"values"`
}

// SaveResult reports the effects of a product write.
type SaveResult struct {
	ID            int64 `json:"id"`
	Version       int   `json:"version"`
	RemovedValues int   `json:"removed_values"` // values of attributes no longer defined after a category change
	Created       bool  `json:"created"`
	ProductValues *int  `json:"product_values,omitempty"`
	VariantValues *int  `json:"variant_values,omitempty"`
}

var productStatuses = map[string]bool{"draft": true, "pending_review": true, "published": true, "archived": true, "blocked": true}

func (in *ProductInput) validate(create bool) error {
	if in.PrimaryCategoryID <= 0 {
		return fmt.Errorf("%w: primary_category_id is required", ErrInvalid)
	}
	if strings.TrimSpace(in.Names["ru"]) == "" {
		return fmt.Errorf("%w: names.ru is required", ErrInvalid)
	}
	for l := range in.Names {
		if !validLocale(l) {
			return fmt.Errorf("%w: unknown locale %q", ErrInvalid, l)
		}
	}
	if in.Status == "" {
		in.Status = "draft"
	}
	if !productStatuses[in.Status] {
		return fmt.Errorf("%w: unknown status %q", ErrInvalid, in.Status)
	}
	if create && in.Status == "published" {
		return fmt.Errorf("%w: a new product is created as draft; publish it after filling the attributes", ErrInvalid)
	}
	if in.SKU != nil { // keep "present but empty" (clears the SKU on update) apart from "omitted" (keeps it)
		v := strings.TrimSpace(*in.SKU)
		in.SKU = &v
	}
	in.Slug, in.Model, in.MPN = trimPtr(in.Slug), trimPtr(in.Model), trimPtr(in.MPN)
	if c := trimPtr(in.Country); c != nil {
		u := strings.ToUpper(*c)
		in.Country = &u
	} else {
		in.Country = nil
	}
	return nil
}

// CreateProduct creates a draft product with translations and a default variant.
func (s *Store) CreateProduct(ctx context.Context, in ProductInput, a classifier.Actor) (SaveResult, error) {
	var res SaveResult
	if err := in.validate(true); err != nil {
		return res, err
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		src, err := sourceID(ctx, tx, in.Source)
		if err != nil {
			return err
		}
		slug := ""
		if in.Slug != nil {
			slug = classifier.Slugify(*in.Slug)
		}
		if slug == "" {
			slug = classifier.Slugify(in.Names["ru"])
		}
		if slug, err = uniqueSlug(ctx, tx, "products", slug, 0); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO products (sku, slug, brand_id, manufacturer_id, model, manufacturer_part_number,
			primary_category_id, country_of_origin, status, data_source_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id, version`,
			trimPtr(in.SKU), slug, in.BrandID, in.ManufacturerID, in.Model, in.MPN, in.PrimaryCategoryID, in.Country, in.Status, src).
			Scan(&res.ID, &res.Version)
		if err != nil {
			return err
		}
		if err := saveProductTexts(ctx, tx, res.ID, in); err != nil {
			return err
		}
		if err := saveExtraCategories(ctx, tx, res.ID, in, src); err != nil {
			return err
		}
		var vsku *string
		if sku := trimPtr(in.SKU); sku != nil {
			x := *sku + "-STD"
			vsku = &x
		}
		if _, err := tx.Exec(ctx, `INSERT INTO product_variants (product_id, sku, is_default) VALUES ($1, $2, true)`, res.ID, vsku); err != nil {
			return err
		}
		res.Created = true
		_, err = tx.Exec(ctx, `SELECT refresh_product_search_document($1)`, res.ID)
		return err
	})
	return res, err
}

// UpdateProduct updates the general part. When the primary or additional categories change, values of
// attributes that are no longer defined for the product categories are removed (reported in RemovedValues).
func (s *Store) UpdateProduct(ctx context.Context, id int64, in ProductInput, a classifier.Actor) (SaveResult, error) {
	res := SaveResult{ID: id}
	if err := in.validate(false); err != nil {
		return res, err
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		// the publication check runs at commit, after categories, values and status are consistent
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS products_publish_validate DEFERRED`); err != nil {
			return err
		}
		var version int
		var src int64
		var slug string
		err := tx.QueryRow(ctx, `SELECT version, data_source_id, slug FROM products WHERE id = $1 FOR UPDATE`, id).Scan(&version, &src, &slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: product %d", ErrNotFound, id)
		}
		if err != nil {
			return err
		}
		if in.Version != nil && *in.Version != version {
			return fmt.Errorf("%w: the product was changed by someone else (version %d, yours %d); reload the card", ErrInvalid, version, *in.Version)
		}
		if in.Slug != nil {
			if v := classifier.Slugify(*in.Slug); v != "" && v != slug {
				if slug, err = uniqueSlug(ctx, tx, "products", v, id); err != nil {
					return err
				}
			}
		}
		// status last: publishing is validated by the database (products_publish_validate) at the end of the statement
		// the SKU is an identifier: an omitted "sku" keeps it, an empty string clears it
		_, err = tx.Exec(ctx, `UPDATE products SET sku = CASE WHEN $10 THEN $2 ELSE sku END, slug = $3, brand_id = $4,
			manufacturer_id = $5, model = $6, manufacturer_part_number = $7, primary_category_id = $8, country_of_origin = $9,
			version = version + 1
			WHERE id = $1`, id, trimPtr(in.SKU), slug, in.BrandID, in.ManufacturerID, in.Model, in.MPN, in.PrimaryCategoryID, in.Country,
			in.SKU != nil)
		if err != nil {
			return err
		}
		if err := saveProductTexts(ctx, tx, id, in); err != nil {
			return err
		}
		if err := saveExtraCategories(ctx, tx, id, in, src); err != nil {
			return err
		}
		if res.RemovedValues, err = removeOrphanValues(ctx, tx, id); err != nil {
			return err
		}
		if in.Values != nil {
			vr, err := saveValuesTx(ctx, tx, id, src, *in.Values)
			if err != nil {
				return err
			}
			res.ProductValues, res.VariantValues = &vr.ProductValues, &vr.VariantValues
		}
		if err := tx.QueryRow(ctx, `UPDATE products SET status = $2 WHERE id = $1 RETURNING version`, id, in.Status).Scan(&res.Version); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `SELECT refresh_product_search_document($1)`, id)
		return err
	})
	return res, err
}

func saveProductTexts(ctx context.Context, tx pgx.Tx, id int64, in ProductInput) error {
	for _, l := range Locales {
		name := strings.TrimSpace(in.Names[l])
		short := trimPtr(ptr(in.ShortDescriptions[l]))
		descr := trimPtr(ptr(in.Descriptions[l]))
		if name == "" {
			if l == "ru" {
				continue
			}
			if _, err := tx.Exec(ctx, `DELETE FROM product_translations WHERE product_id = $1 AND locale = $2`, id, l); err != nil {
				return err
			}
			continue
		}
		// an operator edit becomes a manual translation; unchanged rows keep their method and review status
		if _, err := tx.Exec(ctx, `INSERT INTO product_translations AS t (product_id, locale, name, short_description, description, translation_method)
			VALUES ($1, $2, $3, $4, $5, 'manual')
			ON CONFLICT (product_id, locale) DO UPDATE SET name = EXCLUDED.name, short_description = EXCLUDED.short_description,
			  description = EXCLUDED.description, translation_method = 'manual', translation_provider = NULL, translated_from = NULL,
			  review_status = 'unreviewed', reviewed_by = NULL, reviewed_at = NULL
			WHERE (t.name, t.short_description, t.description) IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.short_description, EXCLUDED.description)`,
			id, l, name, short, descr); err != nil {
			return err
		}
	}
	return nil
}

func ptr(s string) *string { return &s }

func saveExtraCategories(ctx context.Context, tx pgx.Tx, id int64, in ProductInput, src int64) error {
	extra := []int64{}
	for _, c := range in.ExtraCategoryIDs {
		if c > 0 && c != in.PrimaryCategoryID {
			extra = append(extra, c)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_categories WHERE product_id = $1 AND NOT (category_id = ANY($2))`, id, extra); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO product_categories (product_id, category_id, data_source_id)
		SELECT $1, c, $3 FROM unnest($2::bigint[]) c ON CONFLICT DO NOTHING`, id, extra, src)
	return err
}

func removeOrphanValues(ctx context.Context, tx pgx.Tx, id int64) (int, error) {
	t1, err := tx.Exec(ctx, `DELETE FROM product_attribute_values v WHERE v.product_id = $1 AND NOT EXISTS (
		SELECT 1 FROM product_effective_attributes e WHERE e.product_id = $1 AND e.attribute_id = v.attribute_id AND NOT e.is_variant)`, id)
	if err != nil {
		return 0, err
	}
	t2, err := tx.Exec(ctx, `DELETE FROM variant_attribute_values v USING product_variants pv
		WHERE pv.id = v.variant_id AND pv.product_id = $1 AND NOT EXISTS (
		SELECT 1 FROM product_effective_attributes e WHERE e.product_id = $1 AND e.attribute_id = v.attribute_id AND e.is_variant)`, id)
	if err != nil {
		return 0, err
	}
	return int(t1.RowsAffected() + t2.RowsAffected()), nil
}

// ---------- attribute values ----------

// ValueInput is one attribute value from the dynamic form. Exactly the field matching the attribute type is used:
// option_ids (enum: one, multi_enum: many), string (+ locale for localizable attributes), number (+ unit code),
// boolean, date (YYYY-MM-DD), range_min/range_max.
type ValueInput struct {
	AttributeID int64   `json:"attribute_id"`
	OptionIDs   []int64 `json:"option_ids"`
	String      *string `json:"string"`
	Locale      *string `json:"locale"`
	Number      *string `json:"number"`
	Unit        *string `json:"unit"`
	Boolean     *bool   `json:"boolean"`
	Date        *string `json:"date"`
	RangeMin    *string `json:"range_min"`
	RangeMax    *string `json:"range_max"`
}

// ValuesResult reports SaveValues.
type ValuesResult struct {
	ProductValues int `json:"product_values"`
	VariantValues int `json:"variant_values"`
	Version       int `json:"version"`
}

type valueRow struct {
	Entity   int64   `json:"entity"`
	Attr     int64   `json:"attribute_id"`
	Type     string  `json:"data_type"`
	Locale   *string `json:"locale"`
	Option   *int64  `json:"option_id"`
	Str      *string `json:"value_string"`
	Int      *int64  `json:"value_integer"`
	Dec      *string `json:"value_decimal"`
	Bool     *bool   `json:"value_boolean"`
	Date     *string `json:"value_date"`
	Range    *string `json:"value_range"`
	Unit     *int64  `json:"unit_id"`
	Raw      *string `json:"raw_value"`
	Position int     `json:"position"`
	Variant  bool    `json:"-"`
}

type effAttr struct {
	code     string
	dataType string
	variant  bool
	multiple bool
	unitQty  *string
	local    bool
}

// SaveValues replaces the attribute values of a product with the submitted form. Variant-axis attributes are
// written to the only variant of a single-variant product; products with several variants keep axis values on
// their variants. All rules (category, type, unit, option, multiplicity, validation_rules) are enforced by the
// database triggers; a violation rolls back the whole save.
func (s *Store) SaveValues(ctx context.Context, productID int64, values []ValueInput, version *int, a classifier.Actor) (ValuesResult, error) {
	var res ValuesResult
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS products_publish_validate DEFERRED`); err != nil {
			return err
		}
		var cur, src int64
		var curVersion int
		err := tx.QueryRow(ctx, `SELECT id, version, data_source_id FROM products WHERE id = $1 FOR UPDATE`, productID).Scan(&cur, &curVersion, &src)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: product %d", ErrNotFound, productID)
		}
		if err != nil {
			return err
		}
		if version != nil && *version != curVersion {
			return fmt.Errorf("%w: the product was changed by someone else (version %d, yours %d); reload the card", ErrInvalid, curVersion, *version)
		}
		vr, err := saveValuesTx(ctx, tx, productID, src, values)
		if err != nil {
			return err
		}
		res = vr
		// bump the version; for a published product this re-runs the publication check (products_publish_validate)
		if err := tx.QueryRow(ctx, `UPDATE products SET version = version + 1 WHERE id = $1 RETURNING version`, productID).Scan(&res.Version); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `SELECT refresh_product_search_document($1)`, productID)
		return err
	})
	return res, err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func buildRows(ctx context.Context, tx pgx.Tx, in ValueInput, ea effAttr) ([]valueRow, error) {
	base := valueRow{Attr: in.AttributeID, Type: ea.dataType}
	bad := func(f string, args ...any) error {
		return fmt.Errorf("%w: attribute %q: %s", ErrInvalid, ea.code, fmt.Sprintf(f, args...))
	}
	switch ea.dataType {
	case "enum", "multi_enum":
		if len(in.OptionIDs) == 0 {
			return nil, bad("option_ids required")
		}
		if ea.dataType == "enum" && len(in.OptionIDs) > 1 {
			return nil, bad("accepts one option")
		}
		var rs []valueRow
		seen := map[int64]bool{}
		for _, o := range in.OptionIDs {
			if seen[o] {
				continue
			}
			seen[o] = true
			r := base
			o := o
			r.Option = &o
			rs = append(rs, r)
		}
		return rs, nil
	case "string":
		v := trimPtr(in.String)
		if v == nil {
			return nil, bad("string value required")
		}
		r := base
		r.Str = v
		if ea.local {
			l := deref(in.Locale)
			if !validLocale(l) {
				return nil, bad("localizable attribute: locale ru|kk|en required")
			}
			r.Locale = &l
		}
		return []valueRow{r}, nil
	case "integer", "decimal":
		v := trimPtr(in.Number)
		if v == nil {
			return nil, bad("number required")
		}
		n := strings.ReplaceAll(*v, ",", ".")
		r := base
		r.Raw = v
		if ea.dataType == "integer" {
			i, err := strconv.ParseInt(n, 10, 64)
			if err != nil {
				return nil, bad("%q is not an integer", *v)
			}
			r.Int = &i
		} else {
			if _, err := strconv.ParseFloat(n, 64); err != nil {
				return nil, bad("%q is not a number", *v)
			}
			r.Dec = &n
		}
		if u := trimPtr(in.Unit); u != nil {
			var uid int64
			err := tx.QueryRow(ctx, `SELECT id FROM units WHERE code = $1`, *u).Scan(&uid)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, bad("unknown unit %q", *u)
			}
			if err != nil {
				return nil, err
			}
			r.Unit = &uid
		}
		return []valueRow{r}, nil
	case "boolean":
		if in.Boolean == nil {
			return nil, bad("boolean required")
		}
		r := base
		r.Bool = in.Boolean
		return []valueRow{r}, nil
	case "date":
		v := trimPtr(in.Date)
		if v == nil {
			return nil, bad("date required")
		}
		if _, err := time.Parse("2006-01-02", *v); err != nil {
			return nil, bad("%q is not a date (YYYY-MM-DD)", *v)
		}
		r := base
		r.Date = v
		return []valueRow{r}, nil
	case "range":
		lo, hi := trimPtr(in.RangeMin), trimPtr(in.RangeMax)
		if lo == nil && hi == nil {
			return nil, bad("range_min or range_max required")
		}
		f := func(p *string) (string, error) {
			if p == nil {
				return "", nil
			}
			n := strings.ReplaceAll(*p, ",", ".")
			if _, err := strconv.ParseFloat(n, 64); err != nil {
				return "", bad("%q is not a number", *p)
			}
			return n, nil
		}
		l, err := f(lo)
		if err != nil {
			return nil, err
		}
		h, err := f(hi)
		if err != nil {
			return nil, err
		}
		rg := "[" + l + "," + h + "]"
		if h == "" {
			rg = "[" + l + ",)"
		}
		r := base
		r.Range = &rg
		return []valueRow{r}, nil
	}
	return nil, bad("unsupported data type %s", ea.dataType)
}

// saveValuesTx replaces the product and single-variant axis values inside the caller's transaction.
func saveValuesTx(ctx context.Context, tx pgx.Tx, productID, src int64, values []ValueInput) (ValuesResult, error) {
	var res ValuesResult
	eff := map[int64]effAttr{}
	rows, err := tx.Query(ctx, `SELECT e.attribute_id, a.code, a.data_type, e.is_variant, e.is_multiple, u.quantity, a.is_localizable
		FROM product_effective_attributes e JOIN attributes a ON a.id = e.attribute_id LEFT JOIN units u ON u.id = a.unit_id
		WHERE e.product_id = $1`, productID)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var id int64
		var x effAttr
		if err := rows.Scan(&id, &x.code, &x.dataType, &x.variant, &x.multiple, &x.unitQty, &x.local); err != nil {
			rows.Close()
			return res, err
		}
		eff[id] = x
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	var variants []int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(id ORDER BY is_default DESC, id), '{}') FROM product_variants WHERE product_id = $1`,
		productID).Scan(&variants); err != nil {
		return res, err
	}

	var out []valueRow
	pos := map[string]int{}
	for _, in := range values {
		ea, ok := eff[in.AttributeID]
		if !ok {
			return res, fmt.Errorf("%w: attribute %d is not defined for the product categories", ErrInvalid, in.AttributeID)
		}
		entity := productID
		if ea.variant {
			if len(variants) != 1 {
				return res, fmt.Errorf("%w: attribute %q is a variant axis and the product has %d variants: set it on each variant",
					ErrInvalid, ea.code, len(variants))
			}
			entity = variants[0]
		}
		rs, err := buildRows(ctx, tx, in, ea)
		if err != nil {
			return res, err
		}
		for _, r := range rs {
			key := fmt.Sprintf("%d|%v", r.Attr, deref(r.Locale))
			r.Position = pos[key]
			pos[key]++
			r.Entity, r.Variant = entity, ea.variant
			out = append(out, r)
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM product_attribute_values WHERE product_id = $1`, productID); err != nil {
		return res, err
	}
	if len(variants) == 1 {
		if _, err := tx.Exec(ctx, `DELETE FROM variant_attribute_values v WHERE v.variant_id = $1 AND EXISTS (
			SELECT 1 FROM product_effective_attributes e WHERE e.product_id = $2 AND e.attribute_id = v.attribute_id AND e.is_variant)`,
			variants[0], productID); err != nil {
			return res, err
		}
	}
	var prod, vars []valueRow
	for _, r := range out {
		if r.Variant {
			vars = append(vars, r)
		} else {
			prod = append(prod, r)
		}
	}
	const cols = `attribute_id, data_type, locale, option_id, value_string, value_integer, value_decimal, value_boolean, value_date,
		value_range, unit_id, raw_value, position, data_source_id`
	const sel = `x.attribute_id, x.data_type, x.locale, x.option_id, x.value_string, x.value_integer, x.value_decimal, x.value_boolean,
		x.value_date, x.value_range::numrange, x.unit_id, x.raw_value, x.position, $2
		FROM jsonb_to_recordset($1) AS x(entity bigint, attribute_id bigint, data_type text, locale text, option_id bigint,
		  value_string text, value_integer bigint, value_decimal numeric, value_boolean boolean, value_date date, value_range text,
		  unit_id bigint, raw_value text, position smallint)`
	if len(prod) > 0 {
		b, _ := json.Marshal(prod)
		tag, err := tx.Exec(ctx, `INSERT INTO product_attribute_values (product_id, `+cols+`) SELECT x.entity, `+sel, b, src)
		if err != nil {
			return res, err
		}
		res.ProductValues = int(tag.RowsAffected())
	}
	if len(vars) > 0 {
		b, _ := json.Marshal(vars)
		tag, err := tx.Exec(ctx, `INSERT INTO variant_attribute_values (variant_id, `+cols+`) SELECT x.entity, `+sel, b, src)
		if err != nil {
			return res, err
		}
		res.VariantValues = int(tag.RowsAffected())
	}
	return res, nil
}
