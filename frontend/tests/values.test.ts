import assert from "node:assert/strict";
import { test } from "node:test";
import { formFromCard, isFilled, parseRange, toValueInputs } from "../src/lib/values.ts";

const attr = (id: number, data_type: string, extra: Record<string, unknown> = {}) =>
  ({ id, code: `a${id}`, name: `A${id}`, data_type, unit: null, is_localizable: false, is_variant: false, is_required: false, ...extra }) as never;

const val = (attribute_id: number, data_type: string, extra: Record<string, unknown>) =>
  ({ id: attribute_id * 10, attribute_id, data_type, locale: null, option_id: null, value_string: null, value_integer: null, value_decimal: null,
     value_boolean: null, value_date: null, value_range: null, unit: null, ...extra }) as never;

test("parseRange разбирает numrange", () => {
  assert.deepEqual(parseRange("[1,3]"), ["1", "3"]);
  assert.deepEqual(parseRange("[2.5,)"), ["2.5", ""]);
  assert.deepEqual(parseRange(null), ["", ""]);
});

test("formFromCard: значения товара и оси единственного варианта", () => {
  const card = {
    values: [
      val(1, "multi_enum", { option_id: 11 }),
      val(1, "multi_enum", { option_id: 12 }),
      val(2, "decimal", { value_decimal: "1.5", unit: "kg" }),
      val(3, "boolean", { value_boolean: false }),
      val(4, "string", { locale: "kk", value_string: "Қара" }),
      val(5, "range", { value_range: "[10,20]" }),
    ],
    variants: [{ values: [val(6, "enum", { option_id: 99 })] }],
  } as never;
  const st = formFromCard(card);
  assert.deepEqual(st[1].options, [11, 12]);
  assert.equal(st[2].num, "1.5");
  assert.equal(st[2].unit, "kg");
  assert.equal(st[3].bool, "false");
  assert.deepEqual(st[4].texts, { kk: "Қара" });
  assert.equal(st[5].rmin, "10");
  assert.equal(st[6].options?.[0], 99);
});

test("toValueInputs: только действующий набор, пустые пропускаются, оси при нескольких вариантах — нет", () => {
  const attrs = [
    attr(1, "multi_enum"),
    attr(2, "integer"),
    attr(3, "string", { is_localizable: true }),
    attr(4, "boolean"),
    attr(5, "enum", { is_variant: true }),
    attr(6, "date"),
  ];
  const state = {
    1: { options: [3, 4] },
    2: { num: " 12 ", unit: "g" },
    3: { texts: { ru: "Синий", kk: "", en: "Blue" } },
    4: { bool: "" as const },
    5: { options: [7] },
    6: { date: "2026-01-02" },
    99: { text: "вне категории" },
  };
  assert.deepEqual(toValueInputs(state, attrs, 1), [
    { attribute_id: 1, option_ids: [3, 4] },
    { attribute_id: 2, number: "12", unit: "g" },
    { attribute_id: 3, string: "Синий", locale: "ru" },
    { attribute_id: 3, string: "Blue", locale: "en" },
    { attribute_id: 5, option_ids: [7] },
    { attribute_id: 6, date: "2026-01-02" },
  ]);
  // при нескольких вариантах ось (5) хранится на вариантах и в форму товара не попадает
  assert.equal(toValueInputs(state, attrs, 3).some((v) => v.attribute_id === 5), false);
});

test("isFilled", () => {
  assert.equal(isFilled(undefined), false);
  assert.equal(isFilled({ text: "  " }), false);
  assert.equal(isFilled({ bool: "false" }), true);
  assert.equal(isFilled({ options: [] }), false);
  assert.equal(isFilled({ rmax: "5" }), true);
});
