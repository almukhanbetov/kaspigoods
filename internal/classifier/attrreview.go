package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"kaspigoods/internal/integrations/kaspi"
)

// ErrAttributeMapped is returned when an external attribute already has a confirmed mapping.
var ErrAttributeMapped = errors.New("external attribute already has a confirmed mapping; reject it first")

// AttrMappingDecision is the result of attribute mapping review.
type AttrMappingDecision struct {
	MappingID   int64       `json:"mapping_id"`
	Status      string      `json:"status"`
	AttributeID int64       `json:"attribute_id"`
	External    string      `json:"external_code"`
	Superseded  int         `json:"superseded_proposals"`
	Values      int         `json:"value_matches"`
	Bind        *BindResult `json:"bind,omitempty"`
}

// ConfirmAttributeMapping confirms a proposed attribute mapping: other proposals of the external attribute are
// rejected as superseded, the external identifier is recorded, values are matched to options and category
// bindings of the source are synchronised.
func (s *Store) ConfirmAttributeMapping(ctx context.Context, id int64, a Actor) (AttrMappingDecision, error) {
	d := AttrMappingDecision{MappingID: id}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var status string
		var extID, srcID int64
		err := tx.QueryRow(ctx, `SELECT m.status, m.external_attribute_id, m.attribute_id, e.external_code, e.data_source_id
			FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id
			WHERE m.id = $1 FOR UPDATE OF m`, id).Scan(&status, &extID, &d.AttributeID, &d.External, &srcID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "confirmed" {
			d.Status = status
			return nil
		}
		var other bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM attribute_external_mappings WHERE external_attribute_id = $1
			AND status = 'confirmed' AND id <> $2)`, extID, id).Scan(&other); err != nil {
			return err
		}
		if other {
			return ErrAttributeMapped
		}
		return confirmAttrMappingTx(ctx, tx, id, extID, srcID, a, &d)
	})
	return d, err
}

func confirmAttrMappingTx(ctx context.Context, tx pgx.Tx, id, extID, srcID int64, a Actor, d *AttrMappingDecision) error {
	if _, err := tx.Exec(ctx, `UPDATE attribute_external_mappings SET status = 'confirmed', confirmed_by = $2, confirmed_at = now()
		WHERE id = $1`, id, actorName(a)); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE attribute_external_mappings SET status = 'rejected',
		evidence = evidence || jsonb_build_object('superseded_by', $2::bigint)
		WHERE external_attribute_id = $1 AND status = 'proposed' AND id <> $2`, extID, id)
	if err != nil {
		return err
	}
	d.Superseded = int(tag.RowsAffected())
	if _, err := tx.Exec(ctx, `INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id, last_payload_sha256)
		SELECT e.data_source_id, 'attribute', e.external_code, m.attribute_id, e.payload_sha256
		FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id WHERE m.id = $1
		ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE SET entity_id = EXCLUDED.entity_id,
		  last_payload_sha256 = EXCLUDED.last_payload_sha256, last_seen_at = now()`, id); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT catalog_match_external_values($1)`, srcID).Scan(&d.Values); err != nil {
		return err
	}
	br, _, err := syncBindingsTx(ctx, tx, srcID)
	if err != nil {
		return err
	}
	d.Bind = &br
	d.Status = "confirmed"
	return nil
}

// MapAttribute creates (or confirms) a manual mapping of an external attribute to an internal attribute.
// Types must be compatible (catalog_attribute_type_penalty) and units of the same quantity.
func (s *Store) MapAttribute(ctx context.Context, externalAttributeID, attributeID int64, a Actor) (AttrMappingDecision, error) {
	var d AttrMappingDecision
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var srcID int64
		var compatible, sameQuantity, mapped bool
		err := tx.QueryRow(ctx, `SELECT e.data_source_id, e.external_code,
			catalog_attribute_type_penalty(e.data_type, at.data_type) IS NOT NULL,
			(e.unit_id IS NULL OR at.unit_id IS NULL OR (SELECT quantity FROM units WHERE id = e.unit_id) = (SELECT quantity FROM units WHERE id = at.unit_id)),
			EXISTS (SELECT 1 FROM attribute_external_mappings m WHERE m.external_attribute_id = e.id AND m.status = 'confirmed' AND m.attribute_id <> at.id)
			FROM external_attributes e, attributes at WHERE e.id = $1 AND at.id = $2`, externalAttributeID, attributeID).
			Scan(&srcID, &d.External, &compatible, &sameQuantity, &mapped)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !compatible {
			return fmt.Errorf("%w: data types are not compatible", ErrInvalidState)
		}
		if !sameQuantity {
			return fmt.Errorf("%w: units measure different quantities", ErrInvalidState)
		}
		if mapped {
			return ErrAttributeMapped
		}
		if err := tx.QueryRow(ctx, `INSERT INTO attribute_external_mappings AS m (external_attribute_id, attribute_id, status, match_method,
			confidence, evidence, value_transform)
			SELECT e.id, at.id, 'proposed', 'manual', 1, '{"rule": "manual"}',
			       CASE WHEN e.unit_id IS NOT NULL AND at.unit_id IS NOT NULL AND e.unit_id <> at.unit_id
			            THEN jsonb_build_object('from_unit_id', e.unit_id, 'to_unit_id', at.unit_id) ELSE '{}' END
			FROM external_attributes e, attributes at WHERE e.id = $1 AND at.id = $2
			ON CONFLICT (external_attribute_id, attribute_id) DO UPDATE SET match_method = 'manual', confidence = 1,
			  status = CASE WHEN m.status = 'confirmed' THEN 'confirmed' ELSE 'proposed' END
			RETURNING id`, externalAttributeID, attributeID).Scan(&d.MappingID); err != nil {
			return err
		}
		d.AttributeID = attributeID
		return confirmAttrMappingTx(ctx, tx, d.MappingID, externalAttributeID, srcID, a, &d)
	})
	return d, err
}

// RejectAttributeMapping rejects a proposed or confirmed attribute mapping (confirmed category bindings stay).
func (s *Store) RejectAttributeMapping(ctx context.Context, id int64, reason string, a Actor) (AttrMappingDecision, error) {
	d := AttrMappingDecision{MappingID: id}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		ev, _ := json.Marshal(map[string]any{"rejected_reason": reason})
		err := tx.QueryRow(ctx, `UPDATE attribute_external_mappings m SET status = 'rejected', evidence = evidence || $2::jsonb
			FROM external_attributes e WHERE m.id = $1 AND e.id = m.external_attribute_id
			RETURNING m.attribute_id, e.external_code`, id, ev).Scan(&d.AttributeID, &d.External)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// values mapped through this mapping are no longer valid
		_, err = tx.Exec(ctx, `UPDATE external_attribute_values ev SET option_id = NULL, mapping_status = 'unmapped',
			match_method = NULL, confidence = NULL
			FROM attribute_external_mappings m WHERE m.id = $1 AND ev.external_attribute_id = m.external_attribute_id
			  AND ev.mapping_status IN ('proposed','confirmed')`, id)
		d.Status = "rejected"
		return err
	})
	return d, err
}

// SetAttributeStatus confirms (proposed → confirmed), deprecates or reopens an attribute.
func (s *Store) SetAttributeStatus(ctx context.Context, id int64, status string, a Actor) error {
	if status != "confirmed" && status != "deprecated" && status != "proposed" {
		return fmt.Errorf("%w: status must be confirmed, deprecated or proposed", ErrInvalidState)
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		// demo attributes keep data class demo whatever their status (attribute_data_classes)
		tag, err := tx.Exec(ctx, `UPDATE attributes SET status = $2,
			confirmed_by = CASE WHEN $2 = 'confirmed' THEN $3 ELSE confirmed_by END,
			confirmed_at = CASE WHEN $2 = 'confirmed' THEN now() ELSE confirmed_at END
			WHERE id = $1`, id, status, actorName(a))
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// ConfirmBindings confirms proposed category bindings of a category (optionally with its subtree and/or
// only one attribute). Confirmed bindings are no longer changed or withdrawn by imports.
// With attributes = true the bound attributes that are still proposed are confirmed too.
func (s *Store) ConfirmBindings(ctx context.Context, categoryID int64, subtree bool, attributeID int64, attributes bool, a Actor) (int, int, error) {
	var nb, na int
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM categories WHERE id = $1)`, categoryID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		rows, err := tx.Query(ctx, `UPDATE category_attributes ca SET status = 'confirmed', confirmed_by = $4, confirmed_at = now()
			WHERE ca.status = 'proposed' AND ($3::bigint = 0 OR ca.attribute_id = $3)
			  AND (ca.category_id = $1 OR ($2 AND ca.category_id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $1)))
			RETURNING ca.attribute_id`, categoryID, subtree, attributeID, actorName(a))
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		nb = len(ids)
		if attributes && nb > 0 {
			tag, err := tx.Exec(ctx, `UPDATE attributes SET status = 'confirmed', confirmed_by = $2, confirmed_at = now()
				WHERE id = ANY($1) AND status = 'proposed'`, ids, actorName(a))
			if err != nil {
				return err
			}
			na = int(tag.RowsAffected())
		}
		return nil
	})
	return nb, na, err
}

// ReviewValueMapping confirms or rejects the option proposed for an external value, or maps it to another option.
func (s *Store) ReviewValueMapping(ctx context.Context, valueID int64, action string, optionID int64, a Actor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var q string
		args := []any{valueID}
		switch action {
		case "confirm":
			q = `UPDATE external_attribute_values SET mapping_status = 'confirmed' WHERE id = $1 AND option_id IS NOT NULL`
		case "reject":
			q = `UPDATE external_attribute_values SET mapping_status = 'rejected', option_id = NULL WHERE id = $1`
		case "map":
			// the option must belong to the attribute the external attribute is mapped to (confirmed)
			q = `UPDATE external_attribute_values ev SET option_id = o.id, mapping_status = 'confirmed', match_method = 'manual', confidence = 1
				FROM attribute_external_mappings m, attribute_options o
				WHERE ev.id = $1 AND m.external_attribute_id = ev.external_attribute_id AND m.status = 'confirmed'
				  AND o.id = $2 AND o.attribute_id = m.attribute_id`
			args = append(args, optionID)
		default:
			return fmt.Errorf("%w: action must be confirm, reject or map", ErrInvalidState)
		}
		tag, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func actorName(a Actor) string {
	if a.ID == "" {
		if a.Type == "" {
			return "system"
		}
		return a.Type
	}
	return a.ID
}

// ---------- Kaspi ----------

// LoadKaspiAttributes turns the staged Kaspi responses (raw_import_records kaspi.attributes and
// kaspi.attribute_values, see StageKaspiAttributes) into external attributes, values and bindings.
// Kaspi publishes codes, types and flags only: names are not invented. The tail of the code after the last
// «*» is kept as extra.derived_code_label and the group segment as the group code (both marked derived).
func (s *Store) LoadKaspiAttributes(ctx context.Context, source string, opt AttrImportOptions) (AttrImportResult, error) {
	src, err := s.Source(ctx, source)
	if err != nil {
		return AttrImportResult{Source: source}, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT ON (entity_type, external_key) id, entity_type, external_key, payload
		FROM raw_import_records WHERE data_source_id = $1 AND entity_type IN ('kaspi.attributes', 'kaspi.attribute_values')
		ORDER BY entity_type, external_key, id DESC`, src.ID)
	if err != nil {
		return AttrImportResult{Source: source}, err
	}
	type rec struct {
		id      int64
		entity  string
		key     string
		payload []byte
	}
	var recs []rec
	for rows.Next() {
		var r rec
		if err := rows.Scan(&r.id, &r.entity, &r.key, &r.payload); err != nil {
			rows.Close()
			return AttrImportResult{Source: source}, err
		}
		recs = append(recs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return AttrImportResult{Source: source}, err
	}
	values := map[string][]ExtValue{} // "cat|attr" → values
	var set AttributeSet
	var issues Issues
	for _, r := range recs {
		if r.entity != "kaspi.attribute_values" {
			continue
		}
		var vs []kaspi.Value
		if err := json.Unmarshal(r.payload, &vs); err != nil {
			issues = append(issues, Issue{Severity: Error, Code: IssueParse, ExternalCode: r.key, Message: "values: " + err.Error()})
			continue
		}
		for i, v := range vs {
			names := map[string]string{}
			if v.Name != "" {
				names["ru"] = v.Name
			}
			values[r.key] = append(values[r.key], ExtValue{Code: v.Code, Names: names, SortOrder: i})
		}
	}
	line := 0
	groups := map[string]bool{}
	for _, r := range recs {
		if r.entity != "kaspi.attributes" {
			continue
		}
		var as []kaspi.Attribute
		if err := json.Unmarshal(r.payload, &as); err != nil {
			issues = append(issues, Issue{Severity: Error, Code: IssueParse, ExternalCode: r.key, Message: "attributes: " + err.Error()})
			continue
		}
		for i, ka := range as {
			line++
			group, label := KaspiCodeParts(ka.Code)
			extra := map[string]any{"kaspi_category": r.key, "kaspi_type": ka.Type}
			if label != "" {
				extra["derived_code_label"] = label
			}
			if group != "" {
				extra["derived_group"] = true
				if !groups[group] { // group code derived from the attribute code; Kaspi gives no group names
					groups[group] = true
					set.Groups = append(set.Groups, ExtGroup{Code: group})
				}
			}
			set.Attributes = append(set.Attributes, ExtAttribute{Code: ka.Code, TypeRaw: ka.Type, Multiple: ka.MultiValued,
				Group: group, SortOrder: i, Values: values[r.key+"|"+ka.Code], Extra: extra, Line: line, RawRecordID: r.id})
			set.Bindings = append(set.Bindings, ExtBinding{Category: r.key, Attribute: ka.Code, Required: ka.Mandatory,
				SortOrder: i, Line: line})
		}
	}
	if len(set.Attributes) == 0 {
		return AttrImportResult{Source: source}, errors.New("no staged Kaspi attributes: run `importer kaspi attributes` first")
	}
	opt.Source = source
	opt.CategorySource = source
	opt.JobType = "kaspi_classifier"
	opt.InputRef = "raw_import_records:kaspi.attributes"
	if opt.OptionsPolicy == "" {
		opt.OptionsPolicy = "recommended"
	}
	return s.ImportAttributes(ctx, set, issues, opt)
}
