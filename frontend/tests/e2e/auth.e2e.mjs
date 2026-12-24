// Сквозная проверка входа администраторов (STAGE 06) в настоящем браузере.
//
//   KG_E2E_AUTH=1 KG_UI_URL=http://127.0.0.1:3011 KG_E2E_ADMIN=<логин admin> KG_UI_PASSWORD=<пароль> \
//   KG_E2E_OPERATOR=<логин operator> KG_E2E_VIEWER=<логин viewer> KG_E2E_PSQL="docker exec … psql … -d <тестовая БД> -Atc" npm run test:e2e
//
// У всех трёх учётных записей один тестовый пароль; KG_E2E_ADMIN — не та запись, под которой идут другие тесты. Запускайте только на отдельной тестовой копии БД: сценарий
// завершает сессии, временно меняет пароль viewer и (через KG_E2E_PSQL) старит сессию. Без KG_E2E_AUTH=1 пропускается.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { join } from "node:path";
import { after, before, describe, test } from "node:test";
import { chromium } from "playwright-core";
import { fill, PASSWORD, signIn } from "./login.mjs";

const URL = process.env.KG_UI_URL ?? "http://127.0.0.1:3001";
const CHROME = process.env.CHROME_PATH ?? "/usr/bin/google-chrome";
const SHOTS = process.env.KG_UI_SHOTS;
const LOGIN = process.env.KG_E2E_ADMIN ?? "";
const OPERATOR = process.env.KG_E2E_OPERATOR ?? "";
const VIEWER = process.env.KG_E2E_VIEWER ?? "";
const PSQL = process.env.KG_E2E_PSQL;
const skip = process.env.KG_E2E_AUTH === "1" ? false : "KG_E2E_AUTH=1 не задан (тест меняет сессии и пароль)";

let browser;
const errors = [];
const seen = []; // все адреса запросов: в них не должно быть пароля и токенов

async function open(lang = "ru", viewport = { width: 1280, height: 800 }) {
  const ctx = await browser.newContext({ viewport, locale: "ru-RU" });
  await ctx.addInitScript((l) => localStorage.getItem("kaspigoods.lang") ?? localStorage.setItem("kaspigoods.lang", l), lang);
  const page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("request", (r) => seen.push(r.url()));
  return page;
}
const shot = async (page, name) => SHOTS && page.screenshot({ path: join(SHOTS, `${name}.png`), fullPage: true });
const cookie = async (page) => (await page.context().cookies()).find((c) => c.name.endsWith("kg_admin"));
const status = (page, path, init) =>
  page.evaluate(async ([p, i]) => (await fetch(`/api/v1${p}`, i)).status, [path, init]);

describe("Вход администраторов", { skip }, () => {
  before(async () => {
    assert.ok(LOGIN && PASSWORD && OPERATOR && VIEWER, "нужны KG_E2E_ADMIN, KG_UI_PASSWORD, KG_E2E_OPERATOR, KG_E2E_VIEWER");
    browser = await chromium.launch({ executablePath: CHROME, headless: true });
  });
  after(async () => browser?.close());

  test("без входа: перенаправление, данные закрыты, витрина открыта", async () => {
    const page = await open();
    await page.goto(`${URL}/admin/products?q=x`);
    await page.waitForURL(/\/admin\/login\?next=%2Fadmin%2Fproducts%3Fq%3Dx$/);
    assert.equal(await page.getByTestId("account").count(), 0);
    assert.equal(await page.getByText("Сессия завершена").count(), 0, "первый вход — без сообщения о завершении");
    assert.equal(await status(page, "/admin/auth-events"), 401);
    assert.equal(await status(page, "/auth/me"), 401);
    await page.goto(URL);
    assert.equal(await status(page, "/categories?limit=1"), 200);
    const h = (await fetch(`${URL}/admin/login`)).headers.get("content-security-policy") ?? "";
    assert.match(h, /frame-ancestors 'none'/);
    await page.context().close();
  });

  test("неверный пароль: общая ошибка, пароль не показан и очищен, языки", async () => {
    const page = await open();
    await page.goto(`${URL}/admin/login`);
    await page.locator("#password").fill("Пароль-для-показа");
    assert.equal(await page.locator("#password").getAttribute("type"), "password");
    await page.getByRole("button", { name: "Показать пароль" }).click();
    assert.equal(await page.locator("#password").getAttribute("type"), "text");
    await page.getByRole("button", { name: "Скрыть пароль" }).click();
    await shot(page, "auth-01-login-ru");
    await fill(page, `nobody-${Date.now()}`, "wrong-password-123");
    await page.getByRole("alert").filter({ hasText: "Неверный логин или пароль." }).waitFor();
    assert.equal(await page.locator("#password").inputValue(), "");
    assert.equal(await cookie(page), undefined);
    await shot(page, "auth-02-wrong");
    for (const [l, submit] of [["kk", "Кіру"], ["en", "Sign in"], ["ru", "Войти"]]) {
      await page.getByRole("button", { name: l, exact: true }).click();
      await page.getByRole("button", { name: submit, exact: true }).waitFor();
      await shot(page, `auth-03-login-${l}`);
    }
    await page.context().close();
  });

  test("успешный вход: возврат на страницу, имя, роль, ничего секретного в браузере", async () => {
    const page = await open();
    await page.goto(URL);
    await page.evaluate(() => localStorage.setItem("kaspigoods.token", "old-token"));
    await page.goto(`${URL}/admin/products`);
    await page.waitForURL(/\/admin\/login/);
    await fill(page, `  ${LOGIN.toUpperCase()} `, PASSWORD); // логин не зависит от регистра и пробелов
    await page.waitForURL(`${URL}/admin/products`);
    assert.match(await page.getByTestId("account").innerText(), /Администратор/);
    await shot(page, "auth-04-header");
    const c = await cookie(page);
    assert.ok(c.httpOnly && c.sameSite === "Strict" && c.path === "/", JSON.stringify({ ...c, value: "…" }));
    const store = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie]));
    assert.ok(!store.includes(c.value) && !store.includes("old-token") && !/token|csrf/i.test(store), "в хранилище браузера нет токенов");
    // чужой сайт не может изменить данные: без CSRF-токена запрос с cookie отклоняется
    assert.equal(await status(page, "/admin/products", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }), 403);
    await page.reload();
    await page.getByTestId("account").waitFor();
    await page.goto(`${URL}/admin/login`);
    await page.waitForURL(`${URL}/admin`);
    for (const [l, role, out] of [["kk", "Әкімші", "Шығу"], ["en", "Administrator", "Sign out"], ["ru", "Администратор", "Выйти"]]) {
      await page.locator("header").getByRole("button", { name: l, exact: true }).click();
      await page.getByTestId("account").getByText(role).waitFor();
      await page.getByRole("button", { name: out, exact: true }).waitFor();
    }
    // выход
    await page.getByRole("button", { name: "Выйти", exact: true }).click();
    await page.waitForURL(/\/admin\/login/);
    assert.equal(await cookie(page), undefined, "cookie удалена");
    await page.context().addCookies([{ ...c }]);
    assert.equal(await status(page, "/auth/me"), 401, "старая cookie после выхода не действует");
    await page.context().close();
  });

  test("отзыв сессии с другого устройства", async () => {
    const a = await open();
    const b = await open();
    await signIn(a, URL, LOGIN);
    await signIn(b, URL, LOGIN);
    await b.goto(`${URL}/admin/settings`);
    await b.getByText("эта сессия").waitFor();
    await shot(b, "auth-05-settings");
    await b.getByRole("button", { name: "Завершить остальные" }).click();
    await b.waitForFunction(() => document.querySelectorAll("table tbody tr").length === 1);
    await a.getByRole("link", { name: "Товары" }).first().click();
    await a.waitForURL(/\/admin\/login\?.*ended=1/);
    await a.getByText("Сессия завершена. Войдите снова.").waitFor();
    await shot(a, "auth-06-ended");
    assert.equal(await status(b, "/auth/me"), 200, "своя сессия осталась");
    await a.context().close();
    await b.context().close();
  });

  test("истёкшая сессия", { skip: PSQL ? false : "KG_E2E_PSQL не задан" }, async () => {
    const page = await open();
    await signIn(page, URL, LOGIN);
    const id = await page.evaluate(async () => (await (await fetch("/api/v1/auth/sessions")).json()).items.find((s) => s.current).id);
    const [cmd, ...args] = PSQL.split(" ");
    execFileSync(cmd, [...args, `update admin_sessions set created_at = now() - interval '2 day', last_seen_at = now() - interval '1 day', expires_at = now() - interval '1 minute' where id = ${Number(id)}`]);
    await page.goto(`${URL}/admin/categories`);
    await page.waitForURL(/\/admin\/login/);
    assert.equal(await status(page, "/auth/me"), 401);
    await page.context().close();
  });

  test("оператор: товары — да, категории — нет, закупочных цен нет", async () => {
    const page = await open();
    await signIn(page, URL, OPERATOR);
    assert.match(await page.getByTestId("account").innerText(), /Оператор/);
    const me = await page.evaluate(async () => (await fetch("/api/v1/auth/me")).json());
    assert.deepEqual([...me.permissions].sort(), ["catalog:read", "import:read", "import:run", "mapping:read", "product:write"]);
    await page.goto(`${URL}/admin/categories`);
    await page.getByRole("heading").first().waitFor();
    const h = { "Content-Type": "application/json", "X-CSRF-Token": me.csrf_token };
    assert.equal(await status(page, "/admin/categories", { method: "POST", headers: h, body: "{}" }), 403);
    assert.notEqual(await status(page, "/admin/products", { method: "POST", headers: h, body: "{}" }), 403);
    assert.equal(await status(page, "/admin/auth-events"), 403);
    await page.context().close();
  });

  test("viewer: только чтение; смена пароля", async () => {
    const page = await open();
    await signIn(page, URL, VIEWER);
    const me = await page.evaluate(async () => (await fetch("/api/v1/auth/me")).json());
    const h = { "Content-Type": "application/json", "X-CSRF-Token": me.csrf_token };
    for (const p of ["/admin/products", "/admin/categories"]) assert.equal(await status(page, p, { method: "POST", headers: h, body: "{}" }), 403, p);
    const other = await open();
    await signIn(other, URL, VIEWER);
    const change = async (cur, next) => {
      await page.goto(`${URL}/admin/settings`);
      await page.locator('input[name="current"]').fill(cur);
      await page.locator('input[name="next"]').fill(next);
      await page.locator('input[name="repeat"]').fill(next);
      await page.getByRole("button", { name: "Сменить пароль", exact: true }).click();
    };
    const fresh = "Vremennyi-Parol-7391";
    await change("wrong-current-000", fresh);
    await page.getByText("Текущий пароль указан неверно.").waitFor();
    await change(PASSWORD, "short");
    await page.getByText(/Пароль не подходит/).waitFor();
    await change(PASSWORD, fresh);
    await page.getByText("Пароль изменён, остальные сессии завершены.").waitFor();
    assert.equal(await status(other, "/auth/me"), 401, "другая сессия завершена");
    await change(fresh, PASSWORD);
    await page.getByText("Пароль изменён, остальные сессии завершены.").waitFor();
    await other.context().close();
    await page.context().close();
  });

  test("подбор пароля блокируется; телефон", async () => {
    const page = await open("ru", { width: 375, height: 740 });
    await page.goto(`${URL}/admin/login`);
    const who = `guess-${Date.now()}`;
    for (let i = 0; i < 6; i++) {
      const done = page.waitForResponse((r) => r.url().includes("/auth/login"));
      await fill(page, who, `wrong-password-${i}`);
      const s = (await done).status();
      assert.equal(s, i < 5 ? 401 : 429, `попытка ${i + 1}`);
      await page.getByRole("alert").filter({ hasText: i < 5 ? "Неверный логин" : "Слишком много" }).waitFor();
    }
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "нет горизонтальной прокрутки");
    await shot(page, "auth-07-mobile-blocked");
    await page.context().close();
  });

  test("в адресах запросов нет секретов, ошибок страницы нет", () => {
    assert.ok(!seen.some((u) => u.includes(encodeURIComponent(PASSWORD)) || /password=|token=|csrf/i.test(u)));
    assert.deepEqual(errors, []);
  });
});
