package classifier

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ParseAttributes reads an attribute classifier.
//
// JSON: {"category_source", "groups": [...], "attributes": [...], "bindings": [...]} or a flat array of
// attributes (Kaspi-like: {code, type, multiValued, mandatory, category}). An attribute may list its
// categories inline: "categories": ["267", {"category": "268", "required": true}].
//
// CSV / XLSX: one row per (category, attribute); columns category, code, name[_ru|_kk|_en], type, unit,
// multiple, required, filterable, variant, group, group_name[_ru|_kk|_en], values ("code=name|…"),
// values_<locale>, description_<locale>, sort_order. A row without category only defines the attribute.
func ParseAttributes(f Format, r io.Reader, opt ParseOptions) (AttributeSet, Issues, error) {
	opt = opt.withDefaults()
	switch f {
	case FormatJSON, FormatKaspi:
		return parseAttrJSON(r, opt)
	case FormatCSV:
		rows, err := readCSVRows(r)
		if err != nil {
			return AttributeSet{}, nil, err
		}
		return attrTable(rows, opt)
	case FormatXLSX:
		rows, err := readXLSXRows(r, opt.Sheet)
		if err != nil {
			return AttributeSet{}, nil, err
		}
		return attrTable(rows, opt)
	}
	return AttributeSet{}, nil, fmt.Errorf("attributes: unsupported format %q (json, csv, xlsx)", f)
}

// ParseAttributeFiles parses and concatenates several attribute files of one format.
func ParseAttributeFiles(f Format, files []InputFile, opt ParseOptions) (AttributeSet, Issues, error) {
	var all AttributeSet
	var issues Issues
	for _, file := range files {
		set, is, err := ParseAttributes(f, file.R, opt)
		if err != nil {
			return all, nil, fmt.Errorf("%s: %w", file.Name, err)
		}
		if all.CategorySource == "" {
			all.CategorySource = set.CategorySource
		} else if set.CategorySource != "" && set.CategorySource != all.CategorySource {
			return all, nil, fmt.Errorf("%s: category_source %q differs from %q", file.Name, set.CategorySource, all.CategorySource)
		}
		all.Groups = append(all.Groups, set.Groups...)
		all.Attributes = append(all.Attributes, set.Attributes...)
		all.Bindings = append(all.Bindings, set.Bindings...)
		issues = append(issues, is...)
	}
	return all, issues, nil
}

// ---------- tables ----------

func attrTable(rows [][]string, opt ParseOptions) (AttributeSet, Issues, error) {
	if len(rows) < 1 {
		return AttributeSet{}, nil, fmt.Errorf("attributes: empty table")
	}
	header := make([]string, len(rows[0]))
	for i, h := range rows[0] {
		header[i] = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
	}
	col := func(names ...string) int {
		for _, n := range names {
			for i, h := range header {
				if h == n {
					return i
				}
			}
		}
		return -1
	}
	iCode := col("code", "attribute", "attribute_code", "attr_code", "код")
	if iCode < 0 {
		return AttributeSet{}, nil, fmt.Errorf("attributes: column code (or attribute) is required")
	}
	iCat := col("category", "category_code", "external_category", "категория")
	iType := col("type", "data_type", "тип")
	iUnit := col("unit", "единица")
	iMulti := col("multiple", "multi", "multivalued", "is_multiple")
	iReq := col("required", "mandatory", "is_required", "обязательная")
	iFilt := col("filterable", "filter", "is_filterable")
	iVar := col("variant", "is_variant")
	iExcl := col("excluded", "is_excluded")
	iGroup := col("group", "group_code")
	iValues := col("values", "options")
	iSort := col("sort_order", "sort", "position")

	var set AttributeSet
	var issues Issues
	groups := map[string]int{}
	for n, row := range rows[1:] {
		line := n + 2
		get := func(i int) string {
			if i < 0 || i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		code := get(iCode)
		if code == "" && strings.Join(row, "") == "" {
			continue
		}
		a := ExtAttribute{Code: code, TypeRaw: get(iType), Unit: get(iUnit), Group: get(iGroup), Line: line,
			Names: map[string]string{}, Descriptions: map[string]string{}}
		if a.TypeRaw == "" {
			a.TypeRaw = "string"
		}
		a.Multiple, _ = parseBool(get(iMulti))
		a.SortOrder, _ = strconv.Atoi(get(iSort))
		valueNames := map[string]map[string]string{} // code → locale → name
		var valueOrder []string
		addValues := func(s, loc string) {
			for _, part := range strings.Split(s, "|") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				vc, vn := part, part
				if k := strings.Index(part, "="); k >= 0 {
					vc, vn = strings.TrimSpace(part[:k]), strings.TrimSpace(part[k+1:])
				}
				if _, ok := valueNames[vc]; !ok {
					valueNames[vc] = map[string]string{}
					valueOrder = append(valueOrder, vc)
				}
				if vn != "" {
					valueNames[vc][loc] = vn
				}
			}
		}
		addValues(get(iValues), opt.DefaultLocale)
		for i, h := range header {
			v := get(i)
			if v == "" {
				continue
			}
			switch {
			case h == "name" || h == "title" || h == "название":
				a.Names[opt.DefaultLocale] = v
			case strings.HasPrefix(h, "name_") && IsLocale(h[5:]):
				a.Names[h[5:]] = v
			case strings.HasPrefix(h, "description_") && IsLocale(h[12:]):
				a.Descriptions[h[12:]] = v
			case strings.HasPrefix(h, "values_") && IsLocale(h[7:]):
				addValues(v, h[7:])
			case strings.HasPrefix(h, "group_name_") && IsLocale(h[11:]), strings.HasPrefix(h, "group_") && IsLocale(h[6:]):
				if a.Group == "" {
					continue
				}
				loc := h[strings.LastIndex(h, "_")+1:]
				gi, ok := groups[a.Group]
				if !ok {
					gi = len(set.Groups)
					groups[a.Group] = gi
					set.Groups = append(set.Groups, ExtGroup{Code: a.Group, Names: map[string]string{}, SortOrder: gi})
				}
				if set.Groups[gi].Names[loc] == "" {
					set.Groups[gi].Names[loc] = v
				}
			}
		}
		if a.Group != "" {
			if _, ok := groups[a.Group]; !ok {
				groups[a.Group] = len(set.Groups)
				set.Groups = append(set.Groups, ExtGroup{Code: a.Group, Names: map[string]string{}, SortOrder: len(set.Groups)})
			}
		}
		for i, vc := range valueOrder {
			a.Values = append(a.Values, ExtValue{Code: vc, Names: valueNames[vc], SortOrder: i})
		}
		set.Attributes = append(set.Attributes, a)
		if cat := get(iCat); cat != "" {
			b := ExtBinding{Category: cat, Attribute: code, Line: line, SortOrder: a.SortOrder}
			b.Required, _ = parseBool(get(iReq))
			b.Variant, _ = parseBool(get(iVar))
			b.Excluded, _ = parseBool(get(iExcl))
			if v, ok := parseBool(get(iFilt)); ok {
				b.Filterable = &v
			}
			set.Bindings = append(set.Bindings, b)
		}
	}
	return set, issues, nil
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "y", "+", "да", "иә", "t":
		return true, true
	case "0", "false", "no", "n", "-", "нет", "жоқ", "f":
		return false, true
	}
	return false, false
}

// ---------- JSON ----------

func parseAttrJSON(r io.Reader, opt ParseOptions) (AttributeSet, Issues, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return AttributeSet{}, nil, fmt.Errorf("json: %w", err)
	}
	var set AttributeSet
	var items []any
	switch v := root.(type) {
	case []any:
		items = v
	case map[string]any:
		set.CategorySource = scalar(v["category_source"])
		for i, g := range asList(v["groups"]) {
			m, ok := g.(map[string]any)
			if !ok {
				continue
			}
			sortOrder := i
			if n, err := strconv.Atoi(scalar(m["sort_order"])); err == nil {
				sortOrder = n
			}
			set.Groups = append(set.Groups, ExtGroup{Code: scalar(first(m, "code", "id")), Names: jsonNames(m, opt.DefaultLocale), SortOrder: sortOrder})
		}
		items = asList(first(v, "attributes", "items", "data"))
		for i, b := range asList(v["bindings"]) {
			if m, ok := b.(map[string]any); ok {
				set.Bindings = append(set.Bindings, jsonBinding(m, scalar(first(m, "attribute", "attribute_code")), i+1))
			}
		}
	default:
		return set, nil, fmt.Errorf("json: expected an array or an object with \"attributes\"")
	}
	var issues Issues
	for i, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			issues = append(issues, Issue{Severity: Error, Code: IssueParse, Line: i + 1, Message: "attribute is not an object"})
			continue
		}
		a := ExtAttribute{Code: scalar(first(m, "code", "id", "attribute_code")), TypeRaw: scalar(first(m, "type", "data_type")),
			Unit: scalar(first(m, "unit", "unit_code")), Line: i + 1, Names: jsonNames(m, opt.DefaultLocale),
			Descriptions: jsonLocalized(m, "description", "descriptions", opt.DefaultLocale)}
		if a.TypeRaw == "" {
			a.TypeRaw = "string"
		}
		a.Multiple, _ = parseBool(scalar(first(m, "multiple", "multiValued", "multivalued", "is_multiple")))
		if n, err := strconv.Atoi(scalar(m["sort_order"])); err == nil {
			a.SortOrder = n
		}
		switch g := first(m, "group", "group_code").(type) {
		case map[string]any:
			a.Group = scalar(first(g, "code", "id"))
			set.Groups = append(set.Groups, ExtGroup{Code: a.Group, Names: jsonNames(g, opt.DefaultLocale)})
		default:
			a.Group = scalar(g)
			if gn, ok := m["group_names"].(map[string]any); ok && a.Group != "" {
				set.Groups = append(set.Groups, ExtGroup{Code: a.Group, Names: jsonNames(map[string]any{"names": gn}, opt.DefaultLocale)})
			}
		}
		for j, v := range asList(first(m, "values", "options")) {
			switch x := v.(type) {
			case map[string]any:
				a.Values = append(a.Values, ExtValue{Code: scalar(first(x, "code", "id", "value")), Names: jsonNames(x, opt.DefaultLocale), SortOrder: j})
			default:
				s := scalar(x)
				a.Values = append(a.Values, ExtValue{Code: s, Names: map[string]string{opt.DefaultLocale: s}, SortOrder: j})
			}
		}
		if ex, ok := m["extra"].(map[string]any); ok {
			a.Extra = ex
		}
		set.Attributes = append(set.Attributes, a)
		// inline bindings: "category" (flat Kaspi-like lists) or "categories": [...]
		if c := scalar(m["category"]); c != "" {
			set.Bindings = append(set.Bindings, jsonBinding(m, a.Code, i+1))
		}
		for _, c := range asList(m["categories"]) {
			switch x := c.(type) {
			case map[string]any:
				set.Bindings = append(set.Bindings, jsonBinding(x, a.Code, i+1))
			default:
				b := jsonBinding(m, a.Code, i+1)
				b.Category = scalar(x)
				set.Bindings = append(set.Bindings, b)
			}
		}
	}
	return set, issues, nil
}

func jsonBinding(m map[string]any, attr string, line int) ExtBinding {
	b := ExtBinding{Category: scalar(first(m, "category", "category_code")), Attribute: attr, Line: line}
	b.Required, _ = parseBool(scalar(first(m, "required", "mandatory", "is_required")))
	b.Variant, _ = parseBool(scalar(first(m, "variant", "is_variant")))
	b.Excluded, _ = parseBool(scalar(first(m, "excluded", "is_excluded")))
	if v, ok := parseBool(scalar(first(m, "filterable", "is_filterable"))); ok {
		b.Filterable = &v
	}
	if n, err := strconv.Atoi(scalar(m["sort_order"])); err == nil {
		b.SortOrder = n
	}
	return b
}

// jsonNames reads names{ru,kk,en} | name_<locale> | name | title.
func jsonNames(m map[string]any, defLocale string) map[string]string {
	out := jsonLocalized(m, "name", "names", defLocale)
	if len(out) == 0 {
		if t := scalar(m["title"]); t != "" {
			out[defLocale] = t
		}
	}
	return out
}

func jsonLocalized(m map[string]any, single, plural, defLocale string) map[string]string {
	out := map[string]string{}
	if ns, ok := m[plural].(map[string]any); ok {
		for k, v := range ns {
			if s := scalar(v); s != "" {
				out[strings.ToLower(k)] = s
			}
		}
	}
	for _, l := range Locales {
		if s := scalar(m[single+"_"+l]); s != "" {
			out[l] = s
		}
	}
	switch v := m[single].(type) {
	case map[string]any:
		for k, x := range v {
			if s := scalar(x); s != "" {
				out[strings.ToLower(k)] = s
			}
		}
	default:
		if s := scalar(v); s != "" && out[defLocale] == "" {
			out[defLocale] = s
		}
	}
	return out
}

func first(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func asList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}
