"use client";

import Link from "next/link";
import { useState } from "react";
import { useLoad } from "@/lib/hooks";
import { storeApi, type BrandListItem } from "@/lib/store";
import { DemoTag, StoreCrumbs, useStore } from "@/components/store/shell";

export default function BrandsPage() {
  const { t } = useStore();
  const [q, setQ] = useState("");
  const data = useLoad(() => storeApi.get<{ items: BrandListItem[]; total: number }>("/brands", { params: { limit: 500 } }).then((r) => r.data.items), []);
  const items = (data.data ?? []).filter((b) => b.is_active && (!q || b.name.toLowerCase().includes(q.toLowerCase())));
  const groups = new Map<string, BrandListItem[]>();
  for (const b of [...items].sort((a, b) => a.name.localeCompare(b.name, "ru"))) {
    const k = b.name.charAt(0).toUpperCase();
    groups.set(k, [...(groups.get(k) ?? []), b]);
  }
  return (
    <div>
      <StoreCrumbs items={[{ label: t("brands") }]} />
      <div className="mb-5 flex flex-wrap items-center gap-3">
        <h1 className="flex-1 text-2xl font-bold text-slate-900">{t("brands")}</h1>
        <input
          type="search"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder={t("brand")}
          aria-label={t("brand")}
          className="w-64 rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm outline-none focus:border-sky-500"
        />
      </div>
      {data.error && <div className="rounded-lg border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800">{data.error}</div>}
      {!data.data && !data.error && <div className="h-40 animate-pulse rounded-xl bg-white" />}
      <div className="space-y-6">
        {[...groups.entries()].map(([letter, list]) => (
          <section key={letter}>
            <h2 className="mb-2 text-lg font-bold text-sky-700">{letter}</h2>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
              {list.map((b) => (
                <Link key={b.id} href={`/brand/${b.slug}`} className="flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 py-3 hover:border-sky-300" data-brand={b.slug}>
                  <span className="flex-1 font-medium text-slate-800">{b.name}</span>
                  {b.is_demo && <DemoTag />}
                </Link>
              ))}
            </div>
          </section>
        ))}
      </div>
    </div>
  );
}
