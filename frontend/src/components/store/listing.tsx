"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { SlidersHorizontal, X } from "lucide-react";
import { useLoad } from "@/lib/hooks";
import { activeFilterCount, fmtCount, PAGE_SIZE, productParams, productsWord, SORTS, storeApi, type ProductPage } from "@/lib/store";
import { FilterPanel, cxActive, type Patch } from "./filters";
import { ProductGrid, StorePagination, TileSkeleton } from "./product-tile";
import { useStore } from "./shell";

export interface ListingBase {
  category?: number;
  q?: string;
  brand?: string; // fixed brand (brand page)
}

/**
 * Список товаров с фильтрами, сортировкой и пагинацией. Состояние фильтров хранится в URL
 * (f.<attr>, b.<attr>, min.<attr>, max.<attr>, brand, price_min, price_max, in_stock, sort, page)
 * и передаётся в GET /api/v1/products без преобразования.
 */
export function ProductListing({ base, title, sidebarTop, above, emptyHint }: { base: ListingBase; title: React.ReactNode; sidebarTop?: React.ReactNode; above?: React.ReactNode; emptyHint?: string }) {
  const { t, lang } = useStore();
  const sp = useSearchParams();
  const router = useRouter();
  const path = usePathname();
  const [mobile, setMobile] = useState(false);
  const spKey = sp.toString();
  const data = useLoad(
    () =>
      storeApi
        .get<ProductPage>("/products", { params: productParams(sp, { category: base.category, q: base.q, brand: base.brand, facets: "true" }) })
        .then((r) => r.data),
    [spKey, base.category, base.q, base.brand, lang],
  );
  const page = Math.max(1, Number(sp.get("page") ?? "1") || 1);
  const pages = data.data ? Math.ceil(data.data.total / PAGE_SIZE) : 0;
  const nFilters = activeFilterCount(sp);

  const go = (patch: Patch, keepPage = false) => {
    const n = new URLSearchParams(sp.toString());
    for (const [k, v] of Object.entries(patch)) {
      if (v == null || v === "") n.delete(k);
      else n.set(k, v);
    }
    if (!keepPage) n.delete("page");
    const s = n.toString();
    router.replace(s ? `${path}?${s}` : path, { scroll: false });
  };
  const resetAll = () => {
    const n = new URLSearchParams();
    if (sp.get("q")) n.set("q", sp.get("q")!);
    if (sp.get("sort")) n.set("sort", sp.get("sort")!);
    const s = n.toString();
    router.replace(s ? `${path}?${s}` : path, { scroll: false });
  };

  const sort = sp.get("sort") ?? (base.q ? "relevance" : "new");
  const panel = <FilterPanel data={data.data} sp={sp} onChange={(p) => go(p)} hideBrands={!!base.brand} />;

  return (
    <div className="flex gap-6">
      <aside className="hidden w-72 shrink-0 space-y-4 lg:block">
        {sidebarTop && <div className="rounded-xl border border-slate-200 bg-white p-3">{sidebarTop}</div>}
        {panel}
        {nFilters > 0 && (
          <button type="button" onClick={resetAll} className="w-full text-sm text-sky-700 hover:underline">
            {t("resetAll")}
          </button>
        )}
      </aside>

      <section className="min-w-0 flex-1">
        <div className="mb-4 flex flex-wrap items-end gap-3">
          <div className="w-full min-w-0 sm:w-auto sm:flex-1">
            {title}
            <p className="mt-1 text-sm text-slate-500" data-testid="total">
              {data.data ? `${fmtCount(data.data.total)} ${productsWord(data.data.total, lang)}` : t("loading")}
            </p>
          </div>
          <button
            type="button"
            onClick={() => setMobile(true)}
            className="flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm lg:hidden"
          >
            <SlidersHorizontal className="h-4 w-4" />
            {t("showFilters")}
            <span className={cxActive(nFilters)}>{nFilters}</span>
          </button>
          <label className="ml-auto flex items-center gap-2 text-sm text-slate-500">
            <span className="hidden sm:inline">{t("sort")}:</span>
            <select
              value={sort}
              onChange={(e) => go({ sort: e.target.value })}
              aria-label={t("sort")}
              className="rounded-lg border border-slate-300 bg-white px-2 py-2 text-sm text-slate-700 outline-none focus:border-sky-500"
            >
              {SORTS.filter((s) => s !== "relevance" || base.q).map((s) => (
                <option key={s} value={s}>
                  {t(`sort_${s}`)}
                </option>
              ))}
            </select>
          </label>
        </div>
        {above}
        {data.error && <div className="rounded-lg border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800">{data.error}</div>}
        {!data.data && !data.error && <TileSkeleton />}
        {data.data && data.data.items.length === 0 && (
          <div className="rounded-xl border border-dashed border-slate-300 bg-white p-10 text-center">
            <div className="font-medium text-slate-700">{t("noProducts")}</div>
            <div className="mt-1 text-sm text-slate-500">{nFilters ? t("noProductsHint") : emptyHint ?? t("noProductsHint")}</div>
            {nFilters > 0 && (
              <button type="button" onClick={resetAll} className="mt-3 text-sm text-sky-700 hover:underline">
                {t("resetAll")}
              </button>
            )}
          </div>
        )}
        {data.data && data.data.items.length > 0 && (
          <div className={data.loading ? "opacity-60 transition-opacity" : ""}>
            <ProductGrid items={data.data.items} />
          </div>
        )}
        <StorePagination
          page={page}
          pages={pages}
          onPage={(p) => {
            go({ page: p > 1 ? String(p) : null }, true);
            window.scrollTo({ top: 0, behavior: "smooth" });
          }}
        />
      </section>

      {mobile && (
        <div className="fixed inset-0 z-50 lg:hidden">
          <div className="absolute inset-0 bg-slate-900/40" onClick={() => setMobile(false)} />
          <div className="absolute inset-y-0 right-0 flex w-96 max-w-[92vw] flex-col bg-slate-50 shadow-xl">
            <div className="flex items-center justify-between border-b border-slate-200 bg-white p-3">
              <span className="font-semibold">{t("filters")}</span>
              <button type="button" onClick={() => setMobile(false)} aria-label={t("close")} className="rounded p-1 hover:bg-slate-100">
                <X className="h-5 w-5" />
              </button>
            </div>
            <div className="scroll-thin flex-1 space-y-3 overflow-y-auto p-3">
              {sidebarTop && <div className="rounded-xl border border-slate-200 bg-white p-3">{sidebarTop}</div>}
              {panel}
            </div>
            <div className="flex gap-2 border-t border-slate-200 bg-white p-3">
              {nFilters > 0 && (
                <button type="button" onClick={resetAll} className="rounded-lg border border-slate-300 px-3 py-2 text-sm">
                  {t("reset")}
                </button>
              )}
              <button type="button" onClick={() => setMobile(false)} className="flex-1 rounded-lg bg-sky-600 py-2 text-sm font-medium text-white">
                {t("showProducts")} {data.data ? `(${fmtCount(data.data.total)})` : ""}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
