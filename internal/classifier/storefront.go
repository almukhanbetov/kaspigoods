package classifier

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Storefront (public catalog) helpers: brand facet, price range, key specs of product cards, category product counts.

// KeySpec is a short "name: value" line shown on a product tile.
type KeySpec struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// BrandFacet is one brand of the current result set.
type BrandFacet struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Selected bool   `json:"selected"`
}

// PriceRange is the min/max price of the current result set.
type PriceRange struct {
	Min *float64 `json:"min"`
	Max *float64 `json:"max"`
}

// KeySpecLimit is the number of attribute lines on a product tile.
const KeySpecLimit = 4

// valueDisplaySQL renders a product attribute value (alias v, attribute a, option o) in locale loc with its unit symbol.
func valueDisplaySQL(loc string) string {
	return `CASE v.data_type
	  WHEN 'boolean' THEN CASE WHEN v.value_boolean THEN (CASE ` + loc + ` WHEN 'kk' THEN 'иә' WHEN 'en' THEN 'yes' ELSE 'да' END)
	                      ELSE (CASE ` + loc + ` WHEN 'kk' THEN 'жоқ' WHEN 'en' THEN 'no' ELSE 'нет' END) END
	  WHEN 'enum' THEN coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
	                   ORDER BY array_position(ARRAY[` + loc + `::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code)
	  WHEN 'multi_enum' THEN coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
	                   ORDER BY array_position(ARRAY[` + loc + `::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code)
	  WHEN 'integer' THEN v.value_integer::text
	  WHEN 'decimal' THEN trim_scale(v.value_decimal)::text
	  WHEN 'date' THEN v.value_date::text
	  WHEN 'range' THEN trim_scale(lower(v.value_range))::text || '–' || trim_scale(upper(v.value_range))::text
	  ELSE v.value_string END
	  || CASE WHEN v.data_type IN ('integer', 'decimal', 'range') THEN
	       coalesce(CASE WHEN coalesce(vu.symbols->>` + loc + `, vu.symbols->>'ru', vu.code, au.symbols->>` + loc + `, au.symbols->>'ru', au.code) IN ('"', '″', '%', '°') THEN '' ELSE ' ' END || coalesce(vu.symbols->>` + loc + `, vu.symbols->>'ru', vu.code, au.symbols->>` + loc + `, au.symbols->>'ru', au.code), '')
	     ELSE '' END`
}

// keySpecs fills KeySpecs of the items: the first attributes (by category display order) the product has a value for.
// Multi-valued attributes are joined with ", ". String values in another locale are skipped when a value in loc exists.
func (s *Store) keySpecs(ctx context.Context, items []ProductItem, loc string) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	for i := range items {
		ids[i] = items[i].ID
		items[i].KeySpecs = []KeySpec{}
	}
	rows, err := s.Pool.Query(ctx, `WITH ea AS (
	    SELECT DISTINCT ON (e.product_id, e.attribute_id) e.product_id, e.attribute_id, e.display_order, e.is_required, e.is_filterable
	    FROM product_effective_attributes e WHERE e.product_id = ANY($1)
	    ORDER BY e.product_id, e.attribute_id, e.is_primary DESC, e.display_order),
	  vals AS (
	    SELECT v.product_id, a.code, `+sqlAttrName("a", "$2")+` AS name, ea.display_order, ea.is_required, ea.is_filterable,
	           string_agg(`+valueDisplaySQL("$2")+`, ', ' ORDER BY v.position) AS value
	    FROM product_attribute_values v JOIN ea ON ea.product_id = v.product_id AND ea.attribute_id = v.attribute_id
	    JOIN attributes a ON a.id = v.attribute_id
	    LEFT JOIN attribute_options o ON o.id = v.option_id
	    LEFT JOIN units vu ON vu.id = v.unit_id LEFT JOIN units au ON au.id = a.unit_id
	    WHERE a.status <> 'deprecated' AND (v.locale IS NULL OR v.locale = $2
	          OR NOT EXISTS (SELECT 1 FROM product_attribute_values v2 WHERE v2.product_id = v.product_id AND v2.attribute_id = v.attribute_id AND v2.locale = $2))
	    GROUP BY v.product_id, a.id, a.code, ea.display_order, ea.is_required, ea.is_filterable),
	  ranked AS (
	    SELECT *, row_number() OVER (PARTITION BY product_id ORDER BY is_filterable DESC, is_required DESC, display_order, code) AS rn FROM vals)
	  SELECT product_id, code, name, value FROM ranked WHERE rn <= `+strconv.Itoa(KeySpecLimit)+` ORDER BY product_id, rn`, ids, loc)
	if err != nil {
		return err
	}
	by := map[int64][]KeySpec{}
	for rows.Next() {
		var id int64
		var k KeySpec
		if err := rows.Scan(&id, &k.Code, &k.Name, &k.Value); err != nil {
			rows.Close()
			return err
		}
		by[id] = append(by[id], k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if ks := by[items[i].ID]; ks != nil {
			items[i].KeySpecs = ks
		}
	}
	return nil
}

// brandFacet counts products per brand, ignoring the brand filter (disjunctive facet).
func (s *Store) brandFacet(ctx context.Context, q ProductQuery) ([]BrandFacet, error) {
	sel := map[int64]bool{}
	for _, id := range q.BrandIDs {
		sel[id] = true
	}
	q.BrandIDs = nil
	a := &sqlArgs{}
	where := baseWhere(q, 0, a)
	rows, err := s.Pool.Query(ctx, `SELECT b.id, b.slug, b.name, count(*) FROM product_search_documents d JOIN brands b ON b.id = d.brand_id
		WHERE `+where+` GROUP BY b.id, b.slug, b.name ORDER BY count(*) DESC, b.name`, a.v...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (BrandFacet, error) {
		var b BrandFacet
		err := r.Scan(&b.ID, &b.Slug, &b.Name, &b.Count)
		b.Selected = sel[b.ID]
		return b, err
	})
	if out == nil {
		out = []BrandFacet{}
	}
	return out, err
}

// priceRange returns the price bounds, ignoring the price filter.
func (s *Store) priceRange(ctx context.Context, q ProductQuery) (*PriceRange, error) {
	q.PriceMin, q.PriceMax = nil, nil
	a := &sqlArgs{}
	where := baseWhere(q, 0, a)
	var r PriceRange
	err := s.Pool.QueryRow(ctx, `SELECT min(d.min_price)::float8, max(d.min_price)::float8 FROM product_search_documents d WHERE `+where, a.v...).
		Scan(&r.Min, &r.Max)
	return &r, err
}

// ResolveBrands maps brand slugs or ids to ids; unknown refs are reported as ErrNotFound.
func (s *Store) ResolveBrands(ctx context.Context, refs []string) ([]int64, error) {
	var ids []int64
	for _, ref := range refs {
		var id int64
		err := s.Pool.QueryRow(ctx, `SELECT id FROM brands WHERE id::text = $1 OR slug = $1 ORDER BY (id::text = $1) DESC LIMIT 1`, ref).Scan(&id)
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// StoreCategory is a category node of the public catalog with the number of published products in its subtree.
type StoreCategory struct {
	ID            int64   `json:"id"`
	ParentID      *int64  `json:"parent_id"`
	Code          string  `json:"code"`
	Slug          string  `json:"slug"`
	Name          string  `json:"name"`
	Level         int     `json:"level"`
	IsLeaf        bool    `json:"is_leaf"`
	ChildrenCount int     `json:"children_count"`
	ProductCount  int     `json:"product_count"`
	DataClass     string  `json:"data_class"`
	IsDemo        bool    `json:"is_demo"`
	Icon          *string `json:"icon"`
}

// StoreCategoryQuery configures StoreCategories.
type StoreCategoryQuery struct {
	ParentID   int64 // 0 = roots
	Locale     string
	NonEmpty   bool // only categories with published products in the subtree
	WithDemo   bool // false hides demo categories/products
	Depth      int  // 1 = direct children only; 2 = also grandchildren (used by the catalog page)
	ChildLimit int  // max grandchildren per child when Depth = 2
}

// StoreCategories lists active, non-system categories with product counts (published products, subtree, incl. extra categories).
func (s *Store) StoreCategories(ctx context.Context, q StoreCategoryQuery) ([]StoreCategory, error) {
	loc := NormLocale(q.Locale)
	if q.Depth < 1 || q.Depth > 2 {
		q.Depth = 1
	}
	parent := "c.parent_id IS NULL"
	args := []any{loc, q.WithDemo, q.NonEmpty}
	if q.ParentID != 0 {
		parent = "c.parent_id = $4"
		args = append(args, q.ParentID)
	}
	levels := "c2.parent_id = c.id"
	if q.Depth == 1 {
		levels = "false"
	}
	sql := `WITH counts AS (
	    SELECT x.cid, count(*) AS n FROM product_search_documents d
	    JOIN products p ON p.id = d.product_id JOIN data_sources s ON s.id = p.data_source_id
	    CROSS JOIN LATERAL unnest(d.category_ids) AS x(cid)
	    WHERE d.status = 'published' AND ($2 OR NOT s.is_demo) GROUP BY x.cid),
	  lvl1 AS (
	    SELECT c.* FROM categories c WHERE ` + parent + ` AND c.is_active AND NOT c.is_system),
	  nodes AS (
	    SELECT c.*, 1 AS depth FROM lvl1 c
	    UNION ALL
	    SELECT c2.*, 2 FROM lvl1 c JOIN categories c2 ON ` + levels + ` AND c2.is_active AND NOT c2.is_system)
	  SELECT c.id, c.parent_id, c.code, c.slug, coalesce((SELECT t.name FROM category_translations t WHERE t.category_id = c.id AND t.review_status <> 'rejected'
	    ORDER BY array_position(ARRAY[$1::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), c.code), c.level, c.is_leaf,
	    (SELECT count(*) FROM categories k WHERE k.parent_id = c.id AND k.is_active AND NOT k.is_system)::int,
	    coalesce(n.n, 0)::int, dc.data_class, c.metadata->>'icon', c.depth
	  FROM nodes c JOIN category_data_classes dc ON dc.category_id = c.id LEFT JOIN counts n ON n.cid = c.id
	  WHERE ($2 OR dc.data_class <> 'demo') AND (NOT $3 OR coalesce(n.n, 0) > 0)
	  ORDER BY c.depth, coalesce(n.n, 0) DESC, c.sort_order, 5, c.id`
	rows, err := s.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	perParent := map[int64]int{}
	out := []StoreCategory{}
	for rows.Next() {
		var c StoreCategory
		var depth int
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Code, &c.Slug, &c.Name, &c.Level, &c.IsLeaf, &c.ChildrenCount, &c.ProductCount,
			&c.DataClass, &c.Icon, &depth); err != nil {
			rows.Close()
			return nil, err
		}
		c.IsDemo = c.DataClass == "demo"
		if depth == 2 && q.ChildLimit > 0 && c.ParentID != nil {
			if perParent[*c.ParentID] >= q.ChildLimit {
				continue
			}
			perParent[*c.ParentID]++
		}
		out = append(out, c)
	}
	rows.Close()
	return out, rows.Err()
}
