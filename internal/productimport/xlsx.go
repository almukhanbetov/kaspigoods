// Package productimport imports supplier products from XLSX workbooks into the catalog.
//
// Pipeline: Open (safe unpacking) → Analyze (sheets, columns, suggested mapping) → Parse (typed records and issues)
// → Store.Run (one transaction; a dry run executes the same transaction and rolls it back).
package productimport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Limits protect the server from oversized files and ZIP bombs.
type Limits struct {
	FileBytes     int64 // size of the uploaded file
	UnpackedBytes int64 // total size of unpacked parts, measured while unpacking (declared sizes are not trusted)
	Entries       int   // files inside the archive
	Rows          int   // non-empty data rows
	Columns       int
	CellChars     int
}

// DefaultLimits are used by the API and the CLI.
var DefaultLimits = Limits{FileBytes: 20 << 20, UnpackedBytes: 150 << 20, Entries: 2000, Rows: 5000, Columns: 300, CellChars: 32767}

// ErrFile is a file that cannot be read or exceeds a limit.
var ErrFile = errors.New("unreadable xlsx file")

func fileErr(f string, a ...any) error { return fmt.Errorf("%w: %s", ErrFile, fmt.Sprintf(f, a...)) }

// Workbook is an opened XLSX file.
type Workbook struct {
	SHA256 string
	Size   int
	lim    Limits
	f      *excelize.File
}

// Open checks the archive against the limits and opens the workbook.
func Open(data []byte, lim Limits) (*Workbook, error) {
	if int64(len(data)) > lim.FileBytes {
		return nil, fileErr("the file is larger than %d MiB", lim.FileBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fileErr("not an XLSX workbook (ZIP archive expected; .xls and password-protected files are not supported)")
	}
	if len(zr.File) > lim.Entries {
		return nil, fileErr("more than %d files in the archive", lim.Entries)
	}
	left := lim.UnpackedBytes
	hasBook := false
	for _, e := range zr.File {
		hasBook = hasBook || e.Name == "xl/workbook.xml"
		if e.FileInfo().IsDir() {
			continue
		}
		rc, err := e.Open()
		if err != nil {
			return nil, fileErr("damaged archive entry")
		}
		n, err := io.Copy(io.Discard, io.LimitReader(rc, left+1))
		rc.Close()
		if left -= n; left < 0 {
			return nil, fileErr("unpacked content is larger than %d MiB", lim.UnpackedBytes>>20)
		}
		if err != nil {
			return nil, fileErr("damaged archive entry")
		}
	}
	if !hasBook {
		return nil, fileErr("xl/workbook.xml is missing")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: lim.UnpackedBytes + 1<<20})
	if err != nil {
		return nil, fileErr("%v", err)
	}
	sum := sha256.Sum256(data)
	return &Workbook{SHA256: hex.EncodeToString(sum[:]), Size: len(data), lim: lim, f: f}, nil
}

// Close releases temporary files.
func (w *Workbook) Close() { _ = w.f.Close() }

// Sheets lists worksheet names in workbook order.
func (w *Workbook) Sheets() []string { return w.f.GetSheetList() }

// Row is a non-empty worksheet row with its 1-based Excel number.
type Row struct {
	Line  int
	Cells []string
}

func (r Row) cell(i int) string {
	if i < 0 || i >= len(r.Cells) {
		return ""
	}
	return r.Cells[i]
}

// Rows reads every row that is actually present in the sheet. The declared <dimension> is ignored: some exporters
// write ref="A1" for a sheet of any size.
func (w *Workbook) Rows(sheet string) ([]Row, error) {
	if sheet == "" {
		if l := w.Sheets(); len(l) > 0 {
			sheet = l[0]
		}
	}
	it, err := w.f.Rows(sheet)
	if err != nil {
		return nil, fileErr("sheet %q: %v", sheet, err)
	}
	defer it.Close()
	var out []Row
	for line := 1; it.Next(); line++ {
		cells, err := it.Columns()
		if err != nil {
			return nil, fileErr("sheet %q, row %d: %v", sheet, line, err)
		}
		last := 0
		for i, c := range cells {
			if len(c) > 4*w.lim.CellChars {
				return nil, fileErr("row %d: a cell is longer than %d characters", line, w.lim.CellChars)
			}
			if cells[i] = strings.TrimSpace(c); cells[i] != "" {
				last = i + 1
			}
		}
		if last == 0 {
			continue
		}
		if last > w.lim.Columns {
			return nil, fileErr("row %d: more than %d columns", line, w.lim.Columns)
		}
		if len(out) > w.lim.Rows { // + the header row
			return nil, fileErr("more than %d rows", w.lim.Rows)
		}
		out = append(out, Row{Line: line, Cells: append([]string(nil), cells[:last]...)})
	}
	if err := it.Error(); err != nil {
		return nil, fileErr("sheet %q: %v", sheet, err)
	}
	if len(out) == 0 {
		return nil, fileErr("sheet %q is empty", sheet)
	}
	return out, nil
}

// DeclaredDimension returns the <dimension> of the sheet as written in the file (may be wrong; for diagnostics).
func (w *Workbook) DeclaredDimension(sheet string) string {
	d, _ := w.f.GetSheetDimension(sheet)
	return d
}

// Column is a source column with its suggested field.
type Column struct {
	Index   int      `json:"index"` // 0-based
	Letter  string   `json:"letter"`
	Header  string   `json:"header"`
	Filled  int      `json:"filled"`
	Samples []string `json:"samples"`
	Field   string   `json:"field"`
}

// Analysis describes the structure of a workbook.
type Analysis struct {
	SHA256            string         `json:"file_sha256"`
	Size              int            `json:"file_size"`
	Sheets            []string       `json:"sheets"`
	Sheet             string         `json:"sheet"`
	HeaderRow         int            `json:"header_row"`
	Rows              int            `json:"rows"` // data rows
	DeclaredDimension string         `json:"declared_dimension"`
	ActualDimension   string         `json:"actual_dimension"`
	Columns           []Column       `json:"columns"`
	Mapping           map[string]int `json:"mapping"`
	Fields            []Field        `json:"fields"`
	Preview           []PreviewRow   `json:"preview"`
	MissingRequired   []string       `json:"missing_required"`
}

// PreviewRow is a raw source row.
type PreviewRow struct {
	Line  int      `json:"line"`
	Cells []string `json:"cells"`
}

// Analyze reads the sheet structure. headerRow 0 = detect (the row with the most recognised headers of the first 20).
func (w *Workbook) Analyze(sheet string, headerRow int) (Analysis, error) {
	a := Analysis{SHA256: w.SHA256, Size: w.Size, Sheets: w.Sheets(), Sheet: sheet, Fields: Fields, MissingRequired: []string{}}
	if a.Sheet == "" && len(a.Sheets) > 0 {
		a.Sheet = a.Sheets[0]
	}
	rows, err := w.Rows(a.Sheet)
	if err != nil {
		return a, err
	}
	h, err := findHeader(rows, headerRow)
	if err != nil {
		return a, err
	}
	data := rows[h+1:]
	a.HeaderRow, a.Rows = rows[h].Line, len(data)
	a.Mapping = SuggestMapping(rows[h].Cells)
	byCol := map[int]string{}
	for f, i := range a.Mapping {
		byCol[i] = f
	}
	width := len(rows[h].Cells)
	for _, r := range data {
		width = max(width, len(r.Cells))
	}
	for i := range width {
		c := Column{Index: i, Header: rows[h].cell(i), Samples: []string{}, Field: byCol[i]}
		c.Letter, _ = excelize.ColumnNumberToName(i + 1)
		for _, r := range data {
			if v := r.cell(i); v != "" {
				if c.Filled++; len(c.Samples) < 3 {
					c.Samples = append(c.Samples, clip(v, 80))
				}
			}
		}
		a.Columns = append(a.Columns, c)
	}
	last, _ := excelize.ColumnNumberToName(width)
	a.DeclaredDimension = w.DeclaredDimension(a.Sheet)
	a.ActualDimension = fmt.Sprintf("A1:%s%d", last, rows[len(rows)-1].Line)
	a.Preview = []PreviewRow{}
	for _, r := range data[:min(len(data), 10)] {
		cells := make([]string, width)
		for i := range cells {
			cells[i] = clip(r.cell(i), 80)
		}
		a.Preview = append(a.Preview, PreviewRow{r.Line, cells})
	}
	for _, f := range Fields {
		if _, ok := a.Mapping[f.Key]; f.Required && !ok {
			a.MissingRequired = append(a.MissingRequired, f.Key)
		}
	}
	return a, nil
}

func findHeader(rows []Row, line int) (int, error) {
	if line > 0 {
		for i, r := range rows {
			if r.Line == line {
				return i, nil
			}
		}
		return 0, fileErr("header row %d is empty or missing", line)
	}
	best, score := 0, -1
	for i, r := range rows[:min(len(rows), 20)] {
		if n := len(SuggestMapping(r.Cells)); n > score {
			best, score = i, n
		}
	}
	return best, nil
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func normHeader(s string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ReplaceAll(strings.ToLower(s), "ё", "е"), " "))
}
