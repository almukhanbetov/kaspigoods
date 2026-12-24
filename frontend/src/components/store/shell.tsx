"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { createContext, Suspense, useContext, useEffect, useRef, useState } from "react";
import { ChevronRight, LayoutGrid, MapPin, Menu, Search, Settings2, X } from "lucide-react";
import type { Lang } from "@/lib/api";
import { useSettings } from "@/components/settings";
import { cx } from "@/components/ui";
import { CITY_KEY, fmtCount, storeApi, tr, type City, type DictKey, type StoreCategory } from "@/lib/store";

interface StoreState {
  lang: Lang;
  t: (k: DictKey) => string;
  city: string;
  setCity: (c: string) => void;
  cities: City[];
}

const Ctx = createContext<StoreState | null>(null);

export function useStore(): StoreState {
  const v = useContext(Ctx);
  if (!v) throw new Error("useStore outside StoreShell");
  return v;
}

/** Логотип KASPIGOODS: собственный знак (коробка) и палитра sky/slate, как в интерфейсе управления. */
export function Logo({ compact }: { compact?: boolean }) {
  return (
    <span className="flex items-center gap-2">
      <svg viewBox="0 0 32 32" className="h-8 w-8 shrink-0" aria-hidden>
        <rect width="32" height="32" rx="8" fill="#0284c7" />
        <path d="M8 11l8-4 8 4v10l-8 4-8-4z" fill="none" stroke="#fff" strokeWidth="2" strokeLinejoin="round" />
        <path d="M8 11l8 4 8-4M16 15v10" fill="none" stroke="#fff" strokeWidth="2" strokeLinejoin="round" />
      </svg>
      {!compact && (
        <span className="text-lg font-bold tracking-tight text-slate-900">
          KASPI<span className="text-sky-600">GOODS</span>
        </span>
      )}
    </span>
  );
}

function CatalogMenu({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t, lang } = useStore();
  const [items, setItems] = useState<StoreCategory[]>();
  const [active, setActive] = useState<number>();
  useEffect(() => {
    if (!open || items) return;
    storeApi
      .get<{ items: StoreCategory[] }>("/storefront/categories", { params: { depth: 2, child_limit: 12 } })
      .then((r) => {
        setItems(r.data.items);
        const first = r.data.items.find((c) => c.parent_id === null);
        setActive(first?.id);
      })
      .catch(() => setItems([]));
  }, [open, items]);
  useEffect(() => setItems(undefined), [lang]);
  if (!open) return null;
  const roots = (items ?? []).filter((c) => c.parent_id === null);
  const children = (items ?? []).filter((c) => c.parent_id === active);
  const cur = roots.find((r) => r.id === active);
  return (
    <>
      <div className="fixed inset-0 top-16 z-30 bg-slate-900/30" onClick={onClose} />
      <div className="absolute inset-x-0 top-full z-40 border-b border-slate-200 bg-white shadow-xl" role="dialog" aria-label={t("allCategories")}>
        <div className="mx-auto flex max-h-[70vh] max-w-7xl">
          <ul className="scroll-thin w-full overflow-y-auto border-r border-slate-100 py-2 sm:w-80">
            {!items && <li className="px-4 py-2 text-sm text-slate-400">{t("loading")}</li>}
            {roots.map((r) => (
              <li key={r.id}>
                <Link
                  href={`/catalog/${r.slug}`}
                  onMouseEnter={() => setActive(r.id)}
                  onClick={onClose}
                  className={cx(
                    "flex items-center gap-2 px-4 py-2 text-sm",
                    active === r.id ? "bg-sky-50 text-sky-800" : "text-slate-700 hover:bg-slate-50",
                    r.product_count === 0 && "text-slate-400",
                  )}
                >
                  <span className="flex-1 truncate">{r.name}</span>
                  {r.is_demo && <DemoTag />}
                  {r.product_count > 0 && <span className="text-xs text-slate-400">{fmtCount(r.product_count)}</span>}
                  <ChevronRight className="h-3.5 w-3.5 text-slate-300" />
                </Link>
              </li>
            ))}
          </ul>
          <div className="scroll-thin hidden flex-1 overflow-y-auto p-5 sm:block">
            {cur && (
              <>
                <Link href={`/catalog/${cur.slug}`} onClick={onClose} className="text-lg font-semibold text-slate-900 hover:text-sky-700">
                  {cur.name}
                </Link>
                <div className="mt-3 grid grid-cols-2 gap-x-6 gap-y-1.5 lg:grid-cols-3">
                  {children.map((c) => (
                    <Link
                      key={c.id}
                      href={`/catalog/${c.slug}`}
                      onClick={onClose}
                      className={cx("truncate text-sm hover:text-sky-700", c.product_count ? "text-slate-700" : "text-slate-400")}
                    >
                      {c.name}
                      {c.product_count > 0 && <span className="ml-1 text-xs text-slate-400">{c.product_count}</span>}
                    </Link>
                  ))}
                </div>
                {cur.children_count > children.length && (
                  <Link href={`/catalog/${cur.slug}`} onClick={onClose} className="mt-3 inline-block text-sm text-sky-700 hover:underline">
                    {t("showAll")} ({cur.children_count})
                  </Link>
                )}
              </>
            )}
          </div>
        </div>
      </div>
    </>
  );
}

function SearchBar({ className }: { className?: string }) {
  const { t } = useStore();
  const router = useRouter();
  const sp = useSearchParams();
  const path = usePathname();
  const [q, setQ] = useState("");
  useEffect(() => {
    if (path === "/search") setQ(sp.get("q") ?? "");
  }, [path, sp]);
  return (
    <form
      role="search"
      className={cx("flex min-w-0 flex-1", className)}
      onSubmit={(e) => {
        e.preventDefault();
        const v = q.trim();
        router.push(v ? `/search?q=${encodeURIComponent(v)}` : "/search");
      }}
    >
      <input
        type="search"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder={t("searchPlaceholder")}
        aria-label={t("searchPlaceholder")}
        className="min-w-0 flex-1 rounded-l-lg border border-r-0 border-slate-300 bg-white px-3 py-2 text-sm outline-none focus:border-sky-500"
      />
      <button type="submit" className="flex items-center gap-1.5 rounded-r-lg bg-sky-600 px-4 text-sm font-medium text-white hover:bg-sky-700">
        <Search className="h-4 w-4" />
        <span className="hidden md:inline">{t("search")}</span>
      </button>
    </form>
  );
}

function CitySelect() {
  const { t, city, setCity, cities } = useStore();
  return (
    <label className="flex items-center gap-1 text-sm text-slate-600" title={t("city")}>
      <MapPin className="h-4 w-4 text-sky-600" />
      <select
        aria-label={t("city")}
        value={city}
        onChange={(e) => setCity(e.target.value)}
        className="max-w-32 cursor-pointer bg-transparent py-1 outline-none hover:text-sky-700"
      >
        <option value="">{t("anyCity")}</option>
        {cities.map((c) => (
          <option key={c.code} value={c.code}>
            {c.name}
          </option>
        ))}
      </select>
    </label>
  );
}

function LangSwitch() {
  const { lang, setLang } = useSettings();
  return (
    <div className="flex overflow-hidden rounded-md border border-slate-300 text-xs" role="group" aria-label="Язык / Тіл / Language">
      {(["ru", "kk", "en"] as Lang[]).map((l) => (
        <button
          key={l}
          type="button"
          onClick={() => setLang(l)}
          aria-pressed={lang === l}
          className={cx("px-2 py-1 uppercase", lang === l ? "bg-sky-600 text-white" : "bg-white text-slate-600 hover:bg-slate-50")}
        >
          {l}
        </button>
      ))}
    </div>
  );
}

function Header() {
  const { t } = useStore();
  const [menu, setMenu] = useState(false);
  const [drawer, setDrawer] = useState(false);
  const path = usePathname();
  const sp = useSearchParams();
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    setMenu(false);
    setDrawer(false);
  }, [path, sp]);
  return (
    <header className="sticky top-0 z-40 border-b border-slate-200 bg-white">
      <div className="relative">
        <div className="mx-auto flex h-16 max-w-7xl items-center gap-3 px-3 sm:px-4">
          <button type="button" className="rounded p-1.5 text-slate-600 hover:bg-slate-100 md:hidden" onClick={() => setDrawer(true)} aria-label={t("menu")}>
            <Menu className="h-5 w-5" />
          </button>
          <Link href="/" aria-label="KASPIGOODS" className="shrink-0">
            <span className="hidden sm:block">
              <Logo />
            </span>
            <span className="sm:hidden">
              <Logo compact />
            </span>
          </Link>
          <button
            type="button"
            onClick={() => setMenu((v) => !v)}
            aria-expanded={menu}
            className={cx(
              "hidden shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-sm font-medium md:flex",
              menu ? "bg-sky-700 text-white" : "bg-sky-50 text-sky-800 hover:bg-sky-100",
            )}
          >
            {menu ? <X className="h-4 w-4" /> : <LayoutGrid className="h-4 w-4" />}
            {t("allCategories")}
          </button>
          <SearchBar />
          <div className="hidden items-center gap-3 lg:flex">
            <CitySelect />
            <LangSwitch />
          </div>
          <Link
            href="/admin"
            className="flex shrink-0 items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-2 text-sm text-slate-600 hover:border-sky-300 hover:text-sky-700"
            title={t("admin")}
          >
            <Settings2 className="h-4 w-4" />
            <span className="hidden xl:inline">{t("admin")}</span>
          </Link>
        </div>
        <CatalogMenu open={menu} onClose={() => setMenu(false)} />
      </div>
      {drawer && <MobileDrawer onClose={() => setDrawer(false)} />}
    </header>
  );
}

function MobileDrawer({ onClose }: { onClose: () => void }) {
  const { t } = useStore();
  const [items, setItems] = useState<StoreCategory[]>();
  useEffect(() => {
    storeApi
      .get<{ items: StoreCategory[] }>("/storefront/categories")
      .then((r) => setItems(r.data.items))
      .catch(() => setItems([]));
  }, []);
  return (
    <div className="fixed inset-0 z-50 md:hidden">
      <div className="absolute inset-0 bg-slate-900/40" onClick={onClose} />
      <div className="absolute inset-y-0 left-0 flex w-80 max-w-[85vw] flex-col bg-white shadow-xl">
        <div className="flex items-center justify-between border-b border-slate-100 p-3">
          <Logo />
          <button type="button" onClick={onClose} aria-label={t("close")} className="rounded p-1 text-slate-500 hover:bg-slate-100">
            <X className="h-5 w-5" />
          </button>
        </div>
        <div className="flex flex-wrap items-center gap-3 border-b border-slate-100 p-3">
          <CitySelect />
          <LangSwitch />
        </div>
        <nav className="scroll-thin flex-1 overflow-y-auto py-2">
          <Link href="/catalog" className="block px-4 py-2 text-sm font-semibold text-sky-800">
            {t("allCategories")}
          </Link>
          {(items ?? []).map((c) => (
            <Link key={c.id} href={`/catalog/${c.slug}`} className="flex items-center gap-2 px-4 py-2 text-sm text-slate-700 hover:bg-slate-50">
              <span className={cx("flex-1 truncate", !c.product_count && "text-slate-400")}>{c.name}</span>
              {c.product_count > 0 && <span className="text-xs text-slate-400">{c.product_count}</span>}
            </Link>
          ))}
          <Link href="/brands" className="block border-t border-slate-100 px-4 py-2 text-sm text-slate-700">
            {t("brands")}
          </Link>
        </nav>
      </div>
    </div>
  );
}

function Footer() {
  const { t } = useStore();
  return (
    <footer className="mt-12 border-t border-slate-200 bg-white">
      <div className="mx-auto flex max-w-7xl flex-col gap-4 px-4 py-8 text-sm text-slate-500 md:flex-row md:items-start md:justify-between">
        <div className="max-w-xl space-y-2">
          <Logo />
          <p>{t("footerNote")}</p>
        </div>
        <nav className="flex flex-wrap gap-x-6 gap-y-2">
          <Link href="/catalog" className="hover:text-sky-700">
            {t("catalog")}
          </Link>
          <Link href="/brands" className="hover:text-sky-700">
            {t("brands")}
          </Link>
          <Link href="/search" className="hover:text-sky-700">
            {t("search")}
          </Link>
          <Link href="/admin" className="hover:text-sky-700">
            {t("admin")}
          </Link>
        </nav>
      </div>
    </footer>
  );
}

export function DemoTag({ className }: { className?: string }) {
  return (
    <span
      className={cx("inline-flex shrink-0 items-center rounded bg-amber-100 px-1.5 py-px text-[10px] font-bold uppercase tracking-wide text-amber-800", className)}
      title="Демонстрационные данные KASPIGOODS, не данные Kaspi"
    >
      DEMO
    </span>
  );
}

export function StoreShell({ children }: { children: React.ReactNode }) {
  const { lang, ready } = useSettings();
  const [city, setCityState] = useState("");
  const [cities, setCities] = useState<City[]>([]);
  useEffect(() => {
    setCityState(window.localStorage.getItem(CITY_KEY) ?? "");
  }, []);
  useEffect(() => {
    if (!ready) return;
    storeApi
      .get<{ items: City[] }>("/cities")
      .then((r) => setCities(r.data.items))
      .catch(() => setCities([]));
  }, [lang, ready]);
  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);
  const setCity = (c: string) => {
    if (c) window.localStorage.setItem(CITY_KEY, c);
    else window.localStorage.removeItem(CITY_KEY);
    setCityState(c);
  };
  const value: StoreState = { lang, t: (k) => tr(lang, k), city, setCity, cities };
  return (
    <Ctx.Provider value={value}>
      <div className="flex min-h-screen flex-col bg-slate-50 text-slate-800">
        <Suspense fallback={<div className="h-16 border-b border-slate-200 bg-white" />}>
          <Header />
        </Suspense>
        <main className="mx-auto w-full max-w-7xl flex-1 px-3 py-4 sm:px-4 sm:py-6">{ready ? children : null}</main>
        <Footer />
      </div>
    </Ctx.Provider>
  );
}

export interface Crumb {
  label: string;
  href?: string;
}

export function StoreCrumbs({ items }: { items: Crumb[] }) {
  const { t } = useStore();
  const all: Crumb[] = [{ label: t("home"), href: "/" }, ...items];
  return (
    <nav aria-label="breadcrumbs" className="mb-3 flex flex-wrap items-center gap-1 text-sm text-slate-500">
      {all.map((c, i) => (
        <span key={i} className="flex items-center gap-1">
          {i > 0 && <ChevronRight className="h-3.5 w-3.5 text-slate-300" />}
          {c.href && i < all.length - 1 ? (
            <Link href={c.href} className="hover:text-sky-700">
              {c.label}
            </Link>
          ) : (
            <span className={i === all.length - 1 ? "text-slate-700" : ""}>{c.label}</span>
          )}
        </span>
      ))}
    </nav>
  );
}
