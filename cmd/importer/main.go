// Command importer manages the KASPIGOODS database: migrations, seeds, integrity checks,
// and (from STAGE 03) catalog import jobs.
//
//	importer migrate up|down|redo|reset|status|version|up-to N|down-to N
//	importer seed [reference|demo|all]
//	importer partitions [months]
//	importer check
//	importer stats
//	importer categories import|match|adopt|mappings|confirm|reject|confirm-placement|tree|stats|job
//	importer kaspi categories|attributes
//	importer clients create|list|revoke
//	importer translations export|import
//	importer products import|template
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"text/tabwriter"

	"github.com/jackc/pgx/v5/pgxpool"

	"kaspigoods/internal/config"
	"kaspigoods/internal/db"
	"kaspigoods/internal/seed"
	"kaspigoods/seeds"
)

const usage = `usage:
  importer migrate up|down|redo|reset|status|version|up-to N|down-to N
  importer seed [reference|demo|all]   apply idempotent seed sets (default: all)
  importer partitions [months]         create monthly partitions ahead (default: 12)
  importer check                       integrity checks (closure, publishable products, demo marking)
  importer stats                       catalog row counts by data source
  importer categories ...              classifier import, matching, adoption, review (see: importer categories)
  importer kaspi categories|attributes Kaspi classifier API (GET only; fixtures without KASPI_API_TOKEN)
  importer clients create|list|revoke  admin API tokens
  importer users ...                   administrator accounts: login, role, password, sessions (see: importer users)
  importer translations export|import  kk/en translation exchange (CSV)
  importer translations machine|queue|review  machine translation (kk drafts) and operator review
  importer attributes ...              attribute classifier: import, matching, adoption, bindings, review
  importer products import|template    products from XLSX (dry run by default; see: importer products)
  importer synonyms import|export|add|list|review  synonyms of categories, attributes, values (ru/kk/en)`

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(os.Args[1:]); err != nil {
		log.Error("importer failed", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Println(usage)
		return errors.New("command required")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg.DB.StatementTimeout = 0 // migrations and seeds may be long
	pool, err := db.NewPool(ctx, cfg.DB, "kaspigoods-importer")
	if err != nil {
		return err
	}
	defer pool.Close()

	switch args[0] {
	case "migrate":
		return migrate(ctx, pool, args[1:])
	case "seed":
		res, err := seed.Apply(ctx, pool, seeds.FS, args[1:]...)
		if err != nil {
			return err
		}
		for _, r := range res {
			fmt.Printf("seed applied: %s\n", r.File)
		}
		return nil
	case "partitions":
		months := 12
		if len(args) > 1 {
			if months, err = strconv.Atoi(args[1]); err != nil {
				return err
			}
		}
		var a, b int
		err := pool.QueryRow(ctx, `SELECT ensure_monthly_partitions('catalog_audit_logs', current_date, $1),
		                                  ensure_monthly_partitions('price_history', current_date, $1)`, months).Scan(&a, &b)
		fmt.Printf("partitions created: catalog_audit_logs=%d price_history=%d\n", a, b)
		return err
	case "check":
		return check(ctx, pool)
	case "stats":
		return stats(ctx, pool)
	case "categories":
		return categoriesCmd(ctx, pool, args[1:])
	case "kaspi":
		return kaspiCmd(ctx, pool, cfg.Kaspi, args[1:])
	case "clients":
		return clientsCmd(ctx, pool, args[1:])
	case "translations":
		if len(args) > 1 {
			if handled, err := translationsExtra(ctx, pool, cfg.Translate, args[1:]); handled {
				return err
			}
		}
		return translationsCmd(ctx, pool, args[1:])
	case "attributes":
		return attributesCmd(ctx, pool, args[1:])
	case "users":
		return usersCmd(ctx, pool, cfg, args[1:])
	case "products":
		return productsCmd(ctx, pool, args[1:])
	case "synonyms":
		return synonymsCmd(ctx, pool, args[1:])
	default:
		fmt.Println(usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func migrate(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	m, err := db.NewMigrator(pool)
	if err != nil {
		return err
	}
	defer m.Close()
	if len(args) == 0 {
		args = []string{"up"}
	}
	num := func() (int64, error) {
		if len(args) < 2 {
			return 0, errors.New("version required")
		}
		return strconv.ParseInt(args[1], 10, 64)
	}
	switch args[0] {
	case "up":
		res, err := m.Up(ctx)
		for _, r := range res {
			fmt.Println(r)
		}
		return err
	case "up-to":
		v, err := num()
		if err != nil {
			return err
		}
		res, err := m.UpTo(ctx, v)
		for _, r := range res {
			fmt.Println(r)
		}
		return err
	case "down":
		r, err := m.Down(ctx)
		if r != nil {
			fmt.Println(r)
		}
		return err
	case "down-to":
		v, err := num()
		if err != nil {
			return err
		}
		res, err := m.DownTo(ctx, v)
		for _, r := range res {
			fmt.Println(r)
		}
		return err
	case "redo":
		if r, err := m.Down(ctx); err != nil {
			return err
		} else {
			fmt.Println(r)
		}
		res, err := m.Up(ctx)
		for _, r := range res {
			fmt.Println(r)
		}
		return err
	case "reset":
		res, err := m.DownTo(ctx, 0)
		for _, r := range res {
			fmt.Println(r)
		}
		return err
	case "status":
		st, err := m.Status(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "VERSION\tSTATE\tAPPLIED AT\tFILE")
		for _, s := range st {
			at := ""
			if !s.AppliedAt.IsZero() {
				at = s.AppliedAt.Format("2006-01-02 15:04:05")
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", s.Source.Version, s.State, at, s.Source.Path)
		}
		return w.Flush()
	case "version":
		v, err := m.Version(ctx)
		fmt.Println(v)
		return err
	default:
		return fmt.Errorf("unknown migrate command %q", args[0])
	}
}

func check(ctx context.Context, pool *pgxpool.Pool) error {
	type q struct{ name, sql string }
	checks := []q{
		{"closure/level/leaf inconsistencies", `SELECT count(*) FROM catalog_check_closure()`},
		{"published products failing validate_product()", `SELECT count(*) FROM products p, LATERAL validate_product(p.id) WHERE p.status = 'published'`},
		{"demo-source rows not marked is_demo", `SELECT count(*) FROM data_sources WHERE code = 'demo' AND NOT is_demo`},
		{"machine translations without provider", `SELECT (SELECT count(*) FROM category_translations WHERE translation_method='machine' AND translation_provider IS NULL)
		  + (SELECT count(*) FROM product_translations WHERE translation_method='machine' AND translation_provider IS NULL)`},
		{"duplicate GTIN-14", `SELECT count(*) FROM (SELECT gtin14 FROM product_barcodes WHERE gtin14 IS NOT NULL GROUP BY 1 HAVING count(*) > 1) d`},
		{"barcodes with invalid check digit", `SELECT count(*) FROM product_barcodes WHERE check_digit_valid = false`},
		{"products without default variant", `SELECT count(*) FROM products p WHERE NOT EXISTS (SELECT 1 FROM product_variants v WHERE v.product_id = p.id AND v.is_default)`},
		{"orphan external_identifiers (category)", `SELECT count(*) FROM external_identifiers e WHERE e.entity_type='category' AND NOT EXISTS (SELECT 1 FROM categories c WHERE c.id = e.entity_id)`},
		{"external categories: level/path differ from parent links", `
		  WITH RECURSIVE t AS (
		    SELECT data_source_id, external_code, ARRAY[external_code] AS path FROM external_categories WHERE parent_code IS NULL
		    UNION ALL
		    SELECT e.data_source_id, e.external_code, t.path || e.external_code
		    FROM external_categories e JOIN t ON e.data_source_id = t.data_source_id AND e.parent_code = t.external_code)
		  SELECT (SELECT count(*) FROM external_categories) - (SELECT count(*) FROM t JOIN external_categories e
		    ON e.data_source_id = t.data_source_id AND e.external_code = t.external_code AND e.path_codes = t.path
		    AND e.level = cardinality(t.path) - 1)`},
		{"confirmed exact mappings without external identifier", `SELECT count(*) FROM category_external_mappings m
		  WHERE m.status = 'confirmed' AND m.mapping_type = 'exact' AND NOT EXISTS (SELECT 1 FROM external_identifiers x
		    WHERE x.data_source_id = m.data_source_id AND x.entity_type = 'category' AND x.external_id = m.external_code
		      AND x.entity_id = m.category_id)`},
		// STAGE 04: attribute classifier
		{"confirmed attribute mappings without external identifier", `SELECT count(*) FROM attribute_external_mappings m
		  JOIN external_attributes e ON e.id = m.external_attribute_id
		  WHERE m.status = 'confirmed' AND NOT EXISTS (SELECT 1 FROM external_identifiers x WHERE x.data_source_id = e.data_source_id
		    AND x.entity_type = 'attribute' AND x.external_id = e.external_code AND x.entity_id = m.attribute_id)`},
		{"value mappings to options of another attribute", `SELECT count(*) FROM external_attribute_values v
		  JOIN attribute_options o ON o.id = v.option_id
		  JOIN attribute_external_mappings m ON m.external_attribute_id = v.external_attribute_id AND m.status = 'confirmed'
		  WHERE o.attribute_id <> m.attribute_id`},
		{"non-demo attributes bound to demo categories", `SELECT count(*) FROM category_attributes ca
		  JOIN categories c ON c.id = ca.category_id JOIN data_sources cs ON cs.id = c.data_source_id
		  JOIN attributes a ON a.id = ca.attribute_id JOIN data_sources s ON s.id = a.data_source_id
		  WHERE cs.is_demo AND NOT s.is_demo AND ca.data_source_id <> cs.id`},
		{"bindings of deprecated attributes", `SELECT count(*) FROM category_attributes ca JOIN attributes a ON a.id = ca.attribute_id
		  WHERE a.status = 'deprecated' AND ca.status = 'proposed'`},
		{"machine translations without provider (attributes, options, groups)", `SELECT
		    (SELECT count(*) FROM attribute_translations WHERE translation_method = 'machine' AND translation_provider IS NULL)
		  + (SELECT count(*) FROM attribute_option_translations WHERE translation_method = 'machine' AND translation_provider IS NULL)
		  + (SELECT count(*) FROM attribute_group_translations WHERE translation_method = 'machine' AND translation_provider IS NULL)`},
		// STAGE 05: product import
		{"imported products without external identifier", `SELECT count(*) FROM product_source_records r WHERE NOT EXISTS (
		  SELECT 1 FROM external_identifiers x WHERE x.data_source_id = r.data_source_id AND x.entity_type = 'product'
		    AND x.external_id = r.external_id AND x.entity_id = r.product_id)`},
		{"orphan external_identifiers (product)", `SELECT count(*) FROM external_identifiers e WHERE e.entity_type = 'product'
		  AND NOT EXISTS (SELECT 1 FROM products p WHERE p.id = e.entity_id)`},
		{"published products archived in their source", `SELECT count(*) FROM products p WHERE p.status = 'published'
		  AND EXISTS (SELECT 1 FROM product_source_records r WHERE r.product_id = p.id AND r.is_archived)`},
		{"internal barcodes stored as global GTIN by product import", `SELECT count(*) FROM product_barcodes b WHERE b.gtin14 ~ '^0(2|02|04)'
		  AND EXISTS (SELECT 1 FROM product_source_records r WHERE r.product_id = b.product_id AND r.data_source_id = b.data_source_id)`},
		{"imported offers or products owned by demo sources", `SELECT count(*) FROM product_source_records r JOIN data_sources s ON s.id = r.data_source_id WHERE s.is_demo`},
	}
	failed := 0
	for _, c := range checks {
		var n int64
		if err := pool.QueryRow(ctx, c.sql).Scan(&n); err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
		status := "OK"
		if n > 0 {
			status = "FAIL"
			failed++
		}
		fmt.Printf("%-4s %-66s %d\n", status, c.name, n)
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

func stats(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `
	  SELECT s.code, s.is_demo, t.entity, t.n FROM data_sources s
	  CROSS JOIN LATERAL (VALUES
	    ('categories',         (SELECT count(*) FROM categories WHERE data_source_id = s.id)),
	    ('attributes',         (SELECT count(*) FROM attributes WHERE data_source_id = s.id)),
	    ('attribute_options',  (SELECT count(*) FROM attribute_options WHERE data_source_id = s.id)),
	    ('category_attributes',(SELECT count(*) FROM category_attributes WHERE data_source_id = s.id)),
	    ('external_attributes',(SELECT count(*) FROM external_attributes WHERE data_source_id = s.id)),
	    ('category_synonyms',  (SELECT count(*) FROM category_synonyms WHERE data_source_id = s.id)),
	    ('attribute_synonyms', (SELECT count(*) FROM attribute_synonyms WHERE data_source_id = s.id)),
	    ('brands',             (SELECT count(*) FROM brands WHERE data_source_id = s.id)),
	    ('products',           (SELECT count(*) FROM products WHERE data_source_id = s.id)),
	    ('product_attr_values',(SELECT count(*) FROM product_attribute_values WHERE data_source_id = s.id)),
	    ('variant_attr_values',(SELECT count(*) FROM variant_attribute_values WHERE data_source_id = s.id)),
	    ('product_source_records',(SELECT count(*) FROM product_source_records WHERE data_source_id = s.id)),
	    ('open_import_reviews',(SELECT count(*) FROM product_import_reviews WHERE data_source_id = s.id AND status = 'open')),
	    ('offers',             (SELECT count(*) FROM offers WHERE data_source_id = s.id))
	  ) AS t(entity, n)
	  WHERE t.n > 0 ORDER BY s.id, t.entity`)
	if err != nil {
		return err
	}
	defer rows.Close()
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "SOURCE\tDEMO\tENTITY\tROWS")
	for rows.Next() {
		var src, entity string
		var demo bool
		var n int64
		if err := rows.Scan(&src, &demo, &entity, &n); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s\t%v\t%s\t%d\n", src, demo, entity, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return w.Flush()
}
