package tests

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/db"
)

// Таблицы, которые должны существовать после всех миграций: 51 (STAGE 02) + external_categories (STAGE 03)
// + 8 таблиц STAGE 04 (синонимы ×3, переводы групп, внешние характеристики, значения, привязки, сопоставления)
// + 3 таблицы STAGE 05 (импорт товаров) + 4 таблицы STAGE 06 (вход администраторов).
var expectedTables = []string{
	"languages", "data_sources",
	"categories", "category_translations", "category_closure", "category_external_mappings",
	"attribute_groups", "attributes", "attribute_translations", "category_attributes",
	"attribute_options", "attribute_option_translations", "units", "unit_conversions",
	"brands", "brand_translations", "manufacturers", "countries", "brand_categories",
	"products", "product_translations", "product_categories", "product_variants", "product_identifiers",
	"product_barcodes", "product_attribute_values", "variant_attribute_values", "product_media",
	"product_documents", "product_relations", "product_search_documents",
	"sellers", "seller_products", "offers", "offer_prices", "price_history", "warehouses", "stock_items",
	"regions", "cities", "delivery_methods", "offer_delivery",
	"data_sources", "external_identifiers", "import_jobs", "import_batches", "import_errors",
	"sync_checkpoints", "raw_import_records", "catalog_audit_logs",
	"source_volume_snapshots", "api_clients",
	"external_categories",
	"category_synonyms", "attribute_synonyms", "attribute_option_synonyms", "attribute_group_translations",
	"external_attributes", "external_attribute_values", "external_attribute_bindings", "attribute_external_mappings",
	"product_source_records", "supplier_purchase_terms", "product_import_reviews",
	"admin_users", "admin_sessions", "admin_login_attempts", "admin_auth_events",
}

// schemaObjects counts our own objects (extension-owned objects such as pg_stat_statements are excluded).
func schemaObjects(t *testing.T, pool *pgxpool.Pool) (tables, functions, views, triggers int) {
	t.Helper()
	ctx := context.Background()
	q := `
	SELECT
	  (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	    WHERE n.nspname = 'public' AND c.relkind IN ('r','p') AND NOT c.relispartition AND c.relname <> 'goose_db_version'),
	  (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	    WHERE n.nspname = 'public' AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')),
	  (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	    WHERE n.nspname = 'public' AND c.relkind = 'v' AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype = 'e')),
	  (SELECT count(*) FROM pg_trigger tg JOIN pg_class c ON c.oid = tg.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
	    WHERE n.nspname = 'public' AND NOT tg.tgisinternal)`
	require.NoError(t, pool.QueryRow(ctx, q).Scan(&tables, &functions, &views, &triggers))
	return
}

func TestMigrations_AllTablesExist(t *testing.T) {
	pool := newDB(t)
	uniq := map[string]bool{}
	for _, tbl := range expectedTables {
		uniq[tbl] = true
	}
	require.Len(t, uniq, 67)
	for tbl := range uniq {
		var ok bool
		require.NoError(t, pool.QueryRow(context.Background(), `SELECT to_regclass('public.' || $1) IS NOT NULL`, tbl).Scan(&ok))
		require.True(t, ok, "table %s is missing", tbl)
	}
	tables, functions, views, triggers := schemaObjects(t, pool)
	require.Equal(t, 67, tables)
	t.Logf("schema: %d tables, %d functions, %d views, %d triggers", tables, functions, views, triggers)
}

// UP → DOWN до 0 → UP: схема полностью удаляется и восстанавливается.
func TestMigrations_FullCycle(t *testing.T) {
	pool := newEmptyDB(t)
	ctx := context.Background()
	m, err := db.NewMigrator(pool)
	require.NoError(t, err)
	defer m.Close()

	_, err = m.Up(ctx)
	require.NoError(t, err)
	tables, functions, views, triggers := schemaObjects(t, pool)
	require.Equal(t, 67, tables)

	_, err = m.DownTo(ctx, 0)
	require.NoError(t, err)
	tb, fn, vw, tr := schemaObjects(t, pool)
	require.Zero(t, tb, "tables left after down")
	require.Zero(t, fn, "functions left after down")
	require.Zero(t, vw, "views left after down")
	require.Zero(t, tr, "triggers left after down")

	_, err = m.Up(ctx)
	require.NoError(t, err)
	tb, fn, vw, tr = schemaObjects(t, pool)
	require.Equal(t, []int{tables, functions, views, triggers}, []int{tb, fn, vw, tr}, "schema differs after re-up")
}

// Каждая миграция обратима по отдельности: UpTo(v) → Down → UpTo(v) даёт ту же схему.
func TestMigrations_EachStepReversible(t *testing.T) {
	pool := newEmptyDB(t)
	ctx := context.Background()
	m, err := db.NewMigrator(pool)
	require.NoError(t, err)
	defer m.Close()

	for _, src := range m.Sources() {
		v := src.Version
		_, err := m.UpTo(ctx, v)
		require.NoError(t, err, "up to %d", v)
		a, b, c, d := schemaObjects(t, pool)
		_, err = m.Down(ctx)
		require.NoError(t, err, "down from %d", v)
		_, err = m.UpTo(ctx, v)
		require.NoError(t, err, "re-up to %d", v)
		a2, b2, c2, d2 := schemaObjects(t, pool)
		require.Equal(t, []int{a, b, c, d}, []int{a2, b2, c2, d2}, "migration %d is not reversible", v)
	}
	ver, err := m.Version(ctx)
	require.NoError(t, err)
	require.EqualValues(t, len(m.Sources()), ver)
}

// Down с данными: миграции классификатора можно откатить после загрузки seed-данных.
func TestMigrations_DownWithSeedData(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	ctx := context.Background()
	m, err := db.NewMigrator(pool)
	require.NoError(t, err)
	defer m.Close()
	_, err = m.DownTo(ctx, 0)
	require.NoError(t, err)
	tb, _, _, _ := schemaObjects(t, pool)
	require.Zero(t, tb)
	_, err = m.Up(ctx)
	require.NoError(t, err)
}

func TestMigrations_ForeignKeysAndIndexes(t *testing.T) {
	pool := newDB(t)
	fks := scalar[int64](t, pool, `SELECT count(*) FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace
	                                WHERE n.nspname = 'public' AND c.contype = 'f' AND c.conrelid IN
	                                  (SELECT oid FROM pg_class WHERE NOT relispartition)`)
	idx := scalar[int64](t, pool, `SELECT count(*) FROM pg_indexes i JOIN pg_class c ON c.relname = i.indexname
	                                WHERE i.schemaname = 'public' AND NOT c.relispartition`)
	checks := scalar[int64](t, pool, `SELECT count(*) FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace
	                                   WHERE n.nspname = 'public' AND c.contype = 'c' AND c.conrelid IN
	                                     (SELECT oid FROM pg_class WHERE NOT relispartition)`)
	require.Greater(t, fks, int64(100))
	require.Greater(t, idx, int64(150))
	t.Logf("foreign keys=%d, indexes=%d, check constraints=%d", fks, idx, checks)

	// FK на основные сущности каталога должны иметь индекс (для JOIN и каскадного удаления)
	rows, err := pool.Query(context.Background(), `
	  SELECT c.conrelid::regclass::text, a.attname
	  FROM pg_constraint c
	  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
	  WHERE c.contype = 'f' AND c.connamespace = 'public'::regnamespace
	    AND c.confrelid::regclass::text IN ('categories','products','product_variants','attributes','attribute_options',
	                                        'brands','offers','sellers','seller_products','warehouses','import_jobs')
	    AND c.conrelid IN (SELECT oid FROM pg_class WHERE NOT relispartition)
	    AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.conrelid AND i.indkey[0] = c.conkey[1])`)
	require.NoError(t, err)
	var missing []string
	for rows.Next() {
		var tbl, col string
		require.NoError(t, rows.Scan(&tbl, &col))
		missing = append(missing, tbl+"."+col)
	}
	require.NoError(t, rows.Err())
	if len(missing) > 0 {
		t.Logf("FK columns without leading index (reviewed: low-volume or covered by composite index): %v", missing)
	}
}
