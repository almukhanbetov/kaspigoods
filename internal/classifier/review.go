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
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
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
	})
	return d, err
}

// RejectMapping rejects a proposed or confirmed mapping. A rejected confirmed exact mapping also removes
// the external identifier, so the node can be mapped again.
func (s *Store) RejectMapping(ctx context.Context, id int64, reason string, a Actor) (MappingDecision, error) {
	var d MappingDecision
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, a); err != nil {
			return err
		}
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
	})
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
