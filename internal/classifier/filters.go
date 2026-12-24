package classifier

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrInvalidFilter is returned for an unknown attribute, option or a filter that does not fit the attribute type.
var ErrInvalidFilter = errors.New("invalid filter")

// AttrFilter is a product filter on one attribute.
//
//	f.<code>=opt1,opt2   reference attributes: any of the options (option codes or ids)
//	b.<code>=true|false  boolean attributes
//	min.<code>, max.<code> [u.<code>=unit]  numbers and ranges, in the attribute unit or in u.<code>
//	s.<code>=text        text attributes (substring)
type AttrFilter struct {
	Code    string   `json:"code"`
	Options []string `json:"options,omitempty"`
	Bool    *bool    `json:"bool,omitempty"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Unit    string   `json:"unit,omitempty"`
	Text    string   `json:"text,omitempty"`

	attrID   int64
	dataType string
	unitID   *int64
	optIDs   []int64
	fromUnit int64
}

// ParseProductFilters reads attribute filters from query parameters (f., b., min., max., u., s.).
func ParseProductFilters(v url.Values) ([]AttrFilter, error) {
	by := map[string]*AttrFilter{}
	var order []string
	get := func(code string) *AttrFilter {
		if f, ok := by[code]; ok {
			return f
		}
		f := &AttrFilter{Code: code}
		by[code] = f
		order = append(order, code)
		return f
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		i := strings.Index(k, ".")
		if i <= 0 || i == len(k)-1 {
			continue
		}
		prefix, code := k[:i], k[i+1:]
		val := strings.TrimSpace(v.Get(k))
		switch prefix {
		case "f":
			f := get(code)
			for _, vs := range v[k] {
				for _, o := range strings.Split(vs, ",") {
					if o = strings.TrimSpace(o); o != "" {
						f.Options = append(f.Options, o)
					}
				}
			}
		case "b":
			b, err := strconv.ParseBool(val)
			if err != nil {
				return nil, fmt.Errorf("%w: %s must be true or false", ErrInvalidFilter, k)
			}
			get(code).Bool = &b
		case "min", "max":
			x, err := strconv.ParseFloat(strings.ReplaceAll(val, ",", "."), 64)
			if err != nil {
				return nil, fmt.Errorf("%w: %s must be a number", ErrInvalidFilter, k)
			}
			if prefix == "min" {
				get(code).Min = &x
			} else {
				get(code).Max = &x
			}
		case "u":
			get(code).Unit = val
		case "s":
			if val != "" {
				get(code).Text = val
			}
		}
	}
	out := make([]AttrFilter, 0, len(order))
	for _, c := range order {
		out = append(out, *by[c])
	}
	return out, nil
}

// ProductQuery configures Products.
type ProductQuery struct {
	CategoryID         int64
	Locale             string
	Q                  string
	Filters            []AttrFilter
	PriceMin, PriceMax *float64
	InStock            bool
	Sort               string // relevance (default with q) | price_asc | price_desc | name | new
	Limit, Offset      int
	Facets             bool
	IncludeUnpublished bool
	ExcludeDemo        bool
	BrandIDs           []int64 // any of the brands
}

// ProductItem is a product in search results.
type ProductItem struct {
	ID         int64     `json:"id"`
	Slug       string    `json:"slug"`
	Name       *string   `json:"name"`
	Brand      *string   `json:"brand"`
	CategoryID int64     `json:"primary_category_id"`
	Status     string    `json:"status"`
	MinPrice   *float64  `json:"min_price"`
	Offers     int       `json:"offers_count"`
	InStock    bool      `json:"has_stock"`
	Source     string    `json:"source"`
	IsDemo     bool      `json:"is_demo"`
	BrandSlug  *string   `json:"brand_slug"`
	Currency   *string   `json:"currency"`
	Image      *string   `json:"image_url"` // only media with a public source_url; null → the UI shows a placeholder
	KeySpecs   []KeySpec `json:"key_specs"`
}

// FacetValue is one option of a reference facet.
type FacetValue struct {
	OptionID int64  `json:"option_id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Selected bool   `json:"selected"`
}

// Facet is a dynamic filter of a category built from its filterable attributes.
type Facet struct {
	AttributeID int64        `json:"attribute_id"`
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	DataType    string       `json:"data_type"`
	Kind        string       `json:"kind"` // options | boolean | number | range
	Unit        *string      `json:"unit,omitempty"`
	Values      []FacetValue `json:"values,omitempty"`
	True        *int         `json:"true_count,omitempty"`
	False       *int         `json:"false_count,omitempty"`
	Min         *float64     `json:"min,omitempty"`
	Max         *float64     `json:"max,omitempty"`
	Count       int          `json:"products_with_value"`
	Selected    bool         `json:"selected"`
	Required    bool         `json:"is_required"`
	DataClass   string       `json:"data_class"`
}

// ProductResult is a page of products with facets.
type ProductResult struct {
	CategoryID int64         `json:"category_id,omitempty"`
	Total      int           `json:"total"`
	Items      []ProductItem `json:"items"`
	Facets     []Facet       `json:"facets,omitempty"`
	Filters    []AttrFilter  `json:"applied_filters"`
	Brands     []BrandFacet  `json:"brands,omitempty"`      // brand facet (ignores the brand filter itself)
	PriceRange *PriceRange   `json:"price_range,omitempty"` // min/max of product prices (ignores the price filter)
}

// resolveFilters loads attribute ids, types and option ids, and checks the filter kind against the type.
func (s *Store) resolveFilters(ctx context.Context, fs []AttrFilter) error {
	for i := range fs {
		f := &fs[i]
		err := s.Pool.QueryRow(ctx, `SELECT id, data_type, unit_id FROM attributes WHERE code = $1 AND status <> 'deprecated'`, f.Code).
			Scan(&f.attrID, &f.dataType, &f.unitID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: unknown attribute %q", ErrInvalidFilter, f.Code)
		}
		if err != nil {
			return err
		}
		switch {
		case len(f.Options) > 0:
			if !isEnumType(f.dataType) {
				return fmt.Errorf("%w: f.%s: attribute type %s has no options", ErrInvalidFilter, f.Code, f.dataType)
			}
			rows, err := s.Pool.Query(ctx, `SELECT id, code FROM attribute_options WHERE attribute_id = $1
				AND (code = ANY($2) OR id::text = ANY($2))`, f.attrID, f.Options)
			if err != nil {
				return err
			}
			found := map[string]bool{}
			for rows.Next() {
				var id int64
				var code string
				if err := rows.Scan(&id, &code); err != nil {
					rows.Close()
					return err
				}
				f.optIDs = append(f.optIDs, id)
				found[code], found[strconv.FormatInt(id, 10)] = true, true
			}
			rows.Close()
			for _, o := range f.Options {
				if !found[o] {
					return fmt.Errorf("%w: f.%s: unknown option %q", ErrInvalidFilter, f.Code, o)
				}
			}
		case f.Bool != nil:
			if f.dataType != "boolean" {
				return fmt.Errorf("%w: b.%s: attribute type is %s", ErrInvalidFilter, f.Code, f.dataType)
			}
		case f.Min != nil || f.Max != nil:
			if !isNumericType(f.dataType) {
				return fmt.Errorf("%w: min/max.%s: attribute type is %s", ErrInvalidFilter, f.Code, f.dataType)
			}
			if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
				return fmt.Errorf("%w: min.%s > max.%s", ErrInvalidFilter, f.Code, f.Code)
			}
			if f.Unit != "" {
				uid, _, err := s.ResolveUnit(ctx, f.Unit)
				if err != nil {
					return fmt.Errorf("%w: u.%s: %v", ErrInvalidFilter, f.Code, err)
				}
				if f.unitID == nil {
					return fmt.Errorf("%w: u.%s: attribute has no unit", ErrInvalidFilter, f.Code)
				}
				var ok bool
				if err := s.Pool.QueryRow(ctx, `SELECT (SELECT quantity FROM units WHERE id = $1) = (SELECT quantity FROM units WHERE id = $2)`,
					uid, *f.unitID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return fmt.Errorf("%w: u.%s: unit %q measures another quantity", ErrInvalidFilter, f.Code, f.Unit)
				}
				f.fromUnit = uid
			}
		case f.Text != "":
			if f.dataType != "string" {
				return fmt.Errorf("%w: s.%s: attribute type is %s", ErrInvalidFilter, f.Code, f.dataType)
			}
		default:
			return fmt.Errorf("%w: %s: empty filter", ErrInvalidFilter, f.Code)
		}
	}
	return nil
}

type sqlArgs struct{ v []any }

func (a *sqlArgs) add(x any) string {
	a.v = append(a.v, x)
	return "$" + strconv.Itoa(len(a.v))
}

// valueExists matches products (or their active variants) having a value of the attribute satisfying cond (alias v).
func valueExists(attr, cond string) string {
	return `(EXISTS (SELECT 1 FROM product_attribute_values v WHERE v.product_id = d.product_id AND v.attribute_id = ` + attr + ` AND ` + cond + `)
	  OR EXISTS (SELECT 1 FROM product_variants pv JOIN variant_attribute_values v ON v.variant_id = pv.id
	             WHERE pv.product_id = d.product_id AND pv.status = 'active' AND v.attribute_id = ` + attr + ` AND ` + cond + `))`
}

func filterClause(f AttrFilter, a *sqlArgs) string {
	switch {
	case len(f.optIDs) > 0:
		return "d.option_ids && " + a.add(f.optIDs) + "::bigint[]"
	case f.Bool != nil && *f.Bool:
		return a.add(f.attrID) + "::bigint = ANY(d.true_flag_attr_ids)"
	case f.Bool != nil:
		return valueExists(a.add(f.attrID)+"::bigint", "v.value_boolean = false")
	case f.Min != nil || f.Max != nil:
		conv := func(x *float64) string {
			if x == nil {
				return "NULL::numeric"
			}
			if f.fromUnit != 0 && f.unitID != nil {
				return "unit_convert(" + a.add(*x) + "::numeric, " + a.add(f.fromUnit) + "::bigint, " + a.add(*f.unitID) + "::bigint)"
			}
			return a.add(*x) + "::numeric"
		}
		lo, hi := conv(f.Min), conv(f.Max)
		attr := a.add(f.attrID) + "::bigint"
		if f.dataType == "range" {
			return valueExists(attr, "v.value_range && numrange("+lo+", "+hi+", '[]')")
		}
		return valueExists(attr, "("+lo+" IS NULL OR v.value_numeric >= "+lo+") AND ("+hi+" IS NULL OR v.value_numeric <= "+hi+")")
	case f.Text != "":
		return valueExists(a.add(f.attrID)+"::bigint", "v.value_string ILIKE '%' || "+a.add(f.Text)+" || '%'")
	}
	return "true"
}

// baseWhere builds the WHERE clause of all filters except the attribute skip (disjunctive facets).
func baseWhere(q ProductQuery, skip int64, a *sqlArgs) string {
	w := []string{"true"}
	if !q.IncludeUnpublished {
		w = append(w, "d.status = 'published'")
	}
	if q.ExcludeDemo {
		w = append(w, "NOT EXISTS (SELECT 1 FROM products p0 JOIN data_sources s0 ON s0.id = p0.data_source_id WHERE p0.id = d.product_id AND s0.is_demo)")
	}
	if q.CategoryID != 0 {
		w = append(w, "d.category_ids @> ARRAY["+a.add(q.CategoryID)+"::bigint]")
	}
	if q.Q != "" {
		p := a.add(q.Q)
		w = append(w, "d.search_vector @@ (websearch_to_tsquery('russian', "+p+") || websearch_to_tsquery('simple', "+p+"))")
	}
	if q.PriceMin != nil {
		w = append(w, "d.min_price >= "+a.add(*q.PriceMin)+"::numeric")
	}
	if q.PriceMax != nil {
		w = append(w, "d.min_price <= "+a.add(*q.PriceMax)+"::numeric")
	}
	if q.InStock {
		w = append(w, "d.has_stock")
	}
	if len(q.BrandIDs) > 0 {
		w = append(w, "d.brand_id = ANY("+a.add(q.BrandIDs)+"::bigint[])")
	}
	for _, f := range q.Filters {
		if f.attrID != skip {
			w = append(w, filterClause(f, a))
		}
	}
	return strings.Join(w, " AND ")
}

// Products searches products with dynamic attribute filters and returns facets of the category's filterable
// attributes. Facets are disjunctive: the counts of an attribute ignore that attribute's own filter.
func (s *Store) Products(ctx context.Context, q ProductQuery) (ProductResult, error) {
	res := ProductResult{CategoryID: q.CategoryID, Items: []ProductItem{}, Filters: q.Filters}
	if res.Filters == nil {
		res.Filters = []AttrFilter{}
	}
	if err := s.resolveFilters(ctx, q.Filters); err != nil {
		return res, err
	}
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 24
	}
	loc := NormLocale(q.Locale)
	a := &sqlArgs{}
	where := baseWhere(q, 0, a)
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM product_search_documents d WHERE `+where, a.v...).Scan(&res.Total); err != nil {
		return res, err
	}
	order := "d.product_id DESC"
	switch q.Sort {
	case "price_asc":
		order = "d.min_price ASC NULLS LAST, d.product_id"
	case "price_desc":
		order = "d.min_price DESC NULLS LAST, d.product_id"
	case "name":
		order = "d.name_ru, d.product_id"
	case "new":
		order = "p.published_at DESC NULLS LAST, d.product_id DESC"
	default:
		if q.Q != "" {
			p := a.add(q.Q)
			order = "ts_rank(d.search_vector, websearch_to_tsquery('russian', " + p + ") || websearch_to_tsquery('simple', " + p + ")) DESC, d.product_id"
		}
	}
	lp := a.add(loc)
	rows, err := s.Pool.Query(ctx, `SELECT p.id, p.slug,
		coalesce((SELECT t.name FROM product_translations t WHERE t.product_id = p.id
		          ORDER BY array_position(ARRAY[`+lp+`::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), d.name_ru),
		b.name, d.primary_category_id, d.status, d.min_price::float8, d.offers_count, d.has_stock, s.code, s.is_demo,
		b.slug, (SELECT m.source_url FROM product_media m WHERE m.product_id = p.id AND m.media_type = 'image' AND m.source_url IS NOT NULL
		         ORDER BY m.is_primary DESC, m.sort_order, m.id LIMIT 1),
		(SELECT op.currency::text FROM seller_products sp JOIN offers o ON o.seller_product_id = sp.id JOIN offer_prices op ON op.offer_id = o.id
		 WHERE sp.product_id = p.id AND op.amount = d.min_price AND op.currency = 'KZT' LIMIT 1)
		FROM product_search_documents d JOIN products p ON p.id = d.product_id JOIN data_sources s ON s.id = p.data_source_id
		LEFT JOIN brands b ON b.id = d.brand_id
		WHERE `+where+` ORDER BY `+order+` LIMIT `+strconv.Itoa(q.Limit)+` OFFSET `+strconv.Itoa(max(q.Offset, 0)), a.v...)
	if err != nil {
		return res, err
	}
	res.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProductItem, error) {
		var p ProductItem
		err := r.Scan(&p.ID, &p.Slug, &p.Name, &p.Brand, &p.CategoryID, &p.Status, &p.MinPrice, &p.Offers, &p.InStock, &p.Source, &p.IsDemo,
			&p.BrandSlug, &p.Image, &p.Currency)
		return p, err
	})
	if err != nil {
		return res, err
	}
	if err := s.keySpecs(ctx, res.Items, loc); err != nil {
		return res, err
	}
	if !q.Facets {
		return res, nil
	}
	if res.Brands, err = s.brandFacet(ctx, q); err != nil {
		return res, err
	}
	if res.PriceRange, err = s.priceRange(ctx, q); err != nil {
		return res, err
	}
	res.Facets, err = s.facets(ctx, q, loc)
	return res, err
}

// Facets returns the dynamic filters of a category for the current query.
func (s *Store) Facets(ctx context.Context, q ProductQuery) ([]Facet, error) {
	if err := s.resolveFilters(ctx, q.Filters); err != nil {
		return nil, err
	}
	return s.facets(ctx, q, NormLocale(q.Locale))
}

func (s *Store) facets(ctx context.Context, q ProductQuery, loc string) ([]Facet, error) {
	if q.CategoryID == 0 {
		return []Facet{}, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT a.id, a.code, `+sqlAttrName("a", "$2")+`, a.data_type, u.code, e.is_required, dc.data_class
		FROM category_effective_attributes e JOIN attributes a ON a.id = e.attribute_id
		JOIN attribute_data_classes dc ON dc.attribute_id = a.id LEFT JOIN units u ON u.id = a.unit_id
		WHERE e.category_id = $1 AND e.is_filterable AND a.status <> 'deprecated' AND a.data_type <> 'string' AND a.data_type <> 'date'
		ORDER BY e.display_order, a.code`, q.CategoryID, loc)
	if err != nil {
		return nil, err
	}
	facets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Facet, error) {
		var f Facet
		err := r.Scan(&f.AttributeID, &f.Code, &f.Name, &f.DataType, &f.Unit, &f.Required, &f.DataClass)
		return f, err
	})
	if err != nil {
		return nil, err
	}
	selected := map[int64]AttrFilter{}
	for _, f := range q.Filters {
		selected[f.attrID] = f
	}
	for i := range facets {
		f := &facets[i]
		sel, isSel := selected[f.AttributeID]
		f.Selected = isSel
		a := &sqlArgs{}
		where := baseWhere(q, f.AttributeID, a)
		attr := a.add(f.AttributeID) + "::bigint"
		switch f.DataType {
		case "enum", "multi_enum":
			f.Kind = "options"
			lp := a.add(loc)
			rows, err := s.Pool.Query(ctx, `SELECT o.id, o.code,
				coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
				          ORDER BY array_position(ARRAY[`+lp+`::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code),
				count(DISTINCT d.product_id)
				FROM product_search_documents d CROSS JOIN LATERAL unnest(d.option_ids) AS x(option_id)
				JOIN attribute_options o ON o.id = x.option_id AND o.attribute_id = `+attr+`
				WHERE `+where+` GROUP BY o.id, o.code, o.sort_order ORDER BY o.sort_order, o.code`, a.v...)
			if err != nil {
				return nil, err
			}
			f.Values, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (FacetValue, error) {
				var v FacetValue
				err := r.Scan(&v.OptionID, &v.Code, &v.Name, &v.Count)
				return v, err
			})
			if err != nil {
				return nil, err
			}
			for j := range f.Values {
				for _, id := range sel.optIDs {
					if id == f.Values[j].OptionID {
						f.Values[j].Selected = true
					}
				}
				f.Count += f.Values[j].Count
			}
		case "boolean":
			f.Kind = "boolean"
			var t, fl int
			if err := s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+attr+` = ANY(d.true_flag_attr_ids)),
				count(*) FILTER (WHERE `+valueExists(attr, "v.value_boolean = false")+`)
				FROM product_search_documents d WHERE `+where, a.v...).Scan(&t, &fl); err != nil {
				return nil, err
			}
			f.True, f.False, f.Count = &t, &fl, t+fl
		case "integer", "decimal", "range":
			f.Kind = "number"
			lo, hi := "v.value_numeric", "v.value_numeric"
			if f.DataType == "range" {
				f.Kind = "range"
				lo, hi = "lower(v.value_range)", "upper(v.value_range)"
			}
			if err := s.Pool.QueryRow(ctx, `WITH vals AS (
				  SELECT d.product_id, `+lo+` AS lo, `+hi+` AS hi FROM product_search_documents d
				  JOIN product_attribute_values v ON v.product_id = d.product_id AND v.attribute_id = `+attr+` WHERE `+where+`
				  UNION ALL
				  SELECT d.product_id, `+lo+`, `+hi+` FROM product_search_documents d
				  JOIN product_variants pv ON pv.product_id = d.product_id AND pv.status = 'active'
				  JOIN variant_attribute_values v ON v.variant_id = pv.id AND v.attribute_id = `+attr+` WHERE `+where+`)
				SELECT min(lo)::float8, max(hi)::float8, count(DISTINCT product_id) FROM vals`, a.v...).Scan(&f.Min, &f.Max, &f.Count); err != nil {
				return nil, err
			}
		}
	}
	return facets, nil
}
