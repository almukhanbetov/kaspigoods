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

// AttributeDataClasses are the data classes of attributes (attribute_data_classes).
var AttributeDataClasses = []string{"confirmed", "imported", "demo", "deprecated"}

// sqlAttrName is the attribute name in locale $loc with fallback ru → en → kk → code (rejected translations skipped).
func sqlAttrName(alias, loc string) string {
	return fmt.Sprintf(`coalesce((SELECT t.name FROM attribute_translations t WHERE t.attribute_id = %[1]s.id AND t.review_status <> 'rejected'
	   ORDER BY array_position(ARRAY[%[2]s::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), %[1]s.code)`, alias, loc)
}

// AttributeRef is an attribute in lists.
type AttributeRef struct {
	ID            int64   `json:"id"`
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	NameIsCode    bool    `json:"name_is_code"`
	DataType      string  `json:"data_type"`
	Unit          *string `json:"unit"`
	OptionsPolicy string  `json:"options_policy"`
	Status        string  `json:"status"`
	DataClass     string  `json:"data_class"`
	Source        string  `json:"source"`
	Categories    int     `json:"bound_categories"`
	OptionsCount  int     `json:"options_count"`
}

// AttributeQuery filters ListAttributes.
type AttributeQuery struct {
	Q        string // name, code or synonym (trigram)
	Locale   string
	Classes  []string
	Status   string
	Source   string
	DataType string
	Limit    int
	Offset   int
}

// ListAttributes lists attributes with data classes; Q searches translations, synonyms and codes.
func (s *Store) ListAttributes(ctx context.Context, q AttributeQuery) ([]AttributeRef, int, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	loc := NormLocale(q.Locale)
	where := `WHERE ($1::text[] IS NULL OR dc.data_class = ANY($1)) AND ($2 = '' OR a.status = $2) AND ($3 = '' OR s.code = $3)
	  AND ($4 = '' OR a.data_type = $4)
	  AND ($5 = '' OR a.code ILIKE '%' || $5 || '%'
	       OR EXISTS (SELECT 1 FROM attribute_translations t WHERE t.attribute_id = a.id
	                  AND catalog_normalize_title(t.name) % catalog_normalize_title($5))
	       OR EXISTS (SELECT 1 FROM attribute_translations t WHERE t.attribute_id = a.id
	                  AND catalog_normalize_title(t.name) LIKE '%' || catalog_normalize_title($5) || '%')
	       OR EXISTS (SELECT 1 FROM attribute_synonyms sy WHERE sy.attribute_id = a.id AND sy.review_status <> 'rejected'
	                  AND sy.term_normalized % catalog_normalize_title($5)))`
	var classes []string
	if len(q.Classes) > 0 {
		classes = q.Classes
	}
	args := []any{classes, q.Status, q.Source, q.DataType, strings.TrimSpace(q.Q)}
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM attributes a JOIN data_sources s ON s.id = a.data_source_id
		JOIN attribute_data_classes dc ON dc.attribute_id = a.id `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT a.id, a.code, `+sqlAttrName("a", "$6")+`,
		NOT EXISTS (SELECT 1 FROM attribute_translations t WHERE t.attribute_id = a.id AND t.review_status <> 'rejected'),
		a.data_type, u.code, a.options_policy, a.status, dc.data_class, s.code,
		(SELECT count(*) FROM category_attributes ca WHERE ca.attribute_id = a.id),
		(SELECT count(*) FROM attribute_options o WHERE o.attribute_id = a.id AND o.is_active)
		FROM attributes a JOIN data_sources s ON s.id = a.data_source_id
		JOIN attribute_data_classes dc ON dc.attribute_id = a.id LEFT JOIN units u ON u.id = a.unit_id `+where+`
		ORDER BY a.code LIMIT $7 OFFSET $8`, append(args, loc, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AttributeRef, error) {
		var a AttributeRef
		err := r.Scan(&a.ID, &a.Code, &a.Name, &a.NameIsCode, &a.DataType, &a.Unit, &a.OptionsPolicy, &a.Status, &a.DataClass,
			&a.Source, &a.Categories, &a.OptionsCount)
		return a, err
	})
	return out, total, err
}

// ResolveAttribute finds an attribute by id or code.
func (s *Store) ResolveAttribute(ctx context.Context, ref string) (int64, error) {
	var id int64
	n, convErr := strconv.ParseInt(ref, 10, 64)
	err := s.Pool.QueryRow(ctx, `SELECT id FROM attributes WHERE code = $1 OR ($2 AND id = $3)`, ref, convErr == nil, n).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// Synonym is a synonym of a category, attribute or option.
type Synonym struct {
	ID       int64   `json:"id"`
	EntityID int64   `json:"entity_id"`
	Locale   string  `json:"locale"`
	Term     string  `json:"term"`
	Kind     string  `json:"kind"`
	Method   string  `json:"translation_method"`
	Provider *string `json:"translation_provider,omitempty"`
	Review   string  `json:"review_status"`
	Source   string  `json:"source"`
}

// OptionInfo is a value of a reference attribute.
type OptionInfo struct {
	ID           int64         `json:"id"`
	Code         string        `json:"code"`
	Name         string        `json:"name"`
	CategoryID   *int64        `json:"category_id,omitempty"`
	SortOrder    int           `json:"sort_order"`
	Active       bool          `json:"is_active"`
	Source       string        `json:"source"`
	Translations []Translation `json:"translations,omitempty"`
}

// AttrMapping is a mapping between an external and an internal attribute.
type AttrMapping struct {
	ID             int64           `json:"id"`
	Source         string          `json:"source"`
	ExternalID     int64           `json:"external_attribute_id"`
	ExternalCode   string          `json:"external_code"`
	ExternalNames  json.RawMessage `json:"external_names"`
	ExternalType   string          `json:"external_type"`
	ExternalUnit   *string         `json:"external_unit"`
	DerivedLabel   *string         `json:"derived_code_label,omitempty"`
	AttributeID    int64           `json:"attribute_id"`
	AttributeCode  string          `json:"attribute_code"`
	AttributeName  string          `json:"attribute_name"`
	AttributeType  string          `json:"attribute_type"`
	Status         string          `json:"status"`
	Method         string          `json:"match_method"`
	Confidence     *float64        `json:"confidence"`
	Evidence       json.RawMessage `json:"evidence"`
	ValueTransform json.RawMessage `json:"value_transform"`
	ConfirmedBy    *string         `json:"confirmed_by,omitempty"`
	ConfirmedAt    *time.Time      `json:"confirmed_at,omitempty"`
}

// AttrMappingQuery filters AttributeMappings.
type AttrMappingQuery struct {
	Status        string
	Source        string
	AttributeID   int64
	MinConfidence float64
	Locale        string
	Limit         int
	Offset        int
}

// AttributeMappings lists attribute mappings (the review queue by default: proposed, by confidence).
func (s *Store) AttributeMappings(ctx context.Context, q AttrMappingQuery) ([]AttrMapping, int, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	where := `WHERE ($1 = '' OR m.status = $1) AND ($2 = '' OR s.code = $2) AND ($3::bigint = 0 OR m.attribute_id = $3)
	  AND coalesce(m.confidence, 0) >= $4`
	args := []any{q.Status, q.Source, q.AttributeID, q.MinConfidence}
	from := ` FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id
	  JOIN data_sources s ON s.id = e.data_source_id JOIN attributes a ON a.id = m.attribute_id
	  LEFT JOIN units u ON u.id = e.unit_id `
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*)`+from+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT m.id, s.code, e.id, e.external_code, e.names, e.data_type, coalesce(u.code, e.unit_raw),
		e.extra->>'derived_code_label', a.id, a.code, `+sqlAttrName("a", "$5")+`, a.data_type, m.status, m.match_method,
		m.confidence::float8, m.evidence, m.value_transform, m.confirmed_by, m.confirmed_at`+from+where+`
		ORDER BY m.confidence DESC NULLS LAST, m.id LIMIT $6 OFFSET $7`, append(args, NormLocale(q.Locale), q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AttrMapping, error) {
		var m AttrMapping
		err := r.Scan(&m.ID, &m.Source, &m.ExternalID, &m.ExternalCode, &m.ExternalNames, &m.ExternalType, &m.ExternalUnit,
			&m.DerivedLabel, &m.AttributeID, &m.AttributeCode, &m.AttributeName, &m.AttributeType, &m.Status, &m.Method,
			&m.Confidence, &m.Evidence, &m.ValueTransform, &m.ConfirmedBy, &m.ConfirmedAt)
		return m, err
	})
	return out, total, err
}

// ExternalAttribute is an attribute of a source with its mapping state.
type ExternalAttribute struct {
	ID           int64           `json:"id"`
	Source       string          `json:"source"`
	Code         string          `json:"external_code"`
	Names        json.RawMessage `json:"names"`
	Group        *string         `json:"group_code"`
	TypeRaw      string          `json:"data_type_raw"`
	DataType     string          `json:"data_type"`
	Multiple     bool            `json:"is_multiple"`
	UnitRaw      *string         `json:"unit_raw"`
	Unit         *string         `json:"unit"`
	Extra        json.RawMessage `json:"extra"`
	Present      bool            `json:"is_present_in_source"`
	State        string          `json:"state"`
	AttributeID  *int64          `json:"attribute_id"`
	Values       int             `json:"values"`
	ValuesMapped int             `json:"values_mapped"`
	Categories   int             `json:"categories"`
}

// ExternalAttributes lists attributes of a source; state: unmapped | proposed | mapped | absent.
func (s *Store) ExternalAttributes(ctx context.Context, source, state string, limit, offset int) ([]ExternalAttribute, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	base := `WITH x AS (
	  SELECT e.*, s.code AS source_code, u.code AS unit_code,
	         (SELECT m.attribute_id FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'confirmed') AS attr_id,
	         CASE WHEN NOT e.is_present_in_source THEN 'absent'
	              WHEN EXISTS (SELECT 1 FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'confirmed') THEN 'mapped'
	              WHEN EXISTS (SELECT 1 FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'proposed') THEN 'proposed'
	              ELSE 'unmapped' END AS state
	  FROM external_attributes e JOIN data_sources s ON s.id = e.data_source_id LEFT JOIN units u ON u.id = e.unit_id
	  WHERE ($1 = '' OR s.code = $1)
	) `
	var total int
	if err := s.Pool.QueryRow(ctx, base+`SELECT count(*) FROM x WHERE ($2 = '' OR state = $2)`, source, state).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Pool.Query(ctx, base+`SELECT x.id, x.source_code, x.external_code, x.names, x.group_code, x.data_type_raw, x.data_type,
		x.is_multiple, x.unit_raw, x.unit_code, x.extra, x.is_present_in_source, x.state, x.attr_id,
		(SELECT count(*) FROM external_attribute_values v WHERE v.external_attribute_id = x.id AND v.is_present_in_source),
		(SELECT count(*) FROM external_attribute_values v WHERE v.external_attribute_id = x.id AND v.mapping_status = 'confirmed'),
		(SELECT count(*) FROM external_attribute_bindings b WHERE b.external_attribute_id = x.id AND b.is_present_in_source)
		FROM x WHERE ($2 = '' OR state = $2) ORDER BY x.source_code, x.sort_order, x.external_code LIMIT $3 OFFSET $4`,
		source, state, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExternalAttribute, error) {
		var e ExternalAttribute
		err := r.Scan(&e.ID, &e.Source, &e.Code, &e.Names, &e.Group, &e.TypeRaw, &e.DataType, &e.Multiple, &e.UnitRaw, &e.Unit,
			&e.Extra, &e.Present, &e.State, &e.AttributeID, &e.Values, &e.ValuesMapped, &e.Categories)
		return e, err
	})
	return out, total, err
}

// ExternalValue is a value of an external reference attribute and its option mapping.
type ExternalValue struct {
	ID         int64           `json:"id"`
	Source     string          `json:"source"`
	Attribute  string          `json:"external_attribute"`
	Code       string          `json:"external_code"`
	Names      json.RawMessage `json:"names"`
	Status     string          `json:"mapping_status"`
	Method     *string         `json:"match_method"`
	Confidence *float64        `json:"confidence"`
	OptionID   *int64          `json:"option_id"`
	OptionCode *string         `json:"option_code"`
}

// ExternalValues lists values of external attributes (review of value mappings).
func (s *Store) ExternalValues(ctx context.Context, source, status string, limit, offset int) ([]ExternalValue, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT v.id, s.code, e.external_code, v.external_code, v.names, v.mapping_status, v.match_method,
		v.confidence::float8, v.option_id, o.code
		FROM external_attribute_values v JOIN external_attributes e ON e.id = v.external_attribute_id
		JOIN data_sources s ON s.id = e.data_source_id LEFT JOIN attribute_options o ON o.id = v.option_id
		WHERE ($1 = '' OR s.code = $1) AND ($2 = '' OR v.mapping_status = $2) AND v.is_present_in_source
		ORDER BY e.external_code, v.sort_order, v.external_code LIMIT $3 OFFSET $4`, source, status, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExternalValue, error) {
		var v ExternalValue
		err := r.Scan(&v.ID, &v.Source, &v.Attribute, &v.Code, &v.Names, &v.Status, &v.Method, &v.Confidence, &v.OptionID, &v.OptionCode)
		return v, err
	})
}

// AttributeDetail is an attribute with translations, options, synonyms, mappings and usage.
type AttributeDetail struct {
	AttributeRef
	Metadata     json.RawMessage `json:"metadata"`
	ConfirmedBy  *string         `json:"confirmed_by,omitempty"`
	ConfirmedAt  *time.Time      `json:"confirmed_at,omitempty"`
	Translations []Translation   `json:"translations"`
	Synonyms     []Synonym       `json:"synonyms"`
	Options      []OptionInfo    `json:"options"`
	Mappings     []AttrMapping   `json:"mappings"`
	BoundIn      []BoundCategory `json:"bound_in"`
}

// BoundCategory is a category where an attribute is defined (category_attributes row).
type BoundCategory struct {
	CategoryID int64  `json:"category_id"`
	Code       string `json:"code"`
	Required   bool   `json:"is_required"`
	Filterable bool   `json:"is_filterable"`
	Excluded   bool   `json:"is_excluded"`
	Status     string `json:"status"`
	Source     string `json:"source"`
}

// Attribute returns attribute details.
func (s *Store) Attribute(ctx context.Context, id int64, locale string) (AttributeDetail, error) {
	loc := NormLocale(locale)
	var d AttributeDetail
	err := s.Pool.QueryRow(ctx, `SELECT a.id, a.code, `+sqlAttrName("a", "$2")+`,
		NOT EXISTS (SELECT 1 FROM attribute_translations t WHERE t.attribute_id = a.id AND t.review_status <> 'rejected'),
		a.data_type, u.code, a.options_policy, a.status, dc.data_class, s.code,
		(SELECT count(*) FROM category_attributes ca WHERE ca.attribute_id = a.id),
		(SELECT count(*) FROM attribute_options o WHERE o.attribute_id = a.id AND o.is_active),
		a.metadata, a.confirmed_by, a.confirmed_at
		FROM attributes a JOIN data_sources s ON s.id = a.data_source_id JOIN attribute_data_classes dc ON dc.attribute_id = a.id
		LEFT JOIN units u ON u.id = a.unit_id WHERE a.id = $1`, id, loc).
		Scan(&d.ID, &d.Code, &d.Name, &d.NameIsCode, &d.DataType, &d.Unit, &d.OptionsPolicy, &d.Status, &d.DataClass, &d.Source,
			&d.Categories, &d.OptionsCount, &d.Metadata, &d.ConfirmedBy, &d.ConfirmedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT locale, name, description, translation_method, translation_provider, translated_from, review_status
		FROM attribute_translations WHERE attribute_id = $1 ORDER BY array_position(ARRAY['ru','kk','en'], locale::text)`, id)
	if err != nil {
		return d, err
	}
	if d.Translations, err = pgx.CollectRows(rows, scanTranslation); err != nil {
		return d, err
	}
	if d.Synonyms, err = s.Synonyms(ctx, "attribute", id, ""); err != nil {
		return d, err
	}
	if d.Options, err = s.Options(ctx, id, loc, true); err != nil {
		return d, err
	}
	if d.Mappings, _, err = s.AttributeMappings(ctx, AttrMappingQuery{AttributeID: id, Locale: loc, Limit: 100}); err != nil {
		return d, err
	}
	rows, err = s.Pool.Query(ctx, `SELECT c.id, c.code, ca.is_required, ca.is_filterable, ca.is_excluded, ca.status, s.code
		FROM category_attributes ca JOIN categories c ON c.id = ca.category_id JOIN data_sources s ON s.id = ca.data_source_id
		WHERE ca.attribute_id = $1 ORDER BY c.code LIMIT 200`, id)
	if err != nil {
		return d, err
	}
	d.BoundIn, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (BoundCategory, error) {
		var b BoundCategory
		err := r.Scan(&b.CategoryID, &b.Code, &b.Required, &b.Filterable, &b.Excluded, &b.Status, &b.Source)
		return b, err
	})
	return d, err
}

func scanTranslation(r pgx.CollectableRow) (Translation, error) {
	var t Translation
	err := r.Scan(&t.Locale, &t.Name, &t.Description, &t.Method, &t.Provider, &t.From, &t.ReviewStatus)
	return t, err
}

// Options lists the options of a reference attribute (names in the locale; all translations when full).
func (s *Store) Options(ctx context.Context, attributeID int64, locale string, full bool) ([]OptionInfo, error) {
	rows, err := s.Pool.Query(ctx, `SELECT o.id, o.code,
		coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
		          ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code),
		o.category_id, o.sort_order, o.is_active, s.code
		FROM attribute_options o JOIN data_sources s ON s.id = o.data_source_id
		WHERE o.attribute_id = $1 ORDER BY o.sort_order, o.code LIMIT 2000`, attributeID, NormLocale(locale))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (OptionInfo, error) {
		var o OptionInfo
		err := r.Scan(&o.ID, &o.Code, &o.Name, &o.CategoryID, &o.SortOrder, &o.Active, &o.Source)
		return o, err
	})
	if err != nil || !full || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, o := range out {
		idx[o.ID], ids[i] = i, o.ID
	}
	rows, err = s.Pool.Query(ctx, `SELECT option_id, locale, name, NULL::text, translation_method, translation_provider, translated_from,
		review_status FROM attribute_option_translations WHERE option_id = ANY($1) ORDER BY option_id, locale`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var t Translation
		if err := rows.Scan(&id, &t.Locale, &t.Name, &t.Description, &t.Method, &t.Provider, &t.From, &t.ReviewStatus); err != nil {
			return nil, err
		}
		out[idx[id]].Translations = append(out[idx[id]].Translations, t)
	}
	return out, rows.Err()
}

// CategoryAttribute is an effective attribute of a category (own or inherited).
type CategoryAttribute struct {
	ID            int64        `json:"id"`
	Code          string       `json:"code"`
	Name          string       `json:"name"`
	NameIsCode    bool         `json:"name_is_code"`
	DataType      string       `json:"data_type"`
	Unit          *string      `json:"unit"`
	OptionsPolicy string       `json:"options_policy"`
	Localizable   bool         `json:"is_localizable"`
	DefinedIn     int64        `json:"defined_in_category_id"`
	DefinedInCode string       `json:"defined_in_category_code"`
	Depth         int          `json:"inherited_depth"`
	Inherited     bool         `json:"is_inherited"`
	Required      bool         `json:"is_required"`
	Filterable    bool         `json:"is_filterable"`
	Searchable    bool         `json:"is_searchable"`
	Comparable    bool         `json:"is_comparable"`
	Variant       bool         `json:"is_variant"`
	Multiple      bool         `json:"is_multiple"`
	Rules         any          `json:"validation_rules"`
	BindingStatus string       `json:"binding_status"`
	Status        string       `json:"attribute_status"`
	DataClass     string       `json:"data_class"`
	Source        string       `json:"source"`
	Options       []OptionInfo `json:"options,omitempty"`
	order         int
	groupID       *int64
}

// AttributeGroupView is a group of category attributes.
type AttributeGroupView struct {
	ID         *int64              `json:"id"`
	Code       string              `json:"code"`
	Name       string              `json:"name"`
	Required   []CategoryAttribute `json:"required"`
	Optional   []CategoryAttribute `json:"optional"`
	sortOrder  int
	firstOrder int
}

// CategoryAttributesView is the attribute card of a category grouped by attribute groups.
type CategoryAttributesView struct {
	CategoryID int64                `json:"category_id"`
	Locale     string               `json:"locale"`
	Total      int                  `json:"total"`
	Required   int                  `json:"required"`
	Groups     []AttributeGroupView `json:"groups"`
}

// CategoryAttributesQuery configures CategoryAttributes.
type CategoryAttributesQuery struct {
	Locale         string
	Classes        []string // attribute data classes; empty = all
	OnlyConfirmed  bool     // only confirmed bindings
	WithOptions    bool
	OptionsLimit   int
	FilterableOnly bool
}

// CategoryAttributes returns the effective attributes of a category (inheritance from ancestors resolved by
// category_effective_attributes) grouped by attribute group, split into required and optional.
func (s *Store) CategoryAttributes(ctx context.Context, categoryID int64, q CategoryAttributesQuery) (CategoryAttributesView, error) {
	loc := NormLocale(q.Locale)
	v := CategoryAttributesView{CategoryID: categoryID, Locale: loc, Groups: []AttributeGroupView{}}
	var classes []string
	if len(q.Classes) > 0 {
		classes = q.Classes
	}
	rows, err := s.Pool.Query(ctx, `
	SELECT a.id, a.code, `+sqlAttrName("a", "$2")+`,
	       NOT EXISTS (SELECT 1 FROM attribute_translations t WHERE t.attribute_id = a.id AND t.review_status <> 'rejected'),
	       a.data_type, u.code, a.options_policy, a.is_localizable, e.defined_in_category_id, dc0.code, e.inherited_depth,
	       e.is_required, e.is_filterable, e.is_searchable, e.is_comparable, e.is_variant, e.is_multiple, e.validation_rules,
	       ca.status, a.status, dc.data_class, s.code, e.display_order, e.group_id
	FROM category_effective_attributes e
	JOIN attributes a ON a.id = e.attribute_id
	JOIN attribute_data_classes dc ON dc.attribute_id = a.id
	JOIN data_sources s ON s.id = a.data_source_id
	JOIN categories dc0 ON dc0.id = e.defined_in_category_id
	JOIN category_attributes ca ON ca.category_id = e.defined_in_category_id AND ca.attribute_id = e.attribute_id
	LEFT JOIN units u ON u.id = a.unit_id
	WHERE e.category_id = $1 AND a.status <> 'deprecated' AND ($3::text[] IS NULL OR dc.data_class = ANY($3))
	  AND (NOT $4 OR ca.status = 'confirmed') AND (NOT $5 OR e.is_filterable)
	ORDER BY e.display_order, a.code`, categoryID, loc, classes, q.OnlyConfirmed, q.FilterableOnly)
	if err != nil {
		return v, err
	}
	attrs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CategoryAttribute, error) {
		var a CategoryAttribute
		var rule json.RawMessage
		err := r.Scan(&a.ID, &a.Code, &a.Name, &a.NameIsCode, &a.DataType, &a.Unit, &a.OptionsPolicy, &a.Localizable, &a.DefinedIn, &a.DefinedInCode,
			&a.Depth, &a.Required, &a.Filterable, &a.Searchable, &a.Comparable, &a.Variant, &a.Multiple, &rule, &a.BindingStatus,
			&a.Status, &a.DataClass, &a.Source, &a.order, &a.groupID)
		a.Inherited = a.Depth > 0
		a.Rules = rule
		return a, err
	})
	if err != nil {
		return v, err
	}
	groupIDs := []int64{}
	for i := range attrs {
		if attrs[i].groupID != nil {
			groupIDs = append(groupIDs, *attrs[i].groupID)
		}
		if q.WithOptions && isEnumType(attrs[i].DataType) {
			opts, err := s.categoryOptions(ctx, attrs[i].ID, categoryID, loc, q.OptionsLimit)
			if err != nil {
				return v, err
			}
			attrs[i].Options = opts
		}
	}
	type ginfo struct {
		code, name string
		sort       int
	}
	gi := map[int64]ginfo{}
	if len(groupIDs) > 0 {
		rows, err := s.Pool.Query(ctx, `SELECT g.id, g.code, coalesce((SELECT t.name FROM attribute_group_translations t
			WHERE t.group_id = g.id AND t.review_status <> 'rejected'
			ORDER BY array_position(ARRAY[$2::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), g.code), g.sort_order
			FROM attribute_groups g WHERE g.id = ANY($1)`, groupIDs, loc)
		if err != nil {
			return v, err
		}
		for rows.Next() {
			var id int64
			var g ginfo
			if err := rows.Scan(&id, &g.code, &g.name, &g.sort); err != nil {
				rows.Close()
				return v, err
			}
			gi[id] = g
		}
		rows.Close()
	}
	idx := map[int64]int{}
	other := -1
	for _, a := range attrs {
		key := int64(0)
		if a.groupID != nil {
			key = *a.groupID
		}
		i, ok := idx[key]
		if !ok && key == 0 {
			if other < 0 {
				other = len(v.Groups)
				v.Groups = append(v.Groups, AttributeGroupView{Code: "other", Name: otherGroupName(loc), sortOrder: 1 << 30, firstOrder: a.order})
			}
			i, ok = other, true
			idx[0] = other
		}
		if !ok {
			g := gi[key]
			id := key
			i = len(v.Groups)
			idx[key] = i
			v.Groups = append(v.Groups, AttributeGroupView{ID: &id, Code: g.code, Name: g.name, sortOrder: g.sort, firstOrder: a.order})
		}
		v.Total++
		if a.Required {
			v.Required++
			v.Groups[i].Required = append(v.Groups[i].Required, a)
		} else {
			v.Groups[i].Optional = append(v.Groups[i].Optional, a)
		}
	}
	for i := range v.Groups {
		if v.Groups[i].Required == nil {
			v.Groups[i].Required = []CategoryAttribute{}
		}
		if v.Groups[i].Optional == nil {
			v.Groups[i].Optional = []CategoryAttribute{}
		}
	}
	sortGroups(v.Groups)
	return v, nil
}

func otherGroupName(loc string) string {
	switch loc {
	case "kk":
		return "Басқа сипаттамалар"
	case "en":
		return "Other attributes"
	}
	return "Прочие характеристики"
}

func sortGroups(g []AttributeGroupView) {
	for i := 1; i < len(g); i++ {
		for j := i; j > 0; j-- {
			a, b := g[j-1], g[j]
			if a.sortOrder < b.sortOrder || (a.sortOrder == b.sortOrder && a.firstOrder <= b.firstOrder) {
				break
			}
			g[j-1], g[j] = g[j], g[j-1]
		}
	}
}

// categoryOptions returns the options of an attribute valid in a category: global options and options
// restricted to the category or its ancestors.
func (s *Store) categoryOptions(ctx context.Context, attributeID, categoryID int64, loc string, limit int) ([]OptionInfo, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `SELECT o.id, o.code,
		coalesce((SELECT t.name FROM attribute_option_translations t WHERE t.option_id = o.id AND t.review_status <> 'rejected'
		          ORDER BY array_position(ARRAY[$3::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), o.code),
		o.category_id, o.sort_order, o.is_active, s.code
		FROM attribute_options o JOIN data_sources s ON s.id = o.data_source_id
		WHERE o.attribute_id = $1 AND o.is_active
		  AND (o.category_id IS NULL OR o.category_id IN (SELECT ancestor_id FROM category_closure WHERE descendant_id = $2))
		ORDER BY o.sort_order, o.code LIMIT $4`, attributeID, categoryID, loc, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OptionInfo, error) {
		var o OptionInfo
		err := r.Scan(&o.ID, &o.Code, &o.Name, &o.CategoryID, &o.SortOrder, &o.Active, &o.Source)
		return o, err
	})
}

// AttributeGroup is an attribute group with translations.
type AttributeGroup struct {
	ID           int64         `json:"id"`
	Code         string        `json:"code"`
	Name         string        `json:"name"`
	SortOrder    int           `json:"sort_order"`
	Source       string        `json:"source"`
	IsDemo       bool          `json:"is_demo"`
	Attributes   int           `json:"bindings"`
	Translations []Translation `json:"translations"`
}

// AttributeGroups lists attribute groups.
func (s *Store) AttributeGroups(ctx context.Context, locale, source string) ([]AttributeGroup, error) {
	rows, err := s.Pool.Query(ctx, `SELECT g.id, g.code, coalesce((SELECT t.name FROM attribute_group_translations t
		WHERE t.group_id = g.id AND t.review_status <> 'rejected'
		ORDER BY array_position(ARRAY[$1::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1), g.code), g.sort_order, s.code, s.is_demo,
		(SELECT count(*) FROM category_attributes ca WHERE ca.group_id = g.id)
		FROM attribute_groups g JOIN data_sources s ON s.id = g.data_source_id WHERE ($2 = '' OR s.code = $2)
		ORDER BY g.sort_order, g.code`, NormLocale(locale), source)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AttributeGroup, error) {
		var g AttributeGroup
		err := r.Scan(&g.ID, &g.Code, &g.Name, &g.SortOrder, &g.Source, &g.IsDemo, &g.Attributes)
		g.Translations = []Translation{}
		return g, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	for i, g := range out {
		idx[g.ID] = i
	}
	rows, err = s.Pool.Query(ctx, `SELECT group_id, locale, name, NULL::text, translation_method, translation_provider, translated_from,
		review_status FROM attribute_group_translations ORDER BY group_id, locale`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var t Translation
		if err := rows.Scan(&id, &t.Locale, &t.Name, &t.Description, &t.Method, &t.Provider, &t.From, &t.ReviewStatus); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].Translations = append(out[i].Translations, t)
		}
	}
	return out, rows.Err()
}

// Unit is a unit of measure.
type Unit struct {
	ID       int64             `json:"id"`
	Code     string            `json:"code"`
	Quantity string            `json:"quantity"`
	IsBase   bool              `json:"is_base"`
	Symbols  map[string]string `json:"symbols"`
	Names    map[string]string `json:"names"`
}

// Units lists units of measure (optionally of one quantity).
func (s *Store) Units(ctx context.Context, quantity string) ([]Unit, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, code, quantity, is_base, symbols, names FROM units
		WHERE ($1 = '' OR quantity = $1) ORDER BY quantity, NOT is_base, code`, quantity)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Unit, error) {
		var u Unit
		err := r.Scan(&u.ID, &u.Code, &u.Quantity, &u.IsBase, &u.Symbols, &u.Names)
		return u, err
	})
}

// ResolveUnit finds a unit by code, symbol or name (catalog_resolve_unit); 0 when unknown or ambiguous.
func (s *Store) ResolveUnit(ctx context.Context, ref string) (int64, string, error) {
	var id *int64
	var code *string
	if err := s.Pool.QueryRow(ctx, `SELECT u.id, u.code FROM (SELECT catalog_resolve_unit($1) AS id) r LEFT JOIN units u ON u.id = r.id`,
		ref).Scan(&id, &code); err != nil {
		return 0, "", err
	}
	if id == nil {
		return 0, "", fmt.Errorf("%w: unit %q is unknown or ambiguous", ErrNotFound, ref)
	}
	return *id, *code, nil
}

// ConvertUnit converts a value between units of the same quantity (unit_convert).
func (s *Store) ConvertUnit(ctx context.Context, value float64, from, to string) (float64, string, string, error) {
	fid, fcode, err := s.ResolveUnit(ctx, from)
	if err != nil {
		return 0, "", "", err
	}
	tid, tcode, err := s.ResolveUnit(ctx, to)
	if err != nil {
		return 0, "", "", err
	}
	var out float64
	err = s.Pool.QueryRow(ctx, `SELECT unit_convert($1::numeric, $2, $3)::float8`, value, fid, tid).Scan(&out)
	return out, fcode, tcode, err
}
