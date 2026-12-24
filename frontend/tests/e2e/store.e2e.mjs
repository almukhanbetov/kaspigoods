// Браузерные e2e-тесты публичной витрины (STAGE 04D): реальные Go API и PostgreSQL, системный Chrome.
// Запуск (API и UI уже запущены):
//   KG_UI_URL=http://127.0.0.1:3001 CHROME_PATH=/usr/bin/google-chrome npm run test:e2e
// Токен не нужен: витрина читает только публичные endpoint'ы. Для сверки с БД используется psql в контейнере
// (docker compose exec postgres), только SELECT.
import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { chromium } from "playwright-core";

const URL = process.env.KG_UI_URL ?? "http://127.0.0.1:3001";
const CHROME = process.env.CHROME_PATH ?? "/usr/bin/google-chrome";
const SHOTS = process.env.KG_UI_SHOTS;
const ROOT = new globalThis.URL("../../..", import.meta.url).pathname;

let browser, page;
const errors = [];
let expected404 = false;

async function api(path) {
  const r = await fetch(`${URL}/api/v1${path}`);
  assert.equal(r.status, 200, `${path}: HTTP ${r.status}`);
  return r.json();
}

/** SELECT в рабочей БД через psql контейнера (без изменений данных). */
function sql(query) {
  const out = execFileSync("docker", ["compose", "exec", "-T", "postgres", "psql", "-U", "kaspigoods", "-d", "kaspigoods", "-AtX", "-c", query], {
    cwd: ROOT,
    encoding: "utf8",
  });
  return out.trim();
}

async function shot(name) {
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/store-${name}.png`, fullPage: true });
}

const total = async () => Number((await page.getByTestId("total").innerText()).replace(/\D/g, ""));
async function waitTotal(n) {
  await page.waitForFunction((n) => document.querySelector('[data-testid="total"]')?.textContent?.replace(/\D/g, "") === String(n), n, { timeout: 15000 });
}

before(async () => {
  browser = await chromium.launch({ executablePath: CHROME });
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: "ru-RU" });
  page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(`pageerror: ${e.message}`));
  page.on("response", (r) => {
    if (r.status() === 401 && r.url().includes("/auth/me")) return; // страница входа: сессии ещё нет
    if (r.status() >= 400 && !(expected404 && r.status() === 404)) errors.push(`http ${r.status()} ${r.url()}`);
  });
  await page.goto(URL);
  await page.evaluate(() => {
    localStorage.setItem("kaspigoods.lang", "ru");
    localStorage.removeItem("kaspigoods.city");
  });
});

after(async () => {
  await browser?.close();
});

test("Главная: шапка, категории с товарами и новые товары из API", async () => {
  const roots = (await api("/storefront/categories?nonempty=true")).items;
  const published = (await api("/products?limit=1&facets=false")).total;
  await page.goto(URL);
  await page.getByRole("search").waitFor();
  await page.getByRole("button", { name: "Все категории" }).waitFor();
  await page.getByLabel("Город").first().waitFor();
  await page.getByRole("link", { name: "Управление" }).first().waitFor();
  await page.locator("[data-root]").first().waitFor();
  const shown = await page.locator("[data-root]").evaluateAll((els) => els.map((e) => e.getAttribute("data-root")));
  assert.deepEqual(shown, roots.map((r) => r.slug), "корневые категории с товарами");
  await page.locator("[data-product]").first().waitFor();
  assert.ok((await page.locator("main").innerText()).includes(`${published} товаров`), "число опубликованных товаров");
  assert.ok((await page.locator("[data-product]").count()) > 0);
  await page.getByText("Демонстрационные данные KASPIGOODS").first().waitFor();
  await shot("01-home");
});

test("Меню «Все категории»: корни и подкатегории при наведении", async () => {
  await page.goto(URL);
  await page.getByRole("button", { name: "Все категории" }).click();
  const dlg = page.getByRole("dialog");
  await dlg.getByRole("link", { name: /Строительство и ремонт/ }).first().hover();
  await dlg.getByRole("link", { name: /^Инструменты/ }).first().waitFor();
  await shot("02-menu");
  await dlg.getByRole("link", { name: /^Инструменты/ }).first().click();
  await page.waitForURL(/\/catalog\/[a-z0-9-]+$/);
  await page.getByTestId("category-title").getByText("Инструменты").waitFor();
});

test("Дерево категорий: раскрытие подкатегорий, счётчики и переход", async () => {
  const root = (await api("/categories/demo.construction")).slug;
  await page.goto(`${URL}/catalog/${root}`);
  const tree = page.locator("aside").first();
  const node = tree.locator(`[data-cat="${root}"]`);
  await node.waitFor();
  const tools = await api("/categories/demo.construction.tools");
  // ветка текущей категории раскрыта автоматически: видны дочерние узлы с числом товаров
  const toolsNode = tree.locator(`[data-cat="${tools.slug}"]`);
  await toolsNode.waitFor();
  const kids = (await api(`/storefront/categories?parent=${tools.id}&nonempty=true`)).items;
  assert.ok(kids.length > 0);
  await toolsNode.locator(":scope > div > button").click(); // раскрыть «Инструменты»
  const power = tree.locator(`[data-cat="${kids[0].slug}"]`);
  await power.waitFor();
  assert.ok((await power.innerText()).includes(String(kids[0].product_count)), "число товаров в подкатегории");
  await toolsNode.locator(":scope > div > button").click(); // свернуть
  await power.waitFor({ state: "detached" });
  await toolsNode.locator(":scope > div > button").click();
  await power.locator(":scope > div a").click();
  await page.waitForURL(new RegExp(`/catalog/${kids[0].slug}$`));
  await waitTotal(kids[0].product_count);
  // «Только с товарами» выключено → появляются категории Google без товаров
  const before = await tree.locator("[data-cat]").count();
  await tree.getByLabel("Только с товарами").uncheck();
  await page.waitForFunction((n) => document.querySelectorAll("aside [data-cat]").length > n, before);
  await shot("03-tree");
});

test("Поиск товаров из шапки", async () => {
  const q = "дрель";
  const res = await api(`/products?q=${encodeURIComponent(q)}&limit=1&facets=false`);
  assert.ok(res.total > 0, "демо-дрели есть в БД");
  await page.goto(URL);
  await page.getByRole("search").getByRole("searchbox").fill(q);
  await page.getByRole("search").getByRole("button").click();
  await page.waitForURL(/\/search\?q=/);
  await page.getByTestId("query").getByText(q).waitFor();
  await waitTotal(res.total);
  assert.equal(await page.locator("[data-product]").count(), res.total);
  await shot("04-search");
});

test("Динамические фильтры: у каждой категории свои характеристики", async () => {
  const cats = {
    drills: "demo.construction.tools.power.drills",
    mixes: "demo.construction.materials.dry_mixes",
    faucets: "demo.construction.plumbing.faucets",
    phones: "demo.phones.smartphones",
  };
  const shown = {};
  for (const [k, code] of Object.entries(cats)) {
    const c = await api(`/categories/${code}`);
    const res = await api(`/products?category=${c.id}&limit=1`);
    await page.goto(`${URL}/catalog/${c.slug}`);
    await waitTotal(res.total);
    await page.locator("[data-facet]").first().waitFor();
    const codes = await page.locator("[data-facet]").evaluateAll((els) => els.map((e) => e.getAttribute("data-facet")));
    // в DOM — ровно непустые фасеты API для этой категории (плюс цена/наличие/бренд)
    const expected = res.facets
      .filter((f) => (f.kind === "options" ? f.values.some((v) => v.count > 0) : f.kind === "boolean" ? f.true_count || f.false_count : f.products_with_value > 0))
      .map((f) => f.code);
    assert.deepEqual(codes.filter((x) => x.includes(".")), expected, `фасеты ${code}`);
    shown[k] = new Set(expected);
  }
  // фильтры не общие для всех товаров
  assert.ok([...shown.drills].some((c) => !shown.phones.has(c)));
  assert.ok([...shown.phones].every((c) => !shown.mixes.has(c) || c === "demo.warranty_months"), "у цемента нет фильтров смартфона");
  assert.notDeepEqual([...shown.faucets], [...shown.drills]);
  assert.ok(shown.phones.has("demo.screen_diagonal") && shown.phones.has("demo.ram_size"), "смартфоны: память, диагональ");

  // фильтр-список: дрели → тип питания
  const drills = await api(`/categories/${cats.drills}`);
  const f = (await api(`/products?category=${drills.id}&limit=1`)).facets.find((x) => x.kind === "options" && x.values.filter((v) => v.count > 0).length > 1);
  assert.ok(f, "у дрелей есть фасет-список с несколькими значениями");
  const opt = f.values.find((v) => v.count > 0);
  await page.goto(`${URL}/catalog/${drills.slug}`);
  await page.locator(`[data-option="${f.code}:${opt.code}"]`).getByRole("checkbox").click();
  await page.waitForURL(new RegExp(`f\\.${f.code.replace(/\./g, "\\.")}=${opt.code}`));
  await waitTotal(opt.count);
  await shot("05-filter-option");

  // числовой фильтр: смартфоны с диагональю от 6.5
  const phones = await api(`/categories/${cats.phones}`);
  const expectedN = (await api(`/products?category=${phones.id}&min.demo.screen_diagonal=6.5&limit=1`)).total;
  await page.goto(`${URL}/catalog/${phones.slug}`);
  const box = page.locator('[data-facet="demo.screen_diagonal"]');
  await box.getByLabel(/от$/).fill("6.5");
  await box.getByRole("button", { name: "Применить" }).click();
  await page.waitForURL(/min\.demo\.screen_diagonal=6\.5/);
  await waitTotal(expectedN);

  // цена и бренд
  const pr = (await api(`/products?category=${phones.id}&limit=1`)).price_range;
  await page.goto(`${URL}/catalog/${phones.slug}`);
  const price = page.locator('[data-facet="price"]');
  await price.getByLabel(/до$/).fill(String(pr.min));
  await price.getByRole("button", { name: "Применить" }).click();
  await page.waitForURL(/price_max=/);
  await waitTotal((await api(`/products?category=${phones.id}&price_max=${pr.min}&limit=1`)).total);
  await page.getByRole("button", { name: "Сбросить все фильтры" }).click();
  await waitTotal((await api(`/products?category=${phones.id}&limit=1`)).total);
  const brand = (await api(`/products?category=${phones.id}&limit=1`)).brands[0];
  await page.locator(`[data-option="brand:${brand.slug}"]`).getByRole("checkbox").click();
  await page.waitForURL(new RegExp(`brand=${brand.slug}`));
  await waitTotal(brand.count);
});

test("Карточка товара: характеристики из PostgreSQL, вкладки, продавцы", async () => {
  const slug = "demo-phone-001";
  const p = await api(`/products/${slug}`);
  await page.goto(`${URL}/catalog/${p.category.slug}`);
  await page.locator(`[data-product="${slug}"]`).getByRole("link", { name: p.name }).click();
  await page.waitForURL(new RegExp(`/product/${slug}$`));
  await page.getByTestId("product-name").getByText(p.name).waitFor();
  await page.getByText("Нет фото").first().waitFor(); // нейтральная заглушка: файл изображения не опубликован

  // продавцы (вкладка по умолчанию): строки = активные предложения в БД
  const offers = Number(sql(`SELECT count(*) FROM seller_products sp JOIN offers o ON o.seller_product_id = sp.id AND o.status = 'active'
    JOIN products p ON p.id = sp.product_id WHERE p.slug = '${slug}'`));
  await page.getByTestId("offers").waitFor();
  assert.equal(await page.getByTestId("offers").locator("> div").count(), offers);

  // характеристики: таблица по группам, значения совпадают с product_attribute_values
  await page.getByRole("tab", { name: "Характеристики" }).click();
  await page.getByTestId("specs").waitFor();
  const rows = await page.locator("[data-spec]").evaluateAll((els) =>
    Object.fromEntries(els.map((e) => [e.getAttribute("data-spec"), e.querySelector("td").textContent.trim()])),
  );
  const db = sql(`SELECT a.code || '|' || coalesce(trim_scale(v.value_numeric)::text, o.code, v.value_boolean::text, v.value_string, v.value_date::text)
    FROM product_attribute_values v JOIN products p ON p.id = v.product_id JOIN attributes a ON a.id = v.attribute_id
    LEFT JOIN attribute_options o ON o.id = v.option_id WHERE p.slug = '${slug}' ORDER BY a.code`)
    .split("\n")
    .map((l) => l.split("|"));
  assert.ok(db.length >= 8, "значения характеристик в БД");
  for (const [code, raw] of db) {
    assert.ok(code in rows, `характеристика ${code} показана`);
    if (/^\d+(\.\d+)?$/.test(raw)) assert.ok(rows[code].startsWith(raw), `${code}: ${rows[code]} ← ${raw}`);
  }
  assert.equal(rows["demo.ram_size"], "8 ГБ");
  assert.equal(rows["demo.has_nfc"], "да");
  const groups = await page.getByTestId("specs").locator("h3").allInnerTexts();
  assert.deepEqual(groups, p.spec_groups.map((g) => g.name).filter(Boolean), "группы характеристик");
  await shot("06-specs");

  // варианты, описание, документы
  await page.getByRole("tab", { name: /Варианты товара/ }).click();
  const variants = Number(sql(`SELECT count(*) FROM product_variants v JOIN products p ON p.id = v.product_id WHERE p.slug = '${slug}' AND v.status = 'active'`));
  assert.equal(await page.getByTestId("variants").locator("tbody tr").count(), variants);
  await page.getByRole("tab", { name: "Описание" }).click();
  await page.getByRole("tabpanel").waitFor();
  await page.getByRole("tab", { name: "Документы" }).click();
  await page.getByRole("tabpanel").getByText(p.documents.length ? /Декларация/ : "Документов нет.").first().waitFor();
});

test("Город меняет цены на карточке товара", async () => {
  await page.goto(`${URL}/product/demo-phone-001`);
  await page.getByTestId("product-name").waitFor();
  await page.getByLabel("Город").first().selectOption("almaty");
  await page.locator("aside").getByText("Алматы").waitFor();
  assert.equal(await page.evaluate(() => localStorage.getItem("kaspigoods.city")), "almaty");
  await page.getByLabel("Город").first().selectOption("");
});

test("Бренды и страница бренда", async () => {
  const b = await api("/brands/demotools");
  await page.goto(`${URL}/brands`);
  await page.locator(`[data-brand="${b.slug}"]`).click();
  await page.waitForURL(/\/brand\/demotools$/);
  await page.getByTestId("brand-title").getByText(b.name).waitFor();
  await waitTotal(b.products);
});

test("Языки: KK переводит интерфейс и данные", async () => {
  await page.goto(`${URL}/catalog/smartphones`);
  await page.getByTestId("category-title").waitFor();
  await page.getByRole("button", { name: "kk" }).click();
  await page.getByPlaceholder("Тауарларды іздеу").waitFor();
  const kk = sql(`SELECT t.name FROM category_translations t JOIN categories c ON c.id = t.category_id WHERE c.code = 'demo.phones.smartphones' AND t.locale = 'kk'`);
  await page.getByTestId("category-title").getByText(kk).waitFor();
  await page.getByRole("button", { name: "ru" }).click();
  await page.getByPlaceholder("Поиск товаров").waitFor();
});

test("Переход между витриной и интерфейсом управления", async () => {
  await page.goto(URL);
  await page.getByRole("link", { name: "Управление" }).first().click();
  // без входа управление закрыто: открывается страница входа, с неё можно вернуться на витрину
  await page.waitForURL(/\/admin\/login$/);
  await page.getByRole("heading", { name: "Вход в управление каталогом" }).waitFor();
  await page.getByRole("link", { name: "На витрину" }).click();
  await page.waitForURL((u) => new globalThis.URL(u).pathname === "/");
  await page.getByRole("search").waitFor();
});

test("Неопубликованный товар не показывается; несуществующий — сообщение", async () => {
  const draft = sql(`SELECT slug FROM products WHERE status = 'draft' ORDER BY id LIMIT 1`);
  expected404 = true;
  for (const slug of [draft, "no-such-product-xyz"]) {
    await page.goto(`${URL}/product/${slug}`);
    await page.getByText("Товар не найден или ещё не опубликован.").waitFor();
  }
  expected404 = false;
});

test("Мобильная версия: меню и панель фильтров", async () => {
  const m = await browser.newPage({ viewport: { width: 390, height: 844 } });
  m.on("pageerror", (e) => errors.push(`mobile pageerror: ${e.message}`));
  await m.goto(`${URL}/catalog/smartphones`);
  await m.getByRole("button", { name: /Фильтры/ }).click();
  await m.locator('[data-facet="demo.screen_diagonal"]:visible').waitFor();
  await m.getByRole("button", { name: /Показать товары/ }).click();
  await m.getByRole("button", { name: "Меню" }).click();
  await m.getByRole("link", { name: "Все категории" }).waitFor();
  if (SHOTS) await m.screenshot({ path: `${SHOTS}/store-07-mobile.png` });
  const overflow = await m.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  assert.ok(overflow <= 1, `нет горизонтальной прокрутки (${overflow}px)`);
  await m.close();
});

test("Без ошибок HTTP и JavaScript", () => {
  assert.deepEqual(errors, []);
});
