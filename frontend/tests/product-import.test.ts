import assert from "node:assert/strict";
import { test } from "node:test";
import { allTexts, translator } from "../src/lib/i18n.ts";
import { csvCell, defaultOptions, formProblems, importSellers, issuesCSV, setColumn, supplierSources, type ImportField } from "../src/lib/product-import.ts";
import type { DataSource, Seller } from "../src/lib/types.ts";

const f = (key: string, required = false): ImportField => ({ key, required, restricted: false, labels: { ru: `${key}-ru`, kk: `${key}-kk`, en: `${key}-en` } });
const fields = [f("uuid", true), f("name", true), f("price")];

test("словарь: у каждой строки есть ru, kk, en и одинаковые подстановки", () => {
  const vars = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join();
  for (const [key, texts] of Object.entries(allTexts)) {
    assert.equal(texts.length, 3, key);
    for (const x of texts) {
      assert.ok(x.trim(), `${key}: пустой перевод`);
      assert.equal(vars(x), vars(texts[0]), `${key}: подстановки различаются`);
    }
  }
});

test("translator: подстановка и неизвестный ключ", () => {
  assert.equal(translator("en")("prod.classified", { n: 5 }), "Products moved to categories: 5");
  assert.equal(translator("kk").maybe("status.draft"), "Жоба");
  assert.equal(translator("ru").maybe("status.nope"), undefined);
  assert.equal(translator("ru").maybe("toString"), undefined);
});

test("supplierSources / importSellers: демо, служебные и неактивные не предлагаются", () => {
  const s = (code: string, p: Partial<DataSource> = {}) => ({ code, kind: "supplier_feed", is_demo: false, is_active: true, ...p }) as DataSource;
  const list = [s("didar"), s("demo", { is_demo: true }), s("reference", { kind: "file_import" }), s("google_product_taxonomy", { kind: "file_import" }), s("old", { is_active: false }), s("api", { kind: "official_api" })];
  assert.deepEqual(supplierSources(list).map((x) => x.code), ["didar"]);
  const v = (code: string, p: Partial<Seller> = {}) => ({ code, status: "active", is_demo: false, ...p }) as Seller;
  assert.deepEqual(importSellers([v("a"), v("b", { is_demo: true }), v("c", { status: "blocked" })]).map((x) => x.code), ["a"]);
});

test("formProblems: источник, продавец и обязательные поля", () => {
  assert.equal(formProblems(defaultOptions, fields, "ru").length, 4);
  const ok = { ...defaultOptions, source: "didar", seller: "s-1", mapping: { uuid: 0, name: 1 } };
  assert.deepEqual(formProblems(ok, fields, "ru"), []);
  assert.match(formProblems({ ...ok, mapping: { uuid: 0 } }, fields, "kk")[0], /name-kk/);
  assert.equal(formProblems({ ...ok, create_source: true, source: "Плохой код" }, fields, "en").length, 1);
  assert.equal(formProblems({ ...ok, create_seller: true }, fields, "en").length, 1, "нужно название нового продавца");
});

test("setColumn: столбец принадлежит только одному полю", () => {
  assert.deepEqual(setColumn({ article: 3, code: 1 }, "code", 3), { code: 3 });
  assert.deepEqual(setColumn({ article: 3, code: 0 }, "code", null), { article: 3 });
  assert.deepEqual(setColumn({}, "uuid", 0), { uuid: 0 });
});

test("CSV-отчёт: формулы обезврежены, разделители экранированы", () => {
  assert.equal(csvCell("=1+1"), "'=1+1");
  assert.equal(csvCell('a;"b"'), '"a;""b"""');
  const csv = issuesCSV([{ severity: "warning", code: "PRICE_INVALID", message: "m", line: 7, field: "price", value: "@x", external_code: "id-1" }], fields, "en");
  assert.equal(csv, "\ufeffRow;Severity;Code;Field;Source value;Message;External ID\n7;warning;PRICE_INVALID;price-en;'@x;m;id-1\n");
});
