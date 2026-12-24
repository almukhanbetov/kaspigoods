package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"kaspigoods/internal/classifier"
)

// saveTranslations upserts operator-entered names (translation_method = manual, unreviewed). An empty name
// removes the kk/en translation; ru is never removed. Unchanged rows keep their method and review status.
func saveTranslations(ctx context.Context, tx pgx.Tx, table, fk string, id int64, names, descriptions map[string]string, hasDescr bool) error {
	for _, l := range Locales {
		name, ok := names[l]
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" {
			if l == "ru" {
				return fmt.Errorf("%w: names.ru cannot be empty", ErrInvalid)
			}
			if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE %s = $1 AND locale = $2`, table, fk), id, l); err != nil {
				return err
			}
			continue
		}
		if hasDescr {
			d := trimPtr(ptr(descriptions[l]))
			if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %[1]s AS t (%[2]s, locale, name, description, translation_method)
				VALUES ($1, $2, $3, $4, 'manual')
				ON CONFLICT (%[2]s, locale) DO UPDATE SET name = EXCLUDED.name, description = coalesce(EXCLUDED.description, t.description),
				  translation_method = 'manual', translation_provider = NULL, translated_from = NULL,
				  review_status = 'unreviewed', reviewed_by = NULL, reviewed_at = NULL
				WHERE t.name IS DISTINCT FROM EXCLUDED.name OR (EXCLUDED.description IS NOT NULL AND t.description IS DISTINCT FROM EXCLUDED.description)`,
				table, fk), id, l, name, d); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %[1]s AS t (%[2]s, locale, name, translation_method)
			VALUES ($1, $2, $3, 'manual')
			ON CONFLICT (%[2]s, locale) DO UPDATE SET name = EXCLUDED.name,
			  translation_method = 'manual', translation_provider = NULL, translated_from = NULL,
			  review_status = 'unreviewed', reviewed_by = NULL, reviewed_at = NULL
			WHERE t.name IS DISTINCT FROM EXCLUDED.name`, table, fk), id, l, name); err != nil {
			return err
		}
	}
	return nil
}

// ---------- categories ----------

// CategoryInput creates or edits a category.
type CategoryInput struct {
	ParentID     *int64            `json:"parent_id"`
	Code         string            `json:"code"`
	Slug         string            `json:"slug"`
	SortOrder    *int              `json:"sort_order"`
	IsActive     *bool             `json:"is_active"`
	Source       string            `json:"source"`
	Names        map[string]string `json:"names"`
	Descriptions map[string]string `json:"descriptions"`
}

var codeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:-]*$`)

// CreateCategory creates a category with placement_status = proposed (the operator confirms it separately).
func (s *Store) CreateCategory(ctx context.Context, in CategoryInput, a classifier.Actor) (int64, error) {
	if strings.TrimSpace(in.Names["ru"]) == "" {
		return 0, fmt.Errorf("%w: names.ru is required", ErrInvalid)
	}
	var id int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		src, err := sourceID(ctx, tx, in.Source)
		if err != nil {
			return err
		}
		if in.ParentID != nil {
			var system bool
			err := tx.QueryRow(ctx, `SELECT is_system FROM categories WHERE id = $1`, *in.ParentID).Scan(&system)
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: parent category %d", ErrNotFound, *in.ParentID)
			}
			if err != nil {
				return err
			}
		}
		slug := classifier.Slugify(in.Slug)
		if slug == "" {
			slug = classifier.Slugify(in.Names["ru"])
		}
		if slug, err = uniqueSlug(ctx, tx, "categories", slug, 0); err != nil {
			return err
		}
		code := strings.TrimSpace(in.Code)
		if code == "" {
			code = "core." + strings.ReplaceAll(slug, "-", "_")
		}
		if !codeRe.MatchString(code) {
			return fmt.Errorf("%w: code %q: use lowercase latin letters, digits and . _ : -", ErrInvalid, code)
		}
		sort := 0
		if in.SortOrder != nil {
			sort = *in.SortOrder
		}
		active := true
		if in.IsActive != nil {
			active = *in.IsActive
		}
		err = tx.QueryRow(ctx, `INSERT INTO categories (parent_id, code, slug, sort_order, is_active, placement_status, data_source_id, metadata)
			VALUES ($1, $2, $3, $4, $5, 'proposed', $6, jsonb_build_object('created_by', $7::text)) RETURNING id`,
			in.ParentID, code, slug, sort, active, src, actorName(a)).Scan(&id)
		if err != nil {
			return err
		}
		return saveTranslations(ctx, tx, "category_translations", "category_id", id, in.Names, in.Descriptions, true)
	})
	return id, err
}

// UpdateCategory edits names, slug, sort order and activity. The parent is changed with MoveCategory, the
// placement status with ConfirmPlacement/RevokePlacement.
func (s *Store) UpdateCategory(ctx context.Context, id int64, in CategoryInput, a classifier.Actor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var system bool
		var slug string
		err := tx.QueryRow(ctx, `SELECT is_system, slug FROM categories WHERE id = $1 FOR UPDATE`, id).Scan(&system, &slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: category %d", ErrNotFound, id)
		}
		if err != nil {
			return err
		}
		if system {
			return fmt.Errorf("%w: system categories cannot be edited", ErrInvalid)
		}
		if v := classifier.Slugify(in.Slug); v != "" && v != slug {
			if slug, err = uniqueSlug(ctx, tx, "categories", v, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE categories SET slug = $2, sort_order = coalesce($3, sort_order),
			is_active = coalesce($4, is_active) WHERE id = $1`, id, slug, in.SortOrder, in.IsActive); err != nil {
			return err
		}
		return saveTranslations(ctx, tx, "category_translations", "category_id", id, in.Names, in.Descriptions, true)
	})
}

// ---------- attributes ----------

// AttributeInput creates or edits an attribute.
type AttributeInput struct {
	Code          string            `json:"code"`
	DataType      string            `json:"data_type"`
	Unit          *string           `json:"unit"` // unit code
	OptionsPolicy string            `json:"options_policy"`
	IsLocalizable bool              `json:"is_localizable"`
	Status        string            `json:"status"`
	Source        string            `json:"source"`
	Names         map[string]string `json:"names"`
	Descriptions  map[string]string `json:"descriptions"`
}

var dataTypes = map[string]bool{"string": true, "integer": true, "decimal": true, "boolean": true, "enum": true, "multi_enum": true,
	"date": true, "range": true}

func unitID(ctx context.Context, tx pgx.Tx, code *string) (*int64, error) {
	c := trimPtr(code)
	if c == nil {
		return nil, nil
	}
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM units WHERE code = $1`, *c).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: unknown unit %q", ErrInvalid, *c)
	}
	return &id, err
}

// CreateAttribute creates an attribute (status proposed unless given).
func (s *Store) CreateAttribute(ctx context.Context, in AttributeInput, a classifier.Actor) (int64, error) {
	if strings.TrimSpace(in.Names["ru"]) == "" {
		return 0, fmt.Errorf("%w: names.ru is required", ErrInvalid)
	}
	if !dataTypes[in.DataType] {
		return 0, fmt.Errorf("%w: data_type must be one of string, integer, decimal, boolean, enum, multi_enum, date, range", ErrInvalid)
	}
	enum := in.DataType == "enum" || in.DataType == "multi_enum"
	if enum && in.OptionsPolicy == "" {
		in.OptionsPolicy = "closed"
	}
	if !enum {
		in.OptionsPolicy = "none"
	}
	if in.Status == "" {
		in.Status = "proposed"
	}
	var id int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		src, err := sourceID(ctx, tx, in.Source)
		if err != nil {
			return err
		}
		code := strings.TrimSpace(in.Code)
		if code == "" {
			code = "core." + strings.ReplaceAll(classifier.Slugify(in.Names["ru"]), "-", "_")
		}
		if !codeRe.MatchString(code) {
			return fmt.Errorf("%w: code %q: use lowercase latin letters, digits and . _ : -", ErrInvalid, code)
		}
		u, err := unitID(ctx, tx, in.Unit)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO attributes (code, data_type, unit_id, options_policy, is_localizable, status, data_source_id, metadata)
			VALUES ($1, $2, $3, $4, $5, $6, $7, jsonb_build_object('created_by', $8::text)) RETURNING id`,
			code, in.DataType, u, in.OptionsPolicy, in.IsLocalizable, in.Status, src, actorName(a)).Scan(&id)
		if err != nil {
			return err
		}
		return saveTranslations(ctx, tx, "attribute_translations", "attribute_id", id, in.Names, in.Descriptions, true)
	})
	return id, err
}

// UpdateAttribute edits names, unit and options policy (type changes are refused by the database when the
// attribute has options or values).
func (s *Store) UpdateAttribute(ctx context.Context, id int64, in AttributeInput, a classifier.Actor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var dt string
		err := tx.QueryRow(ctx, `SELECT data_type FROM attributes WHERE id = $1 FOR UPDATE`, id).Scan(&dt)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: attribute %d", ErrNotFound, id)
		}
		if err != nil {
			return err
		}
		if in.Unit != nil {
			u, err := unitID(ctx, tx, in.Unit)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE attributes SET unit_id = $2 WHERE id = $1 AND unit_id IS DISTINCT FROM $2`, id, u); err != nil {
				return err
			}
		}
		if in.OptionsPolicy != "" && (dt == "enum" || dt == "multi_enum") {
			if _, err := tx.Exec(ctx, `UPDATE attributes SET options_policy = $2 WHERE id = $1 AND options_policy <> $2`, id, in.OptionsPolicy); err != nil {
				return err
			}
		}
		return saveTranslations(ctx, tx, "attribute_translations", "attribute_id", id, in.Names, in.Descriptions, true)
	})
}

// OptionInput creates or edits an allowed value of an enum attribute.
type OptionInput struct {
	Code       string            `json:"code"`
	CategoryID *int64            `json:"category_id"`
	SortOrder  *int              `json:"sort_order"`
	IsActive   *bool             `json:"is_active"`
	Source     string            `json:"source"`
	Names      map[string]string `json:"names"`
}

// CreateOption adds an allowed value.
func (s *Store) CreateOption(ctx context.Context, attrID int64, in OptionInput, a classifier.Actor) (int64, error) {
	if strings.TrimSpace(in.Names["ru"]) == "" {
		return 0, fmt.Errorf("%w: names.ru is required", ErrInvalid)
	}
	var id int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var dt string
		err := tx.QueryRow(ctx, `SELECT data_type FROM attributes WHERE id = $1`, attrID).Scan(&dt)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: attribute %d", ErrNotFound, attrID)
		}
		if err != nil {
			return err
		}
		if dt != "enum" && dt != "multi_enum" {
			return fmt.Errorf("%w: allowed values exist only for enum and multi_enum attributes (this one is %s)", ErrInvalid, dt)
		}
		src, err := sourceID(ctx, tx, in.Source)
		if err != nil {
			return err
		}
		code := strings.TrimSpace(in.Code)
		if code == "" {
			code = strings.ReplaceAll(classifier.Slugify(in.Names["ru"]), "-", "_")
		}
		if code == "" {
			return fmt.Errorf("%w: code is required", ErrInvalid)
		}
		sort := 0
		if in.SortOrder != nil {
			sort = *in.SortOrder
		} else if err := tx.QueryRow(ctx, `SELECT coalesce(max(sort_order), 0) + 10 FROM attribute_options WHERE attribute_id = $1`, attrID).
			Scan(&sort); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO attribute_options (attribute_id, category_id, code, sort_order, is_active, data_source_id)
			VALUES ($1, $2, $3, $4, coalesce($5, true), $6) RETURNING id`, attrID, in.CategoryID, code, sort, in.IsActive, src).Scan(&id); err != nil {
			return err
		}
		return saveTranslations(ctx, tx, "attribute_option_translations", "option_id", id, in.Names, nil, false)
	})
	return id, err
}

// UpdateOption edits names, sort order and activity of an allowed value.
func (s *Store) UpdateOption(ctx context.Context, optionID int64, in OptionInput, a classifier.Actor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE attribute_options SET sort_order = coalesce($2, sort_order), is_active = coalesce($3, is_active)
			WHERE id = $1`, optionID, in.SortOrder, in.IsActive)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: option %d", ErrNotFound, optionID)
		}
		return saveTranslations(ctx, tx, "attribute_option_translations", "option_id", optionID, in.Names, nil, false)
	})
}

// BindingInput binds an attribute to a category (or edits the binding).
type BindingInput struct {
	AttributeID  int64  `json:"attribute_id"`
	GroupID      *int64 `json:"group_id"`
	IsRequired   bool   `json:"is_required"`
	IsFilterable bool   `json:"is_filterable"`
	IsSearchable bool   `json:"is_searchable"`
	IsComparable bool   `json:"is_comparable"`
	IsVariant    bool   `json:"is_variant"`
	IsMultiple   bool   `json:"is_multiple"`
	IsExcluded   bool   `json:"is_excluded"`
	Descendants  *bool  `json:"applies_to_descendants"`
	DisplayOrder int    `json:"display_order"`
	Status       string `json:"status"` // confirmed (default: an operator decision) | proposed
	Source       string `json:"source"`
}

// BindAttribute creates or updates the category_attributes row of (category, attribute).
func (s *Store) BindAttribute(ctx context.Context, categoryID int64, in BindingInput, a classifier.Actor) (int64, error) {
	if in.Status == "" {
		in.Status = "confirmed"
	}
	if in.Status != "confirmed" && in.Status != "proposed" {
		return 0, fmt.Errorf("%w: status must be confirmed or proposed", ErrInvalid)
	}
	desc := true
	if in.Descendants != nil {
		desc = *in.Descendants
	}
	var id int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		src, err := sourceID(ctx, tx, in.Source)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO category_attributes AS ca (category_id, attribute_id, group_id, is_required, is_filterable,
			is_searchable, is_comparable, is_variant, is_multiple, is_excluded, applies_to_descendants, display_order, status, data_source_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			ON CONFLICT (category_id, attribute_id) DO UPDATE SET group_id = EXCLUDED.group_id, is_required = EXCLUDED.is_required,
			  is_filterable = EXCLUDED.is_filterable, is_searchable = EXCLUDED.is_searchable, is_comparable = EXCLUDED.is_comparable,
			  is_variant = EXCLUDED.is_variant, is_multiple = EXCLUDED.is_multiple, is_excluded = EXCLUDED.is_excluded,
			  applies_to_descendants = EXCLUDED.applies_to_descendants, display_order = EXCLUDED.display_order, status = EXCLUDED.status
			RETURNING id`, categoryID, in.AttributeID, in.GroupID, in.IsRequired, in.IsFilterable, in.IsSearchable, in.IsComparable,
			in.IsVariant, in.IsMultiple, in.IsExcluded, desc, in.DisplayOrder, in.Status, src).Scan(&id)
	})
	return id, err
}

// UnbindAttribute removes a category binding. Refused while products in the category subtree have values of the
// attribute that the binding defines (the values would become invalid).
func (s *Store) UnbindAttribute(ctx context.Context, categoryID, attrID int64, a classifier.Actor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM product_attribute_values v JOIN products p ON p.id = v.product_id
			 WHERE v.attribute_id = $2 AND p.primary_category_id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $1))
			+ (SELECT count(*) FROM variant_attribute_values v JOIN product_variants pv ON pv.id = v.variant_id JOIN products p ON p.id = pv.product_id
			 WHERE v.attribute_id = $2 AND p.primary_category_id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $1))`,
			categoryID, attrID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: %d product values of this attribute exist in the category subtree; remove them or mark the binding excluded",
				ErrInvalid, n)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, categoryID, attrID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: binding of attribute %d to category %d", ErrNotFound, attrID, categoryID)
		}
		return nil
	})
}

// GroupInput creates an attribute group.
type GroupInput struct {
	Code      string            `json:"code"`
	SortOrder int               `json:"sort_order"`
	Source    string            `json:"source"`
	Names     map[string]string `json:"names"`
}

// CreateGroup creates an attribute group with translations.
func (s *Store) CreateGroup(ctx context.Context, in GroupInput, a classifier.Actor) (int64, error) {
	if strings.TrimSpace(in.Names["ru"]) == "" {
		return 0, fmt.Errorf("%w: names.ru is required", ErrInvalid)
	}
	var id int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		src, err := sourceID(ctx, tx, in.Source)
		if err != nil {
			return err
		}
		code := strings.TrimSpace(in.Code)
		if code == "" {
			code = "core." + strings.ReplaceAll(classifier.Slugify(in.Names["ru"]), "-", "_")
		}
		if !codeRe.MatchString(code) {
			return fmt.Errorf("%w: code %q: use lowercase latin letters, digits and . _ : -", ErrInvalid, code)
		}
		if err := tx.QueryRow(ctx, `INSERT INTO attribute_groups (code, names, sort_order, data_source_id)
			VALUES ($1, jsonb_build_object('ru', $2::text), $3, $4) RETURNING id`, code, strings.TrimSpace(in.Names["ru"]), in.SortOrder, src).
			Scan(&id); err != nil {
			return err
		}
		return saveTranslations(ctx, tx, "attribute_group_translations", "group_id", id, in.Names, nil, false)
	})
	return id, err
}

// ---------- attribute bindings list ----------

// Binding is a category_attributes row of an attribute.
type Binding struct {
	ID           int64   `json:"id"`
	CategoryID   int64   `json:"category_id"`
	CategoryCode string  `json:"category_code"`
	CategoryName string  `json:"category_name"`
	CategoryPath string  `json:"category_path"`
	Group        *string `json:"group"`
	GroupID      *int64  `json:"group_id"`
	IsRequired   bool    `json:"is_required"`
	IsFilterable bool    `json:"is_filterable"`
	IsVariant    bool    `json:"is_variant"`
	IsMultiple   bool    `json:"is_multiple"`
	IsExcluded   bool    `json:"is_excluded"`
	Descendants  bool    `json:"applies_to_descendants"`
	Status       string  `json:"status"`
	Source       string  `json:"source"`
	IsDemo       bool    `json:"is_demo"`
	Effective    int     `json:"effective_in_categories"`
	Products     int     `json:"products_with_values"`
}

// AttributeBindings lists the categories where an attribute is bound.
func (s *Store) AttributeBindings(ctx context.Context, attrID int64, locale string) ([]Binding, error) {
	if !validLocale(locale) {
		locale = "ru"
	}
	rows, err := s.Pool.Query(ctx, `SELECT ca.id, c.id, c.code, `+catName("c", "$2")+`,
		coalesce((SELECT string_agg(`+catName("x", "$2")+`, ' › ' ORDER BY cc.depth DESC) FROM category_closure cc JOIN categories x ON x.id = cc.ancestor_id
		 WHERE cc.descendant_id = c.id AND NOT x.is_system), ''),
		CASE WHEN g.id IS NOT NULL THEN `+groupName("g", "$2")+` END, ca.group_id,
		ca.is_required, ca.is_filterable, ca.is_variant, ca.is_multiple, ca.is_excluded, ca.applies_to_descendants, ca.status, s.code, s.is_demo,
		(SELECT count(*) FROM category_effective_attributes e WHERE e.attribute_id = ca.attribute_id AND e.defined_in_category_id = c.id),
		(SELECT count(DISTINCT v.product_id) FROM product_attribute_values v JOIN products p ON p.id = v.product_id
		 WHERE v.attribute_id = ca.attribute_id AND p.primary_category_id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = c.id))
		FROM category_attributes ca JOIN categories c ON c.id = ca.category_id JOIN data_sources s ON s.id = ca.data_source_id
		LEFT JOIN attribute_groups g ON g.id = ca.group_id
		WHERE ca.attribute_id = $1 ORDER BY c.level, 5`, attrID, locale)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Binding, error) {
		var b Binding
		err := r.Scan(&b.ID, &b.CategoryID, &b.CategoryCode, &b.CategoryName, &b.CategoryPath, &b.Group, &b.GroupID, &b.IsRequired,
			&b.IsFilterable, &b.IsVariant, &b.IsMultiple, &b.IsExcluded, &b.Descendants, &b.Status, &b.Source, &b.IsDemo, &b.Effective, &b.Products)
		return b, err
	})
}

// CategoryProductCount counts products whose primary or additional category is in the subtree.
func (s *Store) CategoryProductCount(ctx context.Context, categoryID int64) (direct, subtree int, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM products WHERE primary_category_id = $1)
		  + (SELECT count(*) FROM product_categories WHERE category_id = $1),
		(SELECT count(DISTINCT p.id) FROM products p WHERE p.primary_category_id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $1)
		   OR p.id IN (SELECT pc.product_id FROM product_categories pc JOIN category_closure cc ON cc.descendant_id = pc.category_id WHERE cc.ancestor_id = $1))`,
		categoryID).Scan(&direct, &subtree)
	return
}
