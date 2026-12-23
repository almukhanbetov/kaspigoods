package classifier

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func names(ru string) map[string]string { return map[string]string{"ru": ru} }

func codes(ns []Node) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Code
	}
	return out
}

func TestValidate_DuplicatesParentsCycles(t *testing.T) {
	in := []Node{
		{Code: "A", Names: names("Электроника"), Line: 1},
		{Code: "B", ParentCode: "A", Names: names("Телефоны"), Line: 2},
		{Code: "C", ParentCode: "B", Names: names("Смартфоны"), Line: 3},
		{Code: "C", ParentCode: "B", Names: names("Смартфоны"), Line: 4},  // identical duplicate → warning
		{Code: "B", ParentCode: "A", Names: names("Другое имя"), Line: 5}, // conflicting duplicate → error
		{Code: "S", ParentCode: "S", Names: names("Сам себе родитель"), Line: 6},
		{Code: "M", ParentCode: "NOPE", Names: names("Без родителя"), Line: 7},
		{Code: "X", ParentCode: "Z", Names: names("Цикл X"), Line: 8},
		{Code: "Y", ParentCode: "X", Names: names("Цикл Y"), Line: 9},
		{Code: "Z", ParentCode: "Y", Names: names("Цикл Z"), Line: 10},
		{Code: "W", ParentCode: "Z", Names: names("Потомок цикла"), Line: 11},
		{Code: "D", ParentCode: "A", Names: names("телефоны!"), Line: 12}, // same normalized name as sibling B
		{Code: "", Names: names("Без кода"), Line: 13},
		{Code: "N", Names: map[string]string{"de": "Nur Deutsch"}, Line: 14},
		{Code: "E", Names: map[string]string{"en": "English only"}, Line: 15},
	}
	out, is := Validate(in, ValidateOptions{})
	require.Equal(t, []string{"A", "E", "B", "D", "C"}, codes(out))
	bc := is.ByCode()
	require.Equal(t, 1, bc[IssueDuplicateIdentical])
	require.Equal(t, 1, bc[IssueDuplicateCode])
	require.Equal(t, 1, bc[IssueSelfParent])
	require.Equal(t, 1, bc[IssueParentNotFound])
	require.Equal(t, 3, bc[IssueCycle], "X, Y, Z are on the cycle")
	require.Equal(t, 1, bc[IssueParentRejected], "W hangs below the cycle")
	require.Equal(t, 1, bc[IssueDuplicateSibling])
	require.Equal(t, 1, bc[IssueEmptyCode])
	require.Equal(t, 1, bc[IssueNameMissing])
	require.Equal(t, 1, bc[IssueUnknownLocale])
	require.Equal(t, 1, bc[IssueNameRuMissing])

	byCode := map[string]Node{}
	for _, n := range out {
		byCode[n.Code] = n
	}
	require.Equal(t, 2, byCode["C"].Level)
	require.Equal(t, []string{"A", "B", "C"}, byCode["C"].PathCodes)
	require.False(t, byCode["A"].IsLeaf)
	require.True(t, byCode["C"].IsLeaf)
	require.Equal(t, "Телефоны", byCode["B"].Names["ru"], "first record of a duplicated code wins")
}

func TestValidate_KnownParentsAndDepth(t *testing.T) {
	known := map[string]KnownNode{"ROOT": {Level: 0, PathCodes: []string{"ROOT"}}}
	out, is := Validate([]Node{{Code: "K", ParentCode: "ROOT", Names: names("Ребёнок")}}, ValidateOptions{Known: known})
	require.Empty(t, is)
	require.Equal(t, 1, out[0].Level)
	require.Equal(t, []string{"ROOT", "K"}, out[0].PathCodes)

	var chain []Node
	for i := 0; i < 5; i++ {
		n := Node{Code: string(rune('a' + i)), Names: names("уровень " + string(rune('a'+i)))}
		if i > 0 {
			n.ParentCode = string(rune('a' + i - 1))
		}
		chain = append(chain, n)
	}
	out, is = Validate(chain, ValidateOptions{MaxDepth: 2})
	require.Len(t, out, 3)
	require.Equal(t, 1, is.ByCode()[IssueTooDeep])
	require.Equal(t, 1, is.ByCode()[IssueParentRejected])
}

func TestParse_JSON(t *testing.T) {
	nested := `{"categories": [
	  {"code": "1", "names": {"ru": "Дом", "kk": "Үй", "en": "Home"}, "children": [
	    {"id": 2, "name_ru": "Кухня", "name_en": "Kitchen", "sort_order": 5, "custom": "x"}
	  ]}
	]}`
	ns, is, err := Parse(FormatJSON, strings.NewReader(nested), ParseOptions{})
	require.NoError(t, err)
	require.Empty(t, is)
	require.Len(t, ns, 2)
	require.Equal(t, "Үй", ns[0].Names["kk"])
	require.Equal(t, "2", ns[1].Code)
	require.Equal(t, "1", ns[1].ParentCode, "parent from nesting")
	require.Equal(t, 5, ns[1].SortOrder)
	require.Equal(t, "x", ns[1].Extra["custom"])

	kaspi := `[{"code": "Master - Blenders", "title": "Блендеры"}]`
	ns, _, err = Parse(FormatKaspi, strings.NewReader(kaspi), ParseOptions{})
	require.NoError(t, err)
	require.Equal(t, "Master - Blenders", ns[0].Code)
	require.Equal(t, "Блендеры", ns[0].Names["ru"])

	_, _, err = Parse(FormatJSON, strings.NewReader(`{"x": 1}`), ParseOptions{})
	require.Error(t, err)
}

func TestParse_CSV(t *testing.T) {
	csv := "\ufeffcode;parent_code;name_ru;name_kk;name_en;sort_order\n" +
		"10;;Спорт;Спорт;Sports;1\n" +
		"11;10;Велосипеды;Велосипедтер;Bicycles;2\n\n"
	ns, _, err := Parse(FormatCSV, strings.NewReader(csv), ParseOptions{})
	require.NoError(t, err)
	require.Len(t, ns, 2)
	require.Equal(t, "10", ns[1].ParentCode)
	require.Equal(t, "Велосипедтер", ns[1].Names["kk"])
	require.Equal(t, 3, ns[1].Line)

	// path mode: ancestors without own rows get derived codes from the path
	paths := "id,path_ru,path_en\n" +
		"500,Дом > Кухня > Посуда,Home > Kitchen > Cookware\n" +
		"501,Дом > Кухня > Ножи,Home > Kitchen > Knives\n" +
		"400,Дом,Home\n"
	ns, _, err = Parse(FormatCSV, strings.NewReader(paths), ParseOptions{})
	require.NoError(t, err)
	out, is := Validate(ns, ValidateOptions{})
	require.Empty(t, is)
	require.Equal(t, []string{"400", "path:Дом > Кухня", "500", "501"}, codes(out))
	require.Equal(t, "Kitchen", out[1].Names["en"])
	require.Equal(t, true, out[1].Extra["derived_code"])
	require.Equal(t, "path:Дом > Кухня", out[2].ParentCode)

	_, _, err = Parse(FormatCSV, strings.NewReader("name\nX\n"), ParseOptions{})
	require.ErrorContains(t, err, "code column")
}

func TestParse_XML(t *testing.T) {
	generic := `<?xml version="1.0"?>
	<classifier><category code="A"><name lang="ru">Авто</name><name lang="en">Auto</name>
	  <category code="B" sort="3"><name lang="ru">Шины</name></category>
	</category></classifier>`
	ns, _, err := Parse(FormatXML, strings.NewReader(generic), ParseOptions{})
	require.NoError(t, err)
	require.Len(t, ns, 2)
	require.Equal(t, "Auto", ns[0].Names["en"])
	require.Equal(t, "A", ns[1].ParentCode)
	require.Equal(t, 3, ns[1].SortOrder)

	yml := `<yml_catalog><shop><categories>
	  <category id="1">Бытовая техника</category>
	  <category id="2" parentId="1">Пылесосы</category>
	</categories></shop></yml_catalog>`
	ns, _, err = Parse(FormatXML, strings.NewReader(yml), ParseOptions{})
	require.NoError(t, err)
	require.Equal(t, "Пылесосы", ns[1].Names["ru"])
	require.Equal(t, "1", ns[1].ParentCode)
}

func TestParse_XLSX(t *testing.T) {
	f := excelize.NewFile()
	rows := [][]any{{"Code", "Parent", "Name RU", "Name EN"}, {"T1", "", "Игрушки", "Toys"}, {"T2", "T1", "Конструкторы", "Construction sets"}}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, f.SetSheetRow("Sheet1", cell, &r))
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	ns, _, err := Parse(FormatXLSX, &buf, ParseOptions{})
	require.NoError(t, err)
	require.Len(t, ns, 2)
	require.Equal(t, "T1", ns[1].ParentCode)
	require.Equal(t, "Construction sets", ns[1].Names["en"])
}

func TestParse_GoogleTaxonomyMerge(t *testing.T) {
	en := "# Google_Product_Taxonomy_Version: 2021-09-21\n1 - Animals & Pet Supplies\n3237 - Animals & Pet Supplies > Live Animals\n"
	ru := "# Google_Product_Taxonomy_Version: 2021-09-21\n1 - Животные и товары для питомцев\n3237 - Животные и товары для питомцев > Живые животные\n"
	ns, is, err := ParseFiles(FormatGoogle, []InputFile{
		{Name: "taxonomy-with-ids.ru-RU.txt", R: strings.NewReader(ru)},
		{Name: "taxonomy-with-ids.en-US.txt", R: strings.NewReader(en)},
	}, ParseOptions{})
	require.NoError(t, err)
	require.Empty(t, is)
	require.Len(t, ns, 2)
	require.Equal(t, "1", ns[1].ParentCode)
	require.Equal(t, "Живые животные", ns[1].Names["ru"])
	require.Equal(t, "Live Animals", ns[1].Names["en"])
	require.Equal(t, "2021-09-21", ns[1].Extra["taxonomy_version"])

	bad := "1 - A\n2 - A > B > C\n"
	ns, _, err = ParseFiles(FormatGoogle, []InputFile{{Name: "taxonomy-with-ids.en-US.txt", R: strings.NewReader(bad)}}, ParseOptions{})
	require.NoError(t, err)
	_, is = Validate(ns, ValidateOptions{})
	require.Equal(t, 1, is.ByCode()[IssueParentNotFound], "missing parent path is reported, not guessed")
}

func TestText(t *testing.T) {
	require.Equal(t, "bytovaya-tekhnika", Slugify("Бытовая техника"))
	require.Equal(t, "uy-zhane-baq", Slugify("Үй және бақ"))
	require.Equal(t, "animals-and-pet-supplies", Slugify("Animals & Pet Supplies"))
	require.Equal(t, "category", Slugify("!!!"))
	require.Equal(t, "елки палки", NormalizeTitle("Ёлки и палки!"))
	require.Equal(t, "bags luggage", NormalizeTitle("Bags and Luggage"))
	f, err := DetectFormat("x/taxonomy-with-ids.ru-RU.txt")
	require.NoError(t, err)
	require.Equal(t, FormatGoogle, f)
}
