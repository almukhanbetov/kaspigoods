import assert from "node:assert/strict";
import { test } from "node:test";
import { detectDelimiter, detectFormat, parseCSV, summarizeJSON } from "../src/lib/preview.ts";

test("detectFormat по расширению", () => {
  assert.equal(detectFormat("tree.JSON"), "json");
  assert.equal(detectFormat("a.csv"), "csv");
  assert.equal(detectFormat("gpc.xml"), "xml");
  assert.equal(detectFormat("book.xlsx"), "xlsx");
  assert.equal(detectFormat("x.pdf"), "unknown");
});

test("detectDelimiter: точка с запятой (Excel ru) и запятая", () => {
  assert.equal(detectDelimiter("code;name_ru;parent"), ";");
  assert.equal(detectDelimiter("code,name_ru,parent"), ",");
  assert.equal(detectDelimiter("code\tname"), "\t");
});

test("parseCSV: кавычки, удвоенные кавычки, перевод строки в поле, BOM, CRLF", () => {
  const text = '\uFEFFcode;name_ru\r\n1;"Смартфоны; гаджеты"\r\n2;"Сказал ""да"""\r\n3;"две\nстроки"\r\n';
  const p = parseCSV(text);
  assert.equal(p.delimiter, ";");
  assert.deepEqual(p.rows, [
    ["code", "name_ru"],
    ["1", "Смартфоны; гаджеты"],
    ["2", 'Сказал "да"'],
    ["3", "две\nстроки"],
  ]);
  assert.equal(p.truncated, false);
});

test("parseCSV: ограничение числа строк", () => {
  const text = "a,b\n" + Array.from({ length: 100 }, (_, i) => `${i},x`).join("\n");
  const p = parseCSV(text, 10);
  assert.equal(p.rows.length, 10);
  assert.equal(p.truncated, true);
});

test("summarizeJSON: обёртка categories и ошибки разбора", () => {
  const s = summarizeJSON(JSON.stringify({ categories: [{ code: "1", name: "A" }, { code: "2", parent: "1" }] }));
  assert.equal(s.ok, true);
  assert.equal(s.kind, "object.categories");
  assert.equal(s.count, 2);
  assert.deepEqual(s.keys, ["code", "name", "parent"]);
  const bad = summarizeJSON("{oops");
  assert.equal(bad.ok, false);
  assert.ok(bad.error);
});
