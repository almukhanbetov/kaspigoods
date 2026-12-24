"use client";

import { useEffect, useState } from "react";
import { ChevronDown, ChevronUp } from "lucide-react";
import { cx } from "@/components/ui";
import { fmtPrice, toggleListValue, type BrandFacet, type Facet, type ProductPage } from "@/lib/store";
import { DemoTag, useStore } from "./shell";

export type Patch = Record<string, string | null>;

function Section({ title, children, badge, defaultOpen = true, testId }: { title: string; children: React.ReactNode; badge?: React.ReactNode; defaultOpen?: boolean; testId?: string }) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <section className="border-b border-slate-100 py-3 last:border-0" data-facet={testId}>
      <button type="button" onClick={() => setOpen((o) => !o)} className="flex w-full items-center gap-2 text-left text-sm font-semibold text-slate-800" aria-expanded={open}>
        <span className="flex-1">{title}</span>
        {badge}
        {open ? <ChevronUp className="h-4 w-4 text-slate-400" /> : <ChevronDown className="h-4 w-4 text-slate-400" />}
      </button>
      {open && <div className="mt-2">{children}</div>}
    </section>
  );
}

function RangeInputs({
  min,
  max,
  valueMin,
  valueMax,
  unit,
  onApply,
  name,
}: {
  min?: number | null;
  max?: number | null;
  valueMin: string;
  valueMax: string;
  unit?: string;
  onApply: (lo: string, hi: string) => void;
  name: string;
}) {
  const { t } = useStore();
  const [lo, setLo] = useState(valueMin);
  const [hi, setHi] = useState(valueMax);
  useEffect(() => {
    setLo(valueMin);
    setHi(valueMax);
  }, [valueMin, valueMax]);
  const fmt = (v?: number | null) => (v == null ? "" : String(+v.toFixed(2)));
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        onApply(lo.trim().replace(",", "."), hi.trim().replace(",", "."));
      }}
    >
      <div className="flex items-center gap-2">
        <input
          inputMode="decimal"
          value={lo}
          onChange={(e) => setLo(e.target.value)}
          placeholder={`${t("from")} ${fmt(min)}`}
          aria-label={`${name}: ${t("from")}`}
          className="w-full min-w-0 rounded-md border border-slate-300 px-2 py-1.5 text-sm outline-none focus:border-sky-500"
        />
        <span className="text-slate-300">—</span>
        <input
          inputMode="decimal"
          value={hi}
          onChange={(e) => setHi(e.target.value)}
          placeholder={`${t("to")} ${fmt(max)}`}
          aria-label={`${name}: ${t("to")}`}
          className="w-full min-w-0 rounded-md border border-slate-300 px-2 py-1.5 text-sm outline-none focus:border-sky-500"
        />
        {unit && <span className="shrink-0 text-xs text-slate-400">{unit}</span>}
      </div>
      <button type="submit" className="w-full rounded-md bg-slate-100 py-1.5 text-xs font-medium text-slate-700 hover:bg-sky-50 hover:text-sky-800">
        {t("apply")}
      </button>
    </form>
  );
}

function CheckList<T extends { key: string; label: string; count: number; selected: boolean }>({ items, onToggle, testPrefix }: { items: T[]; onToggle: (k: string) => void; testPrefix: string }) {
  const { t } = useStore();
  const [all, setAll] = useState(false);
  const LIMIT = 6;
  const shown = all ? items : items.slice(0, LIMIT);
  return (
    <div className="space-y-1">
      {shown.map((v) => (
        <label key={v.key} className="flex cursor-pointer items-center gap-2 text-sm text-slate-700 hover:text-sky-800" data-option={`${testPrefix}:${v.key}`}>
          <input type="checkbox" checked={v.selected} onChange={() => onToggle(v.key)} className="h-4 w-4 accent-sky-600" />
          <span className="flex-1 truncate">{v.label}</span>
          <span className="text-xs tabular-nums text-slate-400">{v.count}</span>
        </label>
      ))}
      {items.length > LIMIT && (
        <button type="button" onClick={() => setAll((a) => !a)} className="text-xs text-sky-700 hover:underline">
          {all ? t("less") : `${t("more")} ${items.length - LIMIT}`}
        </button>
      )}
    </div>
  );
}

const unitLabel: Record<string, string> = {
  inch: "″", mb: "МБ", gb: "ГБ", tb: "ТБ", kg: "кг", g: "г", t: "т", w: "Вт", kw: "кВт", v: "В", a: "А", mah: "мА·ч", ah: "А·ч",
  hz: "Гц", ghz: "ГГц", mhz: "МГц", mm: "мм", cm: "см", m: "м", m2: "м²", m3: "м³", l: "л", ml: "мл", nm: "Н·м", rpm: "об/мин",
  c: "°C", month: "мес.", year: "г.", percent: "%", kg_m2: "кг/м²", db: "дБ", pcs: "шт.",
};

function FacetBlock({ f, sp, onChange }: { f: Facet; sp: URLSearchParams; onChange: (p: Patch) => void }) {
  const { t } = useStore();
  const badge = f.data_class === "demo" ? <DemoTag /> : undefined;
  if (f.kind === "options") {
    const key = `f.${f.code}`;
    const sel = new Set((sp.get(key) ?? "").split(",").filter(Boolean));
    const items = (f.values ?? [])
      .filter((v) => v.count > 0 || sel.has(v.code))
      .map((v) => ({ key: v.code, label: v.name, count: v.count, selected: sel.has(v.code) }));
    if (!items.length) return null;
    return (
      <Section title={f.name} badge={badge} testId={f.code}>
        <CheckList items={items} testPrefix={f.code} onToggle={(code) => onChange({ [key]: toggleListValue(sp.get(key), code) || null })} />
      </Section>
    );
  }
  if (f.kind === "boolean") {
    const key = `b.${f.code}`;
    const cur = sp.get(key);
    if (!f.true_count && !f.false_count && !cur) return null;
    const opts: [string | null, string, number | undefined][] = [
      ["true", t("yes"), f.true_count],
      ["false", t("no"), f.false_count],
    ];
    return (
      <Section title={f.name} badge={badge} testId={f.code}>
        <div className="space-y-1">
          {opts.map(([v, label, n]) => (
            <label key={String(v)} className="flex cursor-pointer items-center gap-2 text-sm text-slate-700" data-option={`${f.code}:${v}`}>
              <input type="checkbox" checked={cur === v} onChange={() => onChange({ [key]: cur === v ? null : v })} className="h-4 w-4 accent-sky-600" />
              <span className="flex-1">{label}</span>
              <span className="text-xs text-slate-400">{n ?? 0}</span>
            </label>
          ))}
        </div>
      </Section>
    );
  }
  // number / range
  const kmin = `min.${f.code}`, kmax = `max.${f.code}`;
  if (!f.products_with_value && !sp.get(kmin) && !sp.get(kmax)) return null;
  return (
    <Section title={f.name} badge={badge} testId={f.code}>
      <RangeInputs
        name={f.name}
        min={f.min}
        max={f.max}
        valueMin={sp.get(kmin) ?? ""}
        valueMax={sp.get(kmax) ?? ""}
        unit={f.unit ? unitLabel[f.unit] ?? f.unit : undefined}
        onApply={(lo, hi) => onChange({ [kmin]: lo || null, [kmax]: hi || null })}
      />
    </Section>
  );
}

/** Панель фильтров: цена, бренды и динамические фильтры характеристик категории (из /products?facets=true). */
export function FilterPanel({ data, sp, onChange, hideBrands }: { data?: ProductPage; sp: URLSearchParams; onChange: (p: Patch) => void; hideBrands?: boolean }) {
  const { t } = useStore();
  const pr = data?.price_range;
  const brands: BrandFacet[] = data?.brands ?? [];
  const sel = new Set((sp.get("brand") ?? "").split(",").filter(Boolean));
  return (
    <div className="rounded-xl border border-slate-200 bg-white px-4 py-1" aria-label={t("filters")}>
      {(pr?.min != null || sp.get("price_min") || sp.get("price_max")) && (
        <Section title={t("price")} testId="price">
          <RangeInputs
            name={t("price")}
            min={pr?.min}
            max={pr?.max}
            valueMin={sp.get("price_min") ?? ""}
            valueMax={sp.get("price_max") ?? ""}
            unit="₸"
            onApply={(lo, hi) => onChange({ price_min: lo || null, price_max: hi || null })}
          />
          {pr?.min != null && pr.max != null && (
            <div className="mt-1 text-[11px] text-slate-400">
              {fmtPrice(pr.min)} — {fmtPrice(pr.max)}
            </div>
          )}
        </Section>
      )}
      <Section title={t("inStock")} testId="in_stock">
        <label className="flex cursor-pointer items-center gap-2 text-sm text-slate-700">
          <input type="checkbox" checked={sp.get("in_stock") === "true"} onChange={(e) => onChange({ in_stock: e.target.checked ? "true" : null })} className="h-4 w-4 accent-sky-600" />
          {t("inStock")}
        </label>
      </Section>
      {!hideBrands && brands.length > 0 && (
        <Section title={t("brand")} testId="brand">
          <CheckList
            testPrefix="brand"
            items={brands.map((b) => ({ key: b.slug, label: b.name, count: b.count, selected: sel.has(b.slug) }))}
            onToggle={(slug) => onChange({ brand: toggleListValue(sp.get("brand"), slug) || null })}
          />
        </Section>
      )}
      {(data?.facets ?? []).map((f) => (
        <FacetBlock key={f.code} f={f} sp={sp} onChange={onChange} />
      ))}
    </div>
  );
}

export function cxActive(n: number) {
  return cx("ml-1 rounded-full bg-sky-600 px-1.5 text-[10px] text-white", n === 0 && "hidden");
}
