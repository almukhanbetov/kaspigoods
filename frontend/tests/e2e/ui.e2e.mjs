// Сквозная проверка UI в настоящем браузере (Chrome через playwright-core).
//
//   KG_UI_URL=http://127.0.0.1:3001 KG_UI_TOKEN=<admin token> CHROME_PATH=/usr/bin/google-chrome npm run test:e2e
//
// Сценарий работает с рабочей БД через UI и API: создаёт ДЕМО-товар (источник demo, SKU DEMO-UI-E2E-<время>),
// меняет его категорию и проверяет сохранение в PostgreSQL. Другие данные не изменяются; импорт выполняется
// только в режиме dry-run (в базу пишется лишь запись истории import_jobs с is_dry_run = true).
import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { chromium } from "playwright-core";

const URL = process.env.KG_UI_URL ?? "http://127.0.0.1:3001";
const ADMIN = `${URL}/admin`; // интерфейс управления (STAGE 04D: перенесён в /admin)
const TOKEN = process.env.KG_UI_TOKEN ?? "";
const CHROME = process.env.CHROME_PATH ?? "/usr/bin/google-chrome";
const SHOTS = process.env.KG_UI_SHOTS; // каталог для снимков экрана (необязательно)

let browser, page;
const errors = [];

async function api(path, init = {}) {
  const r = await fetch(`${URL}/api/v1${path}`, {
    ...init,
    headers: { ...(init.headers ?? {}), ...(TOKEN ? { Authorization: `Bearer ${TOKEN}` } : {}) },
  });
  assert.ok(r.ok, `${path}: HTTP ${r.status}`);
  return r.json();
}

async function shot(name) {
  if (SHOTS) await page.screenshot({ path: join(SHOTS, `${name}.png`), fullPage: true });
}

before(async () => {
  assert.ok(TOKEN, "KG_UI_TOKEN is required (admin API token)");
  browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: "ru-RU" });
  page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(`pageerror: ${e.message}`));
  page.on("console", (m) => m.type() === "error" && !m.text().startsWith("Failed to load resource") && errors.push(`console: ${m.text()}`));
  // HTTP-ошибки с адресом; 422 — ожидаемый отказ БД при нарушении правила категории (проверяется отдельно)
  page.on("response", (r) => r.status() >= 400 && r.status() !== 422 && errors.push(`http ${r.status()} ${r.url()}`));
  await page.goto(URL);
  await page.evaluate(([t]) => {
    localStorage.setItem("kaspigoods.token", t);
    localStorage.setItem("kaspigoods.lang", "ru");
  }, [TOKEN]);
});

after(async () => {
  await browser?.close();
});

test("Главная: статистика совпадает с API", async () => {
  const o = await api("/overview");
  await page.goto(ADMIN);
  await page.getByText("Подтверждённые и неподтверждённые записи").waitFor();
  const raw = await page.locator("main").innerText();
  const text = raw.replace(/\s/g, "");
  assert.ok(text.includes(o.categories.toLocaleString("ru-RU").replace(/\s/g, "")), "число категорий");
  assert.ok(text.includes(o.subcategories.toLocaleString("ru-RU").replace(/\s/g, "")), "число подкатегорий");
  assert.ok(text.includes(`Характеристики${o.attributes}`), "число характеристик");
  assert.ok(text.includes(`Товары${o.products}`), "число товаров");
  assert.ok(raw.includes("Последние операции импорта"));
  await page.getByText("ui-local-admin").or(page.getByText(/admin/)).first().waitFor();
  await shot("01-dashboard");
});

test("Категории: дерево Google + демо, раскрытие ветки, поиск, карточка", async () => {
  const roots = await api("/categories?limit=500");
  await page.goto(`${ADMIN}/categories`);
  const tree = page.locator("aside ~ div main ul").first();
  await page.getByText("Выберите категорию в дереве слева").waitFor();
  // все корни загружены
  await page.waitForFunction((n) => document.querySelectorAll("main ul > li").length >= n, roots.total);
  // раскрыть первый корень Google
  const g = roots.items.find((c) => c.source === "google_product_taxonomy");
  const row = page.locator("main li", { hasText: g.name }).first();
  await row.getByRole("button", { name: "Развернуть" }).click();
  await row.locator("ul li").first().waitFor();
  // поиск по синониму
  await page.getByPlaceholder("Поиск по названию, синониму, коду…").fill("Смартфоны");
  await page.getByText(/Найдено: \d+/).waitFor();
  await page.locator("main li", { hasText: "demo.phones.smartphones" }).first().click();
  await page.getByText("Характеристики категории").waitFor();
  const panel = await page.locator("main").innerText();
  assert.ok(panel.includes("demo.phones.smartphones"), "код категории");
  assert.ok(panel.includes("Операционная система"), "характеристика категории");
  assert.ok(/Названия[\s\S]*RU[\s\S]*KK[\s\S]*EN/.test(panel), "названия ru/kk/en");
  void tree;
  await shot("02-categories");
});

test("Характеристики: список и карточка с привязанными категориями", async () => {
  const list = await api("/attributes?limit=1");
  await page.goto(`${ADMIN}/attributes`);
  await page.getByText(`из ${list.total.toLocaleString("ru-RU")}`).waitFor();
  await page.getByPlaceholder("Название, код, синоним…").fill("demo.color");
  await page.locator("tbody tr", { hasText: "demo.color" }).first().getByRole("link").click();
  await page.waitForURL(/\/attributes\/\d+$/);
  await page.getByText(/Привязанные категории \(\d+\)/).waitFor();
  const t = await page.locator("main").innerText();
  assert.ok(t.includes("Допустимые значения"));
  assert.ok(t.includes("Смартфоны"));
  await shot("03-attribute");
});

let createdId = 0;
const field = (code) => page.locator(`[data-attr="${code}"]`);
const SKU = `DEMO-UI-E2E-${Date.now()}`;

test("Товар: создание, выбор категории, динамические характеристики, сохранение и повторное открытие", async () => {
  await page.goto(`${ADMIN}/products/new`);
  await page.getByRole("heading", { name: "Новый товар" }).waitFor();
  await page.getByLabel("Название (RU)").fill("Смартфон UI-тест (демо)");
  await page.getByLabel("SKU").fill(SKU);
  await page.getByLabel("Источник данных").selectOption("demo");
  // выбор категории в дереве
  await page.getByRole("button", { name: "Выбрать" }).first().click();
  const dlg = page.getByRole("dialog");
  await dlg.getByPlaceholder("Поиск по названию, синониму, коду…").fill("Смартфоны");
  await dlg.locator("li", { hasText: "demo.phones.smartphones" }).first().click();
  await dlg.getByRole("button", { name: "Выбрать" }).click();
  await page.getByText("Телефоны и гаджеты › Смартфоны").waitFor();
  // форма характеристик сформирована по категории
  await page.getByRole("tab", { name: /Характеристики \(\d+\)/ }).click();
  await page.getByText("Операционная система").waitFor();
  await field("demo.smartphone_os").locator("select").selectOption({ label: "Android" });
  await field("demo.color").locator("select").selectOption({ label: "черный" });
  await field("demo.screen_diagonal").locator("input").fill("6.5");
  await field("demo.ram_size").locator("input").fill("8192");
  await field("demo.ram_size").locator("select").selectOption("mb");
  await field("demo.has_nfc").locator("select").selectOption("true");
  await shot("04-new-product-form");
  await page.getByRole("button", { name: "Создать товар" }).click();
  await page.waitForURL(/\/products\/\d+$/);
  createdId = Number(page.url().split("/").pop());
  await page.getByText("Товар создан и сохранён в PostgreSQL").waitFor();

  // проверка в базе через API
  const card = await api(`/admin/products/${createdId}`);
  assert.equal(card.sku, SKU);
  assert.equal(card.status, "draft");
  assert.equal(card.is_demo, true);
  assert.equal(card.primary_category.code, "demo.phones.smartphones");
  const v = Object.fromEntries(card.values.map((x) => [x.attribute_code, x]));
  assert.equal(v["demo.smartphone_os"].option_code, "android");
  assert.equal(v["demo.has_nfc"].value_boolean, true);
  assert.equal(v["demo.ram_size"].value_normalized, "8", "8192 МБ пересчитаны в 8 ГБ");
  assert.equal(card.variants.length, 1);
  assert.equal(card.variants[0].values.find((x) => x.attribute_code === "demo.color").option_code, "black", "ось варианта — на варианте");

  // повторное открытие карточки
  await page.reload();
  await page.getByRole("tab", { name: /Характеристики/ }).click();
  await page.getByText("Операционная система").waitFor();
  assert.equal(await field("demo.screen_diagonal").locator("input").inputValue(), "6.5");
  assert.equal(await field("demo.has_nfc").locator("select").inputValue(), "true");
  assert.equal(await field("demo.smartphone_os").locator("select").locator("option:checked").innerText(), "Android");
  await shot("05-product-card");
});

test("Товар: смена категории меняет набор характеристик, лишние значения удаляются", async () => {
  assert.ok(createdId > 0);
  await page.goto(`${ADMIN}/products/${createdId}`);
  await page.getByRole("button", { name: "Сменить" }).first().click();
  const dlg = page.getByRole("dialog");
  await dlg.getByPlaceholder("Поиск по названию, синониму, коду…").fill("Ноутбуки");
  await dlg.locator("li", { hasText: "demo.computers.laptops" }).first().click();
  await dlg.getByRole("button", { name: "Выбрать" }).click();
  await page.getByText("Компьютеры › Ноутбуки и аксессуары › Ноутбуки").first().waitFor();
  await page.getByRole("tab", { name: /Характеристики/ }).click();
  await field("demo.cpu_model").waitFor();
  assert.equal(await field("demo.sim_count").count(), 0, "характеристика смартфона исчезла");
  assert.equal(await field("demo.smartphone_os").count(), 0, "ОС смартфона заменена ОС ноутбука");
  await field("demo.laptop_os").waitFor();
  await page.getByText(/будут удалены значения характеристик/).waitFor();
  await field("demo.cpu_model").locator("input").fill("DemoCore UI-1");
  await shot("06-category-changed");
  // 6.5" нарушает правило категории «Ноутбуки» (min 10): БД отклоняет сохранение целиком, категория не меняется
  await page.getByRole("button", { name: "Сохранить" }).click();
  await page.getByText(/VALUE_RULE_VIOLATION/).first().waitFor();
  assert.equal((await api(`/admin/products/${createdId}`)).primary_category.code, "demo.phones.smartphones", "откат всей транзакции");
  await field("demo.screen_diagonal").locator("input").fill("14");
  await field("demo.ssd_size").locator("input").fill("512");
  await page.getByRole("button", { name: "Сохранить" }).click();
  await page.getByText(/Сохранено: общие данные и характеристики/).waitFor();
  const card = await api(`/admin/products/${createdId}`);
  assert.equal(card.primary_category.code, "demo.computers.laptops");
  const codes = card.values.map((x) => x.attribute_code);
  assert.ok(codes.includes("demo.cpu_model"));
  assert.ok(!codes.includes("demo.smartphone_os"), "значения вне новой категории удалены");
  assert.ok(card.values.every((x) => x.in_category));
});

test("API отклоняет характеристику вне категорий товара", async () => {
  const r = await fetch(`${URL}/api/v1/admin/products/${createdId}/attributes`, {
    method: "PUT",
    headers: { "Content-Type": "application/json", Authorization: `Bearer ${TOKEN}` },
    body: JSON.stringify({ values: [{ attribute_id: 999999, string: "x" }] }),
  });
  assert.equal(r.status, 409);
});

test("Импорт: предварительный просмотр CSV и dry-run без записи в каталог", async () => {
  const dir = mkdtempSync(join(tmpdir(), "kg-ui-"));
  const f = join(dir, "demo_tree.csv");
  writeFileSync(f, "code;parent_code;name_ru\nUI-E2E-1;;Тестовый корень (демо)\nUI-E2E-2;UI-E2E-1;Тестовый лист (демо)\n");
  const before = (await api("/overview")).categories;
  await page.goto(`${ADMIN}/import`);
  await page.locator('input[type="file"]').setInputFiles(f);
  await page.getByText(/Разделитель «;», колонок 3/).waitFor();
  await page.getByLabel("Источник данных").selectOption("demo");
  await page.getByRole("button", { name: "Проверить (dry-run)" }).click();
  await page.getByText("dry-run: в базу ничего не записано").waitFor();
  const t = await page.locator("main").innerText();
  assert.ok(/Прочитано\s*2/.test(t), "прочитано 2 записи");
  assert.equal((await api("/overview")).categories, before, "dry-run не меняет каталог");
  await page.getByText("История импорта").waitFor();
  await shot("07-import");
});

test("Остальные разделы открываются без ошибок", async () => {
  for (const [path, text] of [
    ["/attribute-groups", "Группы характеристик"],
    ["/options", "Допустимые значения"],
    ["/brands", "DemoMobile"],
    ["/manufacturers", "Производители"],
    ["/sellers", "Демо-магазин"],
    ["/sources", "google_product_taxonomy"],
    ["/mappings", "Сопоставление категорий"],
    ["/units", "Пересчёт"],
    ["/settings", "Токен администратора"],
  ]) {
    await page.goto(`${ADMIN}${path}`);
    await page.getByText(text).first().waitFor({ timeout: 15000 });
  }
  await shot("08-units");
  assert.deepEqual(errors, [], "ошибки в браузере");
});
