"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { Suspense } from "react";
import { useLoad } from "@/lib/hooks";
import { storeApi, type CategoryInfo, type StoreCategory } from "@/lib/store";
import { DemoTag, StoreCrumbs, useStore } from "@/components/store/shell";
import { StoreCategoryTree } from "@/components/store/category-tree";
import { ProductListing } from "@/components/store/listing";
import { TileSkeleton } from "@/components/store/product-tile";

function CategoryView({ slug }: { slug: string }) {
  const { t, lang } = useStore();
  const cat = useLoad(() => storeApi.get<CategoryInfo>(`/categories/${encodeURIComponent(slug)}`).then((r) => r.data), [slug, lang]);
  const sub = useLoad(
    () =>
      cat.data && cat.data.children_count > 0
        ? storeApi.get<{ items: StoreCategory[] }>("/storefront/categories", { params: { parent: cat.data.id } }).then((r) => r.data.items)
        : Promise.resolve([] as StoreCategory[]),
    [cat.data?.id, lang],
  );
  if (cat.error) {
    return (
      <div className="rounded-xl border border-slate-200 bg-white p-10 text-center text-slate-600">
        <div className="text-lg font-semibold">{t("notFound")}</div>
        <p className="mt-1 text-sm">{t("categoryNotFound")}</p>
        <Link href="/catalog" className="mt-3 inline-block text-sm text-sky-700 hover:underline">
          {t("allCategories")}
        </Link>
      </div>
    );
  }
  if (!cat.data) return <TileSkeleton />;
  const c = cat.data;
  const path = c.path.filter((p) => p.id !== c.id);
  const subs = (sub.data ?? []).filter((s) => s.product_count > 0);
  const emptySubs = (sub.data ?? []).filter((s) => s.product_count === 0);
  return (
    <>
      <StoreCrumbs items={[{ label: t("catalog"), href: "/catalog" }, ...path.map((p) => ({ label: p.name, href: `/catalog/${p.slug}` })), { label: c.name }]} />
      <ProductListing
        base={{ category: c.id }}
        title={
          <h1 className="flex flex-wrap items-center gap-2 text-2xl font-bold text-slate-900" data-testid="category-title">
            {c.name}
            {c.data_class === "demo" && <DemoTag />}
          </h1>
        }
        sidebarTop={<StoreCategoryTree currentId={c.id} pathIds={c.path.map((p) => p.id)} />}
        emptyHint={t("emptyCategory")}
        above={
          sub.data && sub.data.length > 0 ? (
            <div className="mb-4" data-testid="subcategories">
              <div className="flex flex-wrap gap-2">
                {[...subs, ...emptySubs.slice(0, Math.max(0, 16 - subs.length))].map((s) => (
                  <Link
                    key={s.id}
                    href={`/catalog/${s.slug}`}
                    className={`flex items-center gap-1.5 rounded-full border bg-white px-3 py-1.5 text-sm hover:border-sky-300 hover:text-sky-700 ${s.product_count ? "border-slate-200 text-slate-700" : "border-slate-100 text-slate-400"}`}
                  >
                    {s.name}
                    {s.product_count > 0 && <span className="text-xs text-slate-400">{s.product_count}</span>}
                  </Link>
                ))}
              </div>
            </div>
          ) : null
        }
      />
    </>
  );
}

export default function CategoryPage() {
  const { slug } = useParams<{ slug: string }>();
  return (
    <Suspense fallback={<TileSkeleton />}>
      <CategoryView key={slug} slug={decodeURIComponent(slug)} />
    </Suspense>
  );
}
