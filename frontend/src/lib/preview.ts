// Предварительный просмотр файлов импорта в браузере (до отправки на backend).
// Без зависимостей и без синтаксиса, требующего компиляции TS, — модуль проверяется `node --test`.

export type PreviewFormat = "json" | "csv" | "xml" | "xlsx" | "unknown";

export function detectFormat(name: string): PreviewFormat {
  const n = name.toLowerCase();
  if (n.endsWith(".json")) return "json";
  if (n.endsWith(".csv") || n.endsWith(".tsv") || n.endsWith(".txt")) return "csv";
  if (n.endsWith(".xml")) return "xml";
  if (n.endsWith(".xlsx")) return "xlsx";
  return "unknown";
}

/** Разделитель CSV по первой строке: ; , или табуляция (как Excel в ru-локали). */
export function detectDelimiter(firstLine: string): string {
  const counts: [string, number][] = [";", ",", "\t"].map((d) => [d, firstLine.split(d).length - 1]);
  counts.sort((a, b) => b[1] - a[1]);
  return counts[0][1] > 0 ? counts[0][0] : ",";
}

/** Разбор CSV (RFC 4180: кавычки, удвоенные кавычки, переводы строк внутри кавычек). Не более maxRows строк. */
export function parseCSV(text: string, maxRows = 50, delimiter?: string): { rows: string[][]; delimiter: string; truncated: boolean } {
  const src = text.charCodeAt(0) === 0xfeff ? text.slice(1) : text;
  const nl = src.indexOf("\n");
  const d = delimiter ?? detectDelimiter(nl >= 0 ? src.slice(0, nl) : src);
  const rows: string[][] = [];
  let row: string[] = [];
  let field = "";
  let quoted = false;
  let i = 0;
  for (; i < src.length; i++) {
    const c = src[i];
    if (quoted) {
      if (c === '"') {
        if (src[i + 1] === '"') {
          field += '"';
          i++;
        } else quoted = false;
      } else field += c;
      continue;
    }
    if (c === '"' && field === "") quoted = true;
    else if (c === d) {
      row.push(field);
      field = "";
    } else if (c === "\n" || c === "\r") {
      if (c === "\r" && src[i + 1] === "\n") i++;
      row.push(field);
      field = "";
      if (row.length > 1 || row[0] !== "") rows.push(row);
      row = [];
      if (rows.length >= maxRows) break;
    } else field += c;
  }
  if (rows.length < maxRows && (field !== "" || row.length > 0)) {
    row.push(field);
    rows.push(row);
  }
  const truncated = rows.length >= maxRows && i < src.length - 1;
  return { rows, delimiter: d, truncated };
}

/** Краткое описание JSON: корневой тип, число элементов, ключи, первые элементы. */
export function summarizeJSON(text: string, sample = 3): { ok: boolean; error?: string; kind?: string; count?: number; keys?: string[]; sample?: unknown[] } {
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  }
  // типичные обёртки: {"categories": [...]}, {"attributes": [...]}, {"items": [...]}
  let arr: unknown[] | null = Array.isArray(v) ? v : null;
  let kind = Array.isArray(v) ? "array" : typeof v;
  if (!arr && v && typeof v === "object") {
    const o = v as Record<string, unknown>;
    for (const k of ["categories", "attributes", "items", "nodes", "data"]) {
      if (Array.isArray(o[k])) {
        arr = o[k] as unknown[];
        kind = `object.${k}`;
        break;
      }
    }
  }
  if (!arr) return { ok: true, kind, keys: v && typeof v === "object" ? Object.keys(v as object) : [] };
  const keys = new Set<string>();
  for (const x of arr.slice(0, 100)) if (x && typeof x === "object") Object.keys(x as object).forEach((k) => keys.add(k));
  return { ok: true, kind, count: arr.length, keys: [...keys], sample: arr.slice(0, sample) };
}
