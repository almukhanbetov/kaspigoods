package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// DataClasses are the values of category_data_classes.data_class.
var DataClasses = []string{"real", "license_pending", "unconfirmed", "demo", "system"}

// CategoryNode is a category in API responses. Name is in the requested locale, falling back to ru → en → kk;
// NameLocale says which locale was used, so a missing translation is visible instead of hidden.
type CategoryNode struct {
	ID              int64           `json:"id"`
	ParentID        *int64          `json:"parent_id"`
	Code            string          `json:"code"`
	Slug            string          `json:"slug"`
	Level           int             `json:"level"`
	IsLeaf          bool            `json:"is_leaf"`
	IsActive        bool            `json:"is_active"`
	PlacementStatus string          `json:"placement_status"`
	DataClass       string          `json:"data_class"`
	Source          string          `json:"source"`
	Name            string          `json:"name"`
	NameLocale      string          `json:"name_locale"`
	NameMethod      string          `json:"name_translation_method"`
	NameReview      string          `json:"name_review_status"`
	ChildrenCount   int             `json:"children_count"`
	Children        []*CategoryNode `json:"children,omitempty"`
}

// TreeQuery filters the category tree.
type TreeQuery struct {
	Locale     string
	Root       string   // id or code of the subtree root
	MaxDepth   int      // levels below the root (0 = unlimited)
	Classes    []string // data classes (empty = all)
	Source     string
	ActiveOnly bool
}

// Tree is a nested category tree.
type Tree struct {
	Locale string          `json:"locale"`
	Total  int             `json:"total"`
	Roots  []*CategoryNode `json:"roots"`
}

const nodeSelect = `
SELECT c.id, c.parent_id, c.code, c.slug, c.level, c.is_leaf, c.is_active, c.placement_status, dc.data_class, dc.source_code,
       coalesce(nm.name, c.code), coalesce(nm.locale, ''), coalesce(nm.translation_method, ''), coalesce(nm.review_status, ''),
       (SELECT count(*) FROM categories ch WHERE ch.parent_id = c.id)
FROM categories c
JOIN category_data_classes dc ON dc.category_id = c.id
LEFT JOIN LATERAL (
  SELECT t.name, t.locale, t.translation_method, t.review_status FROM category_translations t
  WHERE t.category_id = c.id AND t.review_status <> 'rejected'
  ORDER BY array_position(ARRAY[$1::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1
) nm ON true`

func scanNode(row pgx.Row) (*CategoryNode, error) {
	n := &CategoryNode{}
	err := row.Scan(&n.ID, &n.ParentID, &n.Code, &n.Slug, &n.Level, &n.IsLeaf, &n.IsActive, &n.PlacementStatus,
		&n.DataClass, &n.Source, &n.Name, &n.NameLocale, &n.NameMethod, &n.NameReview, &n.ChildrenCount)
	return n, err
}

// NormLocale returns a supported locale (default ru).
func NormLocale(l string) string {
	l = strings.ToLower(strings.TrimSpace(l))
	if IsLocale(l) {
		return l
	}
	return "ru"
}

// ResolveCategory finds a category id by numeric id, code or slug.
func (s *Store) ResolveCategory(ctx context.Context, ref string) (int64, error) {
	var id int64
	err := s.Pool.QueryRow(ctx, `SELECT id FROM categories WHERE id::text = $1 OR code = $1 OR slug = $1
		ORDER BY (id::text = $1) DESC LIMIT 1`, ref).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// Tree returns the nested tree (optionally a subtree).
func (s *Store) Tree(ctx context.Context, q TreeQuery) (Tree, error) {
	loc := NormLocale(q.Locale)
	where := []string{"true"}
	args := []any{loc}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	var rootID int64
	if q.Root != "" {
		id, err := s.ResolveCategory(ctx, q.Root)
		if err != nil {
			return Tree{}, err
		}
		rootID = id
		where = append(where, "c.id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = "+arg(id)+
			func() string {
				if q.MaxDepth > 0 {
					return " AND depth <= " + arg(q.MaxDepth)
				}
				return ""
			}()+")")
	} else if q.MaxDepth > 0 {
		where = append(where, "c.level < "+arg(q.MaxDepth))
	}
	if len(q.Classes) > 0 {
		where = append(where, "dc.data_class = ANY("+arg(q.Classes)+")")
	}
	if q.Source != "" {
		where = append(where, "dc.source_code = "+arg(q.Source))
	}
	if q.ActiveOnly {
		where = append(where, "c.is_active")
	}
	rows, err := s.Pool.Query(ctx, nodeSelect+" WHERE "+strings.Join(where, " AND ")+" ORDER BY c.level, c.sort_order, c.id", args...)
	if err != nil {
		return Tree{}, err
	}
	defer rows.Close()
	byID := map[int64]*CategoryNode{}
	var order []*CategoryNode
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return Tree{}, err
		}
		byID[n.ID] = n
		order = append(order, n)
	}
	if err := rows.Err(); err != nil {
		return Tree{}, err
	}
	t := Tree{Locale: loc, Total: len(order), Roots: []*CategoryNode{}}
	for _, n := range order {
		if p, ok := byID[derefOr(n.ParentID)]; ok && n.ID != rootID {
			p.Children = append(p.Children, n)
		} else {
			t.Roots = append(t.Roots, n) // root, subtree root, or parent filtered out
		}
	}
	return t, nil
}

func derefOr(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// ListQuery filters a flat category list.
type ListQuery struct {
	Locale   string
	ParentID *int64 // 0 = roots
	Roots    bool
	Search   string
	Classes  []string
	Source   string
	Active   bool
	Limit    int
	Offset   int
}

// List returns categories as a flat page (children of a parent, roots, or a name search).
func (s *Store) List(ctx context.Context, q ListQuery) ([]*CategoryNode, int, error) {
	loc := NormLocale(q.Locale)
	args := []any{loc}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	where := []string{"true"}
	order := "c.sort_order, c.id"
	switch {
	case q.Search != "":
		p := arg(q.Search)
		// names in all locales and the synonyms dictionary (rejected synonyms excluded)
		where = append(where, `(EXISTS (SELECT 1 FROM category_translations st WHERE st.category_id = c.id
			AND (catalog_normalize_title(st.name) % catalog_normalize_title(`+p+`) OR st.name ILIKE '%' || `+p+` || '%'))
			OR EXISTS (SELECT 1 FROM category_synonyms sy WHERE sy.category_id = c.id AND sy.review_status <> 'rejected'
			AND (sy.term_normalized % catalog_normalize_title(`+p+`) OR sy.term_normalized LIKE '%' || catalog_normalize_title(`+p+`) || '%')))`)
		order = `greatest((SELECT max(similarity(catalog_normalize_title(st.name), catalog_normalize_title(` + p + `)))
			FROM category_translations st WHERE st.category_id = c.id),
			(SELECT max(similarity(sy.term_normalized, catalog_normalize_title(` + p + `)))
			FROM category_synonyms sy WHERE sy.category_id = c.id AND sy.review_status <> 'rejected')) DESC NULLS LAST, c.level, c.id`
	case q.ParentID != nil:
		where = append(where, "c.parent_id = "+arg(*q.ParentID))
	case q.Roots:
		where = append(where, "c.parent_id IS NULL")
	}
	if len(q.Classes) > 0 {
		where = append(where, "dc.data_class = ANY("+arg(q.Classes)+")")
	}
	if q.Source != "" {
		where = append(where, "dc.source_code = "+arg(q.Source))
	}
	if q.Active {
		where = append(where, "c.is_active")
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM categories c JOIN category_data_classes dc ON dc.category_id = c.id
		WHERE $1::text IS NOT NULL AND `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, nodeSelect+" WHERE "+w+" ORDER BY "+order+
		" LIMIT "+strconv.Itoa(q.Limit)+" OFFSET "+strconv.Itoa(max(q.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*CategoryNode
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, n)
	}
	return out, total, rows.Err()
}

// Translation is a localized name (category, attribute, option, group) with its method and review state.
type Translation struct {
	Locale       string     `json:"locale"`
	Name         string     `json:"name"`
	Description  *string    `json:"description,omitempty"`
	Method       string     `json:"translation_method"`
	Provider     *string    `json:"translation_provider,omitempty"`
	From         *string    `json:"translated_from,omitempty"`
	ReviewStatus string     `json:"review_status"`
	ReviewedBy   *string    `json:"reviewed_by,omitempty"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
}

// Mapping is a row of category_external_mappings in API responses.
type Mapping struct {
	ID           int64           `json:"id"`
	Source       string          `json:"source"`
	SourceIsDemo bool            `json:"source_is_demo"`
	ExternalCode string          `json:"external_code"`
	ExternalName json.RawMessage `json:"external_names"`
	ExternalPath *string         `json:"external_path,omitempty"`
	CategoryID   *int64          `json:"category_id"`
	CategoryName *string         `json:"category_name,omitempty"`
	CategoryPath *string         `json:"category_path,omitempty"`
	MappingType  string          `json:"mapping_type"`
	Status       string          `json:"status"`
	Method       *string         `json:"match_method"`
	Confidence   *float64        `json:"confidence"`
	Evidence     json.RawMessage `json:"evidence"`
	ConfirmedBy  *string         `json:"confirmed_by,omitempty"`
	Present      bool            `json:"is_present_in_source"`
}

// CategoryDetail is a category with translations, breadcrumbs and mappings.
type CategoryDetail struct {
	CategoryNode
	Translations []Translation   `json:"translations"`
	Missing      []string        `json:"missing_locales"`
	Path         []*CategoryNode `json:"path"`
	Mappings     []Mapping       `json:"external_mappings"`
	Synonyms     []Synonym       `json:"synonyms"`
	Metadata     json.RawMessage `json:"metadata"`
	Products     int             `json:"products_count"`
	Attributes   int             `json:"effective_attributes_count"`
}

// Category returns details of one category.
func (s *Store) Category(ctx context.Context, id int64, locale string) (CategoryDetail, error) {
	loc := NormLocale(locale)
	var d CategoryDetail
	n, err := scanNode(s.Pool.QueryRow(ctx, nodeSelect+" WHERE c.id = $2", loc, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.CategoryNode = *n
	if err := s.Pool.QueryRow(ctx, `SELECT metadata,
		(SELECT count(*) FROM products p WHERE p.primary_category_id = c.id),
		(SELECT count(*) FROM category_effective_attributes a WHERE a.category_id = c.id)
		FROM categories c WHERE id = $1`, id).Scan(&d.Metadata, &d.Products, &d.Attributes); err != nil {
		return d, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT locale, name, translation_method, translation_provider, translated_from,
		review_status, reviewed_by, reviewed_at FROM category_translations WHERE category_id = $1
		ORDER BY array_position(ARRAY['ru','kk','en'], locale::text)`, id)
	if err != nil {
		return d, err
	}
	have := map[string]bool{}
	for rows.Next() {
		var t Translation
		if err := rows.Scan(&t.Locale, &t.Name, &t.Method, &t.Provider, &t.From, &t.ReviewStatus, &t.ReviewedBy, &t.ReviewedAt); err != nil {
			rows.Close()
			return d, err
		}
		have[t.Locale] = true
		d.Translations = append(d.Translations, t)
	}
	rows.Close()
	d.Missing = []string{}
	for _, l := range Locales {
		if !have[l] {
			d.Missing = append(d.Missing, l)
		}
	}
	prow, err := s.Pool.Query(ctx, nodeSelect+` JOIN category_closure cc ON cc.ancestor_id = c.id
		WHERE cc.descendant_id = $2 ORDER BY cc.depth DESC`, loc, id)
	if err != nil {
		return d, err
	}
	for prow.Next() {
		p, err := scanNode(prow)
		if err != nil {
			prow.Close()
			return d, err
		}
		d.Path = append(d.Path, p)
	}
	prow.Close()
	if d.Mappings, _, err = s.Mappings(ctx, MappingQuery{CategoryID: id, Limit: 100}); err != nil {
		return d, err
	}
	d.Synonyms, err = s.Synonyms(ctx, "category", id, "")
	return d, err
}

// MappingQuery filters mappings.
type MappingQuery struct {
	Status        string
	Source        string
	CategoryID    int64
	MinConfidence float64
	Limit, Offset int
}

// Mappings lists external mappings (the operator review queue with Status = proposed).
func (s *Store) Mappings(ctx context.Context, q MappingQuery) ([]Mapping, int, error) {
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	where := []string{"true"}
	if q.Status != "" {
		where = append(where, "m.status = "+arg(q.Status))
	}
	if q.Source != "" {
		where = append(where, "s.code = "+arg(q.Source))
	}
	if q.CategoryID != 0 {
		where = append(where, "m.category_id = "+arg(q.CategoryID))
	}
	if q.MinConfidence > 0 {
		where = append(where, "m.confidence >= "+arg(q.MinConfidence))
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM category_external_mappings m JOIN data_sources s ON s.id = m.data_source_id WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `
	SELECT m.id, s.code, s.is_demo, m.external_code, coalesce(e.names, jsonb_build_object('ru', m.external_title)),
	       coalesce(nullif(m.external_path, ''), array_to_string(e.path_codes, ' > ')),
	       m.category_id, (SELECT t.name FROM category_translations t WHERE t.category_id = m.category_id
	                       ORDER BY array_position(ARRAY['ru','en','kk'], t.locale::text) LIMIT 1),
	       (SELECT string_agg(coalesce((SELECT t.name FROM category_translations t WHERE t.category_id = cc.ancestor_id
	                                    ORDER BY array_position(ARRAY['ru','en','kk'], t.locale::text) LIMIT 1), ''), ' > ' ORDER BY cc.depth DESC)
	        FROM category_closure cc WHERE cc.descendant_id = m.category_id),
	       m.mapping_type, m.status, m.match_method, m.confidence::float8, m.evidence, m.confirmed_by, m.is_present_in_source
	FROM category_external_mappings m
	JOIN data_sources s ON s.id = m.data_source_id
	LEFT JOIN external_categories e ON e.data_source_id = m.data_source_id AND e.external_code = m.external_code
	WHERE `+w+` ORDER BY m.confidence DESC NULLS LAST, m.id LIMIT `+strconv.Itoa(q.Limit)+` OFFSET `+strconv.Itoa(max(q.Offset, 0)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Mapping{}
	for rows.Next() {
		var m Mapping
		if err := rows.Scan(&m.ID, &m.Source, &m.SourceIsDemo, &m.ExternalCode, &m.ExternalName, &m.ExternalPath,
			&m.CategoryID, &m.CategoryName, &m.CategoryPath, &m.MappingType, &m.Status, &m.Method, &m.Confidence,
			&m.Evidence, &m.ConfirmedBy, &m.Present); err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// ExternalCategory is a node of an external classifier with its mapping state.
type ExternalCategory struct {
	Source        string          `json:"source"`
	Code          string          `json:"external_code"`
	ParentCode    *string         `json:"parent_code"`
	Names         json.RawMessage `json:"names"`
	Level         int             `json:"level"`
	IsLeaf        bool            `json:"is_leaf"`
	Present       bool            `json:"is_present_in_source"`
	MappingState  string          `json:"mapping_state"` // confirmed | proposed | unmapped
	CategoryID    *int64          `json:"category_id"`
	ProposalCount int             `json:"proposals"`
}

// ExternalCategories lists external nodes of a source, optionally by mapping state.
func (s *Store) ExternalCategories(ctx context.Context, source, state string, limit, offset int) ([]ExternalCategory, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `
	WITH x AS (
	  SELECT s.code AS source, e.external_code, e.parent_code, e.names, e.level, e.is_leaf, e.is_present_in_source,
	         (SELECT m.category_id FROM category_external_mappings m WHERE m.data_source_id = e.data_source_id
	           AND m.external_code = e.external_code AND m.status = 'confirmed' ORDER BY (m.mapping_type = 'exact') DESC LIMIT 1) AS cat,
	         (SELECT count(*) FROM category_external_mappings m WHERE m.data_source_id = e.data_source_id
	           AND m.external_code = e.external_code AND m.status = 'proposed') AS proposals,
	         e.level AS lvl, e.sort_order AS so
	  FROM external_categories e JOIN data_sources s ON s.id = e.data_source_id
	  WHERE s.code = $1
	), y AS (
	  SELECT *, CASE WHEN cat IS NOT NULL THEN 'confirmed' WHEN proposals > 0 THEN 'proposed' ELSE 'unmapped' END AS state FROM x
	)
	SELECT source, external_code, parent_code, names, level, is_leaf, is_present_in_source, state, cat, proposals,
	       count(*) OVER () FROM y WHERE ($2 = '' OR state = $2) ORDER BY lvl, so, external_code LIMIT $3 OFFSET $4`
	rows, err := s.Pool.Query(ctx, q, source, state, limit, max(offset, 0))
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ExternalCategory{}
	total := 0
	for rows.Next() {
		var e ExternalCategory
		if err := rows.Scan(&e.Source, &e.Code, &e.ParentCode, &e.Names, &e.Level, &e.IsLeaf, &e.Present,
			&e.MappingState, &e.CategoryID, &e.ProposalCount, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// Stats is the classifier coverage report.
type Stats struct {
	Categories   []StatRow         `json:"categories_by_class"`
	Depth        int               `json:"max_depth"`
	Leaves       int               `json:"leaves"`
	Total        int               `json:"total"`
	Translations []TranslationStat `json:"translation_coverage"`
	External     []ExternalStat    `json:"external_sources"`
	Queue        map[string]int    `json:"review_queue_by_method"`
	Attributes   *AttributeStats   `json:"attributes,omitempty"`
}

// AttributeStats is the attribute classifier part of the coverage report.
type AttributeStats struct {
	ByClass        map[string]int `json:"attributes_by_class"`
	BindingsStatus map[string]int `json:"bindings_by_status"`
	External       map[string]int `json:"external_attributes_by_source"`
	MappingQueue   int            `json:"attribute_mappings_proposed"`
	ValueQueue     int            `json:"value_mappings_proposed"`
	ValuesUnmapped int            `json:"values_unmapped"`
	Synonyms       map[string]int `json:"synonyms_by_entity"`
	MachineToCheck map[string]int `json:"machine_translations_unreviewed"`
}

// StatRow counts categories of one class and source.
type StatRow struct {
	DataClass string `json:"data_class"`
	Source    string `json:"source"`
	Count     int    `json:"count"`
	Active    int    `json:"active"`
}

// TranslationStat is the coverage of one locale.
type TranslationStat struct {
	Locale     string  `json:"locale"`
	Translated int     `json:"translated"`
	Missing    int     `json:"missing"`
	Source     int     `json:"from_source"`
	Manual     int     `json:"manual"`
	Machine    int     `json:"machine"`
	Unreviewed int     `json:"unreviewed"`
	Percent    float64 `json:"percent"`
}

// ExternalStat is the mapping state of one external source.
type ExternalStat struct {
	Source    string `json:"source"`
	IsDemo    bool   `json:"is_demo"`
	Total     int    `json:"total"`
	Present   int    `json:"present"`
	Confirmed int    `json:"mapped_confirmed"`
	Proposed  int    `json:"mapped_proposed_only"`
	Unmapped  int    `json:"unmapped"`
}

// Stats computes the coverage report.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	rows, err := s.Pool.Query(ctx, `SELECT dc.data_class, dc.source_code, count(*), count(*) FILTER (WHERE c.is_active)
		FROM categories c JOIN category_data_classes dc ON dc.category_id = c.id GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var r StatRow
		if err := rows.Scan(&r.DataClass, &r.Source, &r.Count, &r.Active); err != nil {
			rows.Close()
			return st, err
		}
		st.Categories = append(st.Categories, r)
	}
	rows.Close()
	if err := s.Pool.QueryRow(ctx, `SELECT count(*), coalesce(max(level), 0), count(*) FILTER (WHERE is_leaf) FROM categories`).
		Scan(&st.Total, &st.Depth, &st.Leaves); err != nil {
		return st, err
	}
	rows, err = s.Pool.Query(ctx, `
	SELECT l.code, count(t.category_id), (SELECT count(*) FROM categories WHERE NOT is_system) - count(t.category_id),
	       count(*) FILTER (WHERE t.translation_method = 'source'), count(*) FILTER (WHERE t.translation_method = 'manual'),
	       count(*) FILTER (WHERE t.translation_method = 'machine'), count(*) FILTER (WHERE t.review_status = 'unreviewed')
	FROM languages l
	LEFT JOIN category_translations t ON t.locale = l.code AND t.category_id IN (SELECT id FROM categories WHERE NOT is_system)
	GROUP BY l.code, l.sort_order ORDER BY l.sort_order`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var t TranslationStat
		if err := rows.Scan(&t.Locale, &t.Translated, &t.Missing, &t.Source, &t.Manual, &t.Machine, &t.Unreviewed); err != nil {
			rows.Close()
			return st, err
		}
		if t.Translated+t.Missing > 0 {
			t.Percent = float64(int(float64(t.Translated)*1000/float64(t.Translated+t.Missing))) / 10
		}
		st.Translations = append(st.Translations, t)
	}
	rows.Close()
	rows, err = s.Pool.Query(ctx, `
	SELECT s.code, s.is_demo, count(*), count(*) FILTER (WHERE e.is_present_in_source),
	       count(*) FILTER (WHERE m.confirmed), count(*) FILTER (WHERE NOT m.confirmed AND m.proposed),
	       count(*) FILTER (WHERE NOT m.confirmed AND NOT m.proposed)
	FROM external_categories e JOIN data_sources s ON s.id = e.data_source_id
	CROSS JOIN LATERAL (
	  SELECT bool_or(status = 'confirmed') IS TRUE AS confirmed, bool_or(status = 'proposed') IS TRUE AS proposed
	  FROM category_external_mappings mm WHERE mm.data_source_id = e.data_source_id AND mm.external_code = e.external_code
	) m
	GROUP BY 1, 2 ORDER BY 1`)
	if err != nil {
		return st, err
	}
	for rows.Next() {
		var e ExternalStat
		if err := rows.Scan(&e.Source, &e.IsDemo, &e.Total, &e.Present, &e.Confirmed, &e.Proposed, &e.Unmapped); err != nil {
			rows.Close()
			return st, err
		}
		st.External = append(st.External, e)
	}
	rows.Close()
	st.Queue = map[string]int{}
	rows, err = s.Pool.Query(ctx, `SELECT coalesce(match_method, 'none'), count(*) FROM category_external_mappings
		WHERE status = 'proposed' GROUP BY 1`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v int
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		st.Queue[k] = v
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	rows.Close()
	a, err := s.attributeStats(ctx)
	st.Attributes = a
	return st, err
}

func (s *Store) attributeStats(ctx context.Context) (*AttributeStats, error) {
	a := &AttributeStats{}
	maps := []struct {
		dst *map[string]int
		sql string
	}{
		{&a.ByClass, `SELECT data_class, count(*) FROM attribute_data_classes GROUP BY 1`},
		{&a.BindingsStatus, `SELECT status, count(*) FROM category_attributes GROUP BY 1`},
		{&a.External, `SELECT s.code, count(*) FROM external_attributes e JOIN data_sources s ON s.id = e.data_source_id
			WHERE e.is_present_in_source GROUP BY 1`},
		{&a.Synonyms, `SELECT 'category/' || locale, count(*) FROM category_synonyms WHERE review_status <> 'rejected' GROUP BY 1
			UNION ALL SELECT 'attribute/' || locale, count(*) FROM attribute_synonyms WHERE review_status <> 'rejected' GROUP BY 1
			UNION ALL SELECT 'option/' || locale, count(*) FROM attribute_option_synonyms WHERE review_status <> 'rejected' GROUP BY 1`},
		{&a.MachineToCheck, `SELECT 'category/' || locale, count(*) FROM category_translations WHERE translation_method = 'machine' AND review_status = 'unreviewed' GROUP BY 1
			UNION ALL SELECT 'attribute/' || locale, count(*) FROM attribute_translations WHERE translation_method = 'machine' AND review_status = 'unreviewed' GROUP BY 1
			UNION ALL SELECT 'option/' || locale, count(*) FROM attribute_option_translations WHERE translation_method = 'machine' AND review_status = 'unreviewed' GROUP BY 1
			UNION ALL SELECT 'group/' || locale, count(*) FROM attribute_group_translations WHERE translation_method = 'machine' AND review_status = 'unreviewed' GROUP BY 1`},
	}
	for _, m := range maps {
		rows, err := s.Pool.Query(ctx, m.sql)
		if err != nil {
			return nil, err
		}
		out := map[string]int{}
		for rows.Next() {
			var k string
			var v int
			if err := rows.Scan(&k, &v); err != nil {
				rows.Close()
				return nil, err
			}
			out[k] = v
		}
		rows.Close()
		*m.dst = out
	}
	err := s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM attribute_external_mappings WHERE status = 'proposed'),
		(SELECT count(*) FROM external_attribute_values WHERE mapping_status = 'proposed' AND is_present_in_source),
		(SELECT count(*) FROM external_attribute_values WHERE mapping_status = 'unmapped' AND is_present_in_source)`).
		Scan(&a.MappingQueue, &a.ValueQueue, &a.ValuesUnmapped)
	return a, err
}

// JobDetail is an import job with an issue summary.
type JobDetail struct {
	ID         int64           `json:"id"`
	Source     string          `json:"source"`
	JobType    string          `json:"job_type"`
	Status     string          `json:"status"`
	DryRun     bool            `json:"is_dry_run"`
	Params     json.RawMessage `json:"params"`
	Stats      json.RawMessage `json:"stats"`
	Error      *string         `json:"error_message"`
	StartedAt  *time.Time      `json:"started_at"`
	FinishedAt *time.Time      `json:"finished_at"`
	Issues     []Issue         `json:"issues"`
}

// Job returns an import job with up to limit issues.
func (s *Store) Job(ctx context.Context, id int64, limit int) (JobDetail, error) {
	var j JobDetail
	err := s.Pool.QueryRow(ctx, `SELECT j.id, s.code, j.job_type, j.status, j.is_dry_run, j.params, j.stats, j.error_message,
		j.started_at, j.finished_at FROM import_jobs j JOIN data_sources s ON s.id = j.data_source_id WHERE j.id = $1`, id).
		Scan(&j.ID, &j.Source, &j.JobType, &j.Status, &j.DryRun, &j.Params, &j.Stats, &j.Error, &j.StartedAt, &j.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrNotFound
	}
	if err != nil {
		return j, err
	}
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `SELECT severity, error_code, message, coalesce(external_key, ''), coalesce((details->>'line')::int, 0),
		coalesce(details->>'field', ''), coalesce(details->>'value', '')
		FROM import_errors WHERE import_job_id = $1 ORDER BY id LIMIT $2`, id, limit)
	if err != nil {
		return j, err
	}
	defer rows.Close()
	j.Issues = []Issue{}
	for rows.Next() {
		var i Issue
		var sev string
		if err := rows.Scan(&sev, &i.Code, &i.Message, &i.ExternalCode, &i.Line, &i.Field, &i.Value); err != nil {
			return j, err
		}
		i.Severity = Severity(sev)
		j.Issues = append(j.Issues, i)
	}
	return j, rows.Err()
}

// MoveCategory changes the parent of a category (cycles are rejected by the database).
func (s *Store) MoveCategory(ctx context.Context, id int64, parent *int64, a Actor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE categories SET parent_id = $2,
			placement_status = CASE WHEN placement_status = 'unplaced' THEN 'proposed' ELSE placement_status END
			WHERE id = $1 AND NOT is_system`, id, parent)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: category %d", ErrNotFound, id)
		}
		return nil
	})
}
