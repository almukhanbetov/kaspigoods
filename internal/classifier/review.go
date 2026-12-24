package classifier

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Review errors.
var (
	ErrNotFound      = errors.New("not found")
	ErrInvalidState  = errors.New("invalid state for this operation")
	ErrAlreadyMapped = errors.New("external category already has a confirmed exact mapping; reject it first")
)

// Actor identifies who performs an operation (written to the audit log).
type Actor struct {
	Type string // user | api_client | import | system
	ID   string
}

func setActor(ctx context.Context, tx pgx.Tx, a Actor) error {
	if a.Type == "" {
		a.Type = "system"
	}
	_, err := tx.Exec(ctx, `SELECT set_config('kaspigoods.actor_type', $1, true), set_config('kaspigoods.actor_id', $2, true)`, a.Type, a.ID)
	return err
}

// MappingDecision is the result of ConfirmMapping/RejectMapping.
type MappingDecision struct {
	MappingID    int64  `json:"mapping_id"`
	Status       string `json:"status"`
	CategoryID   int64  `json:"category_id"`
	ExternalCode string `json:"external_code"`
	Superseded   int    `json:"superseded_proposals"`
}

// ConfirmMapping confirms a proposed mapping. For exact mappings other proposals of the same external node are
// rejected as superseded and the external identifier is recorded (later imports then match by exact_code).
func (s *Store) ConfirmMapping(ctx context.Context, id int64, mappingType string, a Actor) (MappingDecision, error) {
	if mappingType == "" {
		mappingType = "exact"
	}
	var d MappingDecision
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		d, err = confirmMappingTx(ctx, tx, id, mappingType, a)
		return err
	})
	return d, err
}

// MapExternalCategory maps an external category to an internal one chosen by an operator (match_method manual) and
// confirms the mapping. With replace, an existing confirmed exact mapping to another category is rejected first.
func (s *Store) MapExternalCategory(ctx context.Context, source, code string, categoryID int64, mappingType string, replace bool, a Actor) (MappingDecision, error) {
	if mappingType == "" {
		mappingType = "exact"
	}
	src, err := s.Source(ctx, source)
	if err != nil {
		return MappingDecision{}, err
	}
	var d MappingDecision
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var system bool
		err := tx.QueryRow(ctx, `SELECT is_system FROM categories WHERE id = $1`, categoryID).Scan(&system)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: category %d", ErrNotFound, categoryID)
		}
		if err != nil {
			return err
		}
		if system {
			return fmt.Errorf("%w: a system category cannot be a mapping target", ErrInvalidState)
		}
		var cur, curCat int64
		err = tx.QueryRow(ctx, `SELECT id, category_id FROM category_external_mappings WHERE data_source_id = $1 AND external_code = $2
			AND status = 'confirmed' AND mapping_type = 'exact' FOR UPDATE`, src.ID, code).Scan(&cur, &curCat)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if cur != 0 && mappingType == "exact" {
			if curCat == categoryID {
				d = MappingDecision{MappingID: cur, Status: "confirmed", CategoryID: curCat, ExternalCode: code}
				return nil
			}
			if !replace {
				return ErrAlreadyMapped
			}
			if _, err := rejectMappingTx(ctx, tx, cur, "replaced by an operator", a); err != nil {
				return err
			}
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO category_external_mappings AS m (data_source_id, external_code, external_title,
			external_parent_code, external_path, external_level, category_id, status, match_method, confidence)
			SELECT e.data_source_id, e.external_code, coalesce(e.names->>'ru', e.names->>'en'), e.parent_code,
			       array_to_string(e.path_codes, ' > '), e.level, $3, 'proposed', 'manual', 1
			FROM external_categories e WHERE e.data_source_id = $1 AND e.external_code = $2
			ON CONFLICT (data_source_id, external_code, category_id) DO UPDATE
			  SET status = 'proposed', match_method = 'manual', confidence = 1, confirmed_by = NULL, confirmed_at = NULL
			RETURNING id`, src.ID, code, categoryID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: external category %q of source %s", ErrNotFound, code, source)
		}
		if err != nil {
			return err
		}
		d, err = confirmMappingTx(ctx, tx, id, mappingType, a)
		return err
	})
	return d, err
}

func confirmMappingTx(ctx context.Context, tx pgx.Tx, id int64, mappingType string, a Actor) (MappingDecision, error) {
	var d MappingDecision
	err := func() error {
		var status string
		var src int64
		err := tx.QueryRow(ctx, `SELECT status, data_source_id, external_code, category_id FROM category_external_mappings
			WHERE id = $1 FOR UPDATE`, id).Scan(&status, &src, &d.ExternalCode, &d.CategoryID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "confirmed" || status == "unmapped" {
			return fmt.Errorf("%w: mapping is %s", ErrInvalidState, status)
		}
		_, err = tx.Exec(ctx, `UPDATE category_external_mappings SET status = 'confirmed', mapping_type = $2,
			confirmed_by = $3, confirmed_at = now() WHERE id = $1`, id, mappingType, a.Type+":"+a.ID)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.ConstraintName == "category_external_mappings_one_exact" {
			return ErrAlreadyMapped
		}
		if err != nil {
			return err
		}
		if mappingType == "exact" {
			tag, err := tx.Exec(ctx, `UPDATE category_external_mappings
				SET status = 'rejected', evidence = evidence || jsonb_build_object('superseded_by', $1::bigint)
				WHERE data_source_id = $2 AND external_code = $3 AND status = 'proposed' AND id <> $1`, id, src, d.ExternalCode)
			if err != nil {
				return err
			}
			d.Superseded = int(tag.RowsAffected())
			if _, err := tx.Exec(ctx, `INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id)
				VALUES ($1, 'category', $2, $3)
				ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE
				  SET entity_id = EXCLUDED.entity_id, last_seen_at = now(), is_present_in_source = true`,
				src, d.ExternalCode, d.CategoryID); err != nil {
				return err
			}
		}
		d.MappingID, d.Status = id, "confirmed"
		return nil
	}()
	return d, err
}

// RejectMapping rejects a proposed or confirmed mapping. A rejected confirmed exact mapping also removes
// the external identifier, so the node can be mapped again.
func (s *Store) RejectMapping(ctx context.Context, id int64, reason string, a Actor) (MappingDecision, error) {
	var d MappingDecision
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		d, err = rejectMappingTx(ctx, tx, id, reason, a)
		return err
	})
	return d, err
}

func rejectMappingTx(ctx context.Context, tx pgx.Tx, id int64, reason string, a Actor) (MappingDecision, error) {
	var d MappingDecision
	err := func() error {
		var status, mtype string
		var src int64
		err := tx.QueryRow(ctx, `SELECT status, mapping_type, data_source_id, external_code, category_id
			FROM category_external_mappings WHERE id = $1 FOR UPDATE`, id).Scan(&status, &mtype, &src, &d.ExternalCode, &d.CategoryID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "rejected" || status == "unmapped" {
			return fmt.Errorf("%w: mapping is %s", ErrInvalidState, status)
		}
		if _, err := tx.Exec(ctx, `UPDATE category_external_mappings SET status = 'rejected',
			evidence = evidence || jsonb_build_object('rejected_by', $2::text, 'reason', nullif($3, ''))
			WHERE id = $1`, id, a.Type+":"+a.ID, reason); err != nil {
			return err
		}
		if status == "confirmed" && mtype == "exact" {
			if _, err := tx.Exec(ctx, `DELETE FROM external_identifiers
				WHERE data_source_id = $1 AND entity_type = 'category' AND external_id = $2 AND entity_id = $3`,
				src, d.ExternalCode, d.CategoryID); err != nil {
				return err
			}
		}
		d.MappingID, d.Status = id, "rejected"
		return nil
	}()
	return d, err
}

// ConfirmPlacement marks a category (and optionally its subtree) as reviewed: placement_status = confirmed,
// so it becomes "real" data and is no longer changed automatically by imports.
func (s *Store) ConfirmPlacement(ctx context.Context, categoryID int64, subtree bool, a Actor) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var system, demo bool
		var parentPlacement *string
		err := tx.QueryRow(ctx, `SELECT c.is_system, s.is_demo, p.placement_status FROM categories c
			JOIN data_sources s ON s.id = c.data_source_id LEFT JOIN categories p ON p.id = c.parent_id
			WHERE c.id = $1`, categoryID).Scan(&system, &demo, &parentPlacement)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if system {
			return fmt.Errorf("%w: system categories cannot be confirmed", ErrInvalidState)
		}
		if parentPlacement != nil && *parentPlacement == "unplaced" {
			return fmt.Errorf("%w: category is under an unplaced node; move it to its place in the tree first", ErrInvalidState)
		}
		q := `UPDATE categories SET placement_status = 'confirmed' WHERE id = $1 AND placement_status <> 'confirmed'`
		if subtree {
			q = `UPDATE categories c SET placement_status = 'confirmed' FROM category_closure cc
				WHERE cc.ancestor_id = $1 AND c.id = cc.descendant_id AND c.placement_status <> 'confirmed' AND NOT c.is_system`
		}
		tag, err := tx.Exec(ctx, q, categoryID)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// RevokePlacement returns confirmed categories (one or a subtree) to placement_status = proposed, so they are
// again treated as unconfirmed and may be changed by imports. System categories are never touched.
func (s *Store) RevokePlacement(ctx context.Context, categoryID int64, subtree bool, a Actor) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var system bool
		if err := tx.QueryRow(ctx, `SELECT is_system FROM categories WHERE id = $1`, categoryID).Scan(&system); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if system {
			return fmt.Errorf("%w: system categories cannot be changed", ErrInvalidState)
		}
		tag, err := tx.Exec(ctx, `UPDATE categories c SET placement_status = 'proposed'
			WHERE c.placement_status = 'confirmed' AND NOT c.is_system
			  AND (c.id = $1 OR ($2 AND c.id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $1)))`, categoryID, subtree)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// SetCategoryActive activates or deactivates a category (optionally with its subtree). Deactivating a category
// that has published products is refused by the database (catalog_raise).
func (s *Store) SetCategoryActive(ctx context.Context, categoryID int64, subtree, active bool, a Actor) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
		var system bool
		if err := tx.QueryRow(ctx, `SELECT is_system FROM categories WHERE id = $1`, categoryID).Scan(&system); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if system {
			return fmt.Errorf("%w: system categories cannot be changed", ErrInvalidState)
		}
		tag, err := tx.Exec(ctx, `UPDATE categories c SET is_active = $3
			WHERE c.is_active <> $3 AND NOT c.is_system
			  AND (c.id = $1 OR ($2 AND c.id IN (SELECT descendant_id FROM category_closure WHERE ancestor_id = $1)))`,
			categoryID, subtree, active)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}

// ReviewBranch is the review state of a subtree.
type ReviewBranch struct {
	CategoryID    int64          `json:"category_id"`
	Code          string         `json:"code"`
	Total         int            `json:"total"`
	ByPlacement   map[string]int `json:"by_placement_status"`
	ByClass       map[string]int `json:"by_data_class"`
	Inactive      int            `json:"inactive"`
	MissingKK     int            `json:"missing_kk"`
	MachineKK     int            `json:"machine_kk_unreviewed"`
	ProposedLinks int            `json:"proposed_mappings"`
	ProposedBinds int            `json:"proposed_attribute_bindings"`
	SourceLicense string         `json:"source_license_status"`
	SourceUsage   string         `json:"source_usage_scope"`
}

// ReviewSummary reports the review state of a category subtree: what confirming the branch would cover.
func (s *Store) ReviewSummary(ctx context.Context, categoryID int64) (ReviewBranch, error) {
	r := ReviewBranch{CategoryID: categoryID, ByPlacement: map[string]int{}, ByClass: map[string]int{}}
	err := s.Pool.QueryRow(ctx, `SELECT c.code, s.license_status, s.usage_scope FROM categories c JOIN data_sources s ON s.id = c.data_source_id
		WHERE c.id = $1`, categoryID).Scan(&r.Code, &r.SourceLicense, &r.SourceUsage)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT c.placement_status, dc.data_class, c.is_active,
		NOT EXISTS (SELECT 1 FROM category_translations t WHERE t.category_id = c.id AND t.locale = 'kk'),
		EXISTS (SELECT 1 FROM category_translations t WHERE t.category_id = c.id AND t.locale = 'kk'
		        AND t.translation_method = 'machine' AND t.review_status = 'unreviewed'),
		(SELECT count(*) FROM category_external_mappings m WHERE m.category_id = c.id AND m.status = 'proposed'),
		(SELECT count(*) FROM category_attributes ca WHERE ca.category_id = c.id AND ca.status = 'proposed')
		FROM category_closure cc JOIN categories c ON c.id = cc.descendant_id
		JOIN category_data_classes dc ON dc.category_id = c.id WHERE cc.ancestor_id = $1`, categoryID)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var placement, class string
		var active, missing, machine bool
		var links, binds int
		if err := rows.Scan(&placement, &class, &active, &missing, &machine, &links, &binds); err != nil {
			return r, err
		}
		r.Total++
		r.ByPlacement[placement]++
		r.ByClass[class]++
		if !active {
			r.Inactive++
		}
		if missing {
			r.MissingKK++
		}
		if machine {
			r.MachineKK++
		}
		r.ProposedLinks += links
		r.ProposedBinds += binds
	}
	return r, rows.Err()
}
