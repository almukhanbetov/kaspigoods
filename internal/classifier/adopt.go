package classifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// AdoptOptions configures Adopt.
type AdoptOptions struct {
	// Root is the code of the internal category under which external roots are placed.
	// Default: tree root for hierarchical sources, "system.unplaced.<source>" for flat ones (Kaspi).
	Root  string
	Actor string
	// DuplicateThreshold: an unmapped node with a proposal at least this confident (under the same internal parent,
	// or anywhere for flat sources) is not adopted — it waits for the operator instead of creating a duplicate.
	DuplicateThreshold float64
}

// AdoptResult counts changes of the internal tree.
type AdoptResult struct {
	Created               int `json:"created"`
	Moved                 int `json:"moved"`
	Renamed               int `json:"renamed"`
	Reactivated           int `json:"reactivated"`
	Deactivated           int `json:"deactivated"`
	SkippedDuplicates     int `json:"skipped_possible_duplicates"`
	SkippedParentUnmapped int `json:"skipped_parent_unmapped"`
	NeedsReview           int `json:"needs_review"`
}

// Adopt runs adoption for a source in its own transaction.
func (s *Store) Adopt(ctx context.Context, source string, opt AdoptOptions) (AdoptResult, Issues, error) {
	src, err := s.Source(ctx, source)
	if err != nil {
		return AdoptResult{}, nil, err
	}
	var res AdoptResult
	var issues Issues
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('kaspigoods.actor_type', 'import', true), set_config('kaspigoods.actor_id', $1, true)`,
			opt.Actor); err != nil {
			return err
		}
		var e error
		res, issues, e = adoptTx(ctx, tx, src, opt)
		return e
	})
	return res, issues, err
}

type extRow struct {
	code, parent string
	names        map[string]string
	level, sort  int
	present      bool
	sha          []byte

	catID        *int64
	catParent    *int64
	catPlacement string
	catSource    int64
	catActive    bool
	catNames     map[string]string // source-method, unreviewed translations of this source
	bestCat      *int64
	bestConf     float64
	bestParent   *int64
	bestMethod   string
	hasProducts  bool
}

// adoptTx turns unmapped external nodes into internal categories (placement_status = proposed, or unplaced for
// flat sources), each with a confirmed one_to_one_import mapping and an external identifier, and keeps categories
// adopted earlier in sync with the source (names, parent, presence) while the operator has not confirmed them.
// Operator-confirmed or foreign categories are never changed automatically: differences become SOURCE_CHANGE_NEEDS_REVIEW.
func adoptTx(ctx context.Context, tx pgx.Tx, src SourceInfo, opt AdoptOptions) (AdoptResult, Issues, error) {
	var res AdoptResult
	var issues Issues
	if opt.DuplicateThreshold <= 0 {
		opt.DuplicateThreshold = 0.85
	}
	if opt.Actor == "" {
		opt.Actor = "import:adopt"
	}
	placement := "proposed"
	if !src.Hierarchy {
		placement = "unplaced"
	}

	var rootID *int64
	switch {
	case opt.Root != "":
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE code = $1`, opt.Root).Scan(&id); err != nil {
			return res, nil, fmt.Errorf("adopt root %q: %w", opt.Root, err)
		}
		rootID = &id
	case !src.Hierarchy:
		id, err := ensureUnplaced(ctx, tx, src)
		if err != nil {
			return res, nil, err
		}
		rootID = &id
	}

	rows, err := loadExtRows(ctx, tx, src.ID)
	if err != nil {
		return res, nil, err
	}
	mapped := map[string]int64{}
	for _, r := range rows {
		if r.catID != nil {
			mapped[r.code] = *r.catID
		}
	}
	nameIdx, slugs, err := loadIndexes(ctx, tx, src.IsDemo)
	if err != nil {
		return res, nil, err
	}

	desiredParent := func(r *extRow) (*int64, bool) {
		if r.parent == "" {
			return rootID, true
		}
		if p, ok := mapped[r.parent]; ok {
			return &p, true
		}
		return nil, false
	}

	// group by level: parents are created before children
	var levels [][]*extRow
	for i := range rows {
		r := &rows[i]
		for len(levels) <= r.level {
			levels = append(levels, nil)
		}
		levels[r.level] = append(levels[r.level], r)
	}

	for _, level := range levels {
		batch := &pgx.Batch{}
		var kinds []string
		q := func(kind, sql string, args ...any) {
			batch.Queue(sql, args...)
			kinds = append(kinds, kind)
		}
		var created []*extRow
		for _, r := range level {
			switch {
			case !r.present:
				if r.catID == nil {
					continue
				}
				if r.catSource == src.ID && r.catPlacement != "confirmed" {
					if r.catActive && !r.hasProducts {
						q("deactivate", `UPDATE categories SET is_active = false WHERE id = $1 AND is_active`, *r.catID)
					}
				} else {
					res.NeedsReview++
					issues = append(issues, Issue{Severity: Warning, Code: IssueNeedsReview, ExternalCode: r.code,
						Message: fmt.Sprintf("category %d: external node removed from source; confirmed category kept", *r.catID)})
				}

			case r.catID != nil:
				dp, ok := desiredParent(r)
				own := r.catSource == src.ID && r.catPlacement != "confirmed"
				if !own {
					if ok && !sameID(dp, r.catParent) && src.Hierarchy && r.catSource == src.ID {
						res.NeedsReview++
						issues = append(issues, Issue{Severity: Warning, Code: IssueNeedsReview, ExternalCode: r.code,
							Message: fmt.Sprintf("category %d: parent changed in source; placement was confirmed by operator", *r.catID)})
					}
					continue
				}
				if ok && !sameID(dp, r.catParent) {
					q("move", `UPDATE categories SET parent_id = $2 WHERE id = $1`, *r.catID, dp)
				}
				if !r.catActive {
					q("reactivate", `UPDATE categories SET is_active = true WHERE id = $1 AND NOT is_active`, *r.catID)
				}
				for l, name := range r.names {
					if r.catNames[l] == name {
						continue
					}
					q("rename", `INSERT INTO category_translations (category_id, locale, name, translation_method, data_source_id)
						VALUES ($1, $2, $3, 'source', $4)
						ON CONFLICT (category_id, locale) DO UPDATE SET name = EXCLUDED.name
						WHERE category_translations.translation_method = 'source' AND category_translations.review_status = 'unreviewed'
						  AND category_translations.data_source_id = EXCLUDED.data_source_id`, *r.catID, l, name, src.ID)
				}

			default:
				dp, ok := desiredParent(r)
				if !ok {
					res.SkippedParentUnmapped++
					continue
				}
				if dup, why := duplicateOf(r, dp, nameIdx, opt.DuplicateThreshold, src.Hierarchy); dup != 0 {
					res.SkippedDuplicates++
					issues = append(issues, Issue{Severity: Warning, Code: IssuePossibleDuplicate, ExternalCode: r.code,
						Message: fmt.Sprintf("not adopted: %s (internal category %d); confirm or reject the mapping", why, dup)})
					if why == "same name under the same parent" {
						ev, _ := json.Marshal(map[string]any{"rule": "same normalized name under the same internal parent"})
						q("propose", `INSERT INTO category_external_mappings (data_source_id, external_code, external_title,
								external_parent_code, external_level, category_id, mapping_type, status, match_method, confidence, evidence)
							VALUES ($1, $2, $3, nullif($4, ''), $5, $6, 'exact', 'proposed', 'normalized_title', 0.95, $7)
							ON CONFLICT (data_source_id, external_code, category_id) DO NOTHING`,
							src.ID, r.code, nameOf(r.names), r.parent, r.level, dup, ev)
					}
					continue
				}
				slug := uniqueSlug(slugs, nameFor(r.names, "en", "ru", "kk"), r.code, src.Code)
				meta, _ := json.Marshal(map[string]any{"adopted_from": map[string]any{"source": src.Code, "external_code": r.code}})
				names, _ := json.Marshal(r.names)
				var sha any
				if len(r.sha) == 32 {
					sha = r.sha
				}
				q("create", `
				WITH c AS (
				  INSERT INTO categories (parent_id, code, slug, sort_order, is_active, placement_status, data_source_id, metadata)
				  VALUES ($1, $2, $3, $4, true, $5, $6, $7) RETURNING id
				), t AS (
				  INSERT INTO category_translations (category_id, locale, name, translation_method, data_source_id)
				  SELECT c.id, l.key, l.value, 'source', $6 FROM c, jsonb_each_text($8::jsonb) l
				), x AS (
				  INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id, last_payload_sha256)
				  SELECT $6, 'category', $9, c.id, $10 FROM c
				  ON CONFLICT (data_source_id, entity_type, external_id) DO UPDATE
				    SET entity_id = EXCLUDED.entity_id, last_payload_sha256 = EXCLUDED.last_payload_sha256,
				        is_present_in_source = true, last_seen_at = now()
				), m AS (
				  INSERT INTO category_external_mappings (data_source_id, external_code, external_title, external_parent_code,
				         external_level, category_id, mapping_type, status, match_method, confidence, evidence, confirmed_by, confirmed_at)
				  SELECT $6, $9, $11, nullif($12, ''), $13, c.id, 'exact', 'confirmed', 'one_to_one_import', 1,
				         '{"rule": "external node adopted as a new internal category"}', $14, now() FROM c
				)
				SELECT id FROM c`,
					dp, src.Code+":"+r.code, slug, r.sort, placement, src.ID, meta, names, r.code, sha,
					nameOf(r.names), r.parent, r.level, opt.Actor)
				created = append(created, r)
			}
		}
		if batch.Len() == 0 {
			continue
		}
		br := tx.SendBatch(ctx, batch)
		ci := 0
		for i := 0; i < batch.Len(); i++ {
			if kinds[i] == "create" {
				var id int64
				if err := br.QueryRow().Scan(&id); err != nil {
					br.Close()
					return res, issues, fmt.Errorf("create category for %q: %w", created[ci].code, err)
				}
				r := created[ci]
				mapped[r.code] = id
				dp, _ := desiredParent(r)
				for _, n := range r.names {
					nameIdx[nameKey(dp, NormalizeTitle(n))] = id
				}
				ci++
				res.Created++
				continue
			}
			tag, err := br.Exec()
			if err != nil {
				br.Close()
				return res, issues, fmt.Errorf("%s: %w", kinds[i], err)
			}
			if tag.RowsAffected() > 0 {
				switch kinds[i] {
				case "move":
					res.Moved++
				case "reactivate":
					res.Reactivated++
				case "deactivate":
					res.Deactivated++
				case "rename":
					res.Renamed++
				}
			}
		}
		if err := br.Close(); err != nil {
			return res, issues, err
		}
	}
	return res, issues, nil
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func nameKey(parent *int64, norm string) string {
	p := "root"
	if parent != nil {
		p = strconv.FormatInt(*parent, 10)
	}
	return p + "\x00" + norm
}

func duplicateOf(r *extRow, parent *int64, idx map[string]int64, threshold float64, hierarchy bool) (int64, string) {
	for _, n := range r.names {
		if id, ok := idx[nameKey(parent, NormalizeTitle(n))]; ok {
			return id, "same name under the same parent"
		}
	}
	if r.bestCat != nil && r.bestConf >= threshold &&
		(!hierarchy || r.bestMethod == "parent_path" || sameID(r.bestParent, parent)) {
		return *r.bestCat, fmt.Sprintf("proposed mapping %s with confidence %.2f", r.bestMethod, r.bestConf)
	}
	return 0, ""
}

func nameOf(names map[string]string) string { return nameFor(names, "ru", "en", "kk") }

func nameFor(names map[string]string, prefs ...string) string {
	for _, l := range prefs {
		if v := names[l]; v != "" {
			return v
		}
	}
	return ""
}

func uniqueSlug(used map[string]bool, title, code, source string) string {
	base := Slugify(title)
	cands := []string{base, base + "-" + Slugify(code), base + "-" + Slugify(source) + "-" + Slugify(code)}
	for _, c := range cands {
		if !used[c] {
			used[c] = true
			return c
		}
	}
	for i := 2; ; i++ {
		c := cands[2] + "-" + strconv.Itoa(i)
		if !used[c] {
			used[c] = true
			return c
		}
	}
}

func ensureUnplaced(ctx context.Context, tx pgx.Tx, src SourceInfo) (int64, error) {
	code := "system.unplaced." + src.Code
	if src.Code == "kaspi_api" {
		code = "system.unplaced.kaspi"
	}
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE code = $1`, code).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRow(ctx, `
	WITH c AS (
	  INSERT INTO categories (code, slug, is_active, is_system, placement_status, sort_order, data_source_id)
	  SELECT $1, $2, false, true, 'confirmed', 100000, id FROM data_sources WHERE code = 'system' RETURNING id
	), t AS (
	  INSERT INTO category_translations (category_id, locale, name, translation_method)
	  SELECT c.id, v.l, v.n, 'manual' FROM c,
	    (VALUES ('ru', 'Неразмещённые категории: ' || $3), ('en', 'Unplaced categories: ' || $3)) v(l, n)
	)
	SELECT id FROM c`, code, "unplaced-"+Slugify(src.Code), src.Name).Scan(&id)
	return id, err
}

func loadExtRows(ctx context.Context, tx pgx.Tx, srcID int64) ([]extRow, error) {
	rows, err := tx.Query(ctx, `
	SELECT e.external_code, coalesce(e.parent_code, ''), e.names, e.level, e.sort_order, e.is_present_in_source,
	       coalesce(e.payload_sha256, ''::bytea),
	       c.id, c.parent_id, coalesce(c.placement_status, ''), coalesce(c.data_source_id, 0), coalesce(c.is_active, false),
	       coalesce((SELECT jsonb_object_agg(t.locale, t.name) FROM category_translations t
	                 WHERE t.category_id = c.id AND t.translation_method = 'source' AND t.data_source_id = e.data_source_id), '{}'),
	       bp.category_id, coalesce(bp.confidence, 0), bpc.parent_id, coalesce(bp.match_method, ''),
	       c.id IS NOT NULL AND (EXISTS (SELECT 1 FROM products p WHERE p.primary_category_id = c.id)
	                          OR EXISTS (SELECT 1 FROM product_categories pc WHERE pc.category_id = c.id))
	FROM external_categories e
	LEFT JOIN category_external_mappings m ON m.data_source_id = e.data_source_id AND m.external_code = e.external_code
	     AND m.status = 'confirmed' AND m.mapping_type = 'exact'
	LEFT JOIN categories c ON c.id = m.category_id
	LEFT JOIN LATERAL (
	  SELECT p.category_id, p.confidence::float8 AS confidence, p.match_method FROM category_external_mappings p
	  WHERE p.data_source_id = e.data_source_id AND p.external_code = e.external_code AND p.status = 'proposed'
	  ORDER BY p.confidence DESC NULLS LAST LIMIT 1
	) bp ON m.id IS NULL
	LEFT JOIN categories bpc ON bpc.id = bp.category_id
	WHERE e.data_source_id = $1
	ORDER BY e.level, e.sort_order, e.external_code`, srcID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []extRow
	for rows.Next() {
		var r extRow
		if err := rows.Scan(&r.code, &r.parent, &r.names, &r.level, &r.sort, &r.present, &r.sha,
			&r.catID, &r.catParent, &r.catPlacement, &r.catSource, &r.catActive, &r.catNames,
			&r.bestCat, &r.bestConf, &r.bestParent, &r.bestMethod, &r.hasProducts); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// loadIndexes returns (parent, normalized name) → category for duplicate detection and all used slugs.
// Demo categories are a separate data class: they block duplicates only for demo sources.
func loadIndexes(ctx context.Context, tx pgx.Tx, demo bool) (map[string]int64, map[string]bool, error) {
	idx := map[string]int64{}
	rows, err := tx.Query(ctx, `SELECT c.id, c.parent_id, t.name FROM categories c
		JOIN category_translations t ON t.category_id = c.id JOIN data_sources s ON s.id = c.data_source_id
		WHERE s.is_demo = $1 AND NOT c.is_system`, demo)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id int64
		var parent *int64
		var name string
		if err := rows.Scan(&id, &parent, &name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if _, ok := idx[nameKey(parent, NormalizeTitle(name))]; !ok {
			idx[nameKey(parent, NormalizeTitle(name))] = id
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	slugs := map[string]bool{}
	srows, err := tx.Query(ctx, `SELECT slug FROM categories`)
	if err != nil {
		return nil, nil, err
	}
	defer srows.Close()
	for srows.Next() {
		var s string
		if err := srows.Scan(&s); err != nil {
			return nil, nil, err
		}
		slugs[s] = true
	}
	return idx, slugs, srows.Err()
}
