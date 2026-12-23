package classifier

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ExportTranslations writes a CSV for translators: category_id, code, name_ru, name_en, name_kk, name_<locale>_status.
// onlyMissing limits the rows to categories without a translation in locale.
func (s *Store) ExportTranslations(ctx context.Context, w io.Writer, locale, source string, onlyMissing bool) (int, error) {
	if !IsLocale(locale) {
		return 0, fmt.Errorf("unsupported locale %q", locale)
	}
	rows, err := s.Pool.Query(ctx, `
	SELECT c.id, c.code,
	       coalesce((SELECT name FROM category_translations WHERE category_id = c.id AND locale = 'ru'), ''),
	       coalesce((SELECT name FROM category_translations WHERE category_id = c.id AND locale = 'en'), ''),
	       coalesce((SELECT name FROM category_translations WHERE category_id = c.id AND locale = 'kk'), ''),
	       coalesce((SELECT translation_method || '/' || review_status FROM category_translations
	                 WHERE category_id = c.id AND locale = $1), 'missing')
	FROM categories c JOIN data_sources s ON s.id = c.data_source_id
	WHERE NOT c.is_system AND ($2 = '' OR s.code = $2)
	  AND (NOT $3 OR NOT EXISTS (SELECT 1 FROM category_translations t WHERE t.category_id = c.id AND t.locale = $1))
	ORDER BY c.level, c.id`, locale, source, onlyMissing)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"category_id", "code", "name_ru", "name_en", "name_kk", "status_" + locale})
	n := 0
	for rows.Next() {
		var id int64
		var code, ru, en, kk, st string
		if err := rows.Scan(&id, &code, &ru, &en, &kk, &st); err != nil {
			return n, err
		}
		if err := cw.Write([]string{strconv.FormatInt(id, 10), code, ru, en, kk, st}); err != nil {
			return n, err
		}
		n++
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return n, err
	}
	return n, rows.Err()
}

// TranslationImport configures ImportTranslations.
type TranslationImport struct {
	Locale   string // target locale
	Method   string // manual | machine
	Provider string // required for machine (e.g. a translation service name)
	From     string // source locale of the translation (default ru)
	Actor    Actor
}

// TranslationResult counts ImportTranslations changes.
type TranslationResult struct {
	Inserted  int      `json:"inserted"`
	Updated   int      `json:"updated"`
	Kept      int      `json:"kept_existing"`
	Empty     int      `json:"empty"`
	Unknown   int      `json:"unknown_category"`
	Conflicts []string `json:"conflicts,omitempty"`
}

// ImportTranslations reads a CSV (category_id or code, name_<locale>) and stores translations with
// translation_method, provider, source locale and review_status = unreviewed.
// It never overwrites names taken from the source ('source') or translations approved by a reviewer,
// and a machine translation never replaces a manual one.
func (s *Store) ImportTranslations(ctx context.Context, r io.Reader, opt TranslationImport) (TranslationResult, error) {
	var res TranslationResult
	if !IsLocale(opt.Locale) {
		return res, fmt.Errorf("unsupported locale %q", opt.Locale)
	}
	if opt.From == "" {
		opt.From = "ru"
	}
	if opt.Method != "manual" && opt.Method != "machine" {
		return res, errors.New("method must be manual or machine")
	}
	if opt.Method == "machine" && strings.TrimSpace(opt.Provider) == "" {
		return res, errors.New("machine translations require a provider name")
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		return res, fmt.Errorf("csv header: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	nameCol, ok := col["name_"+opt.Locale]
	if !ok {
		return res, fmt.Errorf("column name_%s is required", opt.Locale)
	}
	idCol, hasID := col["category_id"]
	codeCol, hasCode := col["code"]
	if !hasID && !hasCode {
		return res, errors.New("column category_id or code is required")
	}
	type row struct {
		ID   *int64 `json:"id"`
		Code string `json:"code"`
		Name string `json:"name"`
	}
	var in []row
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return res, err
		}
		get := func(i int) string {
			if i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		rr := row{Name: strings.Join(strings.Fields(get(nameCol)), " ")}
		if rr.Name == "" {
			res.Empty++
			continue
		}
		if hasID {
			if id, err := strconv.ParseInt(get(idCol), 10, 64); err == nil {
				rr.ID = &id
			}
		}
		if hasCode {
			rr.Code = get(codeCol)
		}
		in = append(in, rr)
	}
	b, _ := json.Marshal(in)
	var provider *string
	if opt.Method == "machine" {
		provider = &opt.Provider
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := setActor(ctx, tx, opt.Actor); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
		WITH input AS (
		  SELECT c.id AS category_id, r.name
		  FROM jsonb_to_recordset($1::jsonb) AS r(id bigint, code text, name text)
		  LEFT JOIN categories c ON c.id = r.id OR (r.id IS NULL AND c.code = r.code)
		), known AS (SELECT * FROM input WHERE category_id IS NOT NULL),
		up AS (
		  INSERT INTO category_translations AS t (category_id, locale, name, translation_method, translation_provider, translated_from)
		  SELECT category_id, $2, name, $3, $4, $5 FROM known
		  ON CONFLICT (category_id, locale) DO UPDATE SET name = EXCLUDED.name, translation_method = EXCLUDED.translation_method,
		    translation_provider = EXCLUDED.translation_provider, translated_from = EXCLUDED.translated_from,
		    review_status = 'unreviewed', reviewed_by = NULL, reviewed_at = NULL
		  WHERE t.translation_method <> 'source' AND t.review_status <> 'approved'
		    AND NOT (t.translation_method = 'manual' AND EXCLUDED.translation_method = 'machine')
		    AND t.name IS DISTINCT FROM EXCLUDED.name
		  RETURNING (xmax = 0) AS inserted
		)
		SELECT (SELECT count(*) FILTER (WHERE inserted) FROM up), (SELECT count(*) FILTER (WHERE NOT inserted) FROM up),
		       (SELECT count(*) FROM known) - (SELECT count(*) FROM up), (SELECT count(*) FROM input WHERE category_id IS NULL)`,
			b, opt.Locale, opt.Method, provider, opt.From).Scan(&res.Inserted, &res.Updated, &res.Kept, &res.Unknown)
	})
	return res, err
}
