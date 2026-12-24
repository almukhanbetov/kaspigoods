package productimport

import (
	"archive/zip"
	"bytes"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"kaspigoods/internal/classifier"
)

const u1, u2, u3 = "00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000a2", "00000000-0000-4000-8000-0000000000a3"

func book(t *testing.T, rows ...[]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, f.SetSheetRow("Sheet1", cell, &r))
	}
	var b bytes.Buffer
	require.NoError(t, f.Write(&b))
	return b.Bytes()
}

// rezip rewrites the parts of an archive.
func rezip(t *testing.T, data []byte, edit func(name string, body []byte) []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, e := range zr.File {
		rc, err := e.Open()
		require.NoError(t, err)
		body, err := io.ReadAll(rc)
		require.NoError(t, err)
		w, err := zw.Create(e.Name)
		require.NoError(t, err)
		_, err = w.Write(edit(e.Name, body))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return out.Bytes()
}

func TestWrongDimensionIsIgnored(t *testing.T) {
	data := book(t, []any{"UUID", "Наименование"}, []any{u1, "Один"}, []any{u2, "Два"})
	data = rezip(t, data, func(name string, b []byte) []byte {
		if name != "xl/worksheets/sheet1.xml" {
			return b
		}
		s := regexp.MustCompile(`<dimension[^>]*>(</dimension>)?`).ReplaceAllString(string(b), "")
		return []byte(strings.Replace(s, "<sheetData>", `<dimension ref="A1"/><sheetData>`, 1))
	})
	wb, err := Open(data, DefaultLimits)
	require.NoError(t, err)
	defer wb.Close()
	a, err := wb.Analyze("", 0)
	require.NoError(t, err)
	require.Equal(t, "A1", a.DeclaredDimension)
	require.Equal(t, "A1:B3", a.ActualDimension)
	require.Equal(t, 2, a.Rows)
	require.Equal(t, map[string]int{"uuid": 0, "name": 1}, a.Mapping)
	require.Empty(t, a.MissingRequired)
}

func TestHeaderDetectionAndBlankRows(t *testing.T) {
	wb, err := Open(book(t, []any{"Прайс-лист"}, []any{}, []any{"UUID", "Наименование", "Артикул"}, []any{u1, "Один", "A"}, []any{}, []any{u2, "Два", "B"}), DefaultLimits)
	require.NoError(t, err)
	defer wb.Close()
	a, err := wb.Analyze("Sheet1", 0)
	require.NoError(t, err)
	require.Equal(t, 3, a.HeaderRow)
	require.Equal(t, 2, a.Rows)
	require.Equal(t, 6, a.Preview[1].Line, "Excel row numbers are kept")
	_, err = wb.Analyze("Sheet1", 2)
	require.ErrorIs(t, err, ErrFile)
	_, err = wb.Analyze("missing", 0)
	require.ErrorIs(t, err, ErrFile)
}

func TestOpenRejectsDangerousFiles(t *testing.T) {
	good := book(t, []any{"UUID", "Наименование"}, []any{u1, "Один"}, []any{u2, "Два"})
	small := DefaultLimits
	open := func(d []byte, l Limits) error {
		wb, err := Open(d, l)
		if err == nil {
			wb.Close()
		}
		return err
	}
	require.NoError(t, open(good, small))
	require.ErrorIs(t, open([]byte("not a zip"), small), ErrFile)
	require.ErrorIs(t, open(good[:len(good)/2], small), ErrFile)
	small.FileBytes = 100
	require.ErrorContains(t, open(good, small), "larger")

	bomb := rezip(t, good, func(name string, b []byte) []byte {
		if name == "xl/worksheets/sheet1.xml" {
			return append(b, bytes.Repeat([]byte(" "), 8<<20)...)
		}
		return b
	})
	require.Less(t, len(bomb), 1<<20, "highly compressed")
	l := DefaultLimits
	l.UnpackedBytes = 4 << 20
	require.ErrorContains(t, open(bomb, l), "unpacked content")
	l = DefaultLimits
	l.Entries = 2
	require.ErrorContains(t, open(good, l), "files in the archive")

	l = DefaultLimits
	l.Rows = 1
	wb, err := Open(good, l)
	require.NoError(t, err)
	defer wb.Close()
	_, err = wb.Rows("")
	require.ErrorContains(t, err, "more than 1 rows")
}

func TestParseDecimal(t *testing.T) {
	for in, want := range map[string]string{"1350,00": "1350.00", "1 350,5": "1350.50", "1\u00a0350": "1350.00", "1.234,56": "1234.56",
		"1,234.56": "1234.56", "0,00": "", "": "", "77": "77.00", "0.001": "!", "1,350": "!", "-5": "!", "12 тг": "!", "1,2,3": "!",
		"1e3": "1000.00", "9999999999999999": "!"} {
		got, ok := ParseDecimal(in, true)
		if !ok {
			got = "!"
		}
		require.Equal(t, want, got, "%q", in)
	}
	q, ok := ParseDecimal("0,350", false)
	require.True(t, ok)
	require.Equal(t, "0.35", q)
}

func TestParseBarcode(t *testing.T) {
	for _, c := range []struct {
		col, in, typ, code string
		internal           bool
	}{
		{"ean13", "4006381333931", "EAN13", "", false},
		{"ean13", "4006381333932", "", BarcodeInvalid, false},
		{"ean13", "2000000000015", "", "", true},
		{"ean13", "2000000000015 4006381333931", "", BarcodeMultiple, false},
		{"ean13", "12345678", "", BarcodeInvalid, false},
		{"ean13", "4.006381333931E+12", "EAN13", "", false},
		{"ean8", "96385074", "EAN8", "", false},
		{"upc", "036000291452", "UPCA", "", false},
		{"gtin", "00012345600012", "GTIN14", "", false},
		{"ean13", "0000000000000", "", BarcodeInvalid, false},
		{"code128", "8722", "", "", true},
	} {
		b, code := ParseBarcode(c.col, c.in)
		require.Equal(t, c.code, code, c.in)
		if code == "" {
			require.Equal(t, c.typ, b.Type, c.in)
			require.Equal(t, c.internal, b.Internal, c.in)
		}
	}
}

func TestCurrencyIsNotGuessed(t *testing.T) {
	for in, want := range map[string]string{"тенге": "KZT", "Доллар": "USD", "руб.": "RUB", "": "", "тугрик": ""} {
		got, _ := ParseCurrency(in)
		require.Equal(t, want, got, in)
	}
}

func codes(r *Record) []string {
	var out []string
	for _, i := range r.Issues {
		out = append(out, i.Code)
	}
	return out
}

func TestParseDuplicatesAndRestrictedValues(t *testing.T) {
	h := Row{1, []string{"UUID", "Наименование", "Артикул", "Штрихкод EAN13", "Закупочная цена", "Валюта (Закупочная цена)", "Прочее", "Минимальная цена"}}
	m := SuggestMapping(h.Cells)
	require.NotContains(t, m, "price", "the purchase price is never taken for the sale price")
	delete(m, "min_price") // recognised but not mapped: still must not leak into raw data
	recs := Parse(h, []Row{
		{2, []string{u1, "Один", "A-1", "2000000000015", "777,77", "тенге", "x", "555,55"}},
		{3, []string{u2, "Два", "A-1", "2000000000015", "abc", "тенге"}},
		{4, []string{u3, "Три"}},
		{5, []string{u3, "Другое имя"}},
		{6, []string{u1, "Один", "A-1", "2000000000015", "777,77", "тенге", "x", "555,55"}},
		{7, []string{"", "Без UUID"}},
		{8, []string{"xyz", ""}},
	}, m)
	require.True(t, recs[0].Ambiguous["article"] && recs[0].Ambiguous["ean13"])
	require.Contains(t, codes(recs[0]), ArticleDuplicate)
	require.Contains(t, codes(recs[1]), BarcodeDuplicate)
	require.Contains(t, codes(recs[2]), DuplicateUUID)
	require.True(t, recs[2].rejected && recs[3].rejected, "conflicting rows are both rejected")
	require.True(t, recs[4].Skip && !recs[4].rejected && !recs[0].Skip, "an identical repeat is skipped, the first row stays")
	require.Contains(t, codes(recs[5]), EmptyUUID)
	require.Contains(t, codes(recs[6]), InvalidUUID)
	require.Contains(t, codes(recs[6]), NameMissing)
	require.Equal(t, Money{"777.77", "KZT"}, recs[0].Purchase)
	require.Equal(t, "x", recs[0].Raw["Прочее"])
	for _, r := range recs {
		for k, v := range r.Raw {
			require.NotContains(t, k+v, "777")
			require.NotContains(t, k+v, "555")
		}
		for _, i := range r.Issues {
			require.NotContains(t, i.Value, "abc", "restricted values are masked in reports")
		}
	}
}

func TestCheckMapping(t *testing.T) {
	require.NoError(t, CheckMapping(map[string]int{"uuid": 0, "name": 1}, 2))
	for _, m := range []map[string]int{{"uuid": 0}, {"uuid": 0, "name": 0}, {"uuid": 0, "name": 5}, {"uuid": 0, "name": 1, "x": 2}} {
		require.ErrorIs(t, CheckMapping(m, 3), classifier.ErrInvalidState)
	}
}

func TestConfirmTokenDependsOnFileAndSettings(t *testing.T) {
	o := Options{Source: "s1", Seller: "x1"}
	a := o.ConfirmToken("f")
	o.OnExisting, o.Actor = "update", "somebody" // the default value and the actor do not matter
	require.Equal(t, a, o.ConfirmToken("f"))
	require.NotEqual(t, a, o.ConfirmToken("g"))
	o.Archived = "draft"
	require.NotEqual(t, a, o.ConfirmToken("f"))
}

func TestReportIsLocalizedAndFormulaSafe(t *testing.T) {
	var b bytes.Buffer
	require.NoError(t, WriteReport(&b, []classifier.Issue{{Severity: "warning", Code: ArticleDuplicate, Line: 7, Field: "article", Value: "=cmd|x"}}, "kk"))
	require.Contains(t, b.String(), "Жеткізуші артикулы;'=cmd|x;Артикул бірнеше тауарда көрсетілген")
	for code, m := range messages {
		require.True(t, m.ru != "" && m.kk != "" && m.en != "", code)
	}
}

func TestTemplateIsImportable(t *testing.T) {
	f, err := Template()
	require.NoError(t, err)
	defer f.Close()
	var b bytes.Buffer
	require.NoError(t, f.Write(&b))
	wb, err := Open(b.Bytes(), DefaultLimits)
	require.NoError(t, err)
	defer wb.Close()
	rows, err := wb.Rows("")
	require.NoError(t, err)
	recs := Parse(rows[0], rows[1:], SuggestMapping(rows[0].Cells))
	require.Len(t, recs, 3)
	for _, r := range recs {
		require.False(t, r.rejected, "%v", r.Issues)
	}
	require.Empty(t, recs[0].Issues)
	require.True(t, recs[2].Archived)
}
