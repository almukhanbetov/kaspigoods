"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";
import { Check, FileText, MapPin, Store, X } from "lucide-react";
import { cx } from "@/components/ui";
import { useLoad } from "@/lib/hooks";
import { docTypeLabel, fmtPrice, storeApi, type PublicProduct } from "@/lib/store";
import { DemoTag, StoreCrumbs, useStore } from "@/components/store/shell";
import { ImagePlaceholder, PriceTag, ProductImage } from "@/components/store/product-tile";

type Tab = "sellers" | "specs" | "description" | "variants" | "documents";

function Gallery({ p }: { p: PublicProduct }) {
  const [i, setI] = useState(0);
  const media = p.media;
  const cur = media[i];
  return (
    <div className="space-y-3" data-testid="gallery">
      <div className="relative aspect-square overflow-hidden rounded-xl border border-slate-200 bg-white">
        {cur ? <ProductImage url={cur.url} alt={cur.alt ?? p.name} className="h-full w-full" /> : <ImagePlaceholder className="h-full w-full" />}
        {p.is_demo && <DemoTag className="absolute left-3 top-3" />}
      </div>
      {media.length > 1 && (
        <div className="flex gap-2 overflow-x-auto">
          {media.map((m, k) => (
            <button
              key={m.id}
              type="button"
              onClick={() => setI(k)}
              className={cx("h-16 w-16 shrink-0 overflow-hidden rounded-lg border bg-white", k === i ? "border-sky-500" : "border-slate-200")}
              aria-label={m.alt ?? `${k + 1}`}
            >
              {m.url ? <ProductImage url={m.url} alt={m.alt ?? ""} className="h-full w-full" /> : <ImagePlaceholder className="h-full w-full [&_span]:hidden [&_svg]:h-5" />}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function SpecsTable({ p }: { p: PublicProduct }) {
  const { t } = useStore();
  if (!p.spec_groups.length) return <p className="text-sm text-slate-500">{t("noSpecs")}</p>;
  return (
    <div className="space-y-6" data-testid="specs">
      {p.spec_groups.map((g, gi) => (
        <section key={g.code ?? gi}>
          {g.name && <h3 className="mb-2 text-base font-semibold text-slate-900">{g.name}</h3>}
          <table className="w-full text-sm">
            <tbody>
              {g.items.map((s) => (
                <tr key={s.code} className="border-b border-dashed border-slate-200 last:border-0" data-spec={s.code}>
                  <th scope="row" className="w-1/2 py-2 pr-4 text-left font-normal text-slate-500">
                    {s.name}
                  </th>
                  <td className="py-2 text-slate-900">{s.value}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ))}
    </div>
  );
}

function Sellers({ p }: { p: PublicProduct }) {
  const { t } = useStore();
  if (!p.offers.length) return <p className="text-sm text-slate-500">{t("noOffers")}</p>;
  return (
    <div className="divide-y divide-slate-100 rounded-xl border border-slate-200" data-testid="offers">
      {p.offers.map((o, i) => (
        <div key={i} className="flex flex-wrap items-center gap-3 p-4">
          <Store className="h-5 w-5 text-slate-400" />
          <div className="min-w-40 flex-1">
            <div className="flex items-center gap-2 font-medium text-slate-900">
              {o.seller}
              {o.is_demo && <DemoTag />}
            </div>
            <div className="text-xs text-slate-500">
              {o.variant_sku && <span className="font-mono">{o.variant_sku}</span>}
              {o.warranty_months != null && (
                <span className="ml-2">
                  {t("warranty")}: {o.warranty_months} {t("months")}
                </span>
              )}
            </div>
          </div>
          <div className={cx("flex items-center gap-1 text-sm", o.in_stock ? "text-emerald-700" : "text-slate-400")}>
            {o.in_stock ? <Check className="h-4 w-4" /> : <X className="h-4 w-4" />}
            {o.in_stock ? t("inStock") : t("outOfStock")}
          </div>
          <div className="w-40 text-right">
            {o.price != null ? (
              <>
                <div className="text-lg font-bold text-slate-900">{fmtPrice(o.price, o.currency)}</div>
                <div className="text-[11px] text-slate-400">
                  {o.price_city ? p.city?.name : t("allCitiesPrice")}
                  {o.is_demo && <span className="ml-1 text-amber-700">· {t("demoPrice")}</span>}
                </div>
              </>
            ) : (
              <span className="text-sm text-slate-400">{t("noPrice")}</span>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}

function Variants({ p }: { p: PublicProduct }) {
  const { t } = useStore();
  if (p.variants.length <= 1) return <p className="text-sm text-slate-500">{t("noVariants")}</p>;
  const cols = [...new Map(p.variants.flatMap((v) => v.values.map((x) => [x.code, x.name] as const))).entries()];
  return (
    <div className="overflow-x-auto rounded-xl border border-slate-200" data-testid="variants">
      <table className="w-full text-sm">
        <thead className="bg-slate-50 text-left text-xs text-slate-500">
          <tr>
            <th className="px-3 py-2 font-medium">{t("sku")}</th>
            {cols.map(([code, name]) => (
              <th key={code} className="px-3 py-2 font-medium">
                {name}
              </th>
            ))}
            <th className="px-3 py-2 font-medium">{t("stock")}</th>
            <th className="px-3 py-2 text-right font-medium">{t("price")}</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100">
          {p.variants.map((v) => (
            <tr key={v.id}>
              <td className="px-3 py-2 font-mono text-xs">{v.sku ?? "—"}</td>
              {cols.map(([code]) => (
                <td key={code} className="px-3 py-2">
                  {v.values.find((x) => x.code === code)?.value ?? "—"}
                </td>
              ))}
              <td className={cx("px-3 py-2", v.in_stock ? "text-emerald-700" : "text-slate-400")}>{v.in_stock ? t("inStock") : t("outOfStock")}</td>
              <td className="px-3 py-2 text-right font-medium">{v.min_price != null ? fmtPrice(v.min_price, p.currency) : "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Documents({ p }: { p: PublicProduct }) {
  const { t, lang } = useStore();
  if (!p.documents.length) return <p className="text-sm text-slate-500">{t("noDocuments")}</p>;
  return (
    <ul className="space-y-2" data-testid="documents">
      {p.documents.map((d, i) => (
        <li key={i} className="flex items-start gap-3 rounded-xl border border-slate-200 p-4">
          <FileText className="mt-0.5 h-5 w-5 text-slate-400" />
          <div className="flex-1 text-sm">
            <div className="flex items-center gap-2 font-medium text-slate-900">
              {d.title ?? docTypeLabel(lang, d.doc_type)}
              {d.is_demo && <DemoTag />}
            </div>
            <div className="mt-0.5 text-xs text-slate-500">
              {docTypeLabel(lang, d.doc_type)}
              {d.document_number && ` · № ${d.document_number}`}
              {d.issued_by && ` · ${d.issued_by}`}
              {d.issued_at && ` · ${t("issued")}: ${d.issued_at}`}
              {d.valid_until && ` · ${t("validUntil")}: ${d.valid_until}`}
            </div>
          </div>
          {d.file_url ? (
            <a href={d.file_url} target="_blank" rel="noopener noreferrer" className="text-sm text-sky-700 hover:underline">
              PDF
            </a>
          ) : (
            <span className="text-xs text-slate-400">{t("fileNotPublished")}</span>
          )}
        </li>
      ))}
    </ul>
  );
}

export default function ProductPage() {
  const { slug } = useParams<{ slug: string }>();
  const { t, lang, city } = useStore();
  const [tab, setTab] = useState<Tab>("sellers");
  const data = useLoad(
    () => storeApi.get<PublicProduct>(`/products/${encodeURIComponent(decodeURIComponent(slug))}`, { params: { city: city || undefined } }).then((r) => r.data),
    [slug, lang, city],
  );
  useEffect(() => {
    if (data.data) document.title = `${data.data.name} · KASPIGOODS`;
  }, [data.data]);

  if (data.error) {
    return (
      <div className="rounded-xl border border-slate-200 bg-white p-10 text-center text-slate-600">
        <div className="text-lg font-semibold">{t("notFound")}</div>
        <p className="mt-1 text-sm">{t("productNotFound")}</p>
        <Link href="/catalog" className="mt-3 inline-block text-sm text-sky-700 hover:underline">
          {t("allCategories")}
        </Link>
      </div>
    );
  }
  if (!data.data) return <div className="h-96 animate-pulse rounded-xl bg-white" />;
  const p = data.data;
  const top = p.spec_groups.flatMap((g) => g.items).slice(0, 6);
  const tabs: [Tab, string, number?][] = [
    ["sellers", t("sellers"), p.offers.length],
    ["specs", t("specs")],
    ["description", t("description")],
    ["variants", t("variants"), p.variants.length > 1 ? p.variants.length : undefined],
    ["documents", t("documents"), p.documents.length || undefined],
  ];
  return (
    <div>
      <StoreCrumbs items={[{ label: t("catalog"), href: "/catalog" }, ...p.path.map((c) => ({ label: c.name, href: `/catalog/${c.slug}` })), { label: p.name }]} />
      {p.is_demo && <p className="mb-4 rounded-lg border border-amber-200 bg-amber-50 px-4 py-2 text-sm text-amber-900">{t("demoNotice")}</p>}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,5fr)_minmax(0,4fr)_minmax(0,3fr)]">
        <Gallery p={p} />
        <div className="space-y-4">
          <h1 className="text-xl font-bold leading-snug text-slate-900 sm:text-2xl" data-testid="product-name">
            {p.name}
          </h1>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
            {p.brand && (
              <>
                <dt className="text-slate-500">{t("brand")}</dt>
                <dd>
                  <Link href={`/brand/${p.brand.slug}`} className="text-sky-700 hover:underline">
                    {p.brand.name}
                  </Link>
                </dd>
              </>
            )}
            {p.model && (
              <>
                <dt className="text-slate-500">{t("model")}</dt>
                <dd>{p.model}</dd>
              </>
            )}
            {p.sku && (
              <>
                <dt className="text-slate-500">{t("sku")}</dt>
                <dd className="font-mono text-xs leading-5">{p.sku}</dd>
              </>
            )}
            {p.country_of_origin && (
              <>
                <dt className="text-slate-500">{t("country")}</dt>
                <dd>{p.country_of_origin}</dd>
              </>
            )}
          </dl>
          {top.length > 0 && (
            <div className="rounded-xl border border-slate-200 bg-white p-4">
              <ul className="space-y-1.5 text-sm">
                {top.map((s) => (
                  <li key={s.code} className="flex gap-2">
                    <span className="text-slate-500">{s.name}:</span>
                    <span className="text-slate-900">{s.value}</span>
                  </li>
                ))}
              </ul>
              <button type="button" onClick={() => setTab("specs")} className="mt-2 text-sm text-sky-700 hover:underline">
                {t("specs")} →
              </button>
            </div>
          )}
          {p.short_description && <p className="text-sm text-slate-600">{p.short_description}</p>}
        </div>
        <aside className="h-fit space-y-3 rounded-xl border border-slate-200 bg-white p-5 lg:sticky lg:top-20">
          <PriceTag price={p.min_price} currency={p.currency} isDemo={p.is_demo} size="lg" />
          <div className="flex items-center gap-1 text-xs text-slate-500">
            <MapPin className="h-3.5 w-3.5" />
            {p.city ? p.city.name : t("anyCity")}
          </div>
          {p.offers.length > 0 && (
            <button type="button" onClick={() => setTab("sellers")} className="w-full rounded-lg bg-sky-600 py-2.5 text-sm font-semibold text-white hover:bg-sky-700">
              {t("sellers")}: {p.offers.length}
            </button>
          )}
          <div className="border-t border-slate-100 pt-3 text-xs text-slate-400">
            {t("source")}: {p.source_name}
          </div>
        </aside>
      </div>

      <div className="mt-8 rounded-xl border border-slate-200 bg-white">
        <div className="scroll-thin flex overflow-x-auto border-b border-slate-200" role="tablist">
          {tabs.map(([k, label, n]) => (
            <button
              key={k}
              type="button"
              role="tab"
              aria-selected={tab === k}
              onClick={() => setTab(k)}
              className={cx(
                "shrink-0 border-b-2 px-4 py-3 text-sm font-medium",
                tab === k ? "border-sky-600 text-sky-800" : "border-transparent text-slate-500 hover:text-slate-800",
              )}
            >
              {label}
              {n != null && n > 0 && <span className="ml-1.5 rounded-full bg-slate-100 px-1.5 text-xs text-slate-500">{n}</span>}
            </button>
          ))}
        </div>
        <div className="p-4 sm:p-6" role="tabpanel">
          {tab === "sellers" && <Sellers p={p} />}
          {tab === "specs" && <SpecsTable p={p} />}
          {tab === "description" &&
            (p.description || p.short_description ? (
              <div className="max-w-3xl space-y-3 text-sm leading-relaxed text-slate-700" data-testid="description">
                {p.text_locale && p.text_locale !== lang && <p className="text-xs text-slate-400">{t("textFallback")}</p>}
                {(p.description ?? p.short_description ?? "").split(/\n{2,}/).map((para, i) => (
                  <p key={i} className="whitespace-pre-line">
                    {para}
                  </p>
                ))}
              </div>
            ) : (
              <p className="text-sm text-slate-500">{t("noDescription")}</p>
            ))}
          {tab === "variants" && <Variants p={p} />}
          {tab === "documents" && <Documents p={p} />}
          {tab === "specs" && p.barcodes.length > 0 && (
            <div className="mt-6 text-xs text-slate-500">
              {t("barcodes")}: <span className="font-mono">{p.barcodes.join(", ")}</span>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
