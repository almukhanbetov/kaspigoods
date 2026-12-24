package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Public (storefront) product card: only published products, no internal fields (validation, review metadata).

// PublicProduct is the product page of the public catalog.
type PublicProduct struct {
	ID               int64           `json:"id"`
	Slug             string          `json:"slug"`
	SKU              *string         `json:"sku"`
	Name             string          `json:"name"`
	ShortDescription *string         `json:"short_description"`
	Description      *string         `json:"description"`
	TextLocale       *string         `json:"text_locale"` // locale the name/description came from (fallback when not translated)
	Model            *string         `json:"model"`
	MPN              *string         `json:"manufacturer_part_number"`
	Country          *string         `json:"country_of_origin"`
	Brand            *PublicBrand    `json:"brand"`
	Manufacturer     *string         `json:"manufacturer"`
	Category         PublicCatRef    `json:"category"`
	Path             []PublicCatRef  `json:"path"`
	Source           string          `json:"source"`
	SourceName       string          `json:"source_name"`
	IsDemo           bool            `json:"is_demo"`
	PublishedAt      *time.Time      `json:"published_at"`
	Media            []PublicMedia   `json:"media"`
	SpecGroups       []SpecGroup     `json:"spec_groups"`
	Variants         []PublicVariant `json:"variants"`
	Offers           []PublicOffer   `json:"offers"`
	Documents        []PublicDoc     `json:"documents"`
	Barcodes         []string        `json:"barcodes"`
	MinPrice         *float64        `json:"min_price"`
	Currency         *string         `json:"currency"`
	City             *PublicCity     `json:"city"`
}

type PublicBrand struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type PublicCatRef struct {
	ID     int64  `json:"id"`
	Slug   string `json:"slug"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	IsDemo bool   `json:"is_demo"`
}

type PublicMedia struct {
	ID        int64   `json:"id"`
	URL       *string `json:"url"` // null: the file is not published (only a storage key) → placeholder
	Alt       *string `json:"alt"`
	IsPrimary bool    `json:"is_primary"`
	VariantID *int64  `json:"variant_id"`
}

type SpecItem struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SpecGroup struct {
	Code  *string    `json:"code"`
	Name  string     `json:"name"`
	Items []SpecItem `json:"items"`
}

type PublicVariant struct {
	ID        int64      `json:"id"`
	SKU       *string    `json:"sku"`
	IsDefault bool       `json:"is_default"`
	Values    []SpecItem `json:"values"`
	Barcodes  []string   `json:"barcodes"`
	MinPrice  *float64   `json:"min_price"`
	InStock   bool       `json:"in_stock"`
}

type PublicOffer struct {
	Seller     string   `json:"seller"`
	SellerCode string   `json:"seller_code"`
	VariantSKU *string  `json:"variant_sku"`
	Condition  *string  `json:"condition"`
	Warranty   *int     `json:"warranty_months"`
	Price      *float64 `json:"price"`
	Currency   *string  `json:"currency"`
	PriceCity  *string  `json:"price_city"` // null: price valid in all cities
	InStock    bool     `json:"in_stock"`
	Stock      int      `json:"stock_available"`
	IsDemo     bool     `json:"is_demo"`
}

type PublicDoc struct {
	Type       string  `json:"doc_type"`
	Title      *string `json:"title"`
	Number     *string `json:"document_number"`
	IssuedBy   *string `json:"issued_by"`
	IssuedAt   *string `json:"issued_at"`
	ValidUntil *string `json:"valid_until"`
	URL        *string `json:"file_url"`
	IsDemo     bool    `json:"is_demo"`
}

type PublicCity struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// City is an active city of the city selector.
type City struct {
	ID     int64  `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Region string `json:"region"`
}

// Cities lists active cities.
func (s *Store) Cities(ctx context.Context, locale string) ([]City, error) {
	if !validLocale(locale) {
		locale = "ru"
	}
	rows, err := s.Pool.Query(ctx, `SELECT c.id, c.code, coalesce(c.names->>$1, c.names->>'ru', c.code),
		coalesce(r.names->>$1, r.names->>'ru', r.code, '')
		FROM cities c LEFT JOIN regions r ON r.id = c.region_id WHERE c.is_active ORDER BY c.id`, locale)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (City, error) {
		var c City
		err := r.Scan(&c.ID, &c.Code, &c.Name, &c.Region)
		return c, err
	})
}

// PublicBrandInfo is a brand page header.
type PublicBrandInfo struct {
	ID       int64   `json:"id"`
	Slug     string  `json:"slug"`
	Name     string  `json:"name"`
	Country  *string `json:"country_code"`
	Website  *string `json:"website"`
	LogoURL  *string `json:"logo_url"`
	Products int     `json:"products"`
	IsDemo   bool    `json:"is_demo"`
	Source   string  `json:"source"`
}

// Brand returns a brand by slug or id with its published product count.
func (s *Store) Brand(ctx context.Context, ref string) (PublicBrandInfo, error) {
	var b PublicBrandInfo
	err := s.Pool.QueryRow(ctx, `SELECT b.id, b.slug, b.name, b.country_code, b.website, b.logo_url,
		(SELECT count(*) FROM product_search_documents d WHERE d.brand_id = b.id AND d.status = 'published')::int, s.is_demo, s.code
		FROM brands b JOIN data_sources s ON s.id = b.data_source_id
		WHERE (b.id::text = $1 OR b.slug = $1) AND b.is_active ORDER BY (b.id::text = $1) DESC LIMIT 1`, ref).
		Scan(&b.ID, &b.Slug, &b.Name, &b.Country, &b.Website, &b.LogoURL, &b.Products, &b.IsDemo, &b.Source)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, fmt.Errorf("%w: brand %q", ErrNotFound, ref)
	}
	return b, err
}

// PublicProductCard returns a published product for the storefront. city ("" = any) selects city prices:
// a price of that city wins over a price valid in all cities (city_id NULL).
func (s *Store) PublicProductCard(ctx context.Context, ref, locale, city string) (PublicProduct, error) {
	if !validLocale(locale) {
		locale = "ru"
	}
	var p PublicProduct
	var brandID *int64
	var brandSlug, brandName *string
	err := s.Pool.QueryRow(ctx, `SELECT p.id, p.slug, p.sku, p.model, p.manufacturer_part_number, p.country_of_origin,
		p.brand_id, b.slug, b.name, m.name, s.code, s.name, s.is_demo, p.published_at,
		t.name, t.short_description, t.description, t.locale::text
		FROM products p JOIN data_sources s ON s.id = p.data_source_id
		LEFT JOIN brands b ON b.id = p.brand_id LEFT JOIN manufacturers m ON m.id = p.manufacturer_id
		LEFT JOIN LATERAL (SELECT * FROM product_translations t WHERE t.product_id = p.id
		  ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1) t ON true
		WHERE (p.id::text = $1 OR p.slug = $1) AND p.status = 'published'
		ORDER BY (p.id::text = $1) DESC LIMIT 1`, ref, locale).
		Scan(&p.ID, &p.Slug, &p.SKU, &p.Model, &p.MPN, &p.Country, &brandID, &brandSlug, &brandName, &p.Manufacturer,
			&p.Source, &p.SourceName, &p.IsDemo, &p.PublishedAt, &p.Name, &p.ShortDescription, &p.Description, &p.TextLocale)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, fmt.Errorf("%w: published product %q", ErrNotFound, ref)
	}
	if err != nil {
		return p, err
	}
	if brandID != nil {
		p.Brand = &PublicBrand{ID: *brandID, Slug: *brandSlug, Name: *brandName}
	}
	if city != "" {
		var c PublicCity
		if err := s.Pool.QueryRow(ctx, `SELECT code, coalesce(names->>$2, names->>'ru', code) FROM cities WHERE code = $1 AND is_active`,
			city, locale).Scan(&c.Code, &c.Name); err == nil {
			p.City = &c
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return p, err
		} else {
			city = ""
		}
	}

	// category path (primary category), without system nodes
	rows, err := s.Pool.Query(ctx, `SELECT a.id, a.slug, a.code, `+catName("a", "$2")+`, dc.data_class = 'demo'
		FROM products p JOIN category_closure cc ON cc.descendant_id = p.primary_category_id JOIN categories a ON a.id = cc.ancestor_id
		JOIN category_data_classes dc ON dc.category_id = a.id
		WHERE p.id = $1 AND NOT a.is_system ORDER BY cc.depth DESC`, p.ID, locale)
	if err != nil {
		return p, err
	}
	if p.Path, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PublicCatRef]); err != nil {
		return p, err
	}
	if len(p.Path) > 0 {
		p.Category = p.Path[len(p.Path)-1]
	}

	rows, err = s.Pool.Query(ctx, `SELECT m.id, m.source_url, coalesce(m.alt->>$2, m.alt->>'ru'), m.is_primary, m.variant_id
		FROM product_media m WHERE m.product_id = $1 AND m.media_type = 'image' ORDER BY m.is_primary DESC, m.sort_order, m.id`, p.ID, locale)
	if err != nil {
		return p, err
	}
	if p.Media, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PublicMedia]); err != nil {
		return p, err
	}

	if p.SpecGroups, err = s.specGroups(ctx, p.ID, locale); err != nil {
		return p, err
	}
	if p.Variants, err = s.publicVariants(ctx, p.ID, locale, city); err != nil {
		return p, err
	}
	if p.Offers, err = s.publicOffers(ctx, p.ID, locale, city); err != nil {
		return p, err
	}
	for _, o := range p.Offers {
		if o.Price != nil && (p.MinPrice == nil || cheaper(o, *p.MinPrice, p.Currency)) {
			p.MinPrice, p.Currency = o.Price, o.Currency
		}
	}

	rows, err = s.Pool.Query(ctx, `SELECT d.doc_type, d.title, d.document_number, d.issued_by, d.issued_at::text, d.valid_until::text,
		d.file_url, s.is_demo FROM product_documents d JOIN data_sources s ON s.id = d.data_source_id
		WHERE d.product_id = $1 AND (d.locale IS NULL OR d.locale = $2 OR d.locale = 'ru') ORDER BY d.issued_at DESC NULLS LAST, d.id`, p.ID, locale)
	if err != nil {
		return p, err
	}
	if p.Documents, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PublicDoc]); err != nil {
		return p, err
	}

	rows, err = s.Pool.Query(ctx, `SELECT b.value FROM product_barcodes b WHERE b.product_id = $1 ORDER BY b.is_primary DESC, b.value`, p.ID)
	if err != nil {
		return p, err
	}
	if p.Barcodes, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return p, err
	}
	return p, nil
}

// cheaper reports whether offer o replaces the current minimum: KZT wins over other currencies, amounts are
// compared only within one currency.
func cheaper(o PublicOffer, minPrice float64, currency *string) bool {
	oc, mc := deref(o.Currency), deref(currency)
	if oc != mc {
		return oc == "KZT"
	}
	return *o.Price < minPrice
}

// displaySQL renders an attribute value (alias v, attribute a, option o, units vu/au) in locale $2.
const displaySQL = `CASE v.data_type
	  WHEN 'boolean' THEN CASE WHEN v.value_boolean THEN (CASE $2 WHEN 'kk' THEN 'иә' WHEN 'en' THEN 'yes' ELSE 'да' END)
	                      ELSE (CASE $2 WHEN 'kk' THEN 'жоқ' WHEN 'en' THEN 'no' ELSE 'нет' END) END
	  WHEN 'enum' THEN coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
	                   ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code)
	  WHEN 'multi_enum' THEN coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
	                   ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code)
	  WHEN 'integer' THEN v.value_integer::text
	  WHEN 'decimal' THEN trim_scale(v.value_decimal)::text
	  WHEN 'date' THEN v.value_date::text
	  WHEN 'range' THEN trim_scale(lower(v.value_range))::text || '–' || trim_scale(upper(v.value_range))::text
	  ELSE v.value_string END
	  || CASE WHEN v.data_type IN ('integer', 'decimal', 'range') THEN
	       coalesce(CASE WHEN coalesce(vu.symbols->>$2, vu.symbols->>'ru', vu.code, au.symbols->>$2, au.symbols->>'ru', au.code) IN ('"', '″', '%', '°') THEN '' ELSE ' ' END || coalesce(vu.symbols->>$2, vu.symbols->>'ru', vu.code, au.symbols->>$2, au.symbols->>'ru', au.code), '')
	     ELSE '' END`

// localeFilter keeps localized string values in $2, or any locale when the attribute has no value in $2.
const localeFilter = `(v.locale IS NULL OR v.locale = $2 OR NOT EXISTS (SELECT 1 FROM %s v2 WHERE v2.%s = v.%s
	AND v2.attribute_id = v.attribute_id AND v2.locale = $2))`

// specGroups groups product values (and, for a single-variant product, its variant values) by attribute group,
// in category display order. Values of attributes no longer defined for the product's categories are not shown.
func (s *Store) specGroups(ctx context.Context, productID int64, locale string) ([]SpecGroup, error) {
	rows, err := s.Pool.Query(ctx, `WITH ea AS (
	    SELECT DISTINCT ON (e.attribute_id) e.attribute_id, e.group_id, e.display_order
	    FROM product_effective_attributes e WHERE e.product_id = $1 ORDER BY e.attribute_id, e.is_primary DESC, e.display_order),
	  single AS (SELECT (SELECT count(*) FROM product_variants WHERE product_id = $1 AND status = 'active') = 1 AS yes),
	  vals AS (
	    SELECT v.attribute_id, v.position, `+displaySQL+` AS value FROM product_attribute_values v
	    JOIN attributes a ON a.id = v.attribute_id LEFT JOIN attribute_options o ON o.id = v.option_id
	    LEFT JOIN units vu ON vu.id = v.unit_id LEFT JOIN units au ON au.id = a.unit_id
	    WHERE v.product_id = $1 AND `+fmt.Sprintf(localeFilter, "product_attribute_values", "product_id", "product_id")+`
	    UNION ALL
	    SELECT v.attribute_id, v.position, `+displaySQL+` FROM variant_attribute_values v
	    JOIN product_variants pv ON pv.id = v.variant_id AND pv.product_id = $1 AND pv.status = 'active'
	    JOIN attributes a ON a.id = v.attribute_id LEFT JOIN attribute_options o ON o.id = v.option_id
	    LEFT JOIN units vu ON vu.id = v.unit_id LEFT JOIN units au ON au.id = a.unit_id
	    WHERE (SELECT yes FROM single) AND `+fmt.Sprintf(localeFilter, "variant_attribute_values", "variant_id", "variant_id")+`)
	  SELECT g.code, coalesce(`+groupName("g", "$2")+`, ''), coalesce(g.sort_order, 1000000), a.code,
	         coalesce((SELECT t.name FROM attribute_translations t WHERE t.attribute_id = a.id AND t.review_status <> 'rejected'
	                   ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), a.code),
	         string_agg(vals.value, ', ' ORDER BY vals.position)
	  FROM vals JOIN ea ON ea.attribute_id = vals.attribute_id JOIN attributes a ON a.id = vals.attribute_id
	  LEFT JOIN attribute_groups g ON g.id = ea.group_id
	  WHERE a.status <> 'deprecated'
	  GROUP BY g.id, g.code, g.sort_order, a.id, a.code, ea.display_order
	  ORDER BY coalesce(g.sort_order, 1000000), g.code NULLS LAST, ea.display_order, a.code`, productID, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SpecGroup{}
	for rows.Next() {
		var code *string
		var gname string
		var order int
		var it SpecItem
		if err := rows.Scan(&code, &gname, &order, &it.Code, &it.Name, &it.Value); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || !sameGroup(out[n-1].Code, code) {
			out = append(out, SpecGroup{Code: code, Name: gname, Items: []SpecItem{}})
		}
		out[len(out)-1].Items = append(out[len(out)-1].Items, it)
	}
	return out, rows.Err()
}

func sameGroup(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// cityPriceSQL picks the current price of offer o for city $3 (” = any): a city price wins over an all-cities price.
const cityPriceSQL = `LEFT JOIN LATERAL (SELECT op.amount::float8 AS amount, op.currency::text AS currency, ci.code AS city
	  FROM offer_prices op LEFT JOIN cities ci ON ci.id = op.city_id
	  WHERE op.offer_id = o.id AND op.price_type = 'regular' AND op.valid_from <= now() AND (op.valid_to IS NULL OR op.valid_to > now())
	    AND (op.city_id IS NULL OR ($3 <> '' AND ci.code = $3))
	  ORDER BY (op.city_id IS NOT NULL) DESC, op.amount LIMIT 1) pr ON true`

func (s *Store) publicOffers(ctx context.Context, productID int64, locale, city string) ([]PublicOffer, error) {
	rows, err := s.Pool.Query(ctx, `SELECT x.name, x.code, v.sku, o.condition, o.warranty_months, pr.amount, pr.currency, pr.city,
		coalesce((SELECT sum(greatest(si.quantity - si.reserved, 0)) FROM stock_items si WHERE si.offer_id = o.id), 0)::int,
		s.is_demo OR xs.is_demo
		FROM seller_products sp JOIN sellers x ON x.id = sp.seller_id JOIN data_sources s ON s.id = sp.data_source_id
		JOIN data_sources xs ON xs.id = x.data_source_id
		JOIN offers o ON o.seller_product_id = sp.id AND o.status = 'active'
		LEFT JOIN product_variants v ON v.id = sp.variant_id
		`+cityPriceSQL+`
		WHERE sp.product_id = $1 AND x.status = 'active' AND $2 <> ''
		ORDER BY pr.amount NULLS LAST, x.name`, productID, locale, city)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PublicOffer, error) {
		var o PublicOffer
		err := r.Scan(&o.Seller, &o.SellerCode, &o.VariantSKU, &o.Condition, &o.Warranty, &o.Price, &o.Currency, &o.PriceCity,
			&o.Stock, &o.IsDemo)
		o.InStock = o.Stock > 0
		return o, err
	})
	if out == nil {
		out = []PublicOffer{}
	}
	return out, err
}

func (s *Store) publicVariants(ctx context.Context, productID int64, locale, city string) ([]PublicVariant, error) {
	rows, err := s.Pool.Query(ctx, `SELECT pv.id, pv.sku, pv.is_default,
		coalesce((SELECT array_agg(b.value ORDER BY b.value) FROM product_barcodes b WHERE b.variant_id = pv.id), '{}'),
		(SELECT min(pr.amount) FROM seller_products sp JOIN offers o ON o.seller_product_id = sp.id AND o.status = 'active'
		 `+cityPriceSQL+` WHERE sp.product_id = $1 AND sp.variant_id = pv.id AND $2 <> ''),
		EXISTS (SELECT 1 FROM seller_products sp JOIN offers o ON o.seller_product_id = sp.id AND o.status = 'active'
		        JOIN stock_items si ON si.offer_id = o.id WHERE sp.variant_id = pv.id AND si.quantity > si.reserved)
		FROM product_variants pv WHERE pv.product_id = $1 AND pv.status = 'active' ORDER BY pv.is_default DESC, pv.sort_order, pv.id`,
		productID, locale, city)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PublicVariant, error) {
		var v PublicVariant
		err := r.Scan(&v.ID, &v.SKU, &v.IsDefault, &v.Barcodes, &v.MinPrice, &v.InStock)
		v.Values = []SpecItem{}
		return v, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	rows, err = s.Pool.Query(ctx, `SELECT v.variant_id, a.code,
		coalesce((SELECT t.name FROM attribute_translations t WHERE t.attribute_id = a.id AND t.review_status <> 'rejected'
		          ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), a.code),
		string_agg(`+displaySQL+`, ', ' ORDER BY v.position)
		FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id AND pv.product_id = $1
		JOIN attributes a ON a.id = v.attribute_id LEFT JOIN attribute_options o ON o.id = v.option_id
		LEFT JOIN units vu ON vu.id = v.unit_id LEFT JOIN units au ON au.id = a.unit_id
		WHERE `+fmt.Sprintf(localeFilter, "variant_attribute_values", "variant_id", "variant_id")+`
		GROUP BY v.variant_id, a.id, a.code ORDER BY v.variant_id, a.code`, productID, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idx := map[int64]int{}
	for i := range out {
		idx[out[i].ID] = i
	}
	for rows.Next() {
		var vid int64
		var it SpecItem
		if err := rows.Scan(&vid, &it.Code, &it.Name, &it.Value); err != nil {
			return nil, err
		}
		if i, ok := idx[vid]; ok {
			out[i].Values = append(out[i].Values, it)
		}
	}
	return out, rows.Err()
}
