package classifier

import (
	"net/url"
	"strings"
	"testing"
)

func TestMapAttributeType(t *testing.T) {
	cases := []struct {
		raw   string
		multi bool
		want  string
		ok    bool
	}{
		{"number", false, "decimal", true}, // Kaspi
		{"enum", true, "multi_enum", true}, // Kaspi multiValued
		{"Select", false, "enum", true},
		{"строка", false, "string", true},
		{"bool", false, "boolean", true},
		{"hologram", false, "", false},
	}
	for _, c := range cases {
		got, ok := MapAttributeType(c.raw, c.multi)
		if got != c.want || ok != c.ok {
			t.Errorf("MapAttributeType(%q, %v) = %q, %v; want %q, %v", c.raw, c.multi, got, ok, c.want, c.ok)
		}
	}
}

func TestKaspiCodeParts(t *testing.T) {
	g, l := KaspiCodeParts("Exercise notebooks*Obsie harakteristiki.exercise notebooks*cover")
	if g != "Obsie harakteristiki" || l != "cover" {
		t.Fatalf("got %q, %q", g, l)
	}
	if g, l := KaspiCodeParts("plain"); g != "" || l != "" {
		t.Fatalf("plain code must give nothing, got %q %q", g, l)
	}
}

func TestParseAttributesCSV(t *testing.T) {
	csv := "category;code;name_ru;name_kk;type;unit;multiple;required;group;group_name_ru;values;values_kk\n" +
		"10;color;Цвет;Түсі;enum;;нет;да;main;Основные;black=Чёрный|white=Белый;black=Қара\n" +
		"11;color;Цвет;Түсі;enum;;нет;нет;main;Основные;black=Чёрный|red=Красный;\n" +
		";weight;Вес;;number;кг;;;;;;\n"
	set, issues, err := ParseAttributes(FormatCSV, strings.NewReader(csv), ParseOptions{})
	if err != nil || len(issues) > 0 {
		t.Fatal(err, issues)
	}
	if len(set.Attributes) != 3 || len(set.Bindings) != 2 || len(set.Groups) != 1 {
		t.Fatalf("attributes %d, bindings %d, groups %d", len(set.Attributes), len(set.Bindings), len(set.Groups))
	}
	if !set.Bindings[0].Required || set.Bindings[1].Required {
		t.Fatal("required flags per row")
	}
	if set.Attributes[0].Values[0].Names["kk"] != "Қара" || set.Groups[0].Names["ru"] != "Основные" {
		t.Fatalf("localized values/groups: %+v %+v", set.Attributes[0].Values, set.Groups)
	}
	acc, vi := ValidateAttributes(set)
	if len(acc.Attributes) != 2 {
		t.Fatalf("color repeated per category must merge: %d", len(acc.Attributes))
	}
	if len(acc.Attributes[0].Values) != 3 {
		t.Fatalf("values of repeated rows are merged: %+v", acc.Attributes[0].Values)
	}
	if acc.Attributes[1].DataType != "decimal" || acc.Attributes[1].Unit != "кг" {
		t.Fatalf("weight: %+v", acc.Attributes[1])
	}
	if vi.ByCode()[IssueAttrDuplicate] != 1 && vi.ByCode()[IssueAttrDuplicateConflict] != 1 {
		t.Fatalf("issues: %+v", vi)
	}
}

func TestValidateAttributes(t *testing.T) {
	f := true
	set := AttributeSet{
		Attributes: []ExtAttribute{
			{Code: "a", TypeRaw: "string", Unit: "kg", Values: []ExtValue{{Code: "x"}}, Names: map[string]string{"ru": "А", "de": "A"}},
			{Code: "b", TypeRaw: "enum", Multiple: true, Values: []ExtValue{{Code: "x"}, {Code: "x"}, {Names: map[string]string{"ru": "Без кода"}}}},
			{Code: "", TypeRaw: "string"},
		},
		Bindings: []ExtBinding{
			{Category: "1", Attribute: "b", Variant: true, Filterable: &f},
			{Category: "1", Attribute: "b"},
			{Category: "1", Attribute: "zzz"},
			{Category: "1", Attribute: "a", Required: true, Excluded: true},
		},
	}
	acc, is := ValidateAttributes(set)
	c := is.ByCode()
	for _, code := range []string{IssueUnitNotApplicable, IssueValuesNotApplicable, IssueUnknownLocale, IssueValueDuplicate,
		IssueEmptyCode, IssueBindingDuplicate, IssueBindingAttrUnknown, IssueBindingInvalid} {
		if c[code] == 0 {
			t.Errorf("expected issue %s, got %v", code, c)
		}
	}
	if acc.Attributes[1].DataType != "multi_enum" || len(acc.Attributes[1].Values) != 2 || acc.Attributes[1].Values[1].Code != "Без кода" {
		t.Fatalf("b: %+v", acc.Attributes[1])
	}
	if acc.Bindings[0].Variant {
		t.Fatal("multi-valued attribute cannot be a variant axis")
	}
	if len(acc.Bindings) != 2 || acc.Bindings[1].Required {
		t.Fatalf("bindings: %+v", acc.Bindings)
	}
}

func TestParseAttributesJSONFlatKaspiLike(t *testing.T) {
	doc := `[{"code": "c*g.x*size", "type": "enum", "multiValued": true, "mandatory": true, "category": "Master - X",
	          "values": [{"code": "S", "name": "S"}]}]`
	set, _, err := ParseAttributes(FormatJSON, strings.NewReader(doc), ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !set.Attributes[0].Multiple || len(set.Bindings) != 1 || !set.Bindings[0].Required || set.Bindings[0].Category != "Master - X" {
		t.Fatalf("%+v", set)
	}
	if set.Attributes[0].Values[0].Names["ru"] != "S" {
		t.Fatalf("value names: %+v", set.Attributes[0].Values)
	}
}

func TestParseProductFilters(t *testing.T) {
	v, _ := url.ParseQuery("f.demo.color=black,white&f.demo.color=red&b.demo.has_nfc=true&min.demo.ram_size=4,5&max.demo.ram_size=8&u.demo.ram_size=gb&s.model=pro&page=2")
	fs, err := ParseProductFilters(v)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]AttrFilter{}
	for _, f := range fs {
		by[f.Code] = f
	}
	if len(by["demo.color"].Options) != 3 || by["demo.has_nfc"].Bool == nil || !*by["demo.has_nfc"].Bool {
		t.Fatalf("%+v", fs)
	}
	if *by["demo.ram_size"].Min != 4.5 || *by["demo.ram_size"].Max != 8 || by["demo.ram_size"].Unit != "gb" || by["model"].Text != "pro" {
		t.Fatalf("%+v", by["demo.ram_size"])
	}
	if _, ok := by["page"]; ok {
		t.Fatal("non-filter parameters are ignored")
	}
	v, _ = url.ParseQuery("b.x=maybe")
	if _, err := ParseProductFilters(v); err == nil {
		t.Fatal("invalid boolean must fail")
	}
}
