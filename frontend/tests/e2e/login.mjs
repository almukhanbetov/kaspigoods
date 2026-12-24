// Вход администратора через страницу /admin/login. Логин и пароль — только из переменных окружения.
import assert from "node:assert/strict";

export const LOGIN = process.env.KG_UI_LOGIN ?? "";
export const PASSWORD = process.env.KG_UI_PASSWORD ?? "";

export async function fill(page, login, password) {
  await page.locator("#login").fill(login);
  await page.locator("#password").fill(password);
  await page.locator('button[type="submit"]').click();
}

export async function signIn(page, url, login = LOGIN, password = PASSWORD) {
  assert.ok(login && password, "KG_UI_LOGIN and KG_UI_PASSWORD are required (importer users create)");
  await page.goto(`${url}/admin/login`);
  await fill(page, login, password);
  await page.getByTestId("account").waitFor();
}
