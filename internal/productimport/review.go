package productimport

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"

	"kaspigoods/internal/classifier"
)

// Review is an entry of the manual review queue.
type Review struct {
	ID           int64      `json:"id"`
	Source       string     `json:"source"`
	ExternalID   string     `json:"external_id"`
	ProductID    *int64     `json:"product_id"`
	ProductName  *string    `json:"product_name"`
	Reason       string     `json:"reason_code"`
	Message      string     `json:"message"`
	Field        string     `json:"field"`
	Value        string     `json:"source_value"`
	Line         *int       `json:"line"`
	Status       string     `json:"status"`
	Note         *string    `json:"note"`
	ResolvedBy   *string    `json:"resolved_by"`
	ResolvedAt   *time.Time `json:"resolved_at"`
	CategoryName *string    `json:"category_name"`
}

// ReviewQuery filters the queue.
type ReviewQuery struct {
	Source, Reason, Status, Lang string
	Limit, Offset                int
}

// Category entries of products that already have a category (set by an editor) are not a task any more.
const reviewWhere = `($1 = '' OR s.code = $1) AND ($2 = '' OR q.status = $2)
	AND NOT (q.status = 'open' AND q.reason_code IN ('CATEGORY_MISSING', 'CATEGORY_UNMAPPED') AND c.id IS NOT NULL AND NOT c.is_system)`

const reviewFrom = ` FROM product_import_reviews q JOIN data_sources s ON s.id = q.data_source_id
	LEFT JOIN products p ON p.id = q.product_id LEFT JOIN categories c ON c.id = p.primary_category_id `

// Reviews lists the queue with the number of entries per reason.
func (s *Store) Reviews(ctx context.Context, q ReviewQuery) (items []Review, total int, reasons map[string]int, err error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 50
	}
	if q.Status == "" {
		q.Status = "open"
	} else if q.Status == "all" {
		q.Status = ""
	}
	reasons = map[string]int{}
	rows, err := s.Pool.Query(ctx, `SELECT q.reason_code, count(*)`+reviewFrom+`WHERE `+reviewWhere+` GROUP BY 1`, q.Source, q.Status)
	if err != nil {
		return nil, 0, nil, err
	}
	var code string
	var n int
	if _, err = pgx.ForEachRow(rows, []any{&code, &n}, func() error {
		reasons[code] = n
		if q.Reason == "" || q.Reason == code {
			total += n
		}
		return nil
	}); err != nil {
		return nil, 0, nil, err
	}
	rows, err = s.Pool.Query(ctx, `SELECT q.id, s.code, q.external_id, q.product_id,
		(SELECT t.name FROM product_translations t WHERE t.product_id = p.id ORDER BY array_position(ARRAY[$4::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1),
		q.reason_code, q.field, q.source_value, q.source_line, q.status, q.note, q.resolved_by, q.resolved_at,
		(SELECT t.name FROM category_translations t WHERE t.category_id = c.id ORDER BY array_position(ARRAY[$4::text, 'ru', 'en', 'kk'], t.locale::text) LIMIT 1)`+
		reviewFrom+`WHERE `+reviewWhere+` AND ($3 = '' OR q.reason_code = $3)
		ORDER BY s.code, q.source_line NULLS LAST, q.id LIMIT $5 OFFSET $6`, q.Source, q.Status, q.Reason, q.Lang, q.Limit, max(q.Offset, 0))
	if err != nil {
		return nil, 0, nil, err
	}
	items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Review, error) {
		var x Review
		err := r.Scan(&x.ID, &x.Source, &x.ExternalID, &x.ProductID, &x.ProductName, &x.Reason, &x.Field, &x.Value, &x.Line, &x.Status,
			&x.Note, &x.ResolvedBy, &x.ResolvedAt, &x.CategoryName)
		x.Message = Message(x.Reason, q.Lang)
		return x, err
	})
	if items == nil {
		items = []Review{}
	}
	return items, total, reasons, err
}

// Resolve closes or reopens an entry.
func (s *Store) Resolve(ctx context.Context, id int64, status, note, actor string) error {
	if status != "resolved" && status != "ignored" && status != "open" {
		return fmt.Errorf("%w: status must be resolved, ignored or open", classifier.ErrInvalidState)
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE product_import_reviews SET status = $2, note = nullif($3, ''),
		resolved_by = CASE WHEN $2 <> 'open' THEN $4 END, resolved_at = CASE WHEN $2 <> 'open' THEN now() END WHERE id = $1`,
		id, status, strings.TrimSpace(note), actor)
	if err == nil && tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: review %d", classifier.ErrNotFound, id)
	}
	return err
}

// Classify moves unclassified products of the source to the categories confirmed for their groups. Products that
// already have a category are not touched.
func (s *Store) Classify(ctx context.Context, source string, a classifier.Actor) (moved int, err error) {
	src, err := checkSource(ctx, s.Pool, source)
	if err != nil {
		return 0, err
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('kaspigoods.actor_type', $1, true), set_config('kaspigoods.actor_id', $2, true)`, a.Type, a.ID); err != nil {
			return err
		}
		m, err := confirmedCategories(ctx, tx, src, "ru")
		if err != nil {
			return err
		}
		var codes []string
		var cats []int64
		for c, g := range m {
			codes, cats = append(codes, c), append(cats, *g.CategoryID)
		}
		rows, err := tx.Query(ctx, `WITH moved AS (
			  UPDATE products p SET primary_category_id = x.cat, version = p.version + 1
			  FROM product_source_records sr JOIN unnest($2::text[], $3::bigint[]) AS x(code, cat) ON x.code = sr.external_category_code
			  WHERE sr.data_source_id = $1 AND p.id = sr.product_id
			    AND p.primary_category_id = (SELECT id FROM categories WHERE code = $4)
			  RETURNING p.id, p.primary_category_id AS cat, sr.id AS rec, sr.external_id AS ext
			), rec AS (
			  UPDATE product_source_records sr SET applied = sr.applied || jsonb_build_object('category_id', m.cat) FROM moved m WHERE sr.id = m.rec
			), rev AS (
			  UPDATE product_import_reviews q SET status = 'resolved', resolved_by = $5, resolved_at = now() FROM moved m
			  WHERE q.data_source_id = $1 AND q.external_id = m.ext AND q.status = 'open' AND q.reason_code IN ('CATEGORY_UNMAPPED', 'CATEGORY_MISSING')
			) SELECT id FROM moved`, src, codes, cats, UnclassifiedCode, a.Type+":"+a.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		moved = len(ids)
		_, err = tx.Exec(ctx, `SELECT refresh_product_search_document(x) FROM unnest($1::bigint[]) x`, ids)
		return err
	})
	return moved, err
}

// PurchaseTerms are the restricted supplier prices.
type PurchaseTerms struct {
	PurchasePrice    *float64 `json:"purchase_price"`
	PurchaseCurrency *string  `json:"purchase_currency"`
	MinPrice         *float64 `json:"min_price"`
	MinCurrency      *string  `json:"min_currency"`
}

// SourceRecord is a product as described by its import source.
type SourceRecord struct {
	id           int64
	Source       string            `json:"source"`
	SourceName   string            `json:"source_name"`
	ExternalID   string            `json:"external_id"`
	Group        *string           `json:"external_category_code"`
	SupplierCode *string           `json:"supplier_code"`
	Article      *string           `json:"supplier_article"`
	ExternalCode *string           `json:"external_code"`
	Supplier     *string           `json:"supplier_name"`
	Unit         *string           `json:"unit"`
	UnitCode     *string           `json:"unit_code"`
	VAT          *string           `json:"vat"`
	TNVED        *string           `json:"tnved_code"`
	Weight       *float64          `json:"weight"`
	Volume       *float64          `json:"volume"`
	Barcodes     map[string]string `json:"barcodes"`
	Archived     bool              `json:"is_archived"`
	LastJobID    *int64            `json:"last_import_job_id"`
	LastSeenAt   time.Time         `json:"last_seen_at"`
	Purchase     *PurchaseTerms    `json:"purchase_terms,omitempty"` // only with purchase:read
}

// SourceRecords lists the import sources of a product. Purchase terms are queried only when allowed.
func (s *Store) SourceRecords(ctx context.Context, productID int64, withPurchase bool) ([]SourceRecord, error) {
	rows, err := s.Pool.Query(ctx, `SELECT sr.id, s.code, s.name, sr.external_id, sr.external_category_code, sr.supplier_code, sr.supplier_article,
		sr.external_code, sr.supplier_name, sr.unit_raw, u.code, sr.vat_raw, sr.tnved_code, sr.weight::float8, sr.volume::float8, sr.barcodes_raw,
		sr.is_archived, sr.last_import_job_id, sr.last_seen_at
		FROM product_source_records sr JOIN data_sources s ON s.id = sr.data_source_id LEFT JOIN units u ON u.id = sr.unit_id
		WHERE sr.product_id = $1 ORDER BY s.code, sr.id`, productID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SourceRecord, error) {
		var x SourceRecord
		err := r.Scan(&x.id, &x.Source, &x.SourceName, &x.ExternalID, &x.Group, &x.SupplierCode, &x.Article, &x.ExternalCode, &x.Supplier,
			&x.Unit, &x.UnitCode, &x.VAT, &x.TNVED, &x.Weight, &x.Volume, &x.Barcodes, &x.Archived, &x.LastJobID, &x.LastSeenAt)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []SourceRecord{}
	}
	if !withPurchase {
		return out, nil
	}
	for i := range out {
		var t PurchaseTerms
		err := s.Pool.QueryRow(ctx, `SELECT purchase_price::float8, purchase_currency, min_price::float8, min_currency FROM supplier_purchase_terms
			WHERE source_record_id = $1`, out[i].id).Scan(&t.PurchasePrice, &t.PurchaseCurrency, &t.MinPrice, &t.MinCurrency)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[i].Purchase = &t
	}
	return out, nil
}

var csvHeader = map[string][]string{
	"ru": {"Строка", "Уровень", "Код", "Поле", "Исходное значение", "Сообщение", "Внешний ID"},
	"kk": {"Жол", "Деңгей", "Код", "Өріс", "Бастапқы мән", "Хабарлама", "Сыртқы ID"},
	"en": {"Row", "Severity", "Code", "Field", "Source value", "Message", "External ID"},
}

// csvSafe stops spreadsheet programs from running a source value as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteReport writes issues as a semicolon CSV with BOM (opens correctly in Excel).
func WriteReport(w io.Writer, issues []classifier.Issue, lang string) error {
	h, ok := csvHeader[lang]
	if !ok {
		lang, h = "ru", csvHeader["ru"]
	}
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	c := csv.NewWriter(w)
	c.Comma = ';'
	_ = c.Write(h)
	for _, i := range issues {
		msg, label, line := Message(i.Code, lang), i.Field, ""
		if msg == "" {
			msg = i.Message
		}
		if f, ok := fieldByKey[i.Field]; ok {
			label = f.Labels[lang]
		}
		if i.Line > 0 {
			line = strconv.Itoa(i.Line)
		}
		_ = c.Write([]string{line, string(i.Severity), i.Code, csvSafe(label), csvSafe(i.Value), csvSafe(msg), csvSafe(i.ExternalCode)})
	}
	c.Flush()
	return c.Error()
}

// Template builds the demo workbook: fictional products, no supplier data.
func Template() (*excelize.File, error) {
	f := excelize.NewFile()
	const sheet = "Товары"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	rows := [][]any{
		{"Группы", "UUID", "Тип", "Код", "Наименование", "Внешний код", "Артикул", "Единица измерения", "Цена: Цена продажи", "Валюта (Цена продажи)",
			"Закупочная цена", "Валюта (Закупочная цена)", "Штрихкод EAN13", "Описание", "Страна", "Поставщик", "НДС", "Архивный", "Вес", "Объем",
			"Изображение", "Код ТН ВЭД", "Минимальная цена", "Валюта (Минимальная цена)"},
		{"ДЕМО инструменты/ДЕМО диски", "00000000-0000-4000-8000-000000000001", "Товар", "D-1", "ДЕМО Диск отрезной 125 мм", "demo-ext-1", "DEMO-125",
			"шт", "1000,00", "тенге", "700,00", "тенге", "2000000000015", "Вымышленный товар для примера", "Китай", "ДЕМО Поставщик", "без НДС", "нет", "0", "0",
			"", "", "900,00", "тенге"},
		{"ДЕМО инструменты/ДЕМО диски", "00000000-0000-4000-8000-000000000002", "Товар", "D-2", "ДЕМО Диск отрезной 230 мм", "demo-ext-2", "DEMO-230",
			"шт", "2500,00", "тенге", "1800,00", "тенге", "2000000000022", "", "Китай", "ДЕМО Поставщик", "без НДС", "нет", "0,35", "0", "", "", "2300,00", "тенге"},
		{"ДЕМО инструменты", "00000000-0000-4000-8000-000000000003", "Товар", "D-3", "ДЕМО Дрель (снята с продажи)", "demo-ext-3", "DEMO-DR",
			"шт", "49,00", "доллар", "30,00", "доллар", "", "", "Китай", "ДЕМО Поставщик", "без НДС", "да", "0", "0", "", "", "45,00", "доллар"},
	}
	for i, r := range rows {
		if err := f.SetSheetRow(sheet, "A"+strconv.Itoa(i+1), &r); err != nil {
			return nil, err
		}
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	return f, errors.Join(f.SetRowStyle(sheet, 1, 1, bold), f.SetColWidth(sheet, "A", "X", 22))
}
