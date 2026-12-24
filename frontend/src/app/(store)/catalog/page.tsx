"use client";

import Link from "next/link";
import { useLoad } from "@/lib/hooks";
import { fmtCount, storeApi, type StoreCategory } from "@/lib/store";
import { DemoTag, StoreCrumbs, useStore } from "@/components/store/shell";

const CHILD_LIMIT = 10;

function RootCard({ c, kids }: { c: StoreCategory; kids: StoreCategory[] }) {
  const { t } = useStore();
  return (
    <div className="break-inside-avoid rounded-xl border border-slate-200 bg-white p-4" data-root={c.slug}>
      <Link href={`/catalog/${c.slug}`} className="flex items-start gap-2 font-semibold text-slate-900 hover:text-sky-700">
        <span className="flex-1">{c.name}</span>
        {c.is_demo && <DemoTag />}
        {c.product_count > 0 && <span className="text-sm font-normal text-slate-400">{fmtCount(c.product_count)}</span>}
      </Link>
      {kids.length > 0 && (
        <ul className="mt-2 space-y-1">
          {kids.map((k) => (
            <li key={k.id}>
              <Link href={`/catalog/${k.slug}`} className={`flex gap-2 text-sm hover:text-sky-700 ${k.product_count ? "text-slate-600" : "text-slate-400"}`}>
                <span className="flex-1 truncate">{k.name}</span>
                {k.product_count > 0 && <span className="text-xs text-slate-400">{k.product_count}</span>}
              </Link>
            </li>
          ))}
        </ul>
      )}
      {c.children_count > kids.length && (
        <Link href={`/catalog/${c.slug}`} className="mt-2 inline-block text-xs text-sky-700 hover:underline">
          {t("showAll")} ({c.children_count})
        </Link>
      )}
    </div>
  );
}

export default function CatalogPage() {
  const { t, lang } = useStore();
  const data = useLoad(
    () => storeApi.get<{ items: StoreCategory[] }>("/storefront/categories", { params: { depth: 2, child_limit: CHILD_LIMIT } }).then((r) => r.data.items),
    [lang],
  );
  const all = data.data ?? [];
  const roots = all.filter((c) => c.parent_id === null);
  const kids = (id: number) => all.filter((c) => c.parent_id === id);
  const withProducts = roots.filter((r) => r.product_count > 0);
  const empty = roots.filter((r) => r.product_count === 0);
  return (
    <div>
      <StoreCrumbs items={[{ label: t("catalog") }]} />
      <h1 className="mb-5 text-2xl font-bold text-slate-900">{t("allCategories")}</h1>
      {data.error && <div className="rounded-lg border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800">{data.error}</div>}
      {!data.data && !data.error && <div className="h-64 animate-pulse rounded-xl bg-white" />}
      <div className="columns-1 gap-4 space-y-4 sm:columns-2 lg:columns-3 xl:columns-4">
        {withProducts.map((c) => (
          <RootCard key={c.id} c={c} kids={kids(c.id)} />
        ))}
      </div>
      {empty.length > 0 && (
        <>
          <h2 className="mb-3 mt-10 text-lg font-semibold text-slate-700">{t("emptyCategories")}</h2>
          <div className="columns-1 gap-4 space-y-4 sm:columns-2 lg:columns-3 xl:columns-4">
            {empty.map((c) => (
              <RootCard key={c.id} c={c} kids={kids(c.id)} />
            ))}
          </div>
        </>
      )}
    </div>
  );
}
