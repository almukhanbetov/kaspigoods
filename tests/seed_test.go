package tests

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"kaspigoods/internal/domain"
)

func tableCounts(t *testing.T, pool *pgxpool.Pool) map[string]int64 {
	rows, err := pool.Query(context.Background(), `
	  SELECT c.relname, (xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM %I', c.relname), false, true, '')))[1]::text::bigint
	  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	  WHERE n.nspname = 'public' AND c.relkind IN ('r','p') AND NOT c.relispartition
	    AND c.relname NOT IN ('goose_db_version', 'catalog_audit_logs')`)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct {
		k string
		v int64
	}, error) {
		var x struct {
			k string
			v int64
		}
		return x, r.Scan(&x.k, &x.v)
	})
	require.NoError(t, err)
	m := map[string]int64{}
	for _, x := range out {
		m[x.k] = x.v
	}
	return m
}

func TestSeeds_IdempotentAndConsistent(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	first := tableCounts(t, pool)
	seedAll(t, pool)
	require.Equal(t, first, tableCounts(t, pool), "second seed run must not change row counts")

	require.EqualValues(t, 45, first["categories"]-1, "45 demo categories + system node")
	require.EqualValues(t, 23, first["products"])
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM catalog_check_closure()`))
	require.EqualValues(t, 22, scalar[int64](t, pool, `SELECT count(*) FROM products WHERE status = 'published'`))
	require.Equal(t, "draft", scalar[string](t, pool, `SELECT status FROM products WHERE sku = 'DEMO-PHONE-003'`))
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM products p, LATERAL validate_product(p.id) WHERE p.status = 'published'`))
	require.Contains(t, scalar[[]string](t, pool, `SELECT array_agg(DISTINCT error_code) FROM products p, LATERAL validate_product(p.id) WHERE p.sku = 'DEMO-PHONE-003'`), "REQUIRED_MISSING")
}

// Все демо-данные помечены источником demo (is_demo = true) и не выдаются за данные Kaspi.
func TestSeeds_DemoMarking(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	for _, tbl := range []string{"categories", "attributes", "attribute_options", "category_attributes", "attribute_groups",
		"brands", "products", "product_attribute_values", "variant_attribute_values", "sellers", "seller_products", "offers"} {
		nonDemo := scalar[int64](t, pool, `SELECT count(*) FROM `+pgx.Identifier{tbl}.Sanitize()+` x
		  JOIN data_sources s ON s.id = x.data_source_id WHERE NOT s.is_demo AND s.code <> 'system'`)
		require.Zero(t, nonDemo, "%s contains non-demo rows", tbl)
	}
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM products p JOIN data_sources s ON s.id = p.data_source_id WHERE s.code = 'kaspi_api'`))
	// названия демо-товаров содержат пометку
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM product_translations WHERE locale = 'ru' AND name NOT LIKE '%демо%'`))
	// демо-штрихкоды — только из диапазона GS1 200–299
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM product_barcodes WHERE value !~ '^2[0-9]{12}$' OR NOT check_digit_valid`))
	// kk/en — машинный перевод с провайдером, статус «не проверен»
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM category_translations WHERE locale <> 'ru'
	   AND NOT (translation_method = 'machine' AND translation_provider IS NOT NULL AND review_status = 'unreviewed')`))
}

func TestSeeds_ElevenTypesWithOwnAttributes(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	leaves := []string{"demo.phones.smartphones", "demo.computers.laptops", "demo.construction.electrical.extensions.adapters",
		"demo.construction.tools.power.drills", "demo.construction.plumbing.faucets", "demo.construction.materials.dry_mixes",
		"demo.clothing.men.tshirts", "demo.shoes.men.sneakers", "demo.furniture.living.sofas",
		"demo.appliances.large.fridges", "demo.auto.tires_wheels.tires"}
	sets := map[string][]int64{}
	for _, code := range leaves {
		attrs := scalar[[]int64](t, pool, `SELECT array_agg(attribute_id ORDER BY attribute_id) FROM category_effective_attributes e
		   JOIN categories c ON c.id = e.category_id WHERE c.code = $1`, code)
		require.GreaterOrEqual(t, len(attrs), 5, code)
		for other, s := range sets {
			require.NotEqual(t, s, attrs, "%s and %s have identical attribute sets", code, other)
		}
		sets[code] = attrs
		n := scalar[int64](t, pool, `SELECT count(*) FROM products p JOIN categories c ON c.id = p.primary_category_id
		   WHERE c.code = $1 AND p.status = 'published'`, code)
		require.GreaterOrEqual(t, n, int64(2), code)
	}
	// наследование в seed: напряжение — из «Электрика», гарантия — исключена у стройматериалов, обязательна у смартфонов
	has := func(cat, attr string) bool {
		return scalar[bool](t, pool, `SELECT EXISTS (SELECT 1 FROM category_effective_attributes e JOIN categories c ON c.id = e.category_id
		  JOIN attributes a ON a.id = e.attribute_id WHERE c.code = $1 AND a.code = $2)`, cat, attr)
	}
	require.True(t, has("demo.construction.electrical.extensions.adapters", "demo.rated_voltage"))
	require.True(t, has("demo.construction.tools.power.drills", "demo.warranty_months"))
	require.False(t, has("demo.construction.materials.dry_mixes", "demo.warranty_months"))
	require.True(t, scalar[bool](t, pool, `SELECT e.is_required FROM category_effective_attributes e JOIN categories c ON c.id = e.category_id
	  JOIN attributes a ON a.id = e.attribute_id WHERE c.code = 'demo.phones.smartphones' AND a.code = 'demo.warranty_months'`))
}

func TestSeeds_UnitConversions(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	val := func(sku, attr string) string {
		return scalar[string](t, pool, `SELECT trim_scale(v.value_numeric)::text FROM product_attribute_values v
		  JOIN products p ON p.id = v.product_id JOIN attributes a ON a.id = v.attribute_id WHERE p.sku = $1 AND a.code = $2`, sku, attr)
	}
	require.Equal(t, "1.35", val("DEMO-LAPTOP-001", "demo.weight"))           // 1350 g → kg
	require.Equal(t, "1024", val("DEMO-LAPTOP-001", "demo.ssd_size"))         // 1 TB → GB
	require.Equal(t, "5000", val("DEMO-PHONE-002", "demo.battery_capacity"))  // 5 Ah → mAh
	require.Equal(t, "201", val("DEMO-FRIDGE-001", "demo.dim_height"))        // 2010 mm → cm
	require.Equal(t, "210", val("DEMO-SOFA-002", "demo.dim_width"))           // 2100 mm → cm
	require.Equal(t, "220", val("DEMO-FAUC-001", "demo.spout_length"))        // 22 cm → mm
	require.Equal(t, "30", val("DEMO-MIX-002", "demo.package_weight"))        // 30000 g → kg
}

func TestSeeds_SearchDocumentFilters(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	// подкатегории «Строительство и ремонт» с GIN-фильтром по массиву предков
	n := scalar[int64](t, pool, `SELECT count(*) FROM product_search_documents d
	   WHERE d.category_ids @> ARRAY[(SELECT id FROM categories WHERE code = 'demo.construction')] AND d.status = 'published'`)
	require.EqualValues(t, 8, n) // адаптеры, дрели, смесители, смеси — по 2
	// фасет по варианту: смартфоны синего цвета
	blue := scalar[int64](t, pool, `SELECT count(*) FROM product_search_documents d
	   WHERE d.option_ids @> ARRAY[(SELECT o.id FROM attribute_options o JOIN attributes a ON a.id = o.attribute_id
	                               WHERE a.code = 'demo.color' AND o.code = 'blue')]`)
	require.EqualValues(t, 1, blue)
	// полнотекстовый поиск (ru) и trigram
	require.EqualValues(t, 2, scalar[int64](t, pool, `SELECT count(*) FROM product_search_documents WHERE search_vector @@ plainto_tsquery('russian', 'холодильники')`))
	require.EqualValues(t, 1, scalar[int64](t, pool, `SELECT count(*) FROM product_search_documents WHERE name_ru % 'Переходник евровилка британская'`))
	// один товар — несколько продавцов с разной ценой
	require.Equal(t, "2290.00", scalar[string](t, pool, `SELECT min_price::text FROM product_search_documents d JOIN products p ON p.id = d.product_id WHERE p.sku = 'DEMO-ADAPT-001'`))
	require.EqualValues(t, 2, scalar[int32](t, pool, `SELECT offers_count FROM product_search_documents d JOIN products p ON p.id = d.product_id WHERE p.sku = 'DEMO-ADAPT-001'`))
}

// ТЗ §11: новая категория с новым набором характеристик добавляется без изменения структуры SQL-таблиц.
func TestCatalog_NewCategoryWithoutDDL(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	structure := func() string {
		return scalar[string](t, pool, `SELECT md5(string_agg(table_name || '.' || column_name || ':' || data_type, ',' ORDER BY table_name, column_name))
		  FROM information_schema.columns WHERE table_schema = 'public'`) +
			scalar[string](t, pool, `SELECT count(*)::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public'`)
	}
	before := structure()

	f := newFixture(t, pool)
	parent := id(t, pool, `SELECT id FROM categories WHERE code = 'demo.appliances'`)
	small := f.category("demo.appliances.small", parent)
	coffee := f.category("demo.appliances.small.coffee", small)
	pressure := f.attribute("demo.pump_pressure", "decimal", "")
	ctype := f.attribute("demo.coffee_machine_type", "enum", "")
	milk := f.attribute("demo.milk_system", "boolean", "")
	beans := f.attribute("demo.bean_container", "integer", "g")
	auto := f.option(ctype, "automatic")
	f.option(ctype, "capsule")
	f.mustBind(coffee, pressure, ca{required: true, rules: `{"min": 1, "max": 25}`})
	f.mustBind(coffee, ctype, ca{required: true})
	f.mustBind(coffee, milk, ca{})
	f.mustBind(coffee, beans, ca{})
	p := f.product(coffee, "DEMO-COFFEE-001")
	require.NoError(t, f.value(p, pressure, "decimal", "value_decimal", 15))
	require.NoError(t, f.value(p, ctype, "enum", "option_id", auto))
	require.NoError(t, f.value(p, milk, "boolean", "value_boolean", true))
	require.NoError(t, f.value(p, beans, "integer", "value_integer", 250))
	exec(t, pool, `UPDATE products SET status = 'published' WHERE id = $1`, p)

	// гарантия унаследована от «Бытовая техника»
	require.True(t, scalar[bool](t, pool, `SELECT EXISTS (SELECT 1 FROM category_effective_attributes e JOIN attributes a ON a.id = e.attribute_id
	   WHERE e.category_id = $1 AND a.code = 'demo.warranty_months')`, coffee))
	require.Equal(t, before, structure(), "DDL must not change")
}

func TestRoles_DatabasePrivileges(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool)
	ctx := context.Background()
	asRole := func(role, sql string) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+role); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, sql)
			return err
		})
	}
	require.NoError(t, asRole("kaspigoods_api", `SELECT count(*) FROM products`))
	requireSQLState(t, asRole("kaspigoods_api", `UPDATE products SET model = 'x'`), "42501")
	requireSQLState(t, asRole("kaspigoods_api", `DELETE FROM categories`), "42501")
	require.NoError(t, asRole("kaspigoods_api", `INSERT INTO import_jobs (data_source_id, job_type, triggered_by)
	   SELECT id, 'kaspi_classifier', 'test' FROM data_sources WHERE code = 'kaspi_api'`))
	require.NoError(t, asRole("kaspigoods_importer", `UPDATE products SET model = model WHERE sku = 'DEMO-TIRE-001'`))
	requireSQLState(t, asRole("kaspigoods_importer", `CREATE TABLE hack (id int)`), "42501")
}

func TestRoles_PermissionsMatchGo(t *testing.T) {
	pool := newDB(t)
	for role, perms := range domain.RolePermissions {
		got := scalar[[]string](t, pool, `SELECT role_permissions($1)`, string(role))
		want := make([]string, len(perms))
		for i, p := range perms {
			want[i] = string(p)
		}
		slices.Sort(got)
		slices.Sort(want)
		require.Equal(t, want, got, "role %s", role)
	}
	// клиент API: токен хранится как SHA-256; OIDC-клиент — без токена
	exec(t, pool, `INSERT INTO api_clients (name, role, permissions, token_sha256, token_prefix)
	               VALUES ('ci', 'importer', '{audit:read}', sha256('secret'::bytea), 'kg_ci')`)
	require.Contains(t, scalar[[]string](t, pool, `SELECT api_client_effective_permissions(id) FROM api_clients WHERE name = 'ci'`), "audit:read")
	exec(t, pool, `INSERT INTO api_clients (name, role, auth_type, oidc_issuer, oidc_subject) VALUES ('sso-user', 'reviewer', 'oidc', 'https://idp.example', 'user-1')`)
	requireSQLState(t, tryExec(pool, `INSERT INTO api_clients (name, role, permissions, token_sha256) VALUES ('bad', 'reader', '{root}', sha256('x'::bytea))`), "23514")
	requireSQLState(t, tryExec(pool, `INSERT INTO api_clients (name, role) VALUES ('no-token', 'reader')`), "23514")
}
