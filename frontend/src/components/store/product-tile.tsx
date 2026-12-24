"use client";

import Link from "next/link";
import { ChevronLeft, ChevronRight, ImageOff, Package } from "lucide-react";
import { cx } from "@/components/ui";
import { fmtPrice, type ProductTile as Tile } from "@/lib/store";
import { DemoTag, useStore } from "./shell";

/** Нейтральная заглушка вместо фотографии (фото нет или файл не опубликован). */
export function ImagePlaceholder({ className, label }: { className?: string; label?: string }) {
  const { t } = useStore();
  return (
    <div
      className={cx("flex flex-col items-center justify-center gap-1 bg-gradient-to-br from-slate-50 to-slate-100 text-slate-300", className)}
      role="img"
      aria-label={label ?? t("noImage")}
    >
      <Package className="h-10 w-10" strokeWidth={1.25} />
      <span className="flex items-center gap-1 text-[11px] text-slate-400">
        <ImageOff className="h-3 w-3" />
        {t("noImage")}
      </span>
    </div>
  );
}

export function ProductImage({ url, alt, className }: { url: string | null; alt: string; className?: string }) {
  if (!url) return <ImagePlaceholder className={className} />;
  // внешние URL изображений: без оптимизации next/image, чтобы не открывать произвольные домены
  // eslint-disable-next-line @next/next/no-img-element
  return <img src={url} alt={alt} loading="lazy" className={cx("object-contain", className)} />;
}

export function PriceTag({ price, currency, isDemo, size = "md" }: { price: number | null; currency: string | null; isDemo: boolean; size?: "md" | "lg" }) {
  const { t } = useStore();
  if (price == null) return <div className="text-sm text-slate-400">{t("noPrice")}</div>;
  return (
    <div>
      <div className={cx("font-bold text-slate-900", size === "lg" ? "text-3xl" : "text-lg")}>
        <span className={cx("mr-1 font-normal text-slate-500", size === "lg" ? "text-base" : "text-sm")}>{t("from")}</span>
        {fmtPrice(price, currency)}
      </div>
      {isDemo && <div className="text-[11px] text-amber-700">{t("demoPrice")}</div>}
    </div>
  );
}

export function ProductTileCard({ p }: { p: Tile }) {
  const name = p.name ?? p.slug;
  return (
    <article data-product={p.slug} className="group flex flex-col overflow-hidden rounded-xl border border-slate-200 bg-white transition hover:border-sky-300 hover:shadow-md">
      <Link href={`/product/${p.slug}`} className="relative block aspect-square">
        <ProductImage url={p.image_url} alt={name} className="h-full w-full" />
        {p.is_demo && <DemoTag className="absolute left-2 top-2" />}
      </Link>
      <div className="flex flex-1 flex-col gap-2 p-3">
        {p.brand && (
          <div className="text-xs font-medium uppercase tracking-wide text-slate-400">
            {p.brand_slug ? (
              <Link href={`/brand/${p.brand_slug}`} className="hover:text-sky-700">
                {p.brand}
              </Link>
            ) : (
              p.brand
            )}
          </div>
        )}
        <Link href={`/product/${p.slug}`} className="line-clamp-2 text-sm font-medium text-slate-800 group-hover:text-sky-700">
          {name}
        </Link>
        {p.key_specs.length > 0 && (
          <ul className="space-y-0.5 text-xs text-slate-500">
            {p.key_specs.map((s) => (
              <li key={s.code} className="line-clamp-1">
                <span className="text-slate-400">{s.name}:</span> {s.value}
              </li>
            ))}
          </ul>
        )}
        <div className="mt-auto pt-1">
          <PriceTag price={p.min_price} currency={p.currency} isDemo={p.is_demo} />
        </div>
      </div>
    </article>
  );
}

export function ProductGrid({ items, dense }: { items: Tile[]; dense?: boolean }) {
  return (
    <div className={cx("grid grid-cols-2 gap-3 sm:grid-cols-3", dense ? "lg:grid-cols-4 xl:grid-cols-5" : "lg:grid-cols-3 xl:grid-cols-4")}>
      {items.map((p) => (
        <ProductTileCard key={p.id} p={p} />
      ))}
    </div>
  );
}

export function TileSkeleton({ n = 8 }: { n?: number }) {
  return (
    <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-3 xl:grid-cols-4" aria-busy>
      {Array.from({ length: n }, (_, i) => (
        <div key={i} className="h-72 animate-pulse rounded-xl border border-slate-200 bg-white" />
      ))}
    </div>
  );
}

export function StorePagination({ page, pages, onPage }: { page: number; pages: number; onPage: (p: number) => void }) {
  const { t } = useStore();
  if (pages <= 1) return null;
  const nums: (number | "…")[] = [];
  for (let i = 1; i <= pages; i++) {
    if (i === 1 || i === pages || Math.abs(i - page) <= 1) nums.push(i);
    else if (nums[nums.length - 1] !== "…") nums.push("…");
  }
  const btn = "flex h-9 min-w-9 items-center justify-center rounded-lg border px-2 text-sm";
  return (
    <nav className="mt-6 flex flex-wrap items-center justify-center gap-1.5" aria-label="pagination">
      <button type="button" disabled={page <= 1} onClick={() => onPage(page - 1)} className={cx(btn, "border-slate-200 bg-white disabled:opacity-40")} aria-label={t("prev")}>
        <ChevronLeft className="h-4 w-4" />
      </button>
      {nums.map((n, i) =>
        n === "…" ? (
          <span key={i} className="px-1 text-slate-400">
            …
          </span>
        ) : (
          <button
            key={i}
            type="button"
            onClick={() => onPage(n)}
            aria-current={n === page ? "page" : undefined}
            className={cx(btn, n === page ? "border-sky-600 bg-sky-600 text-white" : "border-slate-200 bg-white hover:border-sky-300")}
          >
            {n}
          </button>
        ),
      )}
      <button type="button" disabled={page >= pages} onClick={() => onPage(page + 1)} className={cx(btn, "border-slate-200 bg-white disabled:opacity-40")} aria-label={t("next")}>
        <ChevronRight className="h-4 w-4" />
      </button>
    </nav>
  );
}
