import axios, { AxiosError } from "axios";
import { translator } from "./i18n";

/** Ключ localStorage, где до STAGE 06 хранился API-токен. Больше не используется, при загрузке удаляется. */
export const LEGACY_TOKEN_KEY = "kaspigoods.token";
export const LANG_KEY = "kaspigoods.lang";

export type Lang = "ru" | "kk" | "en";

export function getLang(): Lang {
  if (typeof window === "undefined") return "ru";
  const l = window.localStorage.getItem(LANG_KEY);
  return l === "kk" || l === "en" ? l : "ru";
}

/**
 * Axios-клиент backend KASPIGOODS. Запросы идут на тот же origin (/api/v1), Next.js проксирует их в Go API.
 * Администратора определяет HttpOnly-cookie сессии: браузер отправляет её сам, JavaScript её не видит.
 * Изменяющие запросы дополнительно несут CSRF-токен, который хранится только в памяти страницы.
 */
export const api = axios.create({ baseURL: "/api/v1", timeout: 120_000 });

let csrf = "";
export function setCsrf(token: string) {
  csrf = token;
}

const signedOut = new Set<() => void>();
/** Подписка на ответ 401 «сессии нет». Возвращает функцию отписки. */
export function onSignedOut(fn: () => void): () => void {
  signedOut.add(fn);
  return () => {
    signedOut.delete(fn);
  };
}

const safe = (method?: string) => /^(get|head|options)$/i.test(method ?? "get");

api.interceptors.request.use((cfg) => {
  if (csrf && !safe(cfg.method)) cfg.headers.set("X-CSRF-Token", csrf);
  const p = (cfg.params ?? {}) as Record<string, unknown>;
  if (p.lang === undefined) cfg.params = { ...p, lang: getLang() };
  return cfg;
});

api.interceptors.response.use(undefined, async (e: unknown) => {
  if (e instanceof AxiosError) {
    const code = (e.response?.data as ApiErrorBody | undefined)?.error;
    const cfg = e.config as (typeof e.config & { csrfRetried?: boolean }) | undefined;
    if (e.response?.status === 401 && code !== "invalid_credentials") {
      csrf = "";
      signedOut.forEach((fn) => fn());
    } else if (code === "csrf_failed" && cfg && !cfg.csrfRetried && !cfg.url?.endsWith("/auth/login")) {
      // вход выполнен заново в другой вкладке: cookie уже новая, а CSRF-токен этой вкладки — старый
      csrf = (await api.get<{ csrf_token?: string }>("/auth/me")).data.csrf_token ?? "";
      cfg.csrfRetried = true;
      return api.request(cfg);
    }
  }
  throw e;
});

export interface ApiErrorBody {
  error?: string;
  message?: string;
  code?: string;
  detail?: string;
  missing_permission?: string;
}

/** Человекочитаемое сообщение об ошибке API (с кодом правила БД, если он есть). */
export function errorMessage(e: unknown, lang: Lang = "ru"): string {
  const t = translator(lang);
  if (e instanceof AxiosError) {
    const b = e.response?.data as ApiErrorBody | undefined;
    if (e.response?.status === 401) return t(b?.error === "invalid_credentials" ? "err.invalid_credentials" : "err.token");
    if (e.response?.status === 403) return `${t("err.forbidden")}${b?.missing_permission ? `: ${b.missing_permission}` : ""}.`;
    // известные коды API переводятся; исходный текст сервера остаётся в errorDetail
    const known = b?.error ? t.maybe(`err.${b.error}`) : undefined;
    if (known) return known;
    if (b?.message) return b.code ? `${b.message} [${b.code}]` : b.message;
    if (b?.error) return b.error;
    if (e.code === "ECONNABORTED") return t("err.timeout");
    if (!e.response) return t("err.offline");
    return `HTTP ${e.response.status}`;
  }
  return e instanceof Error ? e.message : String(e);
}

/** Подробности нарушения правил БД (detail из catalog_raise), если они есть. */
export function errorDetail(e: unknown): string | undefined {
  if (e instanceof AxiosError) {
    const b = e.response?.data as ApiErrorBody | undefined;
    return b?.detail ?? (b?.error && translator("ru").maybe(`err.${b.error}`) ? b.message : undefined);
  }
  return undefined;
}

export interface Page<T> {
  items: T[];
  total: number;
}
