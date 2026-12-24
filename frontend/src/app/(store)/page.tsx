"use client";

import Link from "next/link";
import { ArrowRight, FolderTree, Package, Tag } from "lucide-react";
import { useLoad } from "@/lib/hooks";
import { fmtCount, storeApi, type BrandListItem, type ProductPage, type StoreCategory } from "@/lib/store";
import { DemoTag, useStore } from "@/components/store/shell";
import { ProductGrid, TileSkeleton } from "@/components/store/product-tile";

interface Overview {
  categories: number;
}

export default function HomePage() {
  const { t, lang } = useStore();
  const cats = useLoad(
    () => storeApi.get<{ items: StoreCategory[] }>("/storefront/categories", { params: { depth: 2, child_limit: 4, nonempty: true } }).then((r) => r.data.items),
    [lang],
  );
  const fresh = useLoad(() => storeApi.get<ProductPage>("/products", { params: { sort: "new", limit: 10, facets: false } }).then((r) => r.data), [lang]);
  const brands = useLoad(() => storeApi.get<{ items: BrandListItem[]; total: number }>("/brands", { params: { limit: 24 } }).then((r) => r.data), []);
  const ov = useLoad(() => storeApi.get<Overview>("/overview").then((r) => r.data), []);

  const roots = (cats.data ?? []).filter((c) => c.parent_id === null);
  const kids = (id: number) => (cats.data ?? []).filter((c) => c.parent_id === id);
  const anyDemo = (fresh.data?.items ?? []).some((p) => p.is_demo);

  return (
    <div className="space-y-10">
      <section className="overflow-hidden rounded-2xl bg-gradient-to-br from-sky-700 via-sky-600 to-cyan-600 px-6 py-10 text-white sm:px-10">
        <h1 className="max-w-2xl text-2xl font-bold leading-tight sm:text-4xl">{t("heroTitle")}</h1>
        <p className="mt-3 max-w-2xl text-sm text-sky-100 sm:text-base">{t("heroText")}</p>
        <div className="mt-6 flex flex-wrap gap-3">
          <Link href="/catalog" className="flex items-center gap-2 rounded-lg bg-white px-4 py-2.5 text-sm font-semibold text-sky-800 hover:bg-sky-50">
            {t("allCategories")} <ArrowRight className="h-4 w-4" />
          </Link>
          <Link href="/brands" className="rounded-lg border border-white/40 px-4 py-2.5 text-sm font-medium text-white hover:bg-white/10">
            {t("brands")}
          </Link>
        </div>
        <dl className="mt-8 flex flex-wrap gap-x-10 gap-y-3 text-sm">
          {[
            { icon: FolderTree, n: ov.data?.categories, label: t("categoriesTotal") },
            { icon: Package, n: fresh.data?.total, label: t("productsTotal") },
            { icon: Tag, n: brands.data?.total, label: t("brandsTotal") },
          ].map(({ icon: Icon, n, label }) => (
            <div key={label} className="flex items-center gap-2">
              <Icon className="h-5 w-5 text-sky-200" />
              <dt className="sr-only">{label}</dt>
              <dd>
                <span className="text-xl font-bold">{n == null ? "…" : fmtCount(n)}</span> <span className="text-sky-100">{label}</span>
              </dd>
            </div>
          ))}
        </dl>
      </section>

      {anyDemo && <p className="rounded-lg border border-amber-200 bg-amber-50 px-4 py-2 text-sm text-amber-900">{t("demoNotice")}</p>}

      <section>
        <div className="mb-4 flex items-end justify-between">
          <h2 className="text-xl font-bold text-slate-900">{t("popularCategories")}</h2>
          <Link href="/catalog" className="text-sm text-sky-700 hover:underline">
            {t("allCategories")}
          </Link>
        </div>
        {!cats.data && <div className="h-40 animate-pulse rounded-xl bg-white" />}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {roots.map((c) => (
            <div key={c.id} className="rounded-xl border border-slate-200 bg-white p-4 hover:border-sky-300" data-root={c.slug}>
              <Link href={`/catalog/${c.slug}`} className="flex items-start gap-2 font-semibold text-slate-900 hover:text-sky-700">
                <span className="flex-1">{c.name}</span>
                {c.is_demo && <DemoTag />}
              </Link>
              <div className="mt-0.5 text-xs text-slate-400">
                {fmtCount(c.product_count)} {t("productsTotal")}
              </div>
              <ul className="mt-3 space-y-1">
                {kids(c.id).map((k) => (
                  <li key={k.id}>
                    <Link href={`/catalog/${k.slug}`} className="flex text-sm text-slate-600 hover:text-sky-700">
                      <span className="flex-1 truncate">{k.name}</span>
                      <span className="text-xs text-slate-400">{k.product_count}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </section>

      <section>
        <div className="mb-4 flex items-end justify-between">
          <h2 className="text-xl font-bold text-slate-900">{t("newProducts")}</h2>
          <Link href="/search?sort=new" className="text-sm text-sky-700 hover:underline">
            {t("showAll")}
          </Link>
        </div>
        {fresh.data ? <ProductGrid items={fresh.data.items} dense /> : <TileSkeleton n={5} />}
      </section>

      {brands.data && brands.data.items.length > 0 && (
        <section>
          <div className="mb-4 flex items-end justify-between">
            <h2 className="text-xl font-bold text-slate-900">{t("brands")}</h2>
            <Link href="/brands" className="text-sm text-sky-700 hover:underline">
              {t("showAll")}
            </Link>
          </div>
          <div className="flex flex-wrap gap-2">
            {brands.data.items.map((b) => (
              <Link
                key={b.id}
                href={`/brand/${b.slug}`}
                className="flex items-center gap-2 rounded-full border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:border-sky-300 hover:text-sky-700"
              >
                {b.name}
                {b.is_demo && <DemoTag />}
              </Link>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
