"use client";

import { createContext, useCallback, useContext, useEffect, useState } from "react";
import { api, LANG_KEY, TOKEN_KEY, type Lang } from "@/lib/api";

export interface Principal {
  name: string;
  role: string;
  permissions: string[];
}

interface Settings {
  lang: Lang;
  setLang: (l: Lang) => void;
  token: string;
  setToken: (t: string) => void;
  me: Principal | null;
  meError: string | null;
  can: (perm: string) => boolean;
  refreshMe: () => void;
  ready: boolean;
}

const Ctx = createContext<Settings | null>(null);

export function SettingsProvider({ children }: { children: React.ReactNode }) {
  const [lang, setLangState] = useState<Lang>("ru");
  const [token, setTokenState] = useState("");
  const [me, setMe] = useState<Principal | null>(null);
  const [meError, setMeError] = useState<string | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    const l = window.localStorage.getItem(LANG_KEY);
    if (l === "kk" || l === "en" || l === "ru") setLangState(l);
    setTokenState(window.localStorage.getItem(TOKEN_KEY) ?? "");
    setReady(true);
  }, []);

  const refreshMe = useCallback(() => {
    if (!window.localStorage.getItem(TOKEN_KEY)) {
      setMe(null);
      setMeError(null);
      return;
    }
    api
      .get<Principal>("/admin/me")
      .then((r) => {
        setMe(r.data);
        setMeError(null);
      })
      .catch(() => {
        setMe(null);
        setMeError("Токен не принят backend");
      });
  }, []);

  useEffect(() => {
    if (ready) refreshMe();
  }, [ready, token, refreshMe]);

  const setLang = (l: Lang) => {
    window.localStorage.setItem(LANG_KEY, l);
    setLangState(l);
  };
  const setToken = (t: string) => {
    const v = t.trim();
    if (v) window.localStorage.setItem(TOKEN_KEY, v);
    else window.localStorage.removeItem(TOKEN_KEY);
    setTokenState(v);
  };
  const can = (perm: string) => !!me?.permissions?.includes(perm);

  return (
    <Ctx.Provider value={{ lang, setLang, token, setToken, me, meError, can, refreshMe, ready }}>{children}</Ctx.Provider>
  );
}

export function useSettings(): Settings {
  const v = useContext(Ctx);
  if (!v) throw new Error("SettingsProvider missing");
  return v;
}
