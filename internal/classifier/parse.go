package classifier

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Format of a classifier source.
type Format string

const (
	FormatJSON   Format = "json"
	FormatCSV    Format = "csv"
	FormatXML    Format = "xml"
	FormatXLSX   Format = "xlsx"
	FormatGoogle Format = "google" // Google Product Taxonomy "taxonomy-with-ids.<locale>.txt"
	FormatKaspi  Format = "kaspi"  // Kaspi API response [{code, title}]
)

// ParseOptions configures parsers.
type ParseOptions struct {
	// DefaultLocale is used for unlabelled name columns ("name", "title", element text). Default "ru".
	DefaultLocale string
	// PathSeparator separates segments in path columns. Default " > ".
	PathSeparator string
	// Sheet selects the XLSX sheet (default: first).
	Sheet string
}

func (o ParseOptions) withDefaults() ParseOptions {
	if o.DefaultLocale == "" {
		o.DefaultLocale = "ru"
	}
	if o.PathSeparator == "" {
		o.PathSeparator = ">"
	}
	return o
}

// DetectFormat guesses the format from a file name.
func DetectFormat(name string) (Format, error) {
	base := strings.ToLower(filepath.Base(name))
	switch {
	case strings.HasPrefix(base, "taxonomy-with-ids"):
		return FormatGoogle, nil
	case strings.HasSuffix(base, ".json"):
		return FormatJSON, nil
	case strings.HasSuffix(base, ".csv"), strings.HasSuffix(base, ".tsv"):
		return FormatCSV, nil
	case strings.HasSuffix(base, ".xml"), strings.HasSuffix(base, ".yml"):
		return FormatXML, nil
	case strings.HasSuffix(base, ".xlsx"):
		return FormatXLSX, nil
	}
	return "", fmt.Errorf("cannot detect format of %q: use json, csv, xml, xlsx, google or kaspi", name)
}

// Parse reads nodes in the given format. Structural problems of single records are returned as issues;
// an error means the input as a whole is unreadable.
func Parse(f Format, r io.Reader, opt ParseOptions) ([]Node, Issues, error) {
	opt = opt.withDefaults()
	switch f {
	case FormatJSON, FormatKaspi:
		return parseJSON(r, opt)
	case FormatCSV:
		return parseCSV(r, opt)
	case FormatXLSX:
		return parseXLSX(r, opt)
	case FormatXML:
		return parseXML(r, opt)
	case FormatGoogle:
		return ParseGoogleTaxonomy(map[string]io.Reader{opt.DefaultLocale: r})
	}
	return nil, nil, fmt.Errorf("unsupported format %q", f)
}

// ---------- field aliases ----------

func fieldKind(key, defLocale string) (kind, locale string) {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.NewReplacer("-", "_", " ", "_").Replace(k)
	switch k {
	case "code", "id", "category_id", "category_code", "external_code", "external_id", "код":
		return "code", ""
	case "parent", "parent_code", "parent_id", "parentid", "parentcode", "код_родителя":
		return "parent", ""
	case "sort", "sort_order", "position", "order":
		return "sort", ""
	case "name", "title", "название", "наименование":
		return "name", defLocale
	case "path", "full_path", "путь":
		return "path", defLocale
	}
	for _, l := range Locales {
		switch k {
		case l, "name_" + l, "title_" + l, "name" + l:
			return "name", l
		case "path_" + l:
			return "path", l
		}
	}
	return "extra", ""
}

// ---------- tables (CSV, XLSX) ----------

type pathRow struct {
	code  string
	paths map[string][]string
	sort  int
	extra map[string]any
	line  int
}

func tableToNodes(header []string, rows [][]string, firstLine int, opt ParseOptions) ([]Node, Issues, error) {
	type col struct{ kind, locale, name string }
	cols := make([]col, len(header))
	hasCode, hasPath := false, false
	for i, h := range header {
		k, l := fieldKind(h, opt.DefaultLocale)
		cols[i] = col{k, l, strings.TrimSpace(h)}
		hasCode = hasCode || k == "code"
		hasPath = hasPath || k == "path"
	}
	if !hasCode && !hasPath {
		return nil, nil, errors.New("table needs a code column (code/id) or a path column (path, path_ru, ...)")
	}
	var nodes []Node
	var prows []pathRow
	var issues Issues
	for ri, row := range rows {
		line := firstLine + ri
		empty := true
		for _, v := range row {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		// default order = position in the source; an explicit sort column overrides it
		n := Node{Names: map[string]string{}, Line: line, SortOrder: line}
		pr := pathRow{paths: map[string][]string{}, line: line, sort: line}
		for i, v := range row {
			if i >= len(cols) {
				break
			}
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			c := cols[i]
			switch c.kind {
			case "code":
				n.Code, pr.code = v, v
			case "parent":
				n.ParentCode = v
			case "name":
				n.Names[c.locale] = v
			case "path":
				pr.paths[c.locale] = splitPath(v, opt.PathSeparator)
			case "sort":
				s, err := strconv.Atoi(v)
				if err != nil {
					issues = append(issues, Issue{Severity: Warning, Code: IssueParse, Line: line, Message: fmt.Sprintf("sort %q is not an integer", v)})
				}
				n.SortOrder, pr.sort = s, s
			default:
				if n.Extra == nil {
					n.Extra = map[string]any{}
				}
				n.Extra[c.name] = v
			}
		}
		pr.extra = n.Extra
		if hasPath && len(pr.paths) > 0 {
			prows = append(prows, pr)
		} else {
			nodes = append(nodes, n)
		}
	}
	nodes = append(nodes, fromPaths(prows, opt.DefaultLocale)...)
	return nodes, issues, nil
}

func splitPath(s, sep string) []string {
	parts := strings.Split(s, sep)
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// fromPaths builds a tree from full paths ("A > B > C"). Every prefix becomes a node.
// Prefixes without their own row get a derived code "path:<A > B>" (marked extra.derived_code = true):
// the code is computed from the source path, not invented.
func fromPaths(rows []pathRow, defLocale string) []Node {
	if len(rows) == 0 {
		return nil
	}
	primary := func(r pathRow) (string, []string) {
		for _, l := range append([]string{defLocale}, Locales...) {
			if p := r.paths[l]; len(p) > 0 {
				return l, p
			}
		}
		return "", nil
	}
	key := func(p []string) string {
		ks := make([]string, len(p))
		for i, s := range p {
			ks[i] = NormalizeTitle(s)
		}
		return strings.Join(ks, "\x1f")
	}
	explicit := map[string]string{}
	for _, r := range rows {
		if _, p := primary(r); r.code != "" && len(p) > 0 {
			explicit[key(p)] = r.code
		}
	}
	byKey := map[string]*Node{}
	var order []string
	for _, r := range rows {
		pl, p := primary(r)
		parent := ""
		for i := range p {
			k := key(p[:i+1])
			n, ok := byKey[k]
			if !ok {
				code := explicit[k]
				n = &Node{Code: code, ParentCode: parent, Names: map[string]string{}, Line: r.line}
				if code == "" {
					n.Code = "path:" + strings.Join(p[:i+1], " > ")
					n.Extra = map[string]any{"derived_code": true}
				}
				byKey[k] = n
				order = append(order, k)
			}
			for l, lp := range r.paths {
				if len(lp) == len(p) && n.Names[l] == "" {
					n.Names[l] = lp[i]
				}
			}
			if n.Names[pl] == "" {
				n.Names[pl] = p[i]
			}
			if i == len(p)-1 {
				n.SortOrder, n.Line = r.sort, r.line
				for k, v := range r.extra {
					if n.Extra == nil {
						n.Extra = map[string]any{}
					}
					n.Extra[k] = v
				}
			}
			parent = n.Code
		}
	}
	out := make([]Node, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

func parseCSV(r io.Reader, opt ParseOptions) ([]Node, Issues, error) {
	all, err := readCSVRows(r)
	if err != nil {
		return nil, nil, err
	}
	return tableToNodes(all[0], all[1:], 2, opt)
}

// readCSVRows reads a CSV/TSV file (delimiter detected from the header line: comma, semicolon or tab; BOM removed).
func readCSVRows(r io.Reader) ([][]string, error) {
	br := bufio.NewReader(r)
	head, _ := br.Peek(4096)
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	first := string(head)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	delim := ','
	best := strings.Count(first, ",")
	for _, d := range []rune{';', '\t'} {
		if c := strings.Count(first, string(d)); c > best {
			delim, best = d, c
		}
	}
	if bom, _ := br.Peek(3); bytes.Equal(bom, []byte("\xef\xbb\xbf")) {
		_, _ = br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	all, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("csv: %w", err)
	}
	if len(all) == 0 {
		return nil, errors.New("csv: empty file")
	}
	return all, nil
}

func parseXLSX(r io.Reader, opt ParseOptions) ([]Node, Issues, error) {
	rows, err := readXLSXRows(r, opt.Sheet)
	if err != nil {
		return nil, nil, err
	}
	return tableToNodes(rows[0], rows[1:], 2, opt)
}

// readXLSXRows reads one sheet (default: the first) of an XLSX workbook.
func readXLSXRows(r io.Reader, sheet string) ([][]string, error) {
	f, err := excelize.OpenReader(r)
	if err != nil {
		return nil, fmt.Errorf("xlsx: %w", err)
	}
	defer f.Close()
	if sheet == "" {
		sheet = f.GetSheetName(0)
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("xlsx sheet %q: %w", sheet, err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("xlsx sheet %q is empty", sheet)
	}
	return rows, nil
}

// ---------- JSON ----------

// parseJSON accepts an array of categories or an object with "categories"/"items"/"data".
// A category: {code|id, parent_code|parent_id|parentId, names{ru,kk,en} | name_ru… | name | title, sort_order, children[]}.
// Kaspi API responses ([{code, title}]) are a special case.
func parseJSON(r io.Reader, opt ParseOptions) ([]Node, Issues, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, nil, fmt.Errorf("json: %w", err)
	}
	if obj, ok := root.(map[string]any); ok {
		for _, k := range []string{"categories", "items", "data"} {
			if v, ok := obj[k]; ok {
				root = v
				break
			}
		}
	}
	arr, ok := root.([]any)
	if !ok {
		return nil, nil, errors.New("json: expected an array of categories (or {\"categories\": [...]})")
	}
	var nodes []Node
	var issues Issues
	seq := 0
	var walk func(items []any, parent string)
	walk = func(items []any, parent string) {
		for _, it := range items {
			seq++
			obj, ok := it.(map[string]any)
			if !ok {
				issues = append(issues, Issue{Severity: Error, Code: IssueParse, Line: seq, Message: "array element is not an object"})
				continue
			}
			n := Node{Names: map[string]string{}, ParentCode: parent, Line: seq, SortOrder: seq}
			var children []any
			for k, v := range obj {
				if k == "children" || k == "subcategories" {
					children, _ = v.([]any)
					continue
				}
				if k == "names" || k == "titles" {
					if m, ok := v.(map[string]any); ok {
						for l, s := range m {
							n.Names[l] = scalar(s)
						}
					}
					continue
				}
				kind, loc := fieldKind(k, opt.DefaultLocale)
				switch kind {
				case "code":
					n.Code = scalar(v)
				case "parent":
					if p := scalar(v); p != "" {
						n.ParentCode = p
					}
				case "name":
					n.Names[loc] = scalar(v)
				case "sort":
					n.SortOrder, _ = strconv.Atoi(scalar(v))
				default:
					if n.Extra == nil {
						n.Extra = map[string]any{}
					}
					n.Extra[k] = v
				}
			}
			nodes = append(nodes, n)
			if len(children) > 0 {
				walk(children, n.Code)
			}
		}
	}
	walk(arr, "")
	return nodes, issues, nil
}

func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// ---------- XML ----------

// parseXML reads <category> elements at any depth (generic XML and YML feeds):
//
//	<category code="1" parent="…"><name lang="ru">…</name><name lang="en">…</name><category …/></category>
//	<category id="2" parentId="1">Название</category>   (YML)
//
// Nesting defines the parent when no parent attribute is given.
func parseXML(r io.Reader, opt ParseOptions) ([]Node, Issues, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	type frame struct {
		node     *Node
		text     strings.Builder
		nameLang string
		inName   bool
		nameBuf  strings.Builder
	}
	var stack []*frame
	var nodes []*Node
	seq := 0
	found := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if local == "category" {
				found = true
				seq++
				n := &Node{Names: map[string]string{}, Line: seq, SortOrder: seq}
				if len(stack) > 0 {
					n.ParentCode = stack[len(stack)-1].node.Code
				}
				for _, a := range t.Attr {
					kind, loc := fieldKind(a.Name.Local, opt.DefaultLocale)
					switch kind {
					case "code":
						n.Code = a.Value
					case "parent":
						n.ParentCode = a.Value
					case "sort":
						n.SortOrder, _ = strconv.Atoi(a.Value)
					case "name":
						n.Names[loc] = a.Value
					default:
						if n.Extra == nil {
							n.Extra = map[string]any{}
						}
						n.Extra[a.Name.Local] = a.Value
					}
				}
				stack = append(stack, &frame{node: n})
				nodes = append(nodes, n)
				continue
			}
			if len(stack) == 0 {
				continue
			}
			if kind, loc := fieldKind(local, opt.DefaultLocale); kind == "name" {
				f := stack[len(stack)-1]
				f.inName, f.nameLang = true, loc
				f.nameBuf.Reset()
				for _, a := range t.Attr {
					if a.Name.Local == "lang" {
						f.nameLang = strings.ToLower(a.Value)
					}
				}
			}
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			if f.inName {
				f.nameBuf.Write(t)
			} else {
				f.text.Write(t)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			if strings.ToLower(t.Name.Local) == "category" {
				if txt := strings.TrimSpace(f.text.String()); txt != "" && f.node.Names[opt.DefaultLocale] == "" {
					f.node.Names[opt.DefaultLocale] = txt
				}
				stack = stack[:len(stack)-1]
			} else if f.inName {
				f.node.Names[f.nameLang] = strings.TrimSpace(f.nameBuf.String())
				f.inName = false
			}
		}
	}
	if !found {
		return nil, nil, errors.New("xml: no <category> elements found")
	}
	out := make([]Node, len(nodes))
	for i, n := range nodes {
		out[i] = *n
	}
	return out, nil, nil
}

// ---------- Google Product Taxonomy ----------

// ParseGoogleTaxonomy merges "taxonomy-with-ids.<locale>.txt" files ("<id> - A > B > C") by numeric id.
// The tree structure is taken from each file's own paths; names per locale are the last path segments.
func ParseGoogleTaxonomy(files map[string]io.Reader) ([]Node, Issues, error) {
	byID := map[string]*Node{}
	var order []string
	var issues Issues
	version := ""
	for _, loc := range sortedKeys(files) {
		sc := bufio.NewScanner(files[loc])
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		pathToID := map[string]string{}
		line := 0
		for sc.Scan() {
			line++
			s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\xef\xbb\xbf"))
			if s == "" {
				continue
			}
			if strings.HasPrefix(s, "#") {
				if v, ok := strings.CutPrefix(s, "# Google_Product_Taxonomy_Version:"); ok {
					version = strings.TrimSpace(v)
				}
				continue
			}
			id, path, ok := strings.Cut(s, " - ")
			if !ok || strings.TrimSpace(id) == "" {
				issues = append(issues, Issue{Severity: Error, Code: IssueParse, Line: line, Message: fmt.Sprintf("%s: line %q is not \"<id> - <path>\"", loc, s)})
				continue
			}
			id = strings.TrimSpace(id)
			segs := splitPath(path, ">")
			if len(segs) == 0 {
				issues = append(issues, Issue{Severity: Error, Code: IssueParse, Line: line, ExternalCode: id, Message: "empty path"})
				continue
			}
			pathToID[strings.Join(segs, "\x1f")] = id
			parent := ""
			if len(segs) > 1 {
				var found bool
				if parent, found = pathToID[strings.Join(segs[:len(segs)-1], "\x1f")]; !found {
					// Validate reports PARENT_NOT_FOUND for this marker; the parent is not guessed.
					parent = "?missing:" + strings.Join(segs[:len(segs)-1], " > ")
				}
			}
			n, ok := byID[id]
			if !ok {
				n = &Node{Code: id, ParentCode: parent, Names: map[string]string{}, Line: line, SortOrder: line}
				byID[id] = n
				order = append(order, id)
			} else if n.ParentCode != parent {
				issues = append(issues, Issue{Severity: Warning, Code: IssueParse, Line: line, ExternalCode: id,
					Message: fmt.Sprintf("%s: parent %q differs from %q in another locale file", loc, parent, n.ParentCode)})
			}
			n.Names[loc] = segs[len(segs)-1]
		}
		if err := sc.Err(); err != nil {
			return nil, nil, fmt.Errorf("google taxonomy %s: %w", loc, err)
		}
	}
	out := make([]Node, 0, len(order))
	for _, id := range order {
		n := *byID[id]
		n.Extra = map[string]any{"taxonomy_version": version}
		out = append(out, n)
	}
	return out, issues, nil
}

func sortedKeys[V any](m map[string]V) []string {
	// "en" first: it is Google's canonical locale, so its line order defines sort_order.
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := range keys {
		for j := i + 1; j < len(keys); j++ {
			if rank(keys[j]) < rank(keys[i]) {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

func rank(l string) int {
	switch l {
	case "en":
		return 0
	case "ru":
		return 1
	case "kk":
		return 2
	}
	return 3
}

// InputFile is a named input stream.
type InputFile struct {
	Name string
	R    io.Reader
}

var googleLocaleRe = regexp.MustCompile(`taxonomy(?:-with-ids)?\.([a-zA-Z]{2})(?:[-_][a-zA-Z]{2})?\.txt$`)

// ParseFiles parses several files of one format. Google taxonomy files are merged by id
// (locale from the file name, e.g. taxonomy-with-ids.ru-RU.txt); other formats are concatenated.
func ParseFiles(f Format, files []InputFile, opt ParseOptions) ([]Node, Issues, error) {
	opt = opt.withDefaults()
	if f == FormatGoogle {
		m := map[string]io.Reader{}
		for _, file := range files {
			loc := opt.DefaultLocale
			if g := googleLocaleRe.FindStringSubmatch(filepath.Base(file.Name)); g != nil {
				loc = strings.ToLower(g[1])
			}
			if _, dup := m[loc]; dup {
				return nil, nil, fmt.Errorf("google taxonomy: two files for locale %q", loc)
			}
			m[loc] = file.R
		}
		return ParseGoogleTaxonomy(m)
	}
	var all []Node
	var issues Issues
	for _, file := range files {
		n, is, err := Parse(f, file.R, opt)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", file.Name, err)
		}
		all = append(all, n...)
		issues = append(issues, is...)
	}
	return all, issues, nil
}
