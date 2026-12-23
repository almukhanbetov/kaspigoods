package classifier

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"kaspigoods/internal/integrations/kaspi"
)

// KaspiSourceCode returns the data source for a Kaspi source mode: real API data and fixtures (demo) never mix.
func KaspiSourceCode(src kaspi.Source) string {
	if src.Mode() == "api" {
		return "kaspi_api"
	}
	return "kaspi_fixtures"
}

// ImportKaspiCategories loads the flat Kaspi category list (GET only) as a full snapshot of the source.
func (s *Store) ImportKaspiCategories(ctx context.Context, src kaspi.Source, opt ImportOptions) (ImportResult, error) {
	cats, resp, err := src.Categories(ctx)
	if err != nil {
		return ImportResult{Source: KaspiSourceCode(src)}, err
	}
	nodes := make([]Node, 0, len(cats))
	for i, c := range cats {
		nodes = append(nodes, Node{Code: c.Code, Names: map[string]string{"ru": c.Title}, Line: i + 1, SortOrder: i})
	}
	opt.Source = KaspiSourceCode(src)
	opt.JobType = "kaspi_classifier"
	opt.Full = true
	opt.InputRef = src.Mode() + ":" + resp.Endpoint
	opt.VolumeMethod = "api_full_list"
	if src.Mode() != "api" {
		opt.VolumeMethod = "file_manifest"
	}
	return s.ImportNodes(ctx, nodes, nil, opt)
}

// StageResult summarises StageKaspiAttributes.
type StageResult struct {
	JobID      int64  `json:"job_id"`
	Source     string `json:"source"`
	Status     string `json:"status"`
	Categories int    `json:"categories"`
	Skipped    int    `json:"skipped_by_checkpoint"`
	Attributes int    `json:"attributes"`
	Values     int    `json:"value_lists"`
	Stored     int    `json:"raw_records_stored"`
	Unchanged  int    `json:"raw_records_unchanged"`
	Errors     int    `json:"errors"`
}

// StageOptions configures StageKaspiAttributes.
type StageOptions struct {
	Codes      []string // external category codes; empty = all present categories of the source
	WithValues bool     // also fetch values of enum attributes
	Restart    bool     // ignore the checkpoint
	Limit      int      // max categories in this run (0 = all)
	Actor      string
}

// StageKaspiAttributes fetches attributes (and enum values) of Kaspi categories into raw_import_records
// (entity types kaspi.attributes and kaspi.attribute_values). It does not touch attributes tables:
// turning them into typed attributes is STAGE 04. Progress is checkpointed after every category
// (sync_checkpoints stream "attributes"), so an interrupted run resumes where it stopped.
func (s *Store) StageKaspiAttributes(ctx context.Context, src kaspi.Source, opt StageOptions) (StageResult, error) {
	res := StageResult{Source: KaspiSourceCode(src)}
	info, err := s.Source(ctx, res.Source)
	if err != nil {
		return res, err
	}
	codes := opt.Codes
	if len(codes) == 0 {
		rows, err := s.Pool.Query(ctx, `SELECT external_code FROM external_categories
			WHERE data_source_id = $1 AND is_present_in_source ORDER BY external_code`, info.ID)
		if err != nil {
			return res, err
		}
		codes, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return res, err
		}
	}
	sort.Strings(codes)
	if len(codes) == 0 {
		return res, errors.New("no categories to stage: import the Kaspi category list first")
	}
	var last string
	if !opt.Restart {
		_ = s.Pool.QueryRow(ctx, `SELECT CASE WHEN coalesce((cursor->>'completed')::boolean, false) THEN ''
			ELSE coalesce(cursor->>'last_code', '') END FROM sync_checkpoints
			WHERE data_source_id = $1 AND stream = 'attributes'`, info.ID).Scan(&last)
	}
	params, _ := json.Marshal(map[string]any{"stage": "attributes", "categories": len(codes), "with_values": opt.WithValues, "resume_after": last})
	if opt.Actor == "" {
		opt.Actor = "importer"
	}
	if err := s.Pool.QueryRow(ctx, `INSERT INTO import_jobs (data_source_id, job_type, status, params, triggered_by, started_at, heartbeat_at)
		VALUES ($1, 'kaspi_classifier', 'running', $2, $3, now(), now()) RETURNING id`, info.ID, params, opt.Actor).Scan(&res.JobID); err != nil {
		return res, err
	}

	store := func(entity, key string, r kaspi.Response) error {
		sum := sha256.Sum256(r.Raw)
		meta, _ := json.Marshal(map[string]any{"endpoint": r.Endpoint, "mode": r.Mode, "status": r.Status})
		tag, err := s.Pool.Exec(ctx, `INSERT INTO raw_import_records (data_source_id, import_job_id, entity_type, external_key,
			payload, payload_sha256, request_meta) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (data_source_id, entity_type, external_key, payload_sha256) DO NOTHING`,
			info.ID, res.JobID, entity, key, r.Raw, sum[:], meta)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			res.Stored++
		} else {
			res.Unchanged++
		}
		return nil
	}
	issue := func(code, key, msg string) {
		res.Errors++
		_, _ = s.Pool.Exec(ctx, `INSERT INTO import_errors (import_job_id, stage, severity, error_code, message, entity_type, external_key, is_retryable)
			VALUES ($1, 'attributes', 'error', $2, $3, 'category', $4, true)`, res.JobID, code, msg, key)
	}

	var runErr error
loop:
	for _, code := range codes {
		if last != "" && code <= last {
			res.Skipped++
			continue
		}
		if opt.Limit > 0 && res.Categories >= opt.Limit {
			break
		}
		attrs, resp, err := src.Attributes(ctx, code)
		switch {
		case errors.Is(err, kaspi.ErrUnauthorized), ctx.Err() != nil:
			runErr = err
			break loop
		case errors.Is(err, kaspi.ErrFixtureMissing), errors.Is(err, kaspi.ErrNotFound):
			issue("ATTRIBUTES_NOT_AVAILABLE", code, err.Error())
		case err != nil:
			issue("ATTRIBUTES_FETCH_FAILED", code, err.Error())
		default:
			if err := store("kaspi.attributes", code, resp); err != nil {
				runErr = err
				break loop
			}
			res.Attributes += len(attrs)
			if opt.WithValues {
				for _, a := range attrs {
					if a.Type != "enum" {
						continue
					}
					_, vresp, err := src.Values(ctx, code, a.Code)
					if errors.Is(err, kaspi.ErrUnauthorized) {
						runErr = err
						break loop
					}
					if err != nil {
						issue("VALUES_NOT_AVAILABLE", code+"|"+a.Code, err.Error())
						continue
					}
					if err := store("kaspi.attribute_values", code+"|"+a.Code, vresp); err != nil {
						runErr = err
						break loop
					}
					res.Values++
				}
			}
		}
		res.Categories++
		cur, _ := json.Marshal(map[string]any{"last_code": code, "at": time.Now().UTC(), "completed": false})
		if _, err := s.Pool.Exec(ctx, `INSERT INTO sync_checkpoints (data_source_id, stream, cursor, import_job_id, last_success_at)
			VALUES ($1, 'attributes', $2, $3, now())
			ON CONFLICT (data_source_id, stream) DO UPDATE SET cursor = EXCLUDED.cursor, import_job_id = EXCLUDED.import_job_id,
			  last_success_at = now(), updated_at = now()`, info.ID, cur, res.JobID); err != nil {
			runErr = err
			break
		}
		_, _ = s.Pool.Exec(ctx, `UPDATE import_jobs SET heartbeat_at = now() WHERE id = $1`, res.JobID)
	}
	done := res.Skipped+res.Categories == len(codes)
	switch {
	case runErr != nil:
		res.Status = "failed"
	case !done:
		res.Status = "paused"
	case res.Errors > 0:
		res.Status = "partially_succeeded"
	default:
		res.Status = "succeeded"
	}
	if done && runErr == nil {
		_, _ = s.Pool.Exec(ctx, `UPDATE sync_checkpoints SET cursor = cursor || '{"completed": true}', updated_at = now()
			WHERE data_source_id = $1 AND stream = 'attributes'`, info.ID)
	}
	stats, _ := json.Marshal(res)
	var msg *string
	if runErr != nil {
		m := runErr.Error()
		msg = &m
	}
	_, err = s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE import_jobs SET status = $2, stats = $3, error_message = $4,
		finished_at = CASE WHEN $2 = 'paused' THEN NULL ELSE now() END WHERE id = $1`, res.JobID, res.Status, stats, msg)
	if runErr != nil {
		return res, fmt.Errorf("stage attributes: %w", runErr)
	}
	return res, err
}
