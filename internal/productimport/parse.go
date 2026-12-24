package productimport

import (
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"kaspigoods/internal/classifier"
)

// Money is a parsed amount; Amount "" means "no usable price".
type Money struct {
	Amount   string // canonical decimal with two digits
	Currency string // ISO 4217
}

// Barcode is a validated barcode of a source column.
type Barcode struct {
	Column   string // ean13, ean8, code128, upc, gtin
	Type     string // product_barcodes.barcode_type; "" for internal codes
	Value    string
	Internal bool // restricted-circulation or Code128: unique only inside the source
}

// Record is one product row of the file.
type Record struct {
	Line      int
	UUID      string
	Group     []string
	Name      string
	Values    map[string]string // mapped, non-restricted source values as written
	Raw       map[string]string // all source columns except the restricted ones
	Price     Money
	Purchase  Money
	MinPrice  Money
	Barcodes  []Barcode
	Images    []string
	Archived  bool
	Weight    string
	Volume    string
	Ambiguous map[string]bool // identifier fields repeated in the file: kept on the source record only
	Issues    classifier.Issues
	Skip      bool
	rejected  bool
}

// GroupCode is the external category code: the full normalized path.
func (r *Record) GroupCode() string { return strings.Join(r.Group, "/") }

func (r *Record) issue(sev classifier.Severity, code, fld, value string) {
	if fieldByKey[fld].Restricted && value != "" {
		value = "***"
	}
	r.Issues = append(r.Issues, classifier.Issue{Severity: sev, Code: code, Message: Message(code, "ru"),
		ExternalCode: r.UUID, Line: r.Line, Field: fld, Value: clip(value, 300)})
	if sev != classifier.Warning {
		r.rejected = true
	}
}

func (r *Record) warn(code, fld, value string) { r.issue(classifier.Warning, code, fld, value) }
func (r *Record) fail(code, fld, value string) { r.issue(classifier.Error, code, fld, value) }

// CheckMapping validates a mapping against the header width.
func CheckMapping(m map[string]int, width int) error {
	used := map[int]string{}
	for k, i := range m {
		if _, ok := fieldByKey[k]; !ok {
			return fmt.Errorf("%w: unknown field %q", classifier.ErrInvalidState, k)
		}
		if i < 0 || i >= width {
			return fmt.Errorf("%w: field %q: column %d does not exist", classifier.ErrInvalidState, k, i)
		}
		if o, dup := used[i]; dup {
			return fmt.Errorf("%w: column %d is mapped to both %q and %q", classifier.ErrInvalidState, i, o, k)
		}
		used[i] = k
	}
	for _, f := range Fields {
		if _, ok := m[f.Key]; f.Required && !ok {
			return fmt.Errorf("%w: required field %q is not mapped", classifier.ErrInvalidState, f.Key)
		}
	}
	return nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Parse converts data rows (without the header) to records and checks values and duplicates inside the file.
func Parse(header Row, data []Row, mapping map[string]int) []*Record {
	hidden := map[int]bool{} // restricted columns, mapped or merely recognised by their header
	for i, h := range header.Cells {
		if f, ok := fieldByAlias[normHeader(h)]; ok && fieldByKey[f].Restricted {
			hidden[i] = true
		}
	}
	for f, i := range mapping {
		if fieldByKey[f].Restricted {
			hidden[i] = true
		}
	}
	names := make([]string, len(header.Cells))
	seen := map[string]int{}
	for i, h := range header.Cells {
		if h == "" {
			h = "column " + strconv.Itoa(i+1)
		}
		if seen[h]++; seen[h] > 1 {
			h = fmt.Sprintf("%s (%d)", h, seen[h])
		}
		names[i] = h
	}
	out := make([]*Record, 0, len(data))
	for _, row := range data {
		r := &Record{Line: row.Line, Values: map[string]string{}, Raw: map[string]string{}, Ambiguous: map[string]bool{}}
		for i, v := range row.Cells {
			if v == "" || hidden[i] {
				continue
			}
			if i < len(names) {
				r.Raw[names[i]] = v
			} else {
				r.Raw["column "+strconv.Itoa(i+1)] = v
			}
		}
		get := func(k string) string {
			if i, ok := mapping[k]; ok {
				return row.cell(i)
			}
			return ""
		}
		for k := range mapping {
			if v := get(k); v != "" && !fieldByKey[k].Restricted {
				r.Values[k] = v
			}
		}
		parseRow(r, get, mapping)
		out = append(out, r)
	}
	checkDuplicates(out)
	return out
}

func parseRow(r *Record, get func(string) string, mapping map[string]int) {
	mapped := func(k string) bool { _, ok := mapping[k]; return ok }
	r.UUID = strings.ToLower(get("uuid"))
	switch {
	case r.UUID == "":
		r.fail(EmptyUUID, "uuid", "")
	case !uuidRe.MatchString(r.UUID):
		v := r.UUID
		r.UUID = ""
		r.fail(InvalidUUID, "uuid", v)
	}
	if r.Name = strings.Join(strings.Fields(get("name")), " "); r.Name == "" {
		r.fail(NameMissing, "name", "")
	}
	switch t := get("type"); strings.ToLower(t) {
	case "", "товар", "тауар", "product":
	default:
		r.fail(UnsupportedType, "type", t)
	}
	for _, s := range strings.Split(get("group"), "/") {
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			r.Group = append(r.Group, s)
		}
	}
	for _, c := range []struct{ field, code string }{{"code", CodeMissing}, {"article", ArticleMissing}, {"unit", UnitMissing}, {"group", CategoryMissing}} {
		if get(c.field) == "" {
			r.warn(c.code, c.field, "")
		}
	}

	r.Archived = false
	switch v := strings.ToLower(get("archived")); v {
	case "", "нет", "no", "false", "0", "жоқ":
	case "да", "yes", "true", "1", "иә":
		r.Archived = true
	default:
		r.Archived = true
		r.warn(FlagUnknown, "archived", v)
	}

	r.Price = r.money(get, "price", "price_currency")
	if r.Price.Amount != "" && r.Price.Currency != "KZT" {
		r.warn(CurrencyForeign, "price", get("price")+" "+r.Price.Currency)
	}
	if mapped("purchase_price") {
		r.Purchase = r.money(get, "purchase_price", "purchase_currency")
	}
	if mapped("min_price") {
		r.MinPrice = r.money(get, "min_price", "min_currency")
	}
	r.Weight, r.Volume = r.quantity(get, "weight"), r.quantity(get, "volume")

	for _, u := range strings.Fields(get("image")) {
		p, err := url.Parse(u)
		if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" || p.User != nil {
			r.warn(ImageInvalid, "image", u)
			continue
		}
		if !slices.Contains(r.Images, u) {
			r.Images = append(r.Images, u)
		}
	}

	any := false
	for _, col := range []string{"gtin", "ean13", "ean8", "upc", "code128"} {
		v := get(col)
		if v == "" {
			continue
		}
		any = true
		b, code := ParseBarcode(col, v)
		if code != "" {
			r.warn(code, col, v)
			continue
		}
		if !slices.ContainsFunc(r.Barcodes, func(x Barcode) bool { return x.Value == b.Value && x.Internal == b.Internal }) {
			r.Barcodes = append(r.Barcodes, b)
		}
	}
	if !any {
		r.warn(BarcodeMissing, "ean13", "")
	}
}

func (r *Record) money(get func(string) string, amount, currency string) Money {
	raw := get(amount)
	v, ok := ParseDecimal(raw, true)
	if !ok {
		r.warn(PriceInvalid, amount, raw)
		return Money{}
	}
	if v == "" {
		if amount == "price" {
			r.warn(PriceMissing, amount, raw)
		}
		return Money{}
	}
	cur, ok := ParseCurrency(get(currency))
	if !ok {
		code := CurrencyUnknown
		if get(currency) == "" {
			code = CurrencyMissing
		}
		r.warn(code, currency, get(currency))
		return Money{}
	}
	return Money{Amount: v, Currency: cur}
}

func (r *Record) quantity(get func(string) string, f string) string {
	v, ok := ParseDecimal(get(f), false)
	if !ok {
		r.warn(NumberInvalid, f, get(f))
	}
	return v
}

var decimalRe = regexp.MustCompile(`^\d{1,15}(\.\d+)?$`)
var expRe = regexp.MustCompile(`^\d(\.\d+)?[eE][+-]?\d{1,2}$`)

// ParseDecimal parses a non-negative number written with a comma or a dot. Zero and empty give "" (no value).
// money: two digits after the point; a single separator followed by exactly three digits ("1,350") is ambiguous
// (thousands or fraction) and rejected.
func ParseDecimal(s string, money bool) (string, bool) {
	s = strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "", "\u2009", "", "'", "").Replace(strings.TrimSpace(s))
	if s == "" {
		return "", true
	}
	if !expRe.MatchString(s) {
		c, d := strings.LastIndex(s, ","), strings.LastIndex(s, ".")
		switch {
		case c >= 0 && d >= 0: // the last separator is decimal
			if c > d {
				s = strings.Replace(strings.ReplaceAll(s, ".", ""), ",", ".", 1)
			} else {
				s = strings.ReplaceAll(s, ",", "")
			}
		case strings.Count(s, ",") == 1:
			s = strings.Replace(s, ",", ".", 1)
		}
		if !decimalRe.MatchString(s) {
			return "", false
		}
		if _, frac, ok := strings.Cut(s, "."); money && ok && len(frac) == 3 {
			return "", false
		}
	}
	x, ok := new(big.Rat).SetString(s)
	if !ok {
		return "", false
	}
	digits := 6
	if money {
		digits = 2
	}
	out := x.FloatString(digits)
	if len(out) > 12+1+digits {
		return "", false
	}
	if !money {
		out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	}
	if strings.Trim(out, "0.") == "" {
		return "", true
	}
	return out, true
}

var currencies = map[string]string{
	"тенге": "KZT", "теңге": "KZT", "тг": "KZT", "₸": "KZT", "kzt": "KZT",
	"доллар": "USD", "доллар сша": "USD", "$": "USD", "usd": "USD",
	"евро": "EUR", "€": "EUR", "eur": "EUR",
	"рубль": "RUB", "российский рубль": "RUB", "руб": "RUB", "₽": "RUB", "rub": "RUB",
	"юань": "CNY", "cny": "CNY",
}

// ParseCurrency maps a currency name to ISO 4217. An empty or unknown name is not guessed.
func ParseCurrency(s string) (string, bool) {
	c, ok := currencies[strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")]
	return c, ok
}

var barcodeSep = regexp.MustCompile(`[\s,;/|]+`)

// ParseBarcode validates a barcode cell. A non-empty code is the issue code; nothing is corrected or chosen.
func ParseBarcode(column, cell string) (Barcode, string) {
	cell = strings.TrimSpace(cell)
	b := Barcode{Column: column, Value: cell}
	if column == "code128" { // Code128 is a symbology: any text, meaningful only to the supplier
		b.Internal = true
		return b, ""
	}
	if parts := barcodeSep.Split(cell, -1); len(parts) > 1 {
		return b, BarcodeMultiple
	}
	if expRe.MatchString(cell) { // numeric cell stored as 4.6001234567E+12
		if x, ok := new(big.Rat).SetString(cell); ok && x.IsInt() {
			b.Value = x.Num().String()
		}
	}
	types := map[string]map[int]string{
		"ean13": {13: "EAN13"}, "ean8": {8: "EAN8"}, "upc": {12: "UPCA"},
		"gtin": {8: "EAN8", 12: "UPCA", 13: "EAN13", 14: "GTIN14"},
	}
	b.Type = types[column][len(b.Value)]
	if b.Type == "" || !GTINValid(b.Value) {
		return b, BarcodeInvalid
	}
	if restrictedCirculation(b.Value) {
		b.Type, b.Internal = "", true
	}
	return b, ""
}

// GTINValid checks the GS1 check digit (8, 12, 13 or 14 digits). Mirrors SQL gtin_is_valid().
func GTINValid(s string) bool {
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	sum := 0
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		d := int(s[i] - '0')
		if (len(s)-1-i)%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return sum%10 == 0 && strings.Trim(s, "0") != ""
}

// restrictedCirculation: GS1 prefixes 02, 04 and 20–29 (GTIN-13 form) and GTIN-8 0/2 are assigned inside a company
// or a region and are not globally unique.
func restrictedCirculation(s string) bool {
	if len(s) == 8 {
		return s[0] == '0' || s[0] == '2'
	}
	if len(s) == 14 {
		s = s[1:]
	}
	for len(s) < 13 {
		s = "0" + s
	}
	return s[0] == '2' || strings.HasPrefix(s, "02") || strings.HasPrefix(s, "04")
}

func lines(rs []*Record, self *Record) string {
	var l []string
	for _, r := range rs {
		if r != self {
			l = append(l, strconv.Itoa(r.Line))
		}
	}
	if len(l) > 10 {
		l = append(l[:10], "…")
	}
	return strings.Join(l, ", ")
}

// checkDuplicates marks repeated UUIDs (rows rejected) and repeated identifiers (rows imported without them).
// Products are never merged by name, article or a local barcode.
func checkDuplicates(rs []*Record) {
	byUUID := map[string][]*Record{}
	for _, r := range rs {
		if r.UUID != "" {
			byUUID[r.UUID] = append(byUUID[r.UUID], r)
		}
	}
	for _, r := range rs {
		g := byUUID[r.UUID]
		if r.UUID == "" || len(g) < 2 {
			continue
		}
		same := !slices.ContainsFunc(g, func(x *Record) bool { return !sameSource(x, g[0]) })
		switch {
		case !same:
			r.fail(DuplicateUUID, "uuid", r.UUID+" ("+lines(g, r)+")")
		case r != g[0]:
			r.warn(DuplicateRow, "uuid", r.UUID+" ("+strconv.Itoa(g[0].Line)+")")
			r.Skip = true
		}
	}
	mark := func(fld, code string, key func(*Record) []string) {
		by := map[string][]*Record{}
		for _, r := range rs {
			if r.rejected || r.Skip {
				continue
			}
			for _, k := range key(r) {
				by[k] = append(by[k], r)
			}
		}
		for _, r := range rs {
			if r.rejected || r.Skip {
				continue
			}
			for _, k := range key(r) {
				if g := by[k]; len(g) > 1 {
					col, val := fld, k
					if fld == "" {
						col, val, _ = strings.Cut(k, ":")
					}
					r.Ambiguous[col] = true
					r.warn(code, col, val+" ("+lines(g, r)+")")
				}
			}
		}
	}
	one := func(f string) func(*Record) []string {
		return func(r *Record) []string {
			if v := r.Values[f]; v != "" {
				return []string{v}
			}
			return nil
		}
	}
	mark("article", ArticleDuplicate, one("article"))
	mark("code", CodeDuplicate, one("code"))
	mark("external_code", ExternalCodeDup, one("external_code"))
	mark("", BarcodeDuplicate, func(r *Record) []string {
		var k []string
		for _, b := range r.Barcodes {
			k = append(k, b.Column+":"+b.Value)
		}
		return k
	})
}

func sameSource(a, b *Record) bool {
	if len(a.Raw) != len(b.Raw) || a.Purchase != b.Purchase || a.MinPrice != b.MinPrice {
		return false
	}
	for k, v := range a.Raw {
		if b.Raw[k] != v {
			return false
		}
	}
	return true
}
