package classifier

import (
	"fmt"
	"reflect"
	"strings"
)

// AttributeSet is the attribute classifier of one source: groups, attributes (with enum values)
// and their bindings to categories of a category classifier.
type AttributeSet struct {
	// CategorySource is the data source whose external_categories the bindings refer to
	// (default: the attribute source itself).
	CategorySource string         `json:"category_source,omitempty"`
	Groups         []ExtGroup     `json:"groups,omitempty"`
	Attributes     []ExtAttribute `json:"attributes"`
	Bindings       []ExtBinding   `json:"bindings,omitempty"`
}

// ExtGroup is an attribute group of the source.
type ExtGroup struct {
	Code      string            `json:"code"`
	Names     map[string]string `json:"names,omitempty"`
	SortOrder int               `json:"sort_order,omitempty"`
}

// ExtAttribute is an attribute of an external source as read from it.
type ExtAttribute struct {
	Code         string            `json:"code"`
	Names        map[string]string `json:"names,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Group        string            `json:"group,omitempty"`
	TypeRaw      string            `json:"type"`
	Multiple     bool              `json:"multiple,omitempty"`
	Unit         string            `json:"unit,omitempty"`
	SortOrder    int               `json:"sort_order,omitempty"`
	Values       []ExtValue        `json:"values,omitempty"`
	Extra        map[string]any    `json:"extra,omitempty"`
	Line         int               `json:"-"`

	// DataType is the KASPIGOODS type computed by ValidateAttributes.
	DataType string `json:"-"`
	// RawRecordID links to an already stored raw_import_records row (Kaspi staging).
	RawRecordID int64 `json:"-"`
}

// ExtValue is a value of an enum attribute of the source.
type ExtValue struct {
	Code      string            `json:"code"`
	Names     map[string]string `json:"names,omitempty"`
	SortOrder int               `json:"sort_order,omitempty"`
}

// ExtBinding says that an attribute applies to an external category.
type ExtBinding struct {
	Category   string `json:"category"`
	Attribute  string `json:"attribute"`
	Required   bool   `json:"required,omitempty"`
	Filterable *bool  `json:"filterable,omitempty"`
	Variant    bool   `json:"variant,omitempty"`
	Excluded   bool   `json:"excluded,omitempty"`
	SortOrder  int    `json:"sort_order,omitempty"`
	Line       int    `json:"-"`
}

// Attribute issue codes.
const (
	IssueAttrTypeUnknown       = "ATTR_TYPE_UNKNOWN"
	IssueAttrDuplicateConflict = "ATTR_DUPLICATE_CONFLICT"
	IssueAttrDuplicate         = "ATTR_DUPLICATE_IDENTICAL"
	IssueAttrNameMissing       = "ATTR_NAME_MISSING"
	IssueUnitNotApplicable     = "UNIT_NOT_APPLICABLE"
	IssueUnitUnresolved        = "UNIT_UNRESOLVED"
	IssueValuesNotApplicable   = "VALUES_NOT_APPLICABLE"
	IssueValueDuplicate        = "VALUE_DUPLICATE_CODE"
	IssueValueEmptyCode        = "VALUE_EMPTY_CODE"
	IssueGroupUnknown          = "GROUP_UNKNOWN"
	IssueGroupDuplicate        = "GROUP_DUPLICATE_CODE"
	IssueBindingAttrUnknown    = "BINDING_ATTRIBUTE_UNKNOWN"
	IssueBindingCategory       = "BINDING_CATEGORY_NOT_FOUND"
	IssueBindingDuplicate      = "BINDING_DUPLICATE"
	IssueBindingInvalid        = "BINDING_INVALID"
	IssueAttrAmbiguous         = "ATTR_MAPPING_NEEDS_REVIEW"
)

// typeAliases maps source type names (Kaspi, marketplaces, suppliers, files) to KASPIGOODS data types.
var typeAliases = map[string]string{
	"string": "string", "str": "string", "text": "string", "textarea": "string", "varchar": "string", "строка": "string", "текст": "string",
	"integer": "integer", "int": "integer", "long": "integer", "целое": "integer",
	"number": "decimal", "decimal": "decimal", "float": "decimal", "double": "decimal", "numeric": "decimal", "число": "decimal",
	"boolean": "boolean", "bool": "boolean", "flag": "boolean", "логический": "boolean", "да/нет": "boolean",
	"enum": "enum", "select": "enum", "list": "enum", "dictionary": "enum", "option": "enum", "справочник": "enum", "список": "enum",
	"multi_enum": "multi_enum", "multienum": "multi_enum", "multiselect": "multi_enum", "multi_select": "multi_enum",
	"date": "date", "дата": "date",
	"range": "range", "numrange": "range", "диапазон": "range",
}

// MapAttributeType converts a source type to a KASPIGOODS data type. Kaspi: number → decimal,
// enum + multiValued → multi_enum. ok is false for unknown types.
func MapAttributeType(raw string, multiple bool) (dataType string, ok bool) {
	dt, ok := typeAliases[strings.ToLower(strings.TrimSpace(raw))]
	if !ok {
		return "", false
	}
	if dt == "enum" && multiple {
		dt = "multi_enum"
	}
	return dt, true
}

func isNumericType(dt string) bool { return dt == "integer" || dt == "decimal" || dt == "range" }
func isEnumType(dt string) bool    { return dt == "enum" || dt == "multi_enum" }

// ValidateAttributes checks an attribute set: types, duplicates, values, groups and bindings.
// It returns the accepted set; invalid attributes and bindings are dropped with error issues,
// recoverable problems (unit on a text attribute, unknown group) produce warnings.
func ValidateAttributes(in AttributeSet) (AttributeSet, Issues) {
	var issues Issues
	add := func(sev Severity, code, ext string, line int, format string, args ...any) {
		issues = append(issues, Issue{Severity: sev, Code: code, ExternalCode: ext, Line: line, Message: fmt.Sprintf(format, args...)})
	}
	out := AttributeSet{CategorySource: in.CategorySource}

	groups := map[string]bool{}
	for _, g := range in.Groups {
		g.Code = strings.TrimSpace(g.Code)
		if g.Code == "" {
			add(Error, IssueEmptyCode, "", 0, "group without code")
			continue
		}
		if groups[g.Code] {
			add(Warning, IssueGroupDuplicate, g.Code, 0, "group %q is listed twice; the first definition is used", g.Code)
			continue
		}
		groups[g.Code] = true
		g.Names = cleanNames(g.Names)
		out.Groups = append(out.Groups, g)
	}

	index := map[string]int{}
	for _, a := range in.Attributes {
		a.Code = strings.TrimSpace(a.Code)
		if a.Code == "" {
			add(Error, IssueEmptyCode, "", a.Line, "attribute without code")
			continue
		}
		dt, ok := MapAttributeType(a.TypeRaw, a.Multiple)
		if !ok {
			add(Error, IssueAttrTypeUnknown, a.Code, a.Line, "unknown attribute type %q", a.TypeRaw)
			continue
		}
		a.DataType = dt
		if dt == "multi_enum" {
			a.Multiple = true
		}
		a.Names = cleanNames(a.Names)
		a.Descriptions = cleanNames(a.Descriptions)
		for l := range a.Names {
			if !IsLocale(l) {
				add(Warning, IssueUnknownLocale, a.Code, a.Line, "locale %q is not supported and is ignored", l)
				delete(a.Names, l)
			}
		}
		if len(a.Names) == 0 && (a.Extra == nil || a.Extra["derived_code_label"] == nil) {
			add(Warning, IssueAttrNameMissing, a.Code, a.Line, "attribute has no name; it is shown by code until an operator adds one")
		}
		a.Unit = strings.TrimSpace(a.Unit)
		if a.Unit != "" && !isNumericType(dt) {
			add(Warning, IssueUnitNotApplicable, a.Code, a.Line, "unit %q ignored: type %s has no unit", a.Unit, dt)
			a.Unit = ""
		}
		if len(a.Values) > 0 && !isEnumType(dt) {
			add(Warning, IssueValuesNotApplicable, a.Code, a.Line, "%d value(s) ignored: type %s is not a reference type", len(a.Values), dt)
			a.Values = nil
		}
		a.Values = validateValues(a, add)
		if a.Group != "" && !groups[a.Group] {
			// group referenced but not described: keep it as a code-only group
			add(Warning, IssueGroupUnknown, a.Code, a.Line, "group %q is not described; created without names", a.Group)
			groups[a.Group] = true
			out.Groups = append(out.Groups, ExtGroup{Code: a.Group})
		}
		if i, dup := index[a.Code]; dup {
			prev := out.Attributes[i]
			if sameAttribute(prev, a) {
				add(Warning, IssueAttrDuplicate, a.Code, a.Line, "attribute %q repeated with the same definition", a.Code)
			} else {
				add(Error, IssueAttrDuplicateConflict, a.Code, a.Line,
					"attribute %q repeated with a different definition (type %s/%s); the first definition is kept",
					a.Code, prev.DataType, a.DataType)
			}
			// merge values listed in later occurrences (flat lists repeat attributes per category)
			if sameAttribute(prev, a) || prev.DataType == a.DataType {
				out.Attributes[i].Values = mergeValues(prev.Values, a.Values)
			}
			continue
		}
		index[a.Code] = len(out.Attributes)
		out.Attributes = append(out.Attributes, a)
	}

	seen := map[string]bool{}
	for _, b := range in.Bindings {
		b.Category, b.Attribute = strings.TrimSpace(b.Category), strings.TrimSpace(b.Attribute)
		if b.Category == "" || b.Attribute == "" {
			add(Error, IssueBindingInvalid, b.Attribute, b.Line, "binding needs category and attribute")
			continue
		}
		i, ok := index[b.Attribute]
		if !ok {
			add(Error, IssueBindingAttrUnknown, b.Attribute, b.Line, "binding to category %q refers to unknown attribute %q", b.Category, b.Attribute)
			continue
		}
		if b.Excluded && b.Required {
			add(Warning, IssueBindingInvalid, b.Attribute, b.Line, "excluded attribute cannot be required; required ignored")
			b.Required = false
		}
		if b.Variant && out.Attributes[i].Multiple {
			add(Warning, IssueBindingInvalid, b.Attribute, b.Line, "multiple-valued attribute cannot be a variant axis; variant ignored")
			b.Variant = false
		}
		key := b.Category + "\x00" + b.Attribute
		if seen[key] {
			add(Warning, IssueBindingDuplicate, b.Attribute, b.Line, "attribute %q bound to category %q twice; the first binding is used", b.Attribute, b.Category)
			continue
		}
		seen[key] = true
		out.Bindings = append(out.Bindings, b)
	}
	return out, issues
}

func validateValues(a ExtAttribute, add func(Severity, string, string, int, string, ...any)) []ExtValue {
	if len(a.Values) == 0 {
		return nil
	}
	out := make([]ExtValue, 0, len(a.Values))
	seen := map[string]bool{}
	for i, v := range a.Values {
		v.Code = strings.TrimSpace(v.Code)
		v.Names = cleanNames(v.Names)
		if v.Code == "" {
			if n := nameFor(v.Names, "ru", "en", "kk"); n != "" {
				v.Code = n // values without a code are identified by their name
			} else {
				add(Warning, IssueValueEmptyCode, a.Code, a.Line, "value #%d without code and name ignored", i+1)
				continue
			}
		}
		if seen[v.Code] {
			add(Warning, IssueValueDuplicate, a.Code, a.Line, "value %q repeated; the first is used", v.Code)
			continue
		}
		seen[v.Code] = true
		if v.SortOrder == 0 {
			v.SortOrder = i
		}
		out = append(out, v)
	}
	return out
}

func mergeValues(a, b []ExtValue) []ExtValue {
	seen := map[string]bool{}
	for _, v := range a {
		seen[v.Code] = true
	}
	for _, v := range b {
		if !seen[v.Code] {
			seen[v.Code] = true
			a = append(a, v)
		}
	}
	return a
}

func sameAttribute(a, b ExtAttribute) bool {
	return a.DataType == b.DataType && a.Multiple == b.Multiple && a.Unit == b.Unit && a.Group == b.Group &&
		reflect.DeepEqual(a.Names, b.Names)
}

func cleanNames(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		k = strings.ToLower(strings.TrimSpace(k))
		if v = strings.TrimSpace(v); k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

// KaspiCodeParts splits a Kaspi attribute code «<Category>*<Group>.<category>*<label>» into the parts
// that can be derived from it. They are marked derived: Kaspi publishes no attribute names.
func KaspiCodeParts(code string) (group, label string) {
	parts := strings.Split(code, "*")
	if len(parts) < 2 {
		return "", ""
	}
	label = strings.TrimSpace(parts[len(parts)-1])
	if len(parts) >= 3 {
		g := parts[len(parts)-2]
		if i := strings.Index(g, "."); i > 0 {
			g = g[:i]
		}
		group = strings.TrimSpace(g)
	}
	return group, label
}
