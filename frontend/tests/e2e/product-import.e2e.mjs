// Сквозная проверка импорта товаров из Excel (STAGE 05) в настоящем браузере.
//
//   KG_E2E_PRODUCT_IMPORT=1 KG_UI_URL=http://127.0.0.1:3011 KG_UI_LOGIN=<логин admin> KG_UI_PASSWORD=<пароль> \
//   KG_UI_TOKEN=<API-токен admin для сверки данных> npm run test:e2e
//
// ВНИМАНИЕ: тест записывает товары, источник и продавца. Запускайте его только на отдельной тестовой копии БД;
// без KG_E2E_PRODUCT_IMPORT=1 он пропускается. Все данные вымышленные.
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, describe, test } from "node:test";
import { chromium } from "playwright-core";
import { signIn } from "./login.mjs";
import { xlsx } from "./xlsx.mjs";

const URL = process.env.KG_UI_URL ?? "http://127.0.0.1:3001";
const TOKEN = process.env.KG_UI_TOKEN ?? "";
const CHROME = process.env.CHROME_PATH ?? "/usr/bin/google-chrome";
const SHOTS = process.env.KG_UI_SHOTS;
const skip = process.env.KG_E2E_PRODUCT_IMPORT === "1" ? false : "KG_E2E_PRODUCT_IMPORT=1 не задан (тест пишет в БД)";

const run = Date.now().toString(36);
const SOURCE = `e2e-src-${run}`;
const SELLER = `e2e-seller-${run}`;
const GROUP = `E2E группа ${run}`;
const id = [randomUUID(), randomUUID(), randomUUID()];
const head = ["UUID", "Группы", "Тип", "Код", "Наименование", "Артикул", "Единица измерения", "Цена: Цена продажи", "Валюта (Цена продажи)", "Закупочная цена", "Валюта (Закупочная цена)", "Архивный", "Примечание склада"];
const book = (price) => [
  head,
  [id[0], GROUP, "Товар", `K1-${run}`, `Е2Е товар один ${run}`, `A1-${run}`, "шт", price, "тенге", "73519", "тенге", "нет", "полка 1"],
  [id[1], GROUP, "Товар", "", `Е2Е товар два ${run}`, "", "шт", "2500", "тенге", "73519", "тенге", "нет", ""],
  [id[2], "", "Товар", `K3-${run}`, `Е2Е товар три ${run}`, `A3-${run}`, "шт", "49", "доллар", "", "", "да", ""],
  ["", GROUP, "Товар", `K4-${run}`, `Е2Е без UUID ${run}`, `A4-${run}`, "шт", "100", "тенге", "", "", "нет", ""],
];

let browser, page, dir;
const errors = [];

const call = (path, init = {}, token = TOKEN) =>
  fetch(`${URL}/api/v1${path}`, { ...init, headers: { ...(init.headers ?? {}), ...(token ? { Authorization: `Bearer ${token}` } : {}) } });

async function api(path) {
  const r = await call(path);
  assert.ok(r.ok, `${path}: HTTP ${r.status}`);
  return r.json();
}

async function shot(name) {
  if (SHOTS) await page.screenshot({ path: join(SHOTS, `${name}.png`), fullPage: true });
}

function save(name, data) {
  const f = join(dir, name);
  writeFileSync(f, data);
  return f;
}

const button = (name) => page.getByRole("button", { name, exact: true });
const main = async () => (await page.locator("main").innerText()).replace(/\u00a0/g, " ");
const stat = async (label, n) => assert.match(await main(), new RegExp(`${label}\\s*\\n?\\s*${n}(?!\\d)`), `${label} = ${n}`);

async function openProducts(lang = "ru") {
  await page.evaluate((l) => localStorage.setItem("kaspigoods.lang", l), lang);
  await page.goto(`${URL}/admin/import`);
  await page.locator("select").filter({ has: page.locator('option[value="products"]') }).selectOption("products");
}

async function upload(file) {
  await page.locator('input[type="file"]').setInputFiles(file);
}

describe("Импорт товаров из Excel", { skip }, () => {
  before(async () => {
    assert.ok(TOKEN, "KG_UI_TOKEN is required (admin API token)");
    dir = mkdtempSync(join(tmpdir(), "kg-e2e-"));
    browser = await chromium.launch({ executablePath: CHROME, headless: true });
    const ctx = await browser.newContext({ viewport: { width: 1600, height: 1000 }, locale: "ru-RU", acceptDownloads: true });
    page = await ctx.newPage();
    page.setDefaultTimeout(15_000);
    await signIn(page, URL);
    page.on("pageerror", (e) => errors.push(`pageerror: ${e.message}`));
    page.on("console", (m) => m.type() === "error" && !m.text().startsWith("Failed to load resource") && errors.push(`console: ${m.text()}`));
    page.on("response", (r) => r.status() >= 400 && r.status() !== 422 && errors.push(`http ${r.status()} ${r.url()}`));
  });
  after(async () => browser?.close());

  test("интерфейс на трёх языках", async () => {
    for (const [lang, texts, foreign] of [
      ["kk", ["Не импорттаймыз", "Бағандарды сәйкестендіру", "Мұрағаттағы тауарлар", "Тауарларды қолмен тексеру", "Импорт тарихы"], /Источник данных|Архивные товары|Загрузка…|Нет данных/],
      ["en", ["What to import", "Column mapping", "Archived products", "Manual product review", "Import history"], /Источник данных|Сопоставление столбцов|Загрузка…|Нет данных/],
      ["ru", ["Что импортируем", "Сопоставление столбцов", "Архивные товары", "Ручная проверка товаров", "История импорта"], /Column mapping/],
    ]) {
      await openProducts(lang);
      for (const x of texts) await page.getByText(x, { exact: true }).first().waitFor();
      assert.doesNotMatch(await main(), foreign, lang);
      await shot(`import-${lang}`);
    }
  });

  test("файл, который не является XLSX, отклоняется понятным сообщением", async () => {
    await openProducts();
    await upload(save("broken.xlsx", "это не архив"));
    await page.getByText("Файл не удалось прочитать как XLSX.").waitFor();
    assert.ok(await button("Проверить (dry-run)").isDisabled());
  });

  test("структура, сопоставление столбцов и проверка без записи", async () => {
    const was = await api("/overview");
    await openProducts();
    await upload(save("products.xlsx", xlsx(book("1000"), "Товары Е2Е")));
    const map = page.getByTestId("mapping");
    const field = (k) => map.locator(`tr[data-field="${k}"] select`);
    await field("uuid").waitFor();
    assert.equal(await field("uuid").inputValue(), "0");
    assert.equal(await field("price").inputValue(), "7");
    assert.equal(await page.getByLabel("Лист").inputValue(), "Товары Е2Е");
    assert.equal(await page.getByLabel("Строка заголовков").inputValue(), "1");
    await page.getByText("Столбцы без сопоставления: 1").waitFor();

    // источник DIDAR предложен, но продавец — только явный выбор
    await page.getByText("Выберите продавца.").waitFor();
    assert.ok(await button("Проверить (dry-run)").isDisabled());
    const ns = page.getByLabel("Новый источник");
    if (!(await ns.isChecked())) await ns.check();
    await page.getByLabel("Источник данных").fill(SOURCE);
    await page.getByLabel("Название источника").fill(`E2E ${run}`);
    await page.getByLabel("Новый продавец").check();
    await page.getByRole("textbox", { name: "Продавец*" }).fill(SELLER);
    await page.getByLabel("Название продавца").fill(`E2E продавец ${run}`);

    // ручное изменение: обязательное поле снято → проверка недоступна, затем возвращено
    await field("name").selectOption("");
    await page.getByText("Не сопоставлено обязательное поле: Наименование.").waitFor();
    assert.ok(await button("Проверить (dry-run)").isDisabled());
    await field("name").selectOption("4");
    assert.ok(await button("Импортировать").isDisabled(), "без проверки импорт недоступен");

    await button("Проверить (dry-run)").click();
    await page.getByText("dry-run: в базу ничего не записано").waitFor();
    await stat("Прочитано", 4);
    await stat("Добавлено", 3);
    await stat("Отклонено", 1);
    await page.getByRole("cell", { name: "EMPTY_UUID" }).first().waitFor();
    const outcome = page.locator("main > div > div", { hasText: "dry-run: в базу ничего не записано" }).last();
    assert.ok(!(await outcome.innerText()).includes("73519"), "закупочная цена не выводится в результате");
    const now = await api("/overview");
    assert.equal(now.products, was.products, "проверка не меняет каталог");
    assert.ok(!(await api("/data-sources")).items.some((s) => s.code === SOURCE), "проверка не создаёт источник");
    await shot("import-dry-run");

    // отчёт об ошибках
    const [d] = await Promise.all([page.waitForEvent("download"), button("Скачать отчёт об ошибках").click()]);
    const csv = readFileSync(await d.path(), "utf8");
    assert.match(csv, /Строка;Уровень;Код/);
    assert.match(csv, /5;error;EMPTY_UUID/);
    assert.ok(!csv.includes("73519"), "в отчёте нет закупочных цен");

    // изменение настройки отменяет проверку
    await page.getByLabel("Архивные товары").selectOption("skip");
    assert.ok(await button("Импортировать").isDisabled());
    await page.getByLabel("Архивные товары").selectOption("archive");
  });

  test("подтверждённый импорт и повторный запуск", async () => {
    await button("Проверить (dry-run)").click();
    await page.getByText("dry-run: в базу ничего не записано").waitFor();
    await button("Импортировать").click();
    const dlg = page.getByRole("dialog");
    await dlg.getByText(/Новых: 3, обновлений: 0, отклонено строк: 1/).waitFor();
    await dlg.getByRole("button", { name: "Импортировать" }).click();
    await page.getByText("Импорт завершён").waitFor();
    await stat("Добавлено", 3);
    await shot("import-done");

    const q = await api(`/admin/product-reviews?source=${SOURCE}&limit=100`);
    assert.ok(q.total > 0, "неоднозначное ушло в очередь проверки");
    // источник не дублируется, а выбирается из списка
    assert.equal((await api("/data-sources")).items.filter((s) => s.code === SOURCE).length, 1);
    await page.waitForFunction((s) => [...document.querySelectorAll("select")].some((x) => x.value === s), SOURCE);

    await button("Проверить (dry-run)").click();
    await page.getByText("dry-run: в базу ничего не записано").waitFor();
    await stat("Добавлено", 0);
    await stat("Без изменений", 3);

    // изменилась только цена одного товара
    await upload(save("products2.xlsx", xlsx(book("1150"), "Товары Е2Е")));
    await page.getByTestId("mapping").locator('tr[data-field="uuid"]').waitFor();
    await button("Проверить (dry-run)").click();
    await page.getByText("dry-run: в базу ничего не записано").waitFor();
    await stat("Обновлено", 1);
    await button("Импортировать").click();
    await page.getByRole("dialog").getByRole("button", { name: "Импортировать" }).click();
    await page.getByText("Импорт завершён").waitFor();
    await stat("Изменено цен", 1);
  });

  test("сопоставление группы и классификация товаров", async () => {
    await page.getByRole("tab", { name: /Группы/ }).click();
    // название группы есть и в очереди проверки: нужна строка с кнопкой сопоставления
    await page.locator("main tr", { hasText: GROUP }).getByRole("button", { name: "Сопоставить" }).click();
    const dlg = page.getByRole("dialog");
    await dlg.getByPlaceholder("Поиск по названию, синониму, коду…").fill("Смартфоны");
    await dlg.locator("li", { hasText: "demo.phones.smartphones" }).first().click();
    await dlg.getByRole("button", { name: "Выбрать" }).click();
    await page.getByText(/Группа сопоставлена:/).waitFor();
    await button("Применить категории к товарам").click();
    await page.getByText("Товаров перенесено в категории: 2").waitFor();
    await shot("import-groups");
  });

  test("очередь ручной проверки: запись закрывается оператором", async () => {
    const was = (await api(`/admin/product-reviews?source=${SOURCE}`)).total;
    const card = page.locator("main > div > div", { hasText: "Ручная проверка товаров" }).last();
    await openProducts();
    const filtered = page.waitForResponse((r) => r.url().includes("/admin/product-reviews") && r.url().includes("CODE_MISSING"));
    await card.getByLabel("Причина").selectOption("CODE_MISSING");
    await filtered;
    await page.waitForFunction((t) => [...document.querySelectorAll("tbody tr")].filter((r) => r.textContent.includes(t)).length <= 1, `Е2Е товар два ${run}`);
    const row = card.locator("tbody tr", { hasText: `Е2Е товар два ${run}` });
    // очередь общая: нужная запись может быть не на первой странице
    while ((await row.count()) === 0) {
      const first = await card.locator("tbody tr").first().innerText();
      await card.getByRole("button", { name: "Вперёд" }).click();
      await page.waitForFunction((x) => ![...document.querySelectorAll("tbody tr")].some((r) => r.innerText === x), first);
    }
    await row.getByRole("button", { name: "Решено" }).click();
    await row.waitFor({ state: "detached" });
    assert.equal((await api(`/admin/product-reviews?source=${SOURCE}`)).total, was - 1);
  });

  test("закупочная цена: видна администратору в карточке и отсутствует в публичных ответах", async () => {
    const q = await api(`/admin/product-reviews?source=${SOURCE}&status=all&limit=100`);
    const pid = q.items.find((x) => x.external_id === id[1]).product_id;
    await page.goto(`${URL}/admin/products/${pid}`);
    await page.getByRole("tab", { name: /Источник/ }).click();
    await page.getByText(id[1]).waitFor();
    assert.match(await main(), /73\s?519/);
    await shot("import-product-card");
    for (const p of ["/overview", "/data-sources", `/products?limit=100&q=${run}`, "/storefront/categories", "/sellers?limit=500"]) {
      const r = await call(p, {}, "");
      assert.ok(r.ok, `${p}: HTTP ${r.status}`);
      assert.ok(!(await r.text()).includes("73519"), `${p}: закупочная цена в публичном ответе`);
    }
    assert.equal((await call(`/products/${pid}`, {}, "")).status, 404, "черновик не виден на витрине");
    assert.equal((await call(`/admin/products/${pid}/source-records`, {}, "")).status, 401);
  });

  test("в браузере не было ошибок", () => assert.deepEqual(errors, []));
});
