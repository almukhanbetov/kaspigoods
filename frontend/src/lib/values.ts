// Преобразование значений характеристик: карточка товара → состояние формы → строки API.
// Чистые функции без React; проверяются `node --test` (tests/values.test.ts).
import type { AttrValue, CategoryAttribute, ProductCard, ValueInput } from "./types";

/** Значение одной характеристики в форме. */
export interface FormValue {
  options?: number[];
  text?: string;
  texts?: Record<string, string>;
  num?: string;
  unit?: string;
  bool?: "" | "true" | "false";
  date?: string;
  rmin?: string;
  rmax?: string;
}
export type FormState = Record<number, FormValue>;

export function parseRange(s: string | null): [string, string] {
  if (!s) return ["", ""];
  const m = s.match(/^[[(]\s*([^,]*)\s*,\s*([^\])]*)\s*[\])]$/);
  return m ? [m[1], m[2]] : ["", ""];
}

/** Состояние формы из сохранённых значений карточки (оси вариантов — из единственного варианта). */
export function formFromCard(card: ProductCard): FormState {
  const st: FormState = {};
  const rows: AttrValue[] = [...card.values];
  if (card.variants.length === 1) rows.push(...card.variants[0].values);
  for (const v of rows) {
    const f = (st[v.attribute_id] ??= {});
    switch (v.data_type) {
      case "enum":
      case "multi_enum":
        if (v.option_id) f.options = [...(f.options ?? []), v.option_id];
        break;
      case "string":
        if (v.locale) f.texts = { ...(f.texts ?? {}), [v.locale]: v.value_string ?? "" };
        else f.text = v.value_string ?? "";
        break;
      case "integer":
        f.num = v.value_integer?.toString() ?? "";
        f.unit = v.unit ?? undefined;
        break;
      case "decimal":
        f.num = v.value_decimal ?? "";
        f.unit = v.unit ?? undefined;
        break;
      case "boolean":
        f.bool = v.value_boolean === null ? "" : v.value_boolean ? "true" : "false";
        break;
      case "date":
        f.date = v.value_date ?? "";
        break;
      case "range": {
        const [a, b] = parseRange(v.value_range);
        f.rmin = a;
        f.rmax = b;
        break;
      }
    }
  }
  return st;
}

/** Строки для PUT /admin/products/:id/attributes: только характеристики действующего набора, пустые пропускаются. */
export function toValueInputs(state: FormState, attrs: CategoryAttribute[], variantsCount: number): ValueInput[] {
  const out: ValueInput[] = [];
  for (const a of attrs) {
    if (a.is_variant && variantsCount > 1) continue; // оси хранятся на вариантах
    const f = state[a.id];
    if (!f) continue;
    const base = { attribute_id: a.id };
    switch (a.data_type) {
      case "enum":
      case "multi_enum":
        if (f.options?.length) out.push({ ...base, option_ids: f.options });
        break;
      case "string":
        if (a.is_localizable) {
          for (const [l, t] of Object.entries(f.texts ?? {})) if (t.trim()) out.push({ ...base, string: t, locale: l });
        } else if (f.text?.trim()) out.push({ ...base, string: f.text });
        break;
      case "integer":
      case "decimal":
        if (f.num?.trim()) out.push({ ...base, number: f.num.trim(), unit: f.unit || undefined });
        break;
      case "boolean":
        if (f.bool) out.push({ ...base, boolean: f.bool === "true" });
        break;
      case "date":
        if (f.date) out.push({ ...base, date: f.date });
        break;
      case "range":
        if (f.rmin?.trim() || f.rmax?.trim()) out.push({ ...base, range_min: f.rmin?.trim() || undefined, range_max: f.rmax?.trim() || undefined });
        break;
    }
  }
  return out;
}

export function isFilled(f: FormValue | undefined): boolean {
  if (!f) return false;
  return !!(
    f.options?.length ||
    f.text?.trim() ||
    Object.values(f.texts ?? {}).some((t) => t.trim()) ||
    f.num?.trim() ||
    f.bool ||
    f.date ||
    f.rmin?.trim() ||
    f.rmax?.trim()
  );
}

