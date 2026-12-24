package classifier

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// AttrAdoptOptions configures AdoptAttributes.
type AttrAdoptOptions struct {
	// OptionsPolicy of new reference attributes: closed (files, default) or recommended (Kaspi: the value list
	// of the marketplace may grow); open allows free values.
	OptionsPolicy string
	Actor         string
}

// AttrAdoptResult summarises an attribute adoption.
type AttrAdoptResult struct {
	Candidates    int `json:"candidates"`
	Created       int `json:"created"`
	Linked        int `json:"linked_existing_code"`
	NeedsReview   int `json:"needs_review"`
	CodeConflicts int `json:"code_conflicts"`
	Groups        int `json:"groups_created"`
	Translations  int `json:"translations"`
	Options       int `json:"options_created"`
}

// AttributeCodePrefix is the prefix of codes of attributes adopted from a source («<source>:<external code>»);
// the editorial base set of KASPIGOODS keeps its own codes.
func AttributeCodePrefix(source string) string {
	if source == "kaspigoods_core" {
		return ""
	}
	return source + ":"
}

// AdoptAttributes creates internal attributes for external attributes of the source in a transaction of its own.
func (s *Store) AdoptAttributes(ctx context.Context, source string, opt AttrAdoptOptions) (AttrAdoptResult, Issues, error) {
	src, err := s.Source(ctx, source)
	if err != nil {
		return AttrAdoptResult{}, nil, err
	}
	var res AttrAdoptResult
	var issues Issues
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, Actor{Type: "user", ID: opt.Actor}); err != nil {
			return err
		}
		var e error
		if res, issues, e = adoptAttributesTx(ctx, tx, src, opt); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `SELECT catalog_match_external_values($1)`, src.ID)
		return e
	})
	return res, issues, err
}

// adoptAttributesTx turns external attributes without a confirmed mapping and without a strong proposal
// (confidence ≥ 0.85, left to the operator) into attributes with status proposed: translations from the
// source names, groups, options from the source values, a confirmed one_to_one_import mapping and external
// identifiers. Names are never invented: an attribute without names in the source stays without translations.
func adoptAttributesTx(ctx context.Context, tx pgx.Tx, src SourceInfo, opt AttrAdoptOptions) (AttrAdoptResult, Issues, error) {
	var res AttrAdoptResult
	var issues Issues
	policy := opt.OptionsPolicy
	if policy == "" {
		policy = "closed"
		if src.Code == "kaspi_api" || src.Code == "kaspi_fixtures" {
			policy = "recommended"
		}
	}
	if policy != "closed" && policy != "recommended" && policy != "open" {
		return res, nil, fmt.Errorf("options policy %q: use closed, recommended or open", policy)
	}
	if opt.Actor == "" {
		opt.Actor = "importer"
	}
	prefix := AttributeCodePrefix(src.Code)

	if _, err := tx.Exec(ctx, `
	CREATE TEMP TABLE IF NOT EXISTS _aadopt (ext_id bigint, external_code text, attr_id bigint, code text,
	  needs_review boolean, conflict boolean) ON COMMIT DROP;
	TRUNCATE _aadopt;`); err != nil {
		return res, nil, err
	}
	if _, err := tx.Exec(ctx, `
	INSERT INTO _aadopt (ext_id, external_code, code, needs_review, conflict)
	SELECT e.id, e.external_code, $2 || e.external_code,
	       EXISTS (SELECT 1 FROM attribute_external_mappings p WHERE p.external_attribute_id = e.id
	               AND p.status = 'proposed' AND p.confidence >= 0.85),
	       EXISTS (SELECT 1 FROM attributes a WHERE a.code = $2 || e.external_code AND a.data_source_id <> $1)
	FROM external_attributes e
	WHERE e.data_source_id = $1 AND e.is_present_in_source
	  AND NOT EXISTS (SELECT 1 FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'confirmed')`,
		src.ID, prefix); err != nil {
		return res, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT external_code, needs_review, conflict, code FROM _aadopt WHERE needs_review OR conflict ORDER BY external_code`)
	if err != nil {
		return res, nil, err
	}
	for rows.Next() {
		var code, internal string
		var review, conflict bool
		if err := rows.Scan(&code, &review, &conflict, &internal); err != nil {
			rows.Close()
			return res, nil, err
		}
		if review {
			res.NeedsReview++
			issues = append(issues, Issue{Severity: Warning, Code: IssueAttrAmbiguous, ExternalCode: code,
				Message: "a strong match proposal exists (confidence ≥ 0.85): confirm or reject it; no new attribute created"})
		} else {
			res.CodeConflicts++
			issues = append(issues, Issue{Severity: Error, Code: IssueAttrDuplicateConflict, ExternalCode: code,
				Message: fmt.Sprintf("attribute code %q is taken by another source; map the attribute manually", internal)})
		}
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `DELETE FROM _aadopt WHERE needs_review OR conflict`); err != nil {
		return res, nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM _aadopt`).Scan(&res.Candidates); err != nil {
		return res, nil, err
	}

	// groups (code «<prefix><group code>»), names from the source
	if err := tx.QueryRow(ctx, `
	WITH g AS (
	  SELECT DISTINCT ON (e.group_code) e.group_code, e.group_names,
	         coalesce((e.extra->>'group_sort_order')::int, 0) AS sort, coalesce((e.extra->>'derived_group')::boolean, false) AS derived
	  FROM _aadopt c JOIN external_attributes e ON e.id = c.ext_id
	  WHERE e.group_code IS NOT NULL
	  ORDER BY e.group_code, e.id
	), ins AS (
	  INSERT INTO attribute_groups (code, names, sort_order, data_source_id, metadata)
	  SELECT $2 || g.group_code, g.group_names, g.sort, $1,
	         jsonb_build_object('external_code', g.group_code, 'derived_from_code', g.derived)
	  FROM g ON CONFLICT (code) DO NOTHING
	  RETURNING id, code, names
	), tr AS (
	  INSERT INTO attribute_group_translations (group_id, locale, name, translation_method)
	  SELECT i.id, n.key, n.value, 'source' FROM ins i CROSS JOIN LATERAL jsonb_each_text(i.names) n
	  WHERE n.key IN (SELECT code FROM languages) AND btrim(n.value) <> ''
	  ON CONFLICT DO NOTHING
	)
	SELECT count(*) FROM ins`, src.ID, prefix).Scan(&res.Groups); err != nil {
		return res, nil, fmt.Errorf("groups: %w", err)
	}
	// identifiers for every group of the source used by the candidates (new or created earlier)
	if _, err := tx.Exec(ctx, `
	INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id)
	SELECT DISTINCT $1::bigint, 'attribute_group', e.group_code, g.id
	FROM _aadopt c JOIN external_attributes e ON e.id = c.ext_id
	JOIN attribute_groups g ON g.code = $2 || e.group_code AND g.data_source_id = $1
	ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE SET entity_id = EXCLUDED.entity_id, last_seen_at = now()`,
		src.ID, prefix); err != nil {
		return res, nil, fmt.Errorf("group identifiers: %w", err)
	}

	// attributes
	if err := tx.QueryRow(ctx, `
	WITH ins AS (
	  INSERT INTO attributes (code, data_type, unit_id, options_policy, is_localizable, data_source_id, metadata, status)
	  SELECT c.code, e.data_type, CASE WHEN e.data_type IN ('integer','decimal','range') THEN e.unit_id END,
	         CASE WHEN e.data_type IN ('enum','multi_enum') THEN $2 ELSE 'none' END, false, $1,
	         jsonb_strip_nulls(jsonb_build_object('external_code', e.external_code, 'source', $3::text,
	           'derived_code_label', e.extra->>'derived_code_label', 'unit_raw', e.unit_raw,
	           'names_from_source', e.names <> '{}'::jsonb)),
	         'proposed'
	  FROM _aadopt c JOIN external_attributes e ON e.id = c.ext_id
	  ON CONFLICT (code) DO NOTHING
	  RETURNING id
	)
	SELECT count(*) FROM ins`, src.ID, policy, src.Code).Scan(&res.Created); err != nil {
		return res, nil, fmt.Errorf("attributes: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE _aadopt c SET attr_id = a.id FROM attributes a WHERE a.code = c.code AND a.data_source_id = $1`, src.ID); err != nil {
		return res, nil, err
	}
	res.Linked = res.Candidates - res.Created

	if err := tx.QueryRow(ctx, `
	WITH ins AS (
	  INSERT INTO attribute_translations (attribute_id, locale, name, description, translation_method)
	  SELECT c.attr_id, n.key, n.value, e.descriptions->>n.key, 'source'
	  FROM _aadopt c JOIN external_attributes e ON e.id = c.ext_id CROSS JOIN LATERAL jsonb_each_text(e.names) n
	  WHERE c.attr_id IS NOT NULL AND n.key IN (SELECT code FROM languages) AND btrim(n.value) <> ''
	  ON CONFLICT (attribute_id, locale) DO NOTHING
	  RETURNING 1
	)
	SELECT count(*) FROM ins`).Scan(&res.Translations); err != nil {
		return res, nil, fmt.Errorf("translations: %w", err)
	}

	// mappings: weak proposals are superseded by the one-to-one adoption
	if _, err := tx.Exec(ctx, `
	UPDATE attribute_external_mappings m SET status = 'rejected',
	       evidence = m.evidence || jsonb_build_object('superseded_by', 'adopt', 'reason', 'confidence below 0.85')
	FROM _aadopt c WHERE m.external_attribute_id = c.ext_id AND m.status = 'proposed' AND m.attribute_id <> c.attr_id`); err != nil {
		return res, nil, err
	}
	if _, err := tx.Exec(ctx, `
	INSERT INTO attribute_external_mappings AS m (external_attribute_id, attribute_id, status, match_method, confidence, evidence,
	       confirmed_by, confirmed_at)
	SELECT c.ext_id, c.attr_id, 'confirmed', 'one_to_one_import', 1, jsonb_build_object('rule', 'adopt'), $1, now()
	FROM _aadopt c WHERE c.attr_id IS NOT NULL
	ON CONFLICT (external_attribute_id, attribute_id) DO UPDATE SET status = 'confirmed', match_method = 'one_to_one_import',
	  confidence = 1, confirmed_by = EXCLUDED.confirmed_by, confirmed_at = now()`, opt.Actor); err != nil {
		return res, nil, fmt.Errorf("mappings: %w", err)
	}
	if _, err := tx.Exec(ctx, `
	INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id, last_payload_sha256)
	SELECT $1, 'attribute', e.external_code, c.attr_id, e.payload_sha256
	FROM _aadopt c JOIN external_attributes e ON e.id = c.ext_id WHERE c.attr_id IS NOT NULL
	ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE SET entity_id = EXCLUDED.entity_id,
	  last_payload_sha256 = EXCLUDED.last_payload_sha256, is_present_in_source = true, last_seen_at = now()`, src.ID); err != nil {
		return res, nil, err
	}
	n, err := adoptValuesTx(ctx, tx, src.ID)
	if err != nil {
		return res, nil, fmt.Errorf("options: %w", err)
	}
	res.Options = n
	return res, issues, nil
}

// adoptValuesTx creates options for values of external attributes adopted one-to-one from the source
// (the attribute belongs to the source), including values staged after the attribute was adopted.
func adoptValuesTx(ctx context.Context, tx pgx.Tx, srcID int64) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `
	WITH v AS (
	  SELECT ev.id AS value_id, ev.external_code, ev.names, ev.sort_order, m.attribute_id, e.external_code AS attr_code
	  FROM external_attribute_values ev
	  JOIN external_attributes e ON e.id = ev.external_attribute_id AND e.data_source_id = $1
	  JOIN attribute_external_mappings m ON m.external_attribute_id = e.id AND m.status = 'confirmed' AND m.match_method = 'one_to_one_import'
	  JOIN attributes a ON a.id = m.attribute_id AND a.data_source_id = $1 AND a.data_type IN ('enum','multi_enum')
	  WHERE ev.mapping_status = 'unmapped' AND ev.is_present_in_source
	), ins AS (
	  INSERT INTO attribute_options (attribute_id, code, sort_order, data_source_id, metadata)
	  SELECT attribute_id, external_code, sort_order, $1, jsonb_build_object('external_code', external_code) FROM v
	  ON CONFLICT (attribute_id, category_id, code) DO NOTHING
	  RETURNING id, attribute_id, code
	), opt AS (
	  SELECT v.*, coalesce(i.id, o.id) AS option_id FROM v
	  LEFT JOIN ins i ON i.attribute_id = v.attribute_id AND i.code = v.external_code
	  LEFT JOIN attribute_options o ON o.attribute_id = v.attribute_id AND o.category_id IS NULL AND o.code = v.external_code
	  WHERE coalesce(i.id, o.id) IS NOT NULL
	), tr AS (
	  INSERT INTO attribute_option_translations (option_id, locale, name, translation_method)
	  SELECT o.option_id, n.key, n.value, 'source' FROM opt o CROSS JOIN LATERAL jsonb_each_text(o.names) n
	  WHERE n.key IN (SELECT code FROM languages) AND btrim(n.value) <> ''
	  ON CONFLICT DO NOTHING
	), xid AS (
	  INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id)
	  SELECT $1, 'attribute_option', o.attr_code || '|' || o.external_code, o.option_id FROM opt o
	  ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE SET entity_id = EXCLUDED.entity_id, last_seen_at = now()
	), upd AS (
	  UPDATE external_attribute_values ev SET option_id = o.option_id, mapping_status = 'confirmed',
	         match_method = 'one_to_one_import', confidence = 1
	  FROM opt o WHERE ev.id = o.value_id
	)
	SELECT count(*) FROM ins`, srcID).Scan(&n)
	return n, err
}

// BindResult summarises the synchronisation of category bindings from a source.
type BindResult struct {
	Desired        int `json:"desired"`
	Inserted       int `json:"inserted"`
	Updated        int `json:"updated"`
	Inherited      int `json:"skipped_inherited"`
	KeptConfirmed  int `json:"kept_confirmed"`
	OtherSource    int `json:"kept_other_source"`
	Withdrawn      int `json:"withdrawn"`
	KeptWithValues int `json:"kept_with_product_values"`
	Unresolved     int `json:"waiting_for_mapping"`
}

// Issue codes of binding synchronisation.
const (
	IssueBindingKeptValues = "BINDING_ABSENT_HAS_VALUES"
	IssueBindingConfirmed  = "BINDING_CONFIRMED_DIFFERS"
)

// SyncBindings synchronises category_attributes from the bindings of a source (own transaction).
func (s *Store) SyncBindings(ctx context.Context, source string, actor string) (BindResult, Issues, error) {
	src, err := s.Source(ctx, source)
	if err != nil {
		return BindResult{}, nil, err
	}
	var res BindResult
	var issues Issues
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, Actor{Type: "user", ID: actor}); err != nil {
			return err
		}
		var e error
		res, issues, e = syncBindingsTx(ctx, tx, src.ID)
		return e
	})
	return res, issues, err
}

// syncBindingsTx turns bindings of the source (external attribute → external category) into category_attributes
// rows with status proposed, through the confirmed attribute mapping and the confirmed category mapping.
//   - a binding already inherited from an ancestor with the same flags is not repeated;
//   - confirmed rows are never changed by an import; rows of other sources are left alone;
//   - proposed rows of the source that are no longer bound are withdrawn, unless products already have values
//     of the attribute in that category (then they stay and a warning is reported).
func syncBindingsTx(ctx context.Context, tx pgx.Tx, srcID int64) (BindResult, Issues, error) {
	var res BindResult
	var issues Issues
	if _, err := tx.Exec(ctx, `
	CREATE TEMP TABLE IF NOT EXISTS _abind (category_id bigint, attribute_id bigint, group_id bigint, is_required boolean,
	  is_filterable boolean, is_variant boolean, is_multiple boolean, is_excluded boolean, display_order int,
	  redundant boolean DEFAULT false) ON COMMIT DROP;
	TRUNCATE _abind;`); err != nil {
		return res, nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM external_attribute_bindings b
		JOIN external_attributes e ON e.id = b.external_attribute_id AND e.data_source_id = $1
		WHERE b.is_present_in_source AND e.is_present_in_source
		  AND (NOT EXISTS (SELECT 1 FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'confirmed')
		    OR NOT EXISTS (SELECT 1 FROM category_external_mappings cm WHERE cm.data_source_id = b.category_source_id
		                   AND cm.external_code = b.external_category_code AND cm.status = 'confirmed' AND cm.mapping_type = 'exact'))`,
		srcID).Scan(&res.Unresolved); err != nil {
		return res, nil, err
	}
	if _, err := tx.Exec(ctx, `
	INSERT INTO _abind (category_id, attribute_id, group_id, is_required, is_filterable, is_variant, is_multiple, is_excluded, display_order)
	SELECT cm.category_id, a.id,
	       min(gx.entity_id),
	       bool_or(b.is_required),
	       bool_or(coalesce(b.is_filterable, a.data_type IN ('enum','multi_enum','boolean','integer','decimal','range'))),
	       bool_or(b.is_variant) AND a.data_type IN ('enum','string','integer','decimal','boolean') AND NOT bool_or(e.is_multiple)
	         AND a.data_type <> 'multi_enum',
	       CASE a.data_type WHEN 'multi_enum' THEN true WHEN 'enum' THEN false ELSE bool_or(e.is_multiple) END,
	       bool_and(b.is_excluded),
	       min(coalesce(nullif(b.sort_order, 0), e.sort_order))
	FROM external_attribute_bindings b
	JOIN external_attributes e ON e.id = b.external_attribute_id AND e.data_source_id = $1 AND e.is_present_in_source
	JOIN attribute_external_mappings m ON m.external_attribute_id = e.id AND m.status = 'confirmed'
	JOIN attributes a ON a.id = m.attribute_id AND a.status <> 'deprecated'
	JOIN category_external_mappings cm ON cm.data_source_id = b.category_source_id AND cm.external_code = b.external_category_code
	 AND cm.status = 'confirmed' AND cm.mapping_type = 'exact'
	LEFT JOIN external_identifiers gx ON gx.data_source_id = e.data_source_id AND gx.entity_type = 'attribute_group'
	 AND gx.external_id = e.group_code
	WHERE b.is_present_in_source
	GROUP BY cm.category_id, a.id, a.data_type`, srcID); err != nil {
		return res, nil, fmt.Errorf("desired bindings: %w", err)
	}
	// redundant: an ancestor binds the same attribute with the same flags (in this sync or already effective)
	if _, err := tx.Exec(ctx, `
	UPDATE _abind d SET redundant = true
	WHERE NOT d.is_excluded AND (
	  EXISTS (SELECT 1 FROM _abind p JOIN category_closure cc ON cc.ancestor_id = p.category_id AND cc.descendant_id = d.category_id
	          AND cc.depth > 0
	          WHERE p.attribute_id = d.attribute_id AND NOT p.is_excluded AND p.is_required = d.is_required
	            AND p.is_filterable = d.is_filterable AND p.is_variant = d.is_variant)
	  OR EXISTS (SELECT 1 FROM category_effective_attributes ea WHERE ea.category_id = d.category_id AND ea.attribute_id = d.attribute_id
	          AND ea.inherited_depth > 0 AND ea.is_required = d.is_required AND ea.is_filterable = d.is_filterable
	          AND ea.is_variant = d.is_variant))`); err != nil {
		return res, nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE redundant) FROM _abind`).Scan(&res.Desired, &res.Inherited); err != nil {
		return res, nil, err
	}
	if err := tx.QueryRow(ctx, `
	SELECT count(*) FILTER (WHERE ca.status = 'confirmed'),
	       count(*) FILTER (WHERE ca.status = 'proposed' AND ca.data_source_id <> $1)
	FROM _abind d JOIN category_attributes ca ON ca.category_id = d.category_id AND ca.attribute_id = d.attribute_id
	WHERE NOT d.redundant`, srcID).Scan(&res.KeptConfirmed, &res.OtherSource); err != nil {
		return res, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT c.code, a.code FROM _abind d
		JOIN category_attributes ca ON ca.category_id = d.category_id AND ca.attribute_id = d.attribute_id AND ca.status = 'confirmed'
		JOIN categories c ON c.id = d.category_id JOIN attributes a ON a.id = d.attribute_id
		WHERE NOT d.redundant AND (ca.is_required, ca.is_filterable, ca.is_variant, ca.is_excluded)
		      IS DISTINCT FROM (d.is_required, d.is_filterable, d.is_variant, d.is_excluded)
		ORDER BY 1, 2 LIMIT 200`)
	if err != nil {
		return res, nil, err
	}
	for rows.Next() {
		var cat, attr string
		if err := rows.Scan(&cat, &attr); err != nil {
			rows.Close()
			return res, nil, err
		}
		issues = append(issues, Issue{Severity: Warning, Code: IssueBindingConfirmed, ExternalCode: attr,
			Message: fmt.Sprintf("category %s: confirmed binding differs from the source; it is not changed by the import", cat)})
	}
	rows.Close()

	tag, err := tx.Exec(ctx, `
	UPDATE category_attributes ca SET group_id = coalesce(d.group_id, ca.group_id), is_required = d.is_required,
	       is_filterable = d.is_filterable, is_variant = d.is_variant, is_multiple = d.is_multiple, is_excluded = d.is_excluded,
	       display_order = coalesce(d.display_order, ca.display_order)
	FROM _abind d
	WHERE ca.category_id = d.category_id AND ca.attribute_id = d.attribute_id AND NOT d.redundant
	  AND ca.status = 'proposed' AND ca.data_source_id = $1
	  AND (ca.group_id, ca.is_required, ca.is_filterable, ca.is_variant, ca.is_multiple, ca.is_excluded, ca.display_order)
	      IS DISTINCT FROM (coalesce(d.group_id, ca.group_id), d.is_required, d.is_filterable, d.is_variant, d.is_multiple,
	                        d.is_excluded, coalesce(d.display_order, ca.display_order))`, srcID)
	if err != nil {
		return res, nil, fmt.Errorf("update bindings: %w", err)
	}
	res.Updated = int(tag.RowsAffected())
	tag, err = tx.Exec(ctx, `
	INSERT INTO category_attributes (category_id, attribute_id, group_id, is_required, is_filterable, is_variant, is_multiple,
	       is_excluded, display_order, applies_to_descendants, data_source_id, status)
	SELECT d.category_id, d.attribute_id, d.group_id, d.is_required, d.is_filterable, d.is_variant, d.is_multiple, d.is_excluded,
	       coalesce(d.display_order, 0), true, $1, 'proposed'
	FROM _abind d
	WHERE NOT d.redundant
	  AND NOT EXISTS (SELECT 1 FROM category_attributes ca WHERE ca.category_id = d.category_id AND ca.attribute_id = d.attribute_id)`, srcID)
	if err != nil {
		return res, nil, fmt.Errorf("insert bindings: %w", err)
	}
	res.Inserted = int(tag.RowsAffected())

	// withdraw proposed rows of the source that are no longer bound (or are now inherited)
	if _, err := tx.Exec(ctx, `
	CREATE TEMP TABLE IF NOT EXISTS _awithdraw (id bigint, category_id bigint, attribute_id bigint, has_values boolean) ON COMMIT DROP;
	TRUNCATE _awithdraw;`); err != nil {
		return res, nil, err
	}
	if _, err := tx.Exec(ctx, `
	INSERT INTO _awithdraw
	SELECT ca.id, ca.category_id, ca.attribute_id,
	       EXISTS (SELECT 1 FROM category_closure cc JOIN products p ON p.primary_category_id = cc.descendant_id
	               WHERE cc.ancestor_id = ca.category_id
	                 AND (EXISTS (SELECT 1 FROM product_attribute_values v WHERE v.product_id = p.id AND v.attribute_id = ca.attribute_id)
	                   OR EXISTS (SELECT 1 FROM product_variants pv JOIN variant_attribute_values vv ON vv.variant_id = pv.id
	                              WHERE pv.product_id = p.id AND vv.attribute_id = ca.attribute_id)))
	FROM category_attributes ca
	WHERE ca.data_source_id = $1 AND ca.status = 'proposed'
	  AND NOT EXISTS (SELECT 1 FROM _abind d WHERE d.category_id = ca.category_id AND d.attribute_id = ca.attribute_id AND NOT d.redundant)`,
		srcID); err != nil {
		return res, nil, err
	}
	if err := tx.QueryRow(ctx, `WITH del AS (DELETE FROM category_attributes ca USING _awithdraw w WHERE ca.id = w.id AND NOT w.has_values RETURNING 1)
		SELECT count(*) FROM del`).Scan(&res.Withdrawn); err != nil {
		return res, nil, fmt.Errorf("withdraw bindings: %w", err)
	}
	rows, err = tx.Query(ctx, `SELECT c.code, a.code FROM _awithdraw w JOIN categories c ON c.id = w.category_id
		JOIN attributes a ON a.id = w.attribute_id WHERE w.has_values ORDER BY 1, 2`)
	if err != nil {
		return res, nil, err
	}
	for rows.Next() {
		var cat, attr string
		if err := rows.Scan(&cat, &attr); err != nil {
			rows.Close()
			return res, nil, err
		}
		res.KeptWithValues++
		issues = append(issues, Issue{Severity: Warning, Code: IssueBindingKeptValues, ExternalCode: attr,
			Message: fmt.Sprintf("category %s: the source no longer binds the attribute, but products have values; kept for the operator", cat)})
	}
	rows.Close()
	return res, issues, rows.Err()
}
