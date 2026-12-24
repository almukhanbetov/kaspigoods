package tests

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/classifier"
	"kaspigoods/internal/integrations/kaspi"
)

// attrsV1: attributes of the fictional supplier_a, bound to its categories (treeV1).
// K (Кухня) → K1 (Посуда), K2 (Ножи).
const attrsV1 = `{
 "groups": [{"code": "main", "names": {"ru": "Основные", "en": "Main"}, "sort_order": 1},
            {"code": "size", "names": {"ru": "Размеры"}, "sort_order": 2}],
 "attributes": [
  {"code": "MAT", "type": "select", "group": "main", "names": {"ru": "Материал", "en": "Material"},
   "values": [{"code": "steel", "names": {"ru": "Сталь", "en": "Steel"}}, {"code": "cast_iron", "names": {"ru": "Чугун"}}]},
  {"code": "VOL", "type": "number", "unit": "л", "group": "size", "names": {"ru": "Объём", "en": "Volume"}},
  {"code": "WGT", "type": "number", "unit": "попугаев", "group": "size", "names": {"ru": "Масса"}},
  {"code": "DISH", "type": "boolean", "names": {"ru": "Можно мыть в посудомоечной машине"}},
  {"code": "TAGS", "type": "enum", "multiple": true, "names": {"ru": "Особенности"},
   "values": ["антипригарное покрытие", "крышка в комплекте"]},
  {"code": "BAD", "type": "hologram", "names": {"ru": "Неизвестный тип"}},
  {"code": "MAT", "type": "string", "names": {"ru": "Материал"}}
 ],
 "bindings": [
  {"category": "K", "attribute": "MAT", "required": true},
  {"category": "K1", "attribute": "MAT", "required": true},
  {"category": "K1", "attribute": "VOL"},
  {"category": "K2", "attribute": "VOL", "required": true},
  {"category": "K", "attribute": "DISH"},
  {"category": "K1", "attribute": "TAGS"},
  {"category": "K1", "attribute": "WGT"},
  {"category": "NOPE", "attribute": "VOL"},
  {"category": "K", "attribute": "BAD"}
 ]
}`

func importAttrs(t *testing.T, st *classifier.Store, source, doc string, opt classifier.AttrImportOptions) classifier.AttrImportResult {
	t.Helper()
	set, issues, err := classifier.ParseAttributes(classifier.FormatJSON, strings.NewReader(doc), classifier.ParseOptions{})
	require.NoError(t, err)
	opt.Source = source
	res, err := st.ImportAttributes(context.Background(), set, issues, opt)
	require.NoError(t, err)
	return res
}

// supplierWithTree creates supplier_a with the adopted category tree treeV1 (confirmed one-to-one mappings).
func supplierWithTree(t *testing.T, pool *pgxpool.Pool) *classifier.Store {
	t.Helper()
	st := &classifier.Store{Pool: pool}
	newSource(t, st, "supplier_a", false)
	r := importJSON(t, st, "supplier_a", treeV1, classifier.ImportOptions{Adopt: true})
	require.Equal(t, 7, r.Adopt.Created)
	return st
}

func attrID(t *testing.T, pool *pgxpool.Pool, code string) int64 {
	t.Helper()
	return id(t, pool, `SELECT id FROM attributes WHERE code = $1`, code)
}

func TestAttrClassifier_ImportValidateIdempotent(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool) // units
	st := supplierWithTree(t, pool)

	r1 := importAttrs(t, st, "supplier_a", attrsV1, classifier.AttrImportOptions{})
	require.Equal(t, "partially_succeeded", r1.Status)
	require.Equal(t, 7, r1.Read)
	require.Equal(t, 5, r1.Inserted, "MAT, VOL, WGT, DISH, TAGS; BAD has an unknown type")
	require.Equal(t, 1, r1.IssueCodes[classifier.IssueAttrTypeUnknown])
	require.Equal(t, 1, r1.IssueCodes[classifier.IssueAttrDuplicateConflict], "second MAT with another type")
	require.Equal(t, 1, r1.IssueCodes[classifier.IssueBindingCategory], "NOPE is not a category of the source")
	require.Equal(t, 1, r1.IssueCodes[classifier.IssueBindingAttrUnknown], "binding to the rejected attribute")
	require.Equal(t, 1, r1.IssueCodes[classifier.IssueUnitUnresolved], "unknown unit")
	require.Equal(t, 1, r1.UnitsResolved, "«л» → l")
	require.Equal(t, 4, r1.Values)
	require.Equal(t, 7, r1.Bindings)
	require.Equal(t, "l", scalar[string](t, pool, `SELECT u.code FROM external_attributes e JOIN units u ON u.id = e.unit_id WHERE e.external_code = 'VOL'`))
	require.Equal(t, "enum", scalar[string](t, pool, `SELECT data_type FROM external_attributes WHERE external_code = 'MAT'`), "select → enum")
	require.Equal(t, "multi_enum", scalar[string](t, pool, `SELECT data_type FROM external_attributes WHERE external_code = 'TAGS'`), "enum + multiple → multi_enum")
	require.Equal(t, "decimal", scalar[string](t, pool, `SELECT data_type FROM external_attributes WHERE external_code = 'VOL'`), "number → decimal")
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM attributes a JOIN data_sources s ON s.id = a.data_source_id WHERE s.code = 'supplier_a'`),
		"import alone creates no internal attributes")

	r2 := importAttrs(t, st, "supplier_a", attrsV1, classifier.AttrImportOptions{})
	require.Equal(t, 5, r2.Unchanged)
	require.Zero(t, r2.Inserted+r2.Updated)
	require.Equal(t, 5, scalar[int](t, pool, `SELECT count(*) FROM raw_import_records WHERE entity_type = 'attribute'`), "raw payloads deduplicated")

	// dry run leaves only the job
	before := scalar[int](t, pool, `SELECT count(*) FROM external_attributes`)
	r3 := importAttrs(t, st, "supplier_a", `[{"code": "NEW", "type": "string", "names": {"ru": "Новая"}}]`, classifier.AttrImportOptions{DryRun: true})
	require.Equal(t, 1, r3.Inserted)
	require.Equal(t, before, scalar[int](t, pool, `SELECT count(*) FROM external_attributes`))
	require.Equal(t, "succeeded", scalar[string](t, pool, `SELECT status FROM import_jobs WHERE id = $1`, r3.JobID))

	// full snapshot without TAGS: attribute, its values and bindings are marked absent
	full := strings.Replace(attrsV1, `{"code": "TAGS", "type": "enum", "multiple": true, "names": {"ru": "Особенности"},
   "values": ["антипригарное покрытие", "крышка в комплекте"]},`, "", 1)
	full = strings.Replace(full, `{"category": "K1", "attribute": "TAGS"},`, "", 1)
	r4 := importAttrs(t, st, "supplier_a", full, classifier.AttrImportOptions{Full: true})
	require.Equal(t, 1, r4.MarkedAbsent)
	require.Equal(t, 1, r4.BindingsAbsent)
	require.False(t, scalar[bool](t, pool, `SELECT is_present_in_source FROM external_attributes WHERE external_code = 'TAGS'`))
}

func TestAttrClassifier_AdoptBindInheritance(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	st := supplierWithTree(t, pool)
	ctx := context.Background()

	r := importAttrs(t, st, "supplier_a", attrsV1, classifier.AttrImportOptions{Adopt: true})
	require.Equal(t, 5, r.Adopt.Created)
	require.Equal(t, 2, r.Adopt.Groups)
	require.Equal(t, 4, r.Adopt.Options)
	mat := attrID(t, pool, "supplier_a:MAT")
	require.Equal(t, "proposed", scalar[string](t, pool, `SELECT status FROM attributes WHERE id = $1`, mat))
	require.Equal(t, "imported", scalar[string](t, pool, `SELECT data_class FROM attribute_data_classes WHERE attribute_id = $1`, mat))
	require.Equal(t, "closed", scalar[string](t, pool, `SELECT options_policy FROM attributes WHERE id = $1`, mat))
	require.Equal(t, "Steel", scalar[string](t, pool, `SELECT t.name FROM attribute_options o JOIN attribute_option_translations t ON t.option_id = o.id
		WHERE o.attribute_id = $1 AND o.code = 'steel' AND t.locale = 'en'`, mat))
	require.Equal(t, "source", scalar[string](t, pool, `SELECT translation_method FROM attribute_translations WHERE attribute_id = $1 AND locale = 'ru'`, mat))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM attribute_external_mappings WHERE attribute_id = $1 AND status = 'confirmed'
		AND match_method = 'one_to_one_import'`, mat))
	require.Equal(t, mat, id(t, pool, `SELECT entity_id FROM external_identifiers WHERE entity_type = 'attribute' AND external_id = 'MAT'`))
	require.Equal(t, "l", scalar[string](t, pool, `SELECT u.code FROM attributes a JOIN units u ON u.id = a.unit_id WHERE a.code = 'supplier_a:VOL'`))
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM attributes WHERE code = 'supplier_a:WGT' AND unit_id IS NULL`),
		"an unknown unit is not guessed")

	// bindings: K1 repeats MAT with the same flags as K → inherited, not stored again
	require.Equal(t, 7, r.Bind.Desired)
	require.Equal(t, 1, r.Bind.Inherited)
	require.Equal(t, 6, r.Bind.Inserted)
	k, k1, k2 := catByExt(t, pool, "supplier_a", "K"), catByExt(t, pool, "supplier_a", "K1"), catByExt(t, pool, "supplier_a", "K2")
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, k1, mat))
	require.Equal(t, k, id(t, pool, `SELECT defined_in_category_id FROM category_effective_attributes WHERE category_id = $1 AND attribute_id = $2`, k1, mat))
	require.True(t, scalar[bool](t, pool, `SELECT is_required FROM category_effective_attributes WHERE category_id = $1 AND attribute_id = $2`, k2, mat),
		"K2 inherits the required MAT from K")
	require.True(t, scalar[bool](t, pool, `SELECT is_multiple FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, k1,
		attrID(t, pool, "supplier_a:TAGS")))
	require.Equal(t, "proposed", scalar[string](t, pool, `SELECT status FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, k, mat))

	// grouped card of K1: required/optional, groups with names, inherited flag
	card, err := st.CategoryAttributes(ctx, k1, classifier.CategoryAttributesQuery{Locale: "en", WithOptions: true})
	require.NoError(t, err)
	require.Equal(t, 5, card.Total)
	require.Equal(t, 1, card.Required)
	require.Equal(t, "Main", card.Groups[0].Name)
	require.Len(t, card.Groups[0].Required, 1)
	require.True(t, card.Groups[0].Required[0].Inherited)
	require.Len(t, card.Groups[0].Required[0].Options, 2)
	require.Equal(t, "other", card.Groups[len(card.Groups)-1].Code, "attributes without group come last")

	// confirm K's bindings with their attributes; the source then cannot change them
	nb, na, err := st.ConfirmBindings(ctx, k, false, 0, true, classifier.Actor{Type: "user", ID: "op"})
	require.NoError(t, err)
	require.Equal(t, 2, nb)
	require.Equal(t, 2, na)
	require.Equal(t, "confirmed", scalar[string](t, pool, `SELECT data_class FROM attribute_data_classes WHERE attribute_id = $1`, mat))

	// next snapshot: MAT is no longer required at K, VOL no longer bound to K1 at all
	v2 := strings.Replace(attrsV1, `{"category": "K", "attribute": "MAT", "required": true},`, `{"category": "K", "attribute": "MAT"},`, 1)
	v2 = strings.Replace(v2, `{"category": "K1", "attribute": "VOL"},`, "", 1)
	r2 := importAttrs(t, st, "supplier_a", v2, classifier.AttrImportOptions{Full: true, Bind: true})
	require.Equal(t, 2, r2.Bind.KeptConfirmed, "K/MAT and K/DISH")
	require.Equal(t, 1, r2.IssueCodes[classifier.IssueBindingConfirmed])
	require.True(t, scalar[bool](t, pool, `SELECT is_required FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, k, mat),
		"a confirmed binding is not changed by an import")
	require.Equal(t, 1, r2.Bind.Withdrawn, "proposed K1/VOL withdrawn")
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, k1,
		attrID(t, pool, "supplier_a:VOL")))
	// K1 binds MAT as required; the confirmed K binding already gives exactly that by inheritance → not repeated
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, k1, mat))
	require.True(t, scalar[bool](t, pool, `SELECT is_required FROM category_effective_attributes WHERE category_id = $1 AND attribute_id = $2`, k1, mat))
}

func TestAttrClassifier_MatchSynonymsUnitsValues(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	st := supplierWithTree(t, pool)
	ctx := context.Background()
	op := classifier.Actor{Type: "user", ID: "op"}
	importAttrs(t, st, "supplier_a", attrsV1, classifier.AttrImportOptions{Adopt: true})

	// a second supplier describes the same things in its own words and units
	newSource(t, st, "supplier_b", false)
	const b = `[
	  {"code": "b-material", "type": "list", "names": {"ru": "материал"},
	   "values": [{"code": "1", "names": {"ru": "СТАЛЬ"}}, {"code": "2", "names": {"ru": "чугунный"}}, {"code": "3", "names": {"ru": "Медь"}}]},
	  {"code": "b-volume", "type": "number", "unit": "мл", "names": {"ru": "Объем, мл"}},
	  {"code": "b-dish", "type": "boolean", "names": {"ru": "ПММ"}},
	  {"code": "b-mat-text", "type": "boolean", "names": {"ru": "Материал"}}
	]`
	r := importAttrs(t, st, "supplier_b", b, classifier.AttrImportOptions{Match: true})
	require.Positive(t, r.Proposals)
	m := func(ext string) (attr string, method string) {
		var a, mm string
		_ = pool.QueryRow(ctx, `SELECT a.code, m.match_method FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id
			JOIN attributes a ON a.id = m.attribute_id WHERE e.external_code = $1 ORDER BY m.confidence DESC LIMIT 1`, ext).Scan(&a, &mm)
		return a, mm
	}
	a, method := m("b-material")
	require.Equal(t, "supplier_a:MAT", a)
	require.Equal(t, "exact_title", method, "case-insensitive exact name")
	a, _ = m("b-volume")
	require.Equal(t, "supplier_a:VOL", a)
	require.Equal(t, `{"to_unit_id": `+itoa(id(t, pool, `SELECT id FROM units WHERE code = 'l'`))+`, "from_unit_id": `+itoa(id(t, pool, `SELECT id FROM units WHERE code = 'ml'`))+`}`,
		scalar[string](t, pool, `SELECT m.value_transform::text FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id
		WHERE e.external_code = 'b-volume'`), "ml → l conversion recorded")
	a, _ = m("b-mat-text")
	require.Empty(t, a, "boolean is incompatible with enum: no proposal despite the same name")
	a, _ = m("b-dish")
	require.Empty(t, a, "an abbreviation is not guessed")

	// the synonyms dictionary closes the gap
	_, err := st.AddSynonym(ctx, classifier.SynonymInput{Entity: "attribute", Ref: "supplier_a:DISH", Locale: "ru",
		Term: "ПММ", Kind: "abbreviation"}, op)
	require.NoError(t, err)
	_, err = st.AddSynonym(ctx, classifier.SynonymInput{Entity: "attribute", Ref: "supplier_a:DISH", Locale: "ru",
		Term: " пмм! ", Kind: "synonym"}, op)
	require.ErrorIs(t, err, classifier.ErrDuplicateSynonym, "normalized term is unique per attribute and locale")
	_, err = st.MatchAttributes(ctx, "supplier_b", 0, false)
	require.NoError(t, err)
	a, method = m("b-dish")
	require.Equal(t, "supplier_a:DISH", a)
	require.Equal(t, "synonym", method)

	// confirm b-material → values: exact names confirmed, word forms proposed, unknown stays unmapped
	mid := id(t, pool, `SELECT m.id FROM attribute_external_mappings m JOIN external_attributes e ON e.id = m.external_attribute_id
		WHERE e.external_code = 'b-material' AND m.attribute_id = $1`, attrID(t, pool, "supplier_a:MAT"))
	d, err := st.ConfirmAttributeMapping(ctx, mid, op)
	require.NoError(t, err)
	require.Equal(t, 2, d.Values)
	status := func(code string) string {
		return scalar[string](t, pool, `SELECT v.mapping_status FROM external_attribute_values v JOIN external_attributes e ON e.id = v.external_attribute_id
			WHERE e.external_code = 'b-material' AND v.external_code = $1`, code)
	}
	require.Equal(t, "confirmed", status("1"))
	require.Equal(t, "proposed", status("2"), "«чугунный» ~ «Чугун» by stem")
	require.Equal(t, "unmapped", status("3"))
	require.Equal(t, attrID(t, pool, "supplier_a:MAT"), id(t, pool, `SELECT entity_id FROM external_identifiers x JOIN data_sources s ON s.id = x.data_source_id
		WHERE s.code = 'supplier_b' AND x.entity_type = 'attribute' AND x.external_id = 'b-material'`))
	_, err = st.ConfirmAttributeMapping(ctx, mid, op)
	require.NoError(t, err, "confirming twice is idempotent")
	require.Equal(t, 1, scalar[int](t, pool, `SELECT count(*) FROM catalog_audit_logs WHERE entity_type = 'attribute_external_mappings' AND action = 'mapping_confirm'`))

	// a manual mapping must be type-compatible
	_, err = st.MapAttribute(ctx, id(t, pool, `SELECT id FROM external_attributes WHERE external_code = 'b-mat-text'`), attrID(t, pool, "supplier_a:MAT"), op)
	require.ErrorIs(t, err, classifier.ErrInvalidState)

	// rejecting the mapping releases the value mappings
	_, err = st.RejectAttributeMapping(ctx, mid, "wrong", op)
	require.NoError(t, err)
	require.Equal(t, "unmapped", status("1"))
}

func TestAttrClassifier_KaspiFixturesLoad(t *testing.T) {
	pool := newDB(t)
	st := &classifier.Store{Pool: pool}
	ctx := context.Background()
	src := kaspi.Fixtures{Dir: filepath.Join("..", "data", "raw", "kaspi", "fixtures")}
	_, err := st.ImportKaspiCategories(ctx, src, classifier.ImportOptions{Adopt: true})
	require.NoError(t, err)
	_, err = st.LoadKaspiAttributes(ctx, "kaspi_fixtures", classifier.AttrImportOptions{})
	require.Error(t, err, "nothing staged yet")
	_, err = st.StageKaspiAttributes(ctx, src, classifier.StageOptions{WithValues: true})
	require.NoError(t, err)

	r, err := st.LoadKaspiAttributes(ctx, "kaspi_fixtures", classifier.AttrImportOptions{Adopt: true})
	require.NoError(t, err)
	require.Equal(t, "succeeded", r.Status)
	require.Equal(t, 1, r.Inserted)
	require.Equal(t, 2, r.Values)
	require.Equal(t, 1, r.Adopt.Created)
	require.Equal(t, 2, r.Adopt.Options)
	require.Zero(t, r.Adopt.Translations, "Kaspi gives no attribute names: none invented")
	require.Equal(t, 1, r.Bind.Inserted)

	code := "Exercise notebooks*Obsie harakteristiki.exercise notebooks*cover"
	require.Equal(t, "cover", scalar[string](t, pool, `SELECT extra->>'derived_code_label' FROM external_attributes WHERE external_code = $1`, code))
	require.NotZero(t, scalar[int64](t, pool, `SELECT raw_import_record_id FROM external_attributes WHERE external_code = $1`, code),
		"linked to the staged API response")
	a := attrID(t, pool, "kaspi_fixtures:"+code)
	require.Equal(t, "demo", scalar[string](t, pool, `SELECT data_class FROM attribute_data_classes WHERE attribute_id = $1`, a))
	require.Equal(t, "recommended", scalar[string](t, pool, `SELECT options_policy FROM attributes WHERE id = $1`, a))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM attribute_translations WHERE attribute_id = $1`, a))
	require.Equal(t, "мягкая", scalar[string](t, pool, `SELECT t.name FROM attribute_options o JOIN attribute_option_translations t ON t.option_id = o.id
		WHERE o.attribute_id = $1 AND o.code = 'мягкая' AND t.locale = 'ru'`, a))
	cat := catByExt(t, pool, "kaspi_fixtures", "Master - Exercise notebooks")
	require.True(t, scalar[bool](t, pool, `SELECT is_required FROM category_attributes WHERE category_id = $1 AND attribute_id = $2`, cat, a),
		"mandatory → required")
	require.True(t, scalar[bool](t, pool, `SELECT is_derived_from_code FROM (SELECT (metadata->>'derived_from_code')::boolean AS is_derived_from_code
		FROM attribute_groups WHERE code = 'kaspi_fixtures:Obsie harakteristiki') g`))
	require.Zero(t, scalar[int](t, pool, `SELECT count(*) FROM attributes a JOIN data_sources s ON s.id = a.data_source_id WHERE s.code = 'kaspi_api'`),
		"fixtures never produce kaspi_api data")

	r2, err := st.LoadKaspiAttributes(ctx, "kaspi_fixtures", classifier.AttrImportOptions{Adopt: true})
	require.NoError(t, err)
	require.Equal(t, 1, r2.Unchanged)
	require.Zero(t, r2.Adopt.Created)
}

func TestAttrClassifier_CategorySynonymsMatchAndSearch(t *testing.T) {
	pool := newDB(t)
	st := supplierWithTree(t, pool)
	ctx := context.Background()
	op := classifier.Actor{Type: "user", ID: "op"}
	p := catByExt(t, pool, "supplier_a", "P") // «Мобильные телефоны»
	_, err := st.AddSynonym(ctx, classifier.SynonymInput{Entity: "category", Ref: itoa(p), Locale: "ru", Term: "Смартфоны"}, op)
	require.NoError(t, err)
	_, err = st.AddSynonym(ctx, classifier.SynonymInput{Entity: "category", Ref: itoa(p), Locale: "kk", Term: "Смартфондар",
		Method: "machine", Provider: "test-mt"}, op)
	require.NoError(t, err)
	_, err = st.AddSynonym(ctx, classifier.SynonymInput{Entity: "category", Ref: itoa(p), Locale: "kk", Term: "x", Method: "machine"}, op)
	require.ErrorIs(t, err, classifier.ErrInvalidState, "machine synonyms need a provider")

	// search by synonym (ru and kk)
	items, _, err := st.List(ctx, classifier.ListQuery{Search: "смартфон"})
	require.NoError(t, err)
	require.NotEmpty(t, items)
	require.Equal(t, p, items[0].ID)
	items, _, err = st.List(ctx, classifier.ListQuery{Search: "Смартфондар"})
	require.NoError(t, err)
	require.Equal(t, p, items[0].ID)

	// another classifier calls the category differently: matched through the synonym
	newSource(t, st, "supplier_b", false)
	r := importJSON(t, st, "supplier_b", `[{"code": "SP", "names": {"ru": "Смартфоны"}}]`, classifier.ImportOptions{Match: true})
	require.Positive(t, r.Proposals)
	require.Equal(t, p, id(t, pool, `SELECT category_id FROM category_external_mappings m JOIN data_sources s ON s.id = m.data_source_id
		WHERE s.code = 'supplier_b' AND m.external_code = 'SP' AND m.match_method = 'synonym'`))

	// rejected synonyms are not used
	for _, term := range []string{"Смартфоны", "Смартфондар"} {
		sid := id(t, pool, `SELECT id FROM category_synonyms WHERE term = $1`, term)
		require.NoError(t, st.ReviewSynonym(ctx, "category", sid, "reject", "", op))
	}
	items, _, err = st.List(ctx, classifier.ListQuery{Search: "смартфон"})
	require.NoError(t, err)
	for _, i := range items {
		require.NotEqual(t, p, i.ID)
	}

	// CSV import: bad rows are reported, good ones kept
	res, err := st.ImportSynonyms(ctx, strings.NewReader("entity,ref,locale,term,kind\ncategory,supplier_a:K,ru,Кухонные принадлежности,synonym\n"+
		"category,does-not-exist,ru,Х,synonym\ncategory,supplier_a:K,de,Küche,synonym\ncategory,supplier_a:K,ru,кухонные принадлежности,synonym\n"), "kaspigoods_core", op)
	require.NoError(t, err)
	require.Equal(t, 1, res.Inserted)
	require.Equal(t, 1, res.Duplicate)
	require.Equal(t, 2, res.Errors)
	d, err := st.Category(ctx, catByExt(t, pool, "supplier_a", "K"), "ru")
	require.NoError(t, err)
	require.Len(t, d.Synonyms, 1)
}

type fakeMT struct{ calls int }

func (f *fakeMT) Name() string  { return "fake-mt" }
func (f *fakeMT) MaxBatch() int { return 2 }
func (f *fakeMT) Translate(_ context.Context, texts []string, from, to string) ([]string, error) {
	f.calls++
	out := make([]string, len(texts))
	for i, s := range texts {
		out[i] = "[" + to + "] " + s
	}
	return out, nil
}

func TestAttrClassifier_MachineTranslationAndReview(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	st := supplierWithTree(t, pool)
	ctx := context.Background()
	op := classifier.Actor{Type: "user", ID: "op"}
	importAttrs(t, st, "supplier_a", attrsV1, classifier.AttrImportOptions{Adopt: true})
	k := catByExt(t, pool, "supplier_a", "K")
	_, err := pool.Exec(ctx, `INSERT INTO category_translations (category_id, locale, name, translation_method) VALUES ($1, 'kk', 'Ас үй', 'manual')`, k)
	require.NoError(t, err)

	dry, err := st.MachineTranslate(ctx, nil, classifier.MTOptions{DryRun: true, Source: "supplier_a"})
	require.NoError(t, err)
	require.Equal(t, 6, dry.Entities["category"].Candidates, "7 categories, K already has kk")
	require.Equal(t, 5, dry.Entities["attribute"].Candidates)
	require.Equal(t, 4, dry.Entities["option"].Candidates)
	require.Equal(t, 2, dry.Entities["group"].Candidates)
	_, err = st.MachineTranslate(ctx, nil, classifier.MTOptions{Source: "supplier_a"})
	require.Error(t, err, "a real run needs a provider")

	mt := &fakeMT{}
	res, err := st.MachineTranslate(ctx, mt, classifier.MTOptions{Source: "supplier_a"})
	require.NoError(t, err)
	require.Equal(t, 6, res.Entities["category"].Inserted)
	require.Equal(t, 3, res.Entities["category"].Requests, "batches of 2")
	require.Equal(t, "machine_translation", scalar[string](t, pool, `SELECT job_type FROM import_jobs WHERE id = $1`, res.JobID))
	require.Equal(t, "Ас үй", scalar[string](t, pool, `SELECT name FROM category_translations WHERE category_id = $1 AND locale = 'kk'`, k),
		"existing translations are never overwritten")
	mat := attrID(t, pool, "supplier_a:MAT")
	var name, method, provider, from, review string
	require.NoError(t, pool.QueryRow(ctx, `SELECT name, translation_method, translation_provider, translated_from, review_status
		FROM attribute_translations WHERE attribute_id = $1 AND locale = 'kk'`, mat).Scan(&name, &method, &provider, &from, &review))
	require.Equal(t, []string{"[kk] Материал", "machine", "fake-mt", "ru", "unreviewed"}, []string{name, method, provider, from, review})

	again, err := st.MachineTranslate(ctx, mt, classifier.MTOptions{Source: "supplier_a"})
	require.NoError(t, err)
	require.Zero(t, again.Entities["category"].Candidates)

	// operator review queue: approve, edit, reject
	q, total, err := st.Translations(ctx, classifier.TranslationQuery{Entity: "attribute", Locale: "kk"})
	require.NoError(t, err)
	require.Equal(t, 5, total)
	require.NotNil(t, q[0].SourceText)
	require.NoError(t, st.ReviewTranslation(ctx, "attribute", mat, "kk", "edit", "Материалы", op))
	require.Equal(t, "manual", scalar[string](t, pool, `SELECT translation_method FROM attribute_translations WHERE attribute_id = $1 AND locale = 'kk'`, mat))
	require.Equal(t, "approved", scalar[string](t, pool, `SELECT review_status FROM attribute_translations WHERE attribute_id = $1 AND locale = 'kk'`, mat))
	g := id(t, pool, `SELECT id FROM attribute_groups WHERE code = 'supplier_a:main'`)
	require.NoError(t, st.ReviewTranslation(ctx, "group", g, "kk", "approve", "", op))
	require.NoError(t, st.ReviewTranslation(ctx, "category", catByExt(t, pool, "supplier_a", "K1"), "kk", "reject", "", op))
	_, total, err = st.Translations(ctx, classifier.TranslationQuery{Entity: "attribute", Locale: "kk"})
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.ErrorIs(t, st.ReviewTranslation(ctx, "attribute", attrID(t, pool, "supplier_a:WGT"), "en", "approve", "", op), classifier.ErrNotFound)

	// a machine CSV import never replaces the operator's text
	tr, err := st.ImportEntityTranslations(ctx, strings.NewReader("ref,name_kk\nsupplier_a:MAT,Басқа\nsupplier_a:VOL,Көлемі\n"), "attribute",
		classifier.TranslationImport{Locale: "kk", Method: "machine", Provider: "other-mt", Actor: op})
	require.NoError(t, err)
	require.Equal(t, 1, tr.Updated)
	require.Equal(t, 1, tr.Kept)
	require.Equal(t, "Материалы", scalar[string](t, pool, `SELECT name FROM attribute_translations WHERE attribute_id = $1 AND locale = 'kk'`, mat))
}

func TestAttrClassifier_CategoryBranchReview(t *testing.T) {
	pool := newDB(t)
	st := supplierWithTree(t, pool)
	ctx := context.Background()
	op := classifier.Actor{Type: "user", ID: "op"}
	h, k, k1 := catByExt(t, pool, "supplier_a", "H"), catByExt(t, pool, "supplier_a", "K"), catByExt(t, pool, "supplier_a", "K1")

	sum, err := st.ReviewSummary(ctx, h)
	require.NoError(t, err)
	require.Equal(t, 5, sum.Total)
	require.Equal(t, 5, sum.ByClass["unconfirmed"])
	require.Equal(t, 5, sum.MissingKK)

	n, err := st.ConfirmPlacement(ctx, k1, false, op) // one category
	require.NoError(t, err)
	require.Equal(t, 1, n)
	n, err = st.ConfirmPlacement(ctx, h, true, op) // the rest of the branch
	require.NoError(t, err)
	require.Equal(t, 4, n)
	require.Equal(t, "license_pending", scalar[string](t, pool, `SELECT data_class FROM category_data_classes WHERE category_id = $1`, k),
		"file source with unverified terms")

	n, err = st.RevokePlacement(ctx, k, true, op)
	require.NoError(t, err)
	require.Equal(t, 3, n, "K, K1, K2")
	require.Equal(t, "unconfirmed", scalar[string](t, pool, `SELECT data_class FROM category_data_classes WHERE category_id = $1`, k1))

	n, err = st.SetCategoryActive(ctx, k, true, false, op)
	require.NoError(t, err)
	require.Equal(t, 3, n)
	sum, err = st.ReviewSummary(ctx, h)
	require.NoError(t, err)
	require.Equal(t, 3, sum.Inactive)
	require.Equal(t, 2, sum.ByPlacement["confirmed"])

	unplaced, err := st.RevokePlacement(ctx, id(t, pool, `SELECT id FROM categories WHERE is_system LIMIT 1`), false, op)
	require.ErrorIs(t, err, classifier.ErrInvalidState)
	require.Zero(t, unplaced)
}

func TestAttrClassifier_ProductFiltersAndFacets(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	st := &classifier.Store{Pool: pool}
	ctx := context.Background()
	cat, err := st.ResolveCategory(ctx, "demo.phones.smartphones")
	require.NoError(t, err)
	run := func(qs string) classifier.ProductResult {
		t.Helper()
		v, err := url.ParseQuery(qs)
		require.NoError(t, err)
		fs, err := classifier.ParseProductFilters(v)
		require.NoError(t, err)
		res, err := st.Products(ctx, classifier.ProductQuery{CategoryID: cat, Filters: fs, Facets: true})
		require.NoError(t, err)
		return res
	}
	require.Equal(t, 2, run("").Total, "published products only")
	require.Equal(t, 1, run("f.demo.color=black").Total)
	require.Equal(t, 2, run("f.demo.color=black,gray").Total, "OR within an attribute")
	require.Equal(t, 0, run("f.demo.color=gray&b.demo.has_nfc=true").Total, "AND across attributes")
	require.Equal(t, 1, run("b.demo.has_nfc=false").Total)
	require.Equal(t, 1, run("min.demo.ram_size=6").Total)
	require.Equal(t, 1, run("min.demo.ram_size=6000&u.demo.ram_size=MB").Total, "filter value converted to the attribute unit")
	require.Equal(t, 1, run("min.demo.storage_size=200").Total, "variant values count")

	res := run("f.demo.color=black")
	facet := func(code string) classifier.Facet {
		for _, f := range res.Facets {
			if f.Code == code {
				return f
			}
		}
		t.Fatalf("facet %s not found", code)
		return classifier.Facet{}
	}
	color := facet("demo.color")
	require.True(t, color.Selected)
	require.Len(t, color.Values, 4, "disjunctive: own filter ignored")
	nfc := facet("demo.has_nfc")
	require.Equal(t, 1, *nfc.True)
	require.Equal(t, 0, *nfc.False, "other facets follow the color filter")
	storage := facet("demo.storage_size")
	require.Equal(t, "number", storage.Kind)
	require.EqualValues(t, 128, *storage.Min)
	require.EqualValues(t, 256, *storage.Max)

	for _, bad := range []string{"f.demo.color=purple-unicorn", "f.unknown=1", "b.demo.color=true", "min.demo.ram_size=1&u.demo.ram_size=kg"} {
		v, _ := url.ParseQuery(bad)
		fs, err := classifier.ParseProductFilters(v)
		require.NoError(t, err)
		_, err = st.Products(ctx, classifier.ProductQuery{CategoryID: cat, Filters: fs})
		require.ErrorIs(t, err, classifier.ErrInvalidFilter, bad)
	}
}

func TestAPI_AttributeEndpoints(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	api := newAPI(t, pool)

	code, card := api.get("/api/v1/categories/demo.phones.smartphones/attributes?lang=kk&options=true", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, card["groups"])
	require.NotEmpty(t, card["items"])
	require.Positive(t, card["required"])

	code, list := api.get("/api/v1/attributes?q=цвет&class=demo", "")
	require.Equal(t, http.StatusOK, code)
	require.Positive(t, list["total"])
	code, _ = api.get("/api/v1/attributes?class=bogus", "")
	require.Equal(t, http.StatusBadRequest, code)
	code, attr := api.get("/api/v1/attributes/demo.color", "")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "demo", attr["data_class"])
	require.NotEmpty(t, attr["options"])

	code, conv := api.get("/api/v1/units/convert?value=1.5&from=кг&to=g", "")
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 1500, conv["result"])
	code, _ = api.get("/api/v1/units/convert?value=1&from=kg&to=cm", "")
	require.Equal(t, http.StatusUnprocessableEntity, code, "different quantities")
	code, units := api.get("/api/v1/units?quantity=mass", "")
	require.Equal(t, http.StatusOK, code)
	require.Len(t, units["items"], 3)

	code, prods := api.get("/api/v1/products?category=demo.phones.smartphones&f.demo.color=black", "")
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 1, prods["total"])
	require.NotEmpty(t, prods["facets"])
	code, _ = api.get("/api/v1/products?category=demo.phones.smartphones&f.demo.color=nope", "")
	require.Equal(t, http.StatusBadRequest, code)
	code, filters := api.get("/api/v1/categories/demo.phones.smartphones/filters", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, filters["facets"])
	code, groups := api.get("/api/v1/attribute-groups?lang=en", "")
	require.Equal(t, http.StatusOK, code)
	require.NotEmpty(t, groups["items"])

	// admin: machine translation without provider → dry run only
	code, mt := api.postJSON("/api/v1/admin/translations/machine", bootstrap, `{"dry_run": true, "entities": ["category"], "include_demo": false}`)
	require.Equal(t, http.StatusOK, code)
	require.NotNil(t, mt["result"])
	code, _ = api.postJSON("/api/v1/admin/translations/machine", bootstrap, `{"entities": ["category"]}`)
	require.Equal(t, http.StatusServiceUnavailable, code)
	code, _ = api.postJSON("/api/v1/admin/translations/machine", "", `{"dry_run": true}`)
	require.Equal(t, http.StatusUnauthorized, code)

	// admin: synonym add + list, attribute mapping queue
	code, _ = api.postJSON("/api/v1/admin/synonyms", bootstrap, `{"entity": "attribute", "ref": "demo.color", "locale": "kk", "term": "Түс"}`)
	require.Equal(t, http.StatusCreated, code)
	code, _ = api.postJSON("/api/v1/admin/synonyms", bootstrap, `{"entity": "attribute", "ref": "demo.color", "locale": "kk", "term": "түс"}`)
	require.Equal(t, http.StatusConflict, code)
	code, syn := api.get("/api/v1/admin/synonyms?entity=attribute&locale=kk", bootstrap)
	require.Equal(t, http.StatusOK, code)
	require.EqualValues(t, 1, syn["total"])
	code, _ = api.get("/api/v1/admin/attribute-mappings", bootstrap)
	require.Equal(t, http.StatusOK, code)
	code, _ = api.get("/api/v1/admin/translations?entity=category&locale=kk", bootstrap)
	require.Equal(t, http.StatusOK, code)
}
