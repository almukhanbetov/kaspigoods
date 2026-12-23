package tests

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/classifier"
	"kaspigoods/internal/integrations/kaspi"
)

// treeV1: two-level classifier of a fictional supplier (file import source).
const treeV1 = `[
 {"code": "H", "names": {"ru": "Дом и сад", "en": "Home & Garden"}, "children": [
   {"code": "K", "names": {"ru": "Кухня", "en": "Kitchen"}, "children": [
     {"code": "K1", "names": {"ru": "Посуда", "en": "Cookware"}},
     {"code": "K2", "names": {"ru": "Ножи", "en": "Knives"}}
   ]},
   {"code": "G", "names": {"ru": "Сад", "en": "Garden"}}
 ]},
 {"code": "E", "names": {"ru": "Электроника", "en": "Electronics"}, "children": [
   {"code": "P", "names": {"ru": "Мобильные телефоны", "en": "Mobile phones"}}
 ]}
]`

func importJSON(t *testing.T, st *classifier.Store, source, doc string, opt classifier.ImportOptions) classifier.ImportResult {
	t.Helper()
	nodes, issues, err := classifier.Parse(classifier.FormatJSON, strings.NewReader(doc), classifier.ParseOptions{})
	require.NoError(t, err)
	opt.Source = source
	res, err := st.ImportNodes(context.Background(), nodes, issues, opt)
	require.NoError(t, err)
	return res
}

func newSource(t *testing.T, st *classifier.Store, code string, demo bool) {
	t.Helper()
	_, err := st.EnsureFileSource(context.Background(), code, "test "+code, demo, "")
	require.NoError(t, err)
}

func catByExt(t *testing.T, pool *pgxpool.Pool, source, code string) int64 {
	t.Helper()
	return id(t, pool, `SELECT x.entity_id FROM external_identifiers x JOIN data_sources s ON s.id = x.data_source_id
		WHERE s.code = $1 AND x.entity_type = 'category' AND x.external_id = $2`, source, code)
}

func TestClassifier_ImportIdempotentAndRawDedup(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)

	r1 := importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Full: true})
	require.Equal(t, "succeeded", r1.Status)
	require.Equal(t, 7, r1.Inserted)
	require.Equal(t, 7, scalar[int](t, pool, `SELECT count(*) FROM external_categories e JOIN data_sources s ON s.id = e.data_source_id WHERE s.code = 'supplier_a'`))
	require.Equal(t, 2, scalar[int](t, pool, `SELECT level FROM external_categories WHERE external_code = 'K1'`))
	require.Equal(t, []string{"H", "K", "K1"}, scalar[[]string](t, pool, `SELECT path_codes FROM external_categories WHERE external_code = 'K1'`))
	require.False(t, scalar[bool](t, pool, `SELECT is_leaf FROM external_categories WHERE external_code = 'K'`))
	raw := scalar[int](t, pool, `SELECT count(*) FROM raw_import_records WHERE entity_type = 'category'`)
	require.Equal(t, 7, raw)
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM import_batches WHERE import_job_id = $1 AND status = 'succeeded'`, r1.JobID))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM source_volume_snapshots WHERE import_job_id = $1 AND expected_count = 7`, r1.JobID))

	r2 := importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Full: true})
	require.Equal(t, 0, r2.Inserted+r2.Updated)
	require.Equal(t, 7, r2.Unchanged)
	require.Equal(t, raw, scalar[int](t, pool, `SELECT count(*) FROM raw_import_records WHERE entity_type = 'category'`),
		"unchanged payloads are not stored again")
}

func TestClassifier_DryRunKeepsOnlyJob(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)
	bad := `[{"code": "A", "parent_code": "B", "name": "А"}, {"code": "B", "parent_code": "A", "name": "Б"}, {"code": "C", "name": "В"}]`
	r := importJSON(t, st, "supplier_a", bad, classifier.ImportOptions{DryRun: true, Adopt: true})
	require.Equal(t, "partially_succeeded", r.Status)
	require.Equal(t, 1, r.Accepted)
	require.Equal(t, 2, r.IssueCodes[classifier.IssueCycle])
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM external_categories e JOIN data_sources s ON s.id = e.data_source_id WHERE s.code = 'supplier_a'`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM categories c JOIN data_sources s ON s.id = c.data_source_id WHERE s.code = 'supplier_a'`))
	require.True(t, scalar[bool](t, pool, `SELECT is_dry_run FROM import_jobs WHERE id = $1`, r.JobID))
	require.Equal(t, 2, scalar[int](t, pool, `SELECT count(*) FROM import_errors WHERE import_job_id = $1 AND error_code = 'CYCLE'`, r.JobID))
}

func TestClassifier_DatabaseRejectsExternalCycle(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)
	importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{})
	// H > K > K1: making H a child of K1 closes a cycle — the statement trigger rejects it
	err := tryExec(pool, `UPDATE external_categories SET parent_code = 'K1', level = 3 WHERE external_code = 'H'`)
	requireConstraint(t, err, "EXTERNAL_CATEGORY_CYCLE")
	err = tryExec(pool, `UPDATE external_categories SET parent_code = external_code, level = 1 WHERE external_code = 'G'`)
	requireConstraint(t, err, "external_categories_not_self_parent")
	// strict mode refuses the whole file
	nodes, _, _ := classifier.Parse(classifier.FormatJSON, strings.NewReader(`[{"code":"Z","parent_code":"missing","name":"Z"}]`), classifier.ParseOptions{})
	res, err := st.ImportNodes(context.Background(), nodes, nil, classifier.ImportOptions{Source: "supplier_a", Strict: true})
	require.Error(t, err)
	require.Equal(t, "failed", res.Status)
	require.Equal(t, "failed", scalar[string](t, pool, `SELECT status FROM import_jobs WHERE id = $1`, res.JobID))
}

func TestClassifier_AdoptAndSyncWithSource(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)
	r := importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Full: true, Adopt: true})
	require.Equal(t, 7, r.Adopt.Created)

	k1 := catByExt(t, pool, "supplier_a", "K1")
	require.Equal(t, "proposed", scalar[string](t, pool, `SELECT placement_status FROM categories WHERE id = $1`, k1))
	require.Equal(t, "unconfirmed", scalar[string](t, pool, `SELECT data_class FROM category_data_classes WHERE category_id = $1`, k1))
	require.Equal(t, 2, scalar[int](t, pool, `SELECT level FROM categories WHERE id = $1`, k1))
	require.Equal(t, "Cookware", scalar[string](t, pool, `SELECT name FROM category_translations WHERE category_id = $1 AND locale = 'en'`, k1))
	require.Equal(t, 7, scalar[int](t, pool, `SELECT count(*) FROM category_external_mappings WHERE status = 'confirmed' AND match_method = 'one_to_one_import'
		AND data_source_id = (SELECT id FROM data_sources WHERE code = 'supplier_a')`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM catalog_check_closure()`))

	// operator confirms the Electronics branch: imports must not change it any more
	e := catByExt(t, pool, "supplier_a", "E")
	n, err := st.ConfirmPlacement(context.Background(), e, true, classifier.Actor{Type: "user", ID: "test"})
	require.NoError(t, err)
	require.Equal(t, 2, n)

	// v2: K1 renamed, K2 moved under G, G2 added, P moved under H (but P is confirmed), "E" kept, K removed? no — K stays
	v2 := `[
	 {"code": "H", "names": {"ru": "Дом и сад", "en": "Home & Garden"}, "children": [
	   {"code": "K", "names": {"ru": "Кухня", "en": "Kitchen"}, "children": [
	     {"code": "K1", "names": {"ru": "Кухонная посуда", "en": "Cookware"}}
	   ]},
	   {"code": "G", "names": {"ru": "Сад", "en": "Garden"}, "children": [
	     {"code": "K2", "names": {"ru": "Ножи", "en": "Knives"}},
	     {"code": "G2", "names": {"ru": "Газонокосилки", "en": "Lawn mowers"}}
	   ]},
	   {"code": "P", "names": {"ru": "Мобильные телефоны", "en": "Mobile phones"}}
	 ]},
	 {"code": "E", "names": {"ru": "Электроника", "en": "Electronics"}}
	]`
	r = importJSON(t, st, "supplier_a", v2, classifier.ImportOptions{Full: true, Adopt: true})
	require.Equal(t, 1, r.Adopt.Created, "G2")
	require.Equal(t, 1, r.Adopt.Moved, "K2 moved; P is confirmed and only reported")
	require.Equal(t, 1, r.Adopt.Renamed)
	require.Equal(t, 1, r.Adopt.NeedsReview)
	require.Equal(t, "Кухонная посуда", scalar[string](t, pool, `SELECT name FROM category_translations WHERE category_id = $1 AND locale = 'ru'`, k1))
	g := catByExt(t, pool, "supplier_a", "G")
	require.Equal(t, g, scalar[int64](t, pool, `SELECT parent_id FROM categories WHERE id = $1`, catByExt(t, pool, "supplier_a", "K2")))
	p := catByExt(t, pool, "supplier_a", "P")
	require.Equal(t, e, scalar[int64](t, pool, `SELECT parent_id FROM categories WHERE id = $1`, p), "confirmed category not moved")

	// v3: G removed from source → its adopted subtree (G, K2, G2) deactivated; nothing deleted
	v3 := `[{"code": "H", "names": {"ru": "Дом и сад"}, "children": [{"code": "K", "names": {"ru": "Кухня"}, "children": [{"code": "K1", "names": {"ru": "Кухонная посуда"}}]}, {"code": "P", "names": {"ru": "Мобильные телефоны"}}]}, {"code": "E", "names": {"ru": "Электроника"}}]`
	r = importJSON(t, st, "supplier_a", v3, classifier.ImportOptions{Full: true, Adopt: true})
	require.Equal(t, 3, r.MarkedAbsent)
	require.Equal(t, 3, r.Adopt.Deactivated)
	require.False(t, scalar[bool](t, pool, `SELECT is_active FROM categories WHERE id = $1`, g))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM catalog_check_closure()`))
}

func TestClassifier_MatchConfirmReject(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	ctx := context.Background()
	newSource(t, st, "supplier_a", false)
	newSource(t, st, "supplier_b", false)
	importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Adopt: true})

	// supplier B uses other codes and slightly different names
	b := `[
	 {"code": "b-home", "names": {"ru": "Дом и Сад"}, "children": [
	   {"code": "b-kitchen", "names": {"ru": "кухня!"}},
	   {"code": "b-knives", "names": {"ru": "Кухонные ножи"}}
	 ]},
	 {"code": "b-phones", "names": {"ru": "Мобильные телефоны и смартфоны"}},
	 {"code": "b-unique", "names": {"ru": "Товары для рыбалки"}},
	 {"code": "b-gardens", "names": {"ru": "Сады"}}
	]`
	r := importJSON(t, st, "supplier_b", b, classifier.ImportOptions{Match: true})
	require.Positive(t, r.Proposals)
	method := func(code string) string {
		return scalar[string](t, pool, `SELECT match_method FROM category_external_mappings m JOIN data_sources s ON s.id = m.data_source_id
			WHERE s.code = 'supplier_b' AND m.external_code = $1 ORDER BY confidence DESC LIMIT 1`, code)
	}
	require.Equal(t, "exact_title", method("b-home"))
	require.Equal(t, "normalized_title", method("b-kitchen"))
	require.Equal(t, "fuzzy_title", method("b-phones"))
	require.Equal(t, "normalized_title", method("b-gardens"), "word forms: Сады = Сад (Snowball stem)")
	require.Equal(t, "stem", scalar[string](t, pool, `SELECT evidence->>'rule' FROM category_external_mappings WHERE external_code = 'b-gardens' ORDER BY confidence DESC LIMIT 1`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM category_external_mappings WHERE external_code = 'b-unique'`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM category_external_mappings WHERE status = 'proposed' AND category_id IN
		(SELECT c.id FROM categories c JOIN data_sources s ON s.id = c.data_source_id WHERE s.is_demo)`), "demo categories are not candidates")

	// operator confirms "Дом и Сад"; re-matching then upgrades the child to parent_path
	home := id(t, pool, `SELECT id FROM category_external_mappings WHERE external_code = 'b-home' ORDER BY confidence DESC LIMIT 1`)
	d, err := st.ConfirmMapping(ctx, home, "", classifier.Actor{Type: "user", ID: "reviewer"})
	require.NoError(t, err)
	require.Equal(t, catByExt(t, pool, "supplier_a", "H"), d.CategoryID)
	require.Equal(t, d.CategoryID, catByExt(t, pool, "supplier_b", "b-home"), "external identifier recorded")
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM catalog_audit_logs WHERE action = 'mapping_confirm' AND actor_id = 'reviewer'`))
	_, err = st.ConfirmMapping(ctx, home, "", classifier.Actor{Type: "user", ID: "reviewer"})
	require.ErrorIs(t, err, classifier.ErrInvalidState)

	_, err = st.Match(ctx, "supplier_b", 0, false)
	require.NoError(t, err)
	require.Equal(t, "parent_path", method("b-kitchen"))
	require.InDelta(t, 0.97, scalar[float64](t, pool, `SELECT max(confidence)::float8 FROM category_external_mappings WHERE external_code = 'b-kitchen'`), 0.001)

	// adopting supplier B: matched nodes are not duplicated, the unique one is adopted
	ar, issues, err := st.Adopt(ctx, "supplier_b", classifier.AdoptOptions{})
	require.NoError(t, err)
	require.Equal(t, 4, ar.Created, "b-knives, b-phones, b-gardens (proposals below 0.85) and b-unique")
	require.Equal(t, 1, ar.SkippedDuplicates, "b-kitchen (parent_path 0.97) waits for the operator")
	require.Len(t, issues, 1)
	require.Positive(t, scalar[int](t, pool, `SELECT count(*) FROM category_external_mappings WHERE external_code = 'b-phones' AND status = 'proposed'`),
		"low-confidence proposal stays in the review queue")

	// reject the confirmed mapping: identifier removed, node can be mapped again
	_, err = st.RejectMapping(ctx, home, "wrong", classifier.Actor{Type: "user", ID: "reviewer"})
	require.NoError(t, err)
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM external_identifiers WHERE external_id = 'b-home'`))
}

func TestClassifier_KaspiFixturesAndAttributeStaging(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	ctx := context.Background()
	src := kaspi.Fixtures{Dir: filepath.Join("..", "data", "raw", "kaspi", "fixtures")}

	r, err := st.ImportKaspiCategories(ctx, src, classifier.ImportOptions{Adopt: true, Match: true})
	require.NoError(t, err)
	require.Equal(t, "kaspi_fixtures", r.Source)
	require.Equal(t, 8, r.Accepted)
	require.Equal(t, 8, r.Adopt.Created)
	unplaced := id(t, pool, `SELECT id FROM categories WHERE code = 'system.unplaced.kaspi_fixtures'`)
	require.Equal(t, 8, scalar[int](t, pool, `SELECT count(*) FROM categories WHERE parent_id = $1 AND placement_status = 'unplaced'`, unplaced))
	require.Equal(t, "demo", scalar[string](t, pool, `SELECT data_class FROM category_data_classes WHERE category_id = $1`,
		catByExt(t, pool, "kaspi_fixtures", "Master - Blenders")), "fixtures are demo data, never Kaspi data")
	require.Equal(t, "file_manifest", scalar[string](t, pool, `SELECT confirmation_method FROM source_volume_snapshots WHERE import_job_id = $1`, r.JobID))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM categories c JOIN data_sources s ON s.id = c.data_source_id WHERE s.code = 'kaspi_api'`))

	s1, err := st.StageKaspiAttributes(ctx, src, classifier.StageOptions{WithValues: true})
	require.NoError(t, err)
	require.Equal(t, "partially_succeeded", s1.Status, "fixtures exist for one category only")
	require.Equal(t, 1, s1.Attributes)
	require.Equal(t, 1, s1.Values)
	require.Equal(t, 7, s1.Errors)
	require.Equal(t, 2, scalar[int](t, pool, `SELECT count(*) FROM raw_import_records WHERE entity_type IN ('kaspi.attributes', 'kaspi.attribute_values')`))
	require.True(t, scalar[bool](t, pool, `SELECT (cursor->>'completed')::boolean FROM sync_checkpoints WHERE stream = 'attributes'`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM attributes a JOIN data_sources s ON s.id = a.data_source_id WHERE s.code LIKE 'kaspi%'`),
		"staging does not create attributes (STAGE 04)")

	s2, err := st.StageKaspiAttributes(ctx, src, classifier.StageOptions{WithValues: true, Limit: 3})
	require.NoError(t, err)
	require.Equal(t, "paused", s2.Status)
	require.Equal(t, 3, s2.Categories)
	s3, err := st.StageKaspiAttributes(ctx, src, classifier.StageOptions{WithValues: true})
	require.NoError(t, err)
	require.Equal(t, 3, s3.Skipped, "resumes after the checkpoint")
	require.Equal(t, 2, scalar[int](t, pool, `SELECT count(*) FROM raw_import_records WHERE entity_type IN ('kaspi.attributes', 'kaspi.attribute_values')`),
		"unchanged payloads are deduplicated")
}

func TestClassifier_TranslationsExchange(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	ctx := context.Background()
	newSource(t, st, "supplier_a", false)
	importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Adopt: true})

	var buf bytes.Buffer
	n, err := st.ExportTranslations(ctx, &buf, "kk", "supplier_a", true)
	require.NoError(t, err)
	require.Equal(t, 7, n)
	require.Contains(t, buf.String(), "category_id,code,name_ru,name_en,name_kk,status_kk")

	h := catByExt(t, pool, "supplier_a", "H")
	k := catByExt(t, pool, "supplier_a", "K")
	csv := "category_id,name_kk\n" + itoa(h) + ",Үй және бақ\n" + itoa(k) + ",Ас үй\n999999,Жоқ\n"
	_, err = st.ImportTranslations(ctx, strings.NewReader(csv), classifier.TranslationImport{Locale: "kk", Method: "machine"})
	require.Error(t, err, "machine translation needs a provider")
	res, err := st.ImportTranslations(ctx, strings.NewReader(csv), classifier.TranslationImport{Locale: "kk", Method: "machine", Provider: "test-mt"})
	require.NoError(t, err)
	require.Equal(t, 2, res.Inserted)
	require.Equal(t, 1, res.Unknown)
	require.Equal(t, "machine", scalar[string](t, pool, `SELECT translation_method FROM category_translations WHERE category_id = $1 AND locale = 'kk'`, h))
	require.Equal(t, "ru", scalar[string](t, pool, `SELECT translated_from FROM category_translations WHERE category_id = $1 AND locale = 'kk'`, h))

	// manual replaces machine; machine never replaces manual; source names are never overwritten
	res, err = st.ImportTranslations(ctx, strings.NewReader("category_id,name_kk\n"+itoa(h)+",Үй мен бақ\n"), classifier.TranslationImport{Locale: "kk", Method: "manual"})
	require.NoError(t, err)
	require.Equal(t, 1, res.Updated)
	res, err = st.ImportTranslations(ctx, strings.NewReader("category_id,name_kk\n"+itoa(h)+",машина\n"), classifier.TranslationImport{Locale: "kk", Method: "machine", Provider: "test-mt"})
	require.NoError(t, err)
	require.Equal(t, 1, res.Kept)
	res, err = st.ImportTranslations(ctx, strings.NewReader("category_id,name_en\n"+itoa(h)+",Overwrite\n"), classifier.TranslationImport{Locale: "en", Method: "manual"})
	require.NoError(t, err)
	require.Equal(t, 1, res.Kept)
	require.Equal(t, "Home & Garden", scalar[string](t, pool, `SELECT name FROM category_translations WHERE category_id = $1 AND locale = 'en'`, h))
}

func TestClassifier_DataClassesAndSystemNodes(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	require.Equal(t, 45, scalar[int](t, pool, `SELECT count(*) FROM category_data_classes WHERE data_class = 'demo'`))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM category_data_classes WHERE data_class = 'system'`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM category_data_classes WHERE data_class IN ('real', 'unconfirmed')`))
	require.Equal(t, 2, scalar[int](t, pool, `SELECT count(*) FROM external_categories`), "demo mapping examples have external nodes")
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
