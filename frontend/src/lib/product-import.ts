// Импорт товаров из Excel: типы ответов API и чистые функции формы (проверяются unit-тестами).
import type { Lang } from "./api";
import { translator } from "./i18n.ts";
import type { DataSource, Issue, Seller } from "./types";

export interface ImportField {
  key: string;
  labels: Record<Lang, string>;
  required: boolean;
  restricted: boolean;
}

export interface FileColumn {
  index: number;
  letter: string;
  header: string;
  filled: number;
  samples: string[];
  field: string;
}

export interface Analysis {
  file_sha256: string;
  sheets: string[];
  sheet: string;
  header_row: number;
  rows: number;
  actual_dimension: string;
  columns: FileColumn[];
  mapping: Record<string, number>;
  fields: ImportField[];
  preview: { line: number; cells: string[] }[];
}

export interface PlanRow {
  line: number;
  uuid: string;
  name: string;
  action: string;
  status: string;
  article: string;
  group: string;
  category: string;
  price: string;
  currency: string;
  issues: string[] | null;
}

export interface GroupStat {
  external_code: string;
  products: number;
  category_id: number | null;
  category: string;
}

export interface ProductResult extends Record<string, unknown> {
  job_id: number;
  status: string;
  dry_run: boolean;
  source: string;
  seller: string;
  confirm_token?: string;
  read: number;
  inserted: number;
  updated: number;
  rejected: number;
  currencies: Record<string, number> | null;
  barcodes: Record<string, number> | null;
  issue_codes: Record<string, number> | null;
  groups: GroupStat[] | null;
}

export interface ProductResponse {
  result: ProductResult;
  issues: Issue[];
  rows: PlanRow[] | null;
}

export interface ProductOptions {
  source: string;
  create_source: boolean;
  source_name: string;
  seller: string;
  create_seller: boolean;
  seller_name: string;
  sheet: string;
  header_row: number;
  mapping: Record<string, number>;
  on_existing: "update" | "skip";
  on_duplicate: "review" | "skip";
  archived: "archive" | "skip" | "draft";
  overwrite_edited: boolean;
  match: boolean;
}

export const defaultOptions: ProductOptions = {
  source: "",
  create_source: false,
  source_name: "",
  seller: "",
  create_seller: false,
  seller_name: "",
  sheet: "",
  header_row: 0,
  mapping: {},
  on_existing: "update",
  on_duplicate: "review",
  archived: "archive",
  overwrite_edited: false,
  match: true,
};

const reserved = ["system", "reference", "demo", "kaspi_api", "kaspi_fixtures", "google_product_taxonomy", "kaspigoods_core"];

/** Источники, которым могут принадлежать товары поставщика (то же правило проверяет backend). */
export function supplierSources(all: DataSource[]): DataSource[] {
  return all.filter((s) => !s.is_demo && s.is_active && !reserved.includes(s.code) && (s.kind === "file_import" || s.kind === "supplier_feed"));
}

export function importSellers(all: Seller[]): Seller[] {
  return all.filter((s) => !s.is_demo && s.status === "active");
}

const codeRe = /^[a-z0-9][a-z0-9_.-]{1,62}$/;

/** Что мешает запустить проверку; пустой список — форма готова. */
export function formProblems(o: ProductOptions, fields: ImportField[], lang: Lang): string[] {
  const t = translator(lang);
  const out: string[] = [];
  if (!o.source) out.push(t("prod.need.source"));
  if (!o.seller) out.push(t("prod.need.seller"));
  if ((o.create_source && o.source && !codeRe.test(o.source)) || (o.create_seller && o.seller && !codeRe.test(o.seller))) out.push(t("prod.need.code"));
  if (o.create_seller && !o.seller_name.trim()) out.push(t("prod.need.sellerName"));
  for (const f of fields) if (f.required && o.mapping[f.key] === undefined) out.push(t("prod.need.required", { f: f.labels[lang] }));
  return out;
}

/** Назначает столбец полю. Столбец принадлежит одному полю: прежняя привязка снимается. */
export function setColumn(mapping: Record<string, number>, field: string, column: number | null): Record<string, number> {
  const out = Object.fromEntries(Object.entries(mapping).filter(([k, v]) => k !== field && v !== column));
  if (column !== null) out[field] = column;
  return out;
}

/** Значение для CSV: формулы обезвреживаются, спецсимволы экранируются (как в отчёте backend). */
export function csvCell(v: string): string {
  const s = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
  return /[";\r\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
}

/** Отчёт для проверки, у которой нет записи в истории (источник ещё не создан). */
export function issuesCSV(issues: Issue[], fields: ImportField[], lang: Lang): string {
  const t = translator(lang);
  const labels = new Map(fields.map((f) => [f.key, f.labels[lang]]));
  const head = [t("col.line"), t("col.severity"), t("col.code"), t("col.field"), t("col.value"), t("col.message"), t("col.externalId")];
  const rows = issues.map((i) => [
    i.line ? String(i.line) : "",
    i.severity,
    i.code,
    labels.get(i.field ?? "") ?? i.field ?? "",
    i.value ?? "",
    i.message,
    i.external_code ?? "",
  ]);
  return "\ufeff" + [head, ...rows].map((r) => r.map(csvCell).join(";")).join("\n") + "\n";
}
