"use client";

import { usePathname, useRouter } from "next/navigation";
import { useEffect } from "react";
import { Shell } from "@/components/shell";
import { ErrorBox, Spinner, UiLang } from "@/components/ui";
import { loginPath } from "@/lib/auth";
import { translator } from "@/lib/i18n";
import { useSettings } from "./settings";

/**
 * Показывает интерфейс управления только после входа. Это удобство, а не защита: данные закрыты в backend,
 * который проверяет сессию и полномочия на каждом запросе.
 */
export function AdminGate({ children }: { children: React.ReactNode }) {
  const path = usePathname();
  const router = useRouter();
  const { auth, ready, refreshMe, lang } = useSettings();
  const isLogin = path === "/admin/login";

  useEffect(() => {
    if (ready && auth === "loading") void refreshMe();
  }, [ready, auth, refreshMe]);

  useEffect(() => {
    if (!isLogin && (auth === "out" || auth === "ended")) router.replace(loginPath(path + window.location.search, auth === "ended"));
  }, [auth, isLogin, path, router]);

  if (isLogin) return children;
  if (auth === "in") return <Shell>{children}</Shell>;
  return (
    <UiLang lang={lang}>
      <div className="flex min-h-screen items-center justify-center bg-slate-50">
        {auth === "error" ? <ErrorBox error={translator(lang)("err.offline")} onRetry={() => void refreshMe()} /> : <Spinner />}
      </div>
    </UiLang>
  );
}
