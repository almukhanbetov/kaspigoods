import assert from "node:assert/strict";
import { test } from "node:test";
import { allows, loginPath, safeNext } from "../src/lib/auth.ts";
import { translator } from "../src/lib/i18n.ts";

test("safeNext пропускает только страницы управления этого сайта", () => {
  assert.equal(safeNext("/admin/products?q=1&page=2"), "/admin/products?q=1&page=2");
  assert.equal(safeNext("/admin"), "/admin");
  for (const bad of [
    null, undefined, "", "/", "/catalog", "/administrator", "https://evil.example/admin", "//evil.example/admin", "/\\evil.example",
    "/admin\\@evil.example", "/admin/../../evil", "/admin/..//evil.example", "javascript:alert(1)", "/admin/login", "/admin/login?next=/admin/login", "/admin/x/../login", "/admin/\nx",
  ])
    assert.equal(safeNext(bad), "/admin", String(bad));
});

test("loginPath сохраняет страницу и причину", () => {
  assert.equal(loginPath("/admin", false), "/admin/login");
  assert.equal(loginPath("/admin/import?x=1", true), "/admin/login?next=%2Fadmin%2Fimport%3Fx%3D1&ended=1");
});

test("allows: catalog:write включает product:write, но не наоборот", () => {
  assert.ok(allows(["catalog:write"], "product:write"));
  assert.ok(!allows(["product:write"], "catalog:write"));
  assert.ok(!allows(["catalog:read"], "product:write"));
  assert.ok(!allows(undefined, "catalog:read"));
});

test("тексты входа есть на трёх языках и различаются", () => {
  const keys = ["login.title", "login.password", "login.submit", "login.ended", "auth.logout", "role.admin", "role.viewer", "err.invalid_credentials", "err.too_many_attempts", "err.weak_password", "err.wrong_password", "err.token"] as const;
  for (const k of keys) {
    const all = (["ru", "kk", "en"] as const).map((l) => translator(l)(k));
    assert.equal(new Set(all).size, 3, `${k}: ${all}`);
  }
});
