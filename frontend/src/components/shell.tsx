"use client";

import {
  Boxes,
  Building2,
  ChevronRight,
  Database,
  FolderTree,
  GitCompare,
  Home,
  LogOut,
  Layers,
  ListChecks,
  Menu,
  Package,
  Ruler,
  Settings,
  SlidersHorizontal,
  Store,
  Tag,
  Upload,
  UserRound,
} from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, useState } from "react";
import axios from "axios";
import { type Lang } from "@/lib/api";
import { translator } from "@/lib/i18n";
import { useSettings } from "./settings";
import { cx } from "./ui";

export const nav = [
  { href: "/admin", label: "Главная", icon: Home },
  { href: "/admin/categories", label: "Категории", icon: FolderTree },
  { href: "/admin/attributes", label: "Характеристики", icon: SlidersHorizontal },
  { href: "/admin/attribute-groups", label: "Группы характеристик", icon: Layers },
  { href: "/admin/options", label: "Допустимые значения", icon: ListChecks },
  { href: "/admin/products", label: "Товары", icon: Package },
  { href: "/admin/brands", label: "Бренды", icon: Tag },
  { href: "/admin/manufacturers", label: "Производители", icon: Building2 },
  { href: "/admin/sellers", label: "Продавцы", icon: Store },
  { href: "/admin/sources", label: "Источники данных", icon: Database },
  { href: "/admin/import", label: "Импорт", icon: Upload },
  { href: "/admin/mappings", label: "Сопоставление категорий", icon: GitCompare },
  { href: "/admin/units", label: "Единицы измерения", icon: Ruler },
  { href: "/admin/settings", label: "Настройки", icon: Settings },
];

// ---------- breadcrumbs ----------

interface Crumb {
  label: string;
  href?: string;
}
const CrumbCtx = createContext<{ extra: Crumb[]; setExtra: (c: Crumb[]) => void }>({ extra: [], setExtra: () => {} });

/** Страница добавляет свои звенья хлебных крошек (например, название товара). */
export function useCrumbs(c: Crumb[]) {
  const { setExtra } = useContext(CrumbCtx);
  const key = JSON.stringify(c);
  useEffect(() => {
    setExtra(JSON.parse(key));
    return () => setExtra([]);
  }, [key, setExtra]);
}

function Breadcrumbs() {
  const path = usePathname();
  const { extra } = useContext(CrumbCtx);
  const seg = path.split("/").filter(Boolean);
  const crumbs: Crumb[] = [{ label: "Главная", href: "/admin" }];
  if (seg.length > 1) {
    const item = nav.find((n) => n.href === `/admin/${seg[1]}`);
    if (item) crumbs.push({ label: item.label, href: item.href });
  }
  crumbs.push(...extra);
  return (
    <nav aria-label="Хлебные крошки" className="mb-3 flex flex-wrap items-center gap-1 text-xs text-slate-500">
      {crumbs.map((c, i) => (
        <span key={i} className="flex items-center gap-1">
          {i > 0 && <ChevronRight className="h-3 w-3 text-slate-300" />}
          {c.href && i < crumbs.length - 1 ? (
            <Link href={c.href} className="hover:text-sky-700">
              {c.label}
            </Link>
          ) : (
            <span className="text-slate-700">{c.label}</span>
          )}
        </span>
      ))}
    </nav>
  );
}

// ---------- layout ----------

function Header({ onMenu }: { onMenu: () => void }) {
  const { lang, setLang, me, signOut } = useSettings();
  const t = translator(lang);
  const [leaving, setLeaving] = useState(false);
  const [health, setHealth] = useState<"ok" | "down" | "?">("?");
  useEffect(() => {
    const check = () =>
      axios
        .get("/health/ready", { timeout: 10_000 })
        .then(() => setHealth("ok"))
        .catch(() => setHealth("down"));
    check();
    const timer = setInterval(check, 30_000);
    return () => clearInterval(timer);
  }, []);
  return (
    <header className="sticky top-0 z-30 flex h-12 items-center gap-3 border-b border-slate-200 bg-white px-3">
      <button type="button" className="rounded p-1 text-slate-500 hover:bg-slate-100 lg:hidden" onClick={onMenu} aria-label="Меню">
        <Menu className="h-5 w-5" />
      </button>
      <Link href="/admin" className="flex items-center gap-2 font-semibold text-slate-900">
        <Boxes className="h-5 w-5 text-sky-600" />
        KASPIGOODS
        <span className="hidden text-xs font-normal text-slate-400 sm:inline">управление каталогом</span>
      </Link>
      <div className="ml-auto flex items-center gap-3 text-xs">
        <Link href="/" className="flex items-center gap-1 rounded px-2 py-1 text-sky-700 hover:bg-sky-50" title="Публичный каталог">
          <Store className="h-3.5 w-3.5" />
          <span className="hidden sm:inline">Витрина</span>
        </Link>
        <span className="flex items-center gap-1.5 text-slate-500" title="Состояние backend и PostgreSQL (/health/ready)">
          <span className={cx("h-2 w-2 rounded-full", health === "ok" ? "bg-emerald-500" : health === "down" ? "bg-rose-500" : "bg-slate-300")} />
          <span className="hidden sm:inline">{health === "ok" ? "API и БД доступны" : health === "down" ? "API недоступен" : "…"}</span>
        </span>
        <div className="flex overflow-hidden rounded-md border border-slate-300" role="group" aria-label="Язык данных">
          {(["ru", "kk", "en"] as Lang[]).map((l) => (
            <button
              key={l}
              type="button"
              onClick={() => setLang(l)}
              className={cx("px-2 py-0.5 uppercase", lang === l ? "bg-sky-600 text-white" : "bg-white text-slate-600 hover:bg-slate-50")}
            >
              {l}
            </button>
          ))}
        </div>
        {me && (
          <>
            <Link
              href="/admin/settings"
              className="flex min-w-0 items-center gap-1.5 rounded px-2 py-1 text-slate-700 hover:bg-slate-100"
              title={`${me.login} · ${t.maybe(`role.${me.role}`) ?? me.role}`}
              data-testid="account"
            >
              <UserRound className="h-4 w-4 shrink-0 text-sky-600" />
              <span className="hidden max-w-40 truncate font-medium sm:inline">{me.name}</span>
              <span className="hidden rounded bg-slate-100 px-1.5 py-px text-[11px] text-slate-600 md:inline">{t.maybe(`role.${me.role}`) ?? me.role}</span>
            </Link>
            <button
              type="button"
              disabled={leaving}
              onClick={() => {
                setLeaving(true);
                signOut().catch(() => setLeaving(false));
              }}
              className="flex items-center gap-1 rounded border border-slate-300 px-2 py-1 text-slate-600 hover:bg-slate-50 disabled:opacity-50"
              aria-label={t("auth.logout")}
              title={t("auth.logout")}
            >
              <LogOut className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">{t("auth.logout")}</span>
            </button>
          </>
        )}
      </div>
    </header>
  );
}

function Sidebar({ open, onClose }: { open: boolean; onClose: () => void }) {
  const path = usePathname();
  return (
    <>
      {open && <div className="fixed inset-0 z-30 bg-slate-900/30 lg:hidden" onClick={onClose} />}
      <aside
        className={cx(
          "fixed bottom-0 left-0 top-12 z-40 w-60 overflow-y-auto border-r border-slate-200 bg-white py-2 transition-transform lg:sticky lg:z-0 lg:h-[calc(100vh-3rem)] lg:translate-x-0",
          open ? "translate-x-0" : "-translate-x-full",
        )}
      >
        <nav className="space-y-0.5 px-2">
          {nav.map((n) => {
            const active = n.href === "/admin" ? path === "/admin" : path === n.href || path.startsWith(n.href + "/");
            const Icon = n.icon;
            return (
              <Link
                key={n.href}
                href={n.href}
                onClick={onClose}
                className={cx(
                  "flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm",
                  active ? "bg-sky-50 font-medium text-sky-800" : "text-slate-600 hover:bg-slate-50 hover:text-slate-900",
                )}
              >
                <Icon className={cx("h-4 w-4", active ? "text-sky-600" : "text-slate-400")} />
                {n.label}
              </Link>
            );
          })}
        </nav>
      </aside>
    </>
  );
}

export function Shell({ children }: { children: React.ReactNode }) {
  const [menu, setMenu] = useState(false);
  const [extra, setExtra] = useState<Crumb[]>([]);
  return (
    <CrumbCtx.Provider value={{ extra, setExtra }}>
      <div className="min-h-screen bg-slate-50 text-slate-800">
        <Header onMenu={() => setMenu((v) => !v)} />
        <div className="flex">
          <Sidebar open={menu} onClose={() => setMenu(false)} />
          <div className="flex min-h-[calc(100vh-3rem)] min-w-0 flex-1 flex-col">
            <main className="flex-1 p-4 lg:p-6">
              <Breadcrumbs />
              {children}
            </main>
            <footer className="border-t border-slate-200 bg-white px-6 py-3 text-xs text-slate-400">
              KASPIGOODS · каталог товаров для Казахстана · данные из PostgreSQL через Backend API. Демо-записи помечены «демо»
              и не являются данными Kaspi.
            </footer>
          </div>
        </div>
      </div>
    </CrumbCtx.Provider>
  );
}
