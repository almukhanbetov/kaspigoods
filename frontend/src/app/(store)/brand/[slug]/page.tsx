"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { Suspense } from "react";
import { Globe } from "lucide-react";
import { useLoad } from "@/lib/hooks";
import { storeApi, type BrandInfo } from "@/lib/store";
import { DemoTag, StoreCrumbs, useStore } from "@/components/store/shell";
import { ProductListing } from "@/components/store/listing";
import { TileSkeleton } from "@/components/store/product-tile";

function BrandView({ slug }: { slug: string }) {
  const { t } = useStore();
  const b = useLoad(() => storeApi.get<BrandInfo>(`/brands/${encodeURIComponent(slug)}`).then((r) => r.data), [slug]);
  if (b.error) {
    return (
      <div className="rounded-xl border border-slate-200 bg-white p-10 text-center text-slate-600">
        <div className="text-lg font-semibold">{t("notFound")}</div>
        <p className="mt-1 text-sm">{t("brandNotFound")}</p>
        <Link href="/brands" className="mt-3 inline-block text-sm text-sky-700 hover:underline">
          {t("brands")}
        </Link>
      </div>
    );
  }
  if (!b.data) return <TileSkeleton />;
  const brand = b.data;
  return (
    <>
      <StoreCrumbs items={[{ label: t("brands"), href: "/brands" }, { label: brand.name }]} />
      <ProductListing
        base={{ brand: brand.slug }}
        title={
          <div>
            <h1 className="flex flex-wrap items-center gap-2 text-2xl font-bold text-slate-900" data-testid="brand-title">
              {brand.name}
              {brand.is_demo && <DemoTag />}
            </h1>
            <div className="mt-1 flex flex-wrap gap-3 text-xs text-slate-500">
              {brand.country_code && <span>{brand.country_code}</span>}
              {brand.website && (
                <a href={brand.website} target="_blank" rel="noopener noreferrer" className="flex items-center gap-1 text-sky-700 hover:underline">
                  <Globe className="h-3 w-3" />
                  {brand.website.replace(/^https?:\/\//, "")}
                </a>
              )}
            </div>
          </div>
        }
      />
    </>
  );
}

export default function BrandPage() {
  const { slug } = useParams<{ slug: string }>();
  return (
    <Suspense fallback={<TileSkeleton />}>
      <BrandView key={slug} slug={decodeURIComponent(slug)} />
    </Suspense>
  );
}
