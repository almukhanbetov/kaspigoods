import axios, { AxiosError } from "axios";

export const TOKEN_KEY = "kaspigoods.token";
export const LANG_KEY = "kaspigoods.lang";

export type Lang = "ru" | "kk" | "en";

export function getToken(): string {
  if (typeof window === "undefined") return "";
  return window.localStorage.getItem(TOKEN_KEY) ?? "";
}

export function getLang(): Lang {
  if (typeof window === "undefined") return "ru";
  const l = window.localStorage.getItem(LANG_KEY);
  return l === "kk" || l === "en" ? l : "ru";
}

/**
 * Axios-клиент backend KASPIGOODS. Запросы идут на тот же origin (/api/v1), Next.js проксирует их в Go API.
 * Токен администратора хранится только в localStorage браузера оператора (вводится в «Настройках»)
 * и передаётся в заголовке Authorization: Bearer.
 */
export const api = axios.create({ baseURL: "/api/v1", timeout: 120_000 });

api.interceptors.request.use((cfg) => {
  const t = getToken();
  if (t) cfg.headers.set("Authorization", `Bearer ${t}`);
  const p = (cfg.params ?? {}) as Record<string, unknown>;
  if (p.lang === undefined) cfg.params = { ...p, lang: getLang() };
  return cfg;
});

export interface ApiErrorBody {
  error?: string;
  message?: string;
  code?: string;
  detail?: string;
  missing_permission?: string;
}

/** Человекочитаемое сообщение об ошибке API (с кодом правила БД, если он есть). */
export function errorMessage(e: unknown): string {
  if (e instanceof AxiosError) {
    const b = e.response?.data as ApiErrorBody | undefined;
    if (e.response?.status === 401) return "Нужен токен администратора: укажите его в разделе «Настройки».";
    if (e.response?.status === 403) return `Недостаточно прав${b?.missing_permission ? `: ${b.missing_permission}` : ""}.`;
    if (b?.message) return b.code ? `${b.message} [${b.code}]` : b.message;
    if (b?.error) return b.error;
    if (e.code === "ECONNABORTED") return "Превышено время ожидания ответа backend.";
    if (!e.response) return "Backend недоступен. Проверьте, что API запущен.";
    return `HTTP ${e.response.status}`;
  }
  return e instanceof Error ? e.message : String(e);
}

/** Подробности нарушения правил БД (detail из catalog_raise), если они есть. */
export function errorDetail(e: unknown): string | undefined {
  if (e instanceof AxiosError) return (e.response?.data as ApiErrorBody | undefined)?.detail;
  return undefined;
}

export interface Page<T> {
  items: T[];
  total: number;
}
