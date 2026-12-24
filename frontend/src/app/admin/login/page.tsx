"use client";

import { Eye, EyeOff, LogIn } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { useSettings } from "@/components/settings";
import { Logo } from "@/components/store/shell";
import { Button, cx, inputCls, Notice } from "@/components/ui";
import { errorMessage, type Lang } from "@/lib/api";
import { safeNext } from "@/lib/auth";
import { translator } from "@/lib/i18n";

export default function LoginPage() {
  const { lang, setLang, auth, ready, signIn } = useSettings();
  const t = translator(lang);
  const router = useRouter();
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [show, setShow] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [ended, setEnded] = useState(false);
  const pw = useRef<HTMLInputElement>(null);

  useEffect(() => setEnded(new URLSearchParams(window.location.search).has("ended")), []);
  useEffect(() => {
    if (auth === "in") router.replace(safeNext(new URLSearchParams(window.location.search).get("next")));
  }, [auth, router]);
  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !login.trim() || !password) return;
    setBusy(true);
    setErr("");
    try {
      await signIn(login, password);
      setPassword("");
    } catch (x) {
      setErr(errorMessage(x, lang));
      setPassword("");
      setBusy(false);
      pw.current?.focus();
    }
  };

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-slate-50 px-4 py-10 text-slate-800">
      <main className="w-full max-w-sm">
        <div className="mb-6 flex items-center justify-between">
          <Link href="/" aria-label="KASPIGOODS">
            <Logo />
          </Link>
          <div className="flex overflow-hidden rounded-md border border-slate-300 text-xs" role="group" aria-label="Язык / Тіл / Language">
            {(["ru", "kk", "en"] as Lang[]).map((l) => (
              <button
                key={l}
                type="button"
                aria-pressed={lang === l}
                onClick={() => {
                  setLang(l);
                  setErr("");
                }}
                className={cx("px-2 py-1 uppercase", lang === l ? "bg-sky-600 text-white" : "bg-white text-slate-600 hover:bg-slate-50")}
              >
                {l}
              </button>
            ))}
          </div>
        </div>
        {/* method=post: даже без JavaScript пароль не попадёт в адрес страницы */}
        <form method="post" onSubmit={submit} className="space-y-4 rounded-lg border border-slate-200 bg-white p-6 shadow-sm">
          <div>
            <h1 className="text-lg font-semibold text-slate-900">{t("login.title")}</h1>
            <p className="mt-1 text-sm text-slate-500">{t("login.sub")}</p>
          </div>
          {ended && !err && <Notice tone="amber">{t("login.ended")}</Notice>}
          {err && (
            <div role="alert" className="rounded-md border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800">
              {err}
            </div>
          )}
          <div>
            <label htmlFor="login" className="mb-1 block text-sm font-medium text-slate-700">
              {t("login.login")}
            </label>
            <input
              id="login"
              name="login"
              autoFocus
              autoComplete="username"
              autoCapitalize="none"
              spellCheck={false}
              maxLength={64}
              value={login}
              onChange={(e) => setLogin(e.target.value)}
              className={cx(inputCls, "py-2")}
            />
          </div>
          <div>
            <label htmlFor="password" className="mb-1 block text-sm font-medium text-slate-700">
              {t("login.password")}
            </label>
            <div className="relative">
              <input
                id="password"
                name="password"
                ref={pw}
                type={show ? "text" : "password"}
                autoComplete="current-password"
                autoCapitalize="none"
                spellCheck={false}
                maxLength={256}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className={cx(inputCls, "py-2 pr-10")}
              />
              <button
                type="button"
                onClick={() => setShow((v) => !v)}
                aria-label={t(show ? "login.hide" : "login.show")}
                title={t(show ? "login.hide" : "login.show")}
                className="absolute inset-y-0 right-0 flex w-10 items-center justify-center text-slate-400 hover:text-slate-700"
              >
                {show ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </button>
            </div>
          </div>
          <Button type="submit" variant="primary" loading={busy || auth === "in"} disabled={!ready || !login.trim() || !password} className="w-full justify-center py-2">
            {!busy && auth !== "in" && <LogIn className="h-4 w-4" />} {t("login.submit")}
          </Button>
        </form>
        <p className="mt-4 text-center text-sm">
          <Link href="/" className="text-sky-700 hover:underline">
            {t("login.store")}
          </Link>
        </p>
      </main>
    </div>
  );
}
