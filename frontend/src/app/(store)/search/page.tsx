"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense } from "react";
import { useLoad } from "@/lib/hooks";
import { storeApi } from "@/lib/store";
import { DemoTag, StoreCrumbs, useStore } from "@/components/store/shell";
import { ProductListing } from "@/components/store/listing";
import { TileSkeleton } from "@/components/store/product-tile";

interface CatHit {
  id: number;
  slug: string;
  name: string;
  data_class: string;
}

function SearchView() {
  const { t, lang } = useStore();
  const sp = useSearchParams();
  const q = (sp.get("q") ?? "").trim();
  const cats = useLoad(
    () => (q ? storeApi.get<{ items: CatHit[] }>("/categories", { params: { q, limit: 8 } }).then((r) => r.data.items) : Promise.resolve([] as CatHit[])),
    [q, lang],
  );
  return (
    <>
      <StoreCrumbs items={[{ label: t("searchResults") }]} />
      <ProductListing
        base={{ q: q || undefined }}
        title={
          <h1 className="text-2xl font-bold text-slate-900">
            {q ? (
              <>
                {t("searchFor")} «<span data-testid="query">{q}</span>»
              </>
            ) : (
              t("searchResults")
            )}
          </h1>
        }
        above={
          cats.data && cats.data.length > 0 ? (
            <div className="mb-4" data-testid="category-hits">
              <div className="mb-1.5 text-xs font-medium uppercase tracking-wide text-slate-400">{t("foundCategories")}</div>
              <div className="flex flex-wrap gap-2">
                {cats.data.map((c) => (
                  <Link key={c.id} href={`/catalog/${c.slug}`} className="flex items-center gap-1.5 rounded-full border border-slate-200 bg-white px-3 py-1.5 text-sm text-slate-700 hover:border-sky-300 hover:text-sky-700">
                    {c.name}
                    {c.data_class === "demo" && <DemoTag />}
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

export default function SearchPage() {
  return (
    <Suspense fallback={<TileSkeleton />}>
      <SearchView />
    </Suspense>
  );
}
