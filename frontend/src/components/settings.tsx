"use client";

import { createContext, useCallback, useContext, useEffect, useState } from "react";
import { api, LANG_KEY, LEGACY_TOKEN_KEY, onSignedOut, setCsrf, type Lang } from "@/lib/api";
import { allows } from "@/lib/auth";

export interface Principal {
  login: string;
  name: string;
  role: string;
  permissions: string[];
  expires_at?: string;
  csrf_token?: string;
}

/** loading — сессия ещё не проверена; out — входа нет; ended — сессия закончилась во время работы; error — backend недоступен. */
export type AuthStatus = "loading" | "in" | "out" | "ended" | "error";

interface Settings {
  lang: Lang;
  setLang: (l: Lang) => void;
  me: Principal | null;
  auth: AuthStatus;
  can: (perm: string) => boolean;
  refreshMe: () => Promise<void>;
  signIn: (login: string, password: string) => Promise<void>;
  signOut: () => Promise<void>;
  /** Новая сессия, выданная backend (после смены пароля). */
  accept: (p: Principal) => void;
  ready: boolean;
}

const Ctx = createContext<Settings | null>(null);

/**
 * Язык и вход администратора. Сессия живёт в HttpOnly-cookie и недоступна JavaScript; здесь хранятся только
 * сведения об учётной записи и CSRF-токен — в памяти страницы, не в localStorage.
 */
export function SettingsProvider({ children }: { children: React.ReactNode }) {
  const [lang, setLangState] = useState<Lang>("ru");
  const [me, setMe] = useState<Principal | null>(null);
  const [auth, setAuth] = useState<AuthStatus>("loading");
  const [ready, setReady] = useState(false);

  useEffect(() => {
    const l = window.localStorage.getItem(LANG_KEY);
    if (l === "kk" || l === "en" || l === "ru") setLangState(l);
    // до STAGE 06 здесь лежал API-токен администратора: убираем его из браузера
    window.localStorage.removeItem(LEGACY_TOKEN_KEY);
    setReady(true);
    return onSignedOut(() => {
      setMe(null);
      setAuth((s) => (s === "in" ? "ended" : s === "loading" ? "out" : s));
    });
  }, []);

  const accept = useCallback((p: Principal) => {
    setCsrf(p.csrf_token ?? "");
    setMe(p);
    setAuth("in");
  }, []);

  const refreshMe = useCallback(async () => {
    try {
      accept((await api.get<Principal>("/auth/me")).data);
    } catch (e) {
      const status = (e as { response?: { status?: number } }).response?.status;
      if (status !== 401) setAuth("error"); // 401 обработан onSignedOut
    }
  }, [accept]);

  const signIn = useCallback(
    async (login: string, password: string) => accept((await api.post<Principal>("/auth/login", { login, password })).data),
    [accept],
  );

  const signOut = useCallback(async () => {
    await api.post("/auth/logout");
    setCsrf("");
    setMe(null);
    setAuth("out");
  }, []);

  const setLang = (l: Lang) => {
    window.localStorage.setItem(LANG_KEY, l);
    setLangState(l);
  };
  const can = (perm: string) => allows(me?.permissions, perm);

  return <Ctx.Provider value={{ lang, setLang, me, auth, can, refreshMe, signIn, signOut, accept, ready }}>{children}</Ctx.Provider>;
}

export function useSettings(): Settings {
  const v = useContext(Ctx);
  if (!v) throw new Error("SettingsProvider missing");
  return v;
}
