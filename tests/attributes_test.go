package tests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// effective returns attribute ids effective for a category, mapped to is_required.
func effective(t *testing.T, f *fixture, cat int64) map[int64]bool {
	rows, err := f.pool.Query(t.Context(), `SELECT attribute_id, is_required FROM category_effective_attributes WHERE category_id = $1`, cat)
	require.NoError(t, err)
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var a int64
		var r bool
		require.NoError(t, rows.Scan(&a, &r))
		out[a] = r
	}
	require.NoError(t, rows.Err())
	return out
}

func TestAttributes_Inheritance(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	f := newFixture(t, pool)
	root := f.category("i.root", 0)
	mid := f.category("i.mid", root)
	leaf := f.category("i.leaf", mid)
	other := f.category("i.mid.other", mid)

	warranty := f.attribute("i.warranty", "integer", "month")
	localOnly := f.attribute("i.root_only", "string", "")
	voltage := f.attribute("i.voltage", "integer", "v")

	f.mustBind(root, warranty, ca{})                  // наследуется всеми
	f.mustBind(root, localOnly, ca{noInherit: true})  // только у root
	f.mustBind(mid, voltage, ca{required: true})      // наследуется mid и ниже
	f.mustBind(leaf, warranty, ca{required: true})    // переопределение: у leaf гарантия обязательна
	f.mustBind(other, voltage, ca{excluded: true})    // исключение для ветви other

	require.Equal(t, map[int64]bool{warranty: false, localOnly: false}, effective(t, f, root))
	require.Equal(t, map[int64]bool{warranty: false, voltage: true}, effective(t, f, mid))
	require.Equal(t, map[int64]bool{warranty: true, voltage: true}, effective(t, f, leaf))
	require.Equal(t, map[int64]bool{warranty: false}, effective(t, f, other))

	// перенос поддерева меняет набор наследуемых характеристик без изменения данных
	newRoot := f.category("i.newroot", 0)
	exec(t, pool, `UPDATE categories SET parent_id = $1 WHERE id = $2`, newRoot, mid)
	require.Equal(t, map[int64]bool{voltage: true}, effective(t, f, mid))
	require.Equal(t, map[int64]bool{warranty: true, voltage: true}, effective(t, f, leaf), "leaf keeps its own warranty row")

	// исключение и обязательность несовместимы
	require.Error(t, f.bind(f.category("i.x", root), warranty, ca{excluded: true, required: true}))
}

func TestAttributes_CategoryBindingRules(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("b.cat", 0)
	en := f.attribute("b.enum", "enum", "")
	me := f.attribute("b.multi", "multi_enum", "")
	str := f.attribute("b.str", "string", "")
	num := f.attribute("b.num", "decimal", "")

	requireConstraint(t, f.bind(cat, en, ca{multiple: true}), "ENUM_SINGLE_VALUE")
	f.mustBind(cat, me, ca{})
	require.True(t, scalar[bool](t, pool, `SELECT is_multiple FROM category_attributes WHERE attribute_id = $1`, me), "multi_enum ⇒ is_multiple")
	requireConstraint(t, f.bind(f.category("b.cat2", 0), me, ca{variant: true}), "VARIANT_AXIS_MULTIPLE")
	requireConstraint(t, f.bind(cat, str, ca{rules: `{"min": 1}`}), "RULE_NOT_APPLICABLE")
	requireConstraint(t, f.bind(cat, num, ca{rules: `{"pattern": "x"}`}), "RULE_NOT_APPLICABLE")
	requireConstraint(t, f.bind(cat, str, ca{rules: `{"pattern": "[unclosed"}`}), "RULE_INVALID_PATTERN")
	requireConstraint(t, f.bind(cat, num, ca{rules: `{"minimum": 1}`}), "category_attributes_rules_valid")
	requireConstraint(t, f.bind(cat, num, ca{rules: `{"min": 10, "max": 1}`}), "category_attributes_rules_valid")
	f.mustBind(cat, num, ca{rules: `{"min": 1, "max": 10, "step": 0.5}`})

	// тип характеристики нельзя сменить, если есть значения (составной FK)
	p := f.product(cat, "B-1")
	require.NoError(t, f.value(p, num, "decimal", "value_decimal", 2.5))
	requireConstraint(t, tryExec(pool, `UPDATE attributes SET data_type = 'integer' WHERE id = $1`, num), "pav_attribute_type_fk")
	// enum с опциями нельзя превратить в string
	f.option(en, "a")
	requireConstraint(t, tryExec(pool, `UPDATE attributes SET data_type = 'string', options_policy = 'none' WHERE id = $1`, en), "ATTR_TYPE_HAS_OPTIONS")
}

func TestAttributes_ValueTypeAndOwnership(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("v.cat", 0)
	otherCat := f.category("v.other", 0)
	color := f.attribute("v.color", "enum", "")
	size := f.attribute("v.size", "enum", "")
	count := f.attribute("v.count", "integer", "")
	foreign := f.attribute("v.foreign", "integer", "")
	red := f.option(color, "red")
	xl := f.option(size, "xl")
	f.mustBind(cat, color, ca{})
	f.mustBind(cat, size, ca{})
	f.mustBind(cat, count, ca{})
	f.mustBind(otherCat, foreign, ca{})
	p := f.product(cat, "V-1")

	require.NoError(t, f.value(p, color, "enum", "option_id", red))
	// тип в строке ≠ тип характеристики
	requireConstraint(t, f.value(p, count, "string", "value_string", "5"), "pav_attribute_type_fk")
	// значение не в той колонке
	requireConstraint(t, f.value(p, count, "integer", "value_string", "5"), "pav_value_matches_type")
	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_integer, value_string)
	                                     VALUES ($1, $2, 'integer', 5, 'x')`, p, count), "pav_value_matches_type")
	// опция чужой характеристики
	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, option_id, position)
	                                     VALUES ($1, $2, 'enum', $3, 1)`, p, color, xl), "pav_option_attribute_fk")
	// несуществующая опция
	requireSQLState(t, f.value(p, size, "enum", "option_id", int64(999999)), "23503")
	// характеристика не принадлежит категории товара
	requireConstraint(t, f.value(p, foreign, "integer", "value_integer", 1), "ATTR_NOT_IN_CATEGORY")
	// после добавления дополнительной категории — принадлежит
	exec(t, pool, `INSERT INTO product_categories (product_id, category_id) VALUES ($1, $2)`, p, otherCat)
	require.NoError(t, f.value(p, foreign, "integer", "value_integer", 1))
}

func TestAttributes_SingleAndMultipleValues(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("m.cat", 0)
	single := f.attribute("m.single", "string", "")
	multi := f.attribute("m.multi", "multi_enum", "")
	opts := []int64{f.option(multi, "a"), f.option(multi, "b"), f.option(multi, "c")}
	f.mustBind(cat, single, ca{})
	f.mustBind(cat, multi, ca{rules: `{"max_items": 2}`})
	p := f.product(cat, "M-1")

	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_string, position)
	   VALUES ($1, $2, 'string', 'x', 0), ($1, $2, 'string', 'y', 1)`, p, single), "ATTR_NOT_MULTIPLE")
	require.NoError(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, option_id, position)
	   VALUES ($1, $2, 'multi_enum', $3, 0), ($1, $2, 'multi_enum', $4, 1)`, p, multi, opts[0], opts[1]))
	// повтор той же опции
	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, option_id, position)
	   VALUES ($1, $2, 'multi_enum', $3, 5)`, p, multi, opts[0]), "pav_uq_option")
	// превышение max_items
	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, option_id, position)
	   VALUES ($1, $2, 'multi_enum', $3, 2)`, p, multi, opts[2]), "TOO_MANY_VALUES")
}

func TestAttributes_ValidationRules(t *testing.T) {
	pool := newDB(t)
	seedReference(t, pool)
	f := newFixture(t, pool)
	cat := f.category("r.cat", 0)
	width := f.attribute("r.width", "integer", "mm")
	code := f.attribute("r.code", "string", "")
	rel := f.attribute("r.release", "date", "")
	chuck := f.attribute("r.chuck", "range", "mm")
	f.mustBind(cat, width, ca{rules: `{"min": 125, "max": 355, "step": 5}`})
	f.mustBind(cat, code, ca{rules: `{"max_length": 8, "pattern": "^[A-Z0-9-]+$"}`})
	f.mustBind(cat, rel, ca{rules: `{"date_min": "2000-01-01", "date_max": "today"}`})
	f.mustBind(cat, chuck, ca{rules: `{"min": 0.5, "max": 20}`})
	p := f.product(cat, "R-1")

	cases := []struct {
		attr  int64
		typ   string
		col   string
		val   any
		valid bool
	}{
		{width, "integer", "value_integer", 205, true},
		{width, "integer", "value_integer", 100, false},  // < min
		{width, "integer", "value_integer", 400, false},  // > max
		{width, "integer", "value_integer", 207, false},  // шаг 5
		{code, "string", "value_string", "AB-12", true},
		{code, "string", "value_string", "ab-12", false},     // pattern
		{code, "string", "value_string", "ABCDEFGHIJ", false}, // max_length
		{rel, "date", "value_date", "2024-05-01", true},
		{rel, "date", "value_date", "1999-12-31", false},
		{rel, "date", "value_date", "2999-01-01", false}, // позже today
		{chuck, "range", "value_range", "[0.8,10]", true},
		{chuck, "range", "value_range", "[0.1,10]", false},
		{chuck, "range", "value_range", "[1,25]", false},
	}
	for i, c := range cases {
		exec(t, pool, `DELETE FROM product_attribute_values WHERE product_id = $1`, p)
		err := tryExec(pool, fmt.Sprintf(`INSERT INTO product_attribute_values (product_id, attribute_id, data_type, %s)
		                                VALUES ($1, $2, $3, $4::text::%s)`, c.col, map[string]string{
			"value_integer": "bigint", "value_string": "text", "value_date": "date", "value_range": "numrange"}[c.col]),
			p, c.attr, c.typ, fmt.Sprint(c.val))
		if c.valid {
			require.NoError(t, err, "case %d", i)
		} else {
			requireConstraint(t, err, "VALUE_RULE_VIOLATION")
		}
	}
}

func TestAttributes_UnitsNormalization(t *testing.T) {
	pool := newDB(t)
	seedAll(t, pool) // единицы и коэффициенты
	f := newFixture(t, pool)
	cat := f.category("u.cat", 0)
	height := f.attribute("u.height", "integer", "cm")
	weight := f.attribute("u.weight", "decimal", "kg")
	plain := f.attribute("u.plain", "integer", "")
	temp := f.attribute("u.temp", "decimal", "c")
	f.mustBind(cat, height, ca{rules: `{"min": 40, "max": 250}`})
	f.mustBind(cat, weight, ca{})
	f.mustBind(cat, plain, ca{})
	f.mustBind(cat, temp, ca{})
	p := f.product(cat, "U-1")
	mm := id(t, pool, `SELECT id FROM units WHERE code = 'mm'`)
	g := id(t, pool, `SELECT id FROM units WHERE code = 'g'`)
	fahr := id(t, pool, `SELECT id FROM units WHERE code = 'f'`)
	volt := id(t, pool, `SELECT id FROM units WHERE code = 'v'`)

	exec(t, pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_integer, unit_id) VALUES ($1, $2, 'integer', 2010, $3)`, p, height, mm)
	exec(t, pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_decimal, unit_id) VALUES ($1, $2, 'decimal', 1350, $3)`, p, weight, g)
	exec(t, pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_decimal, unit_id) VALUES ($1, $2, 'decimal', 212, $3)`, p, temp, fahr)
	require.Equal(t, "201", scalar[string](t, pool, `SELECT trim_scale(value_numeric)::text FROM product_attribute_values WHERE attribute_id = $1`, height))
	require.Equal(t, "1.35", scalar[string](t, pool, `SELECT trim_scale(value_numeric)::text FROM product_attribute_values WHERE attribute_id = $1`, weight))
	require.Equal(t, "100", scalar[string](t, pool, `SELECT round(value_numeric, 6)::float8::text FROM product_attribute_values WHERE attribute_id = $1`, temp))
	// правило min/max проверяется в единице характеристики: 300 мм = 30 см < 40
	requireConstraint(t, tryExec(pool, `UPDATE product_attribute_values SET value_integer = 300 WHERE attribute_id = $1`, height), "VALUE_RULE_VIOLATION")
	// несовместимые величины, единица у безразмерной характеристики
	requireConstraint(t, tryExec(pool, `UPDATE product_attribute_values SET unit_id = $2 WHERE attribute_id = $1`, height, volt), "UNIT_QUANTITY_MISMATCH")
	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_integer, unit_id) VALUES ($1, $2, 'integer', 1, $3)`, p, plain, mm), "UNIT_NOT_ALLOWED")
	// единицу характеристики со значениями сменить нельзя
	requireConstraint(t, tryExec(pool, `UPDATE attributes SET unit_id = $2 WHERE id = $1`, height, mm), "ATTR_UNIT_CHANGE_WITH_VALUES")
	// коэффициент между разными величинами запрещён
	requireConstraint(t, tryExec(pool, `INSERT INTO unit_conversions (from_unit_id, to_unit_id, factor) VALUES ($1, $2, 1)`, mm, volt), "UNIT_QUANTITY_MISMATCH")
}

func TestAttributes_OptionScopeAndLocalization(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	a := f.category("o.a", 0)
	a1 := f.category("o.a.1", a)
	b := f.category("o.b", 0)
	kind := f.attribute("o.kind", "enum", "")
	f.mustBind(a, kind, ca{})
	f.mustBind(b, kind, ca{})
	general := f.option(kind, "general")
	onlyA := id(t, pool, `INSERT INTO attribute_options (attribute_id, category_id, code, data_source_id) VALUES ($1, $2, 'only_a', $3) RETURNING id`, kind, a, f.src)
	inactive := id(t, pool, `INSERT INTO attribute_options (attribute_id, code, is_active, data_source_id) VALUES ($1, 'old', false, $2) RETURNING id`, kind, f.src)

	pa := f.product(a1, "O-A")
	pb := f.product(b, "O-B")
	require.NoError(t, f.value(pa, kind, "enum", "option_id", onlyA), "option of ancestor category is allowed")
	requireConstraint(t, f.value(pb, kind, "enum", "option_id", onlyA), "OPTION_NOT_IN_CATEGORY")
	require.NoError(t, f.value(pb, kind, "enum", "option_id", general))
	exec(t, pool, `DELETE FROM product_attribute_values WHERE product_id = $1`, pb)
	requireConstraint(t, f.value(pb, kind, "enum", "option_id", inactive), "OPTION_INACTIVE")

	// локализуемая строка: locale обязателен; у нелокализуемой — запрещён
	comp := id(t, pool, `INSERT INTO attributes (code, data_type, is_localizable, data_source_id) VALUES ('o.comp', 'string', true, $1) RETURNING id`, f.src)
	plain := f.attribute("o.plain", "string", "")
	f.mustBind(a, comp, ca{})
	f.mustBind(a, plain, ca{})
	requireConstraint(t, f.value(pa, comp, "string", "value_string", "хлопок"), "LOCALE_REQUIRED")
	exec(t, pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_string, locale)
	               VALUES ($1, $2, 'string', '100% хлопок', 'ru'), ($1, $2, 'string', '100% мақта', 'kk'), ($1, $2, 'string', '100% cotton', 'en')`, pa, comp)
	requireConstraint(t, tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_string, locale)
	               VALUES ($1, $2, 'string', 'x', 'ru')`, pa, plain), "LOCALE_NOT_ALLOWED")
}

// Пакетная вставка проверяется одним set-based триггером; одна ошибочная строка отклоняет весь пакет.
func TestAttributes_BatchInsertIsSetBased(t *testing.T) {
	pool := newDB(t)
	f := newFixture(t, pool)
	cat := f.category("batch.cat", 0)
	n := f.attribute("batch.n", "integer", "")
	foreign := f.attribute("batch.foreign", "integer", "")
	f.mustBind(cat, n, ca{rules: `{"min": 0}`})
	var products []string
	for i := 0; i < 1000; i++ {
		products = append(products, fmt.Sprint(f.product(cat, fmt.Sprintf("BATCH-%04d", i))))
	}
	arr := "{" + strings.Join(products, ",") + "}"
	exec(t, pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_integer)
	               SELECT p, $2, 'integer', 1 FROM unnest($1::bigint[]) p`, arr, n)
	require.EqualValues(t, 1000, scalar[int64](t, pool, `SELECT count(*) FROM product_attribute_values`))
	exec(t, pool, `DELETE FROM product_attribute_values`)

	err := tryExec(pool, `INSERT INTO product_attribute_values (product_id, attribute_id, data_type, value_integer)
	                      SELECT p, CASE WHEN p = ($1::bigint[])[500] THEN $3::bigint ELSE $2::bigint END, 'integer', 2 FROM unnest($1::bigint[]) p`, arr, n, foreign)
	requireConstraint(t, err, "ATTR_NOT_IN_CATEGORY")
	require.Zero(t, scalar[int64](t, pool, `SELECT count(*) FROM product_attribute_values`), "whole batch rolled back")
}
