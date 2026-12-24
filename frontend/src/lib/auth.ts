// Чистые функции входа администратора (проверяются unit-тестами).

/** Проверка полномочия; catalog:write включает product:write (то же правило в backend). */
export function allows(permissions: string[] | undefined, perm: string): boolean {
  if (!permissions) return false;
  return permissions.includes(perm) || (perm === "product:write" && permissions.includes("catalog:write"));
}

/** Куда вернуться после входа: только страницы /admin этого же сайта, иначе /admin. */
export function safeNext(next: string | null | undefined): string {
  if (!next || !/^\/admin(\/|\?|$)/.test(next) || /[\\\u0000-\u001f]/.test(next)) return "/admin";
  const u = new URL(next, "http://local");
  if (u.origin !== "http://local" || !/^\/admin(\/|$)/.test(u.pathname) || /^\/admin\/login(\/|$)/.test(u.pathname)) return "/admin";
  return u.pathname + u.search;
}

export function loginPath(path: string, ended: boolean): string {
  const q = new URLSearchParams();
  const next = safeNext(path);
  if (next !== "/admin") q.set("next", next);
  if (ended) q.set("ended", "1");
  return `/admin/login${q.size ? `?${q}` : ""}`;
}
