"use client";

import { useSettings } from "@/components/settings";
import { Badge, Card, CardHeader, Code, ErrorBox, KV, UiLang, useTr } from "@/components/ui";
import { api } from "@/lib/api";
import { fmtDate, fmtMoney } from "@/lib/format";
import { useLoad } from "@/lib/hooks";

interface SourceRecord {
  source: string;
  source_name: string;
  external_id: string;
  external_category_code: string | null;
  supplier_code: string | null;
  supplier_article: string | null;
  external_code: string | null;
  supplier_name: string | null;
  unit: string | null;
  vat: string | null;
  tnved_code: string | null;
  weight: number | null;
  volume: number | null;
  barcodes: Record<string, string> | null;
  is_archived: boolean;
  last_import_job_id: number | null;
  last_seen_at: string;
  /** Приходит только с правом purchase:read. */
  purchase_terms?: { purchase_price: number | null; purchase_currency: string | null; min_price: number | null; min_currency: string | null };
}

/** Поля поставщика по товару. Коды показываются раздельно: UUID, код, артикул и штрихкоды не смешиваются. */
export function SourceRecords({ productId }: { productId: number }) {
  const { lang } = useSettings();
  return (
    <UiLang lang={lang}>
      <Records productId={productId} />
    </UiLang>
  );
}

function Records({ productId }: { productId: number }) {
  const { can, lang } = useSettings();
  const t = useTr();
  const ok = can("catalog:read");
  const q = useLoad(
    () => (ok ? api.get<{ items: SourceRecord[] }>(`/admin/products/${productId}/source-records`).then((r) => r.data.items) : Promise.resolve([])),
    [productId, ok, lang],
  );
  if (q.error) return <ErrorBox error={q.error} onRetry={q.reload} />;
  return q.data?.map((r) => (
    <Card key={r.source}>
      <CardHeader title={`${t("rec.title")}: ${r.source_name}`} sub={t("rec.sub")} />
      <div className="p-4">
        <KV
          items={[
            ["UUID", <Code key="u">{r.external_id}</Code>],
            [t("col.group"), r.external_category_code],
            [t("rec.code"), r.supplier_code],
            [t("rec.article"), r.supplier_article],
            [t("rec.externalCode"), r.external_code],
            [t("rec.barcodes"), Object.entries(r.barcodes ?? {}).map(([k, v]) => `${k}: ${v}`).join("; ") || null],
            [t("rec.supplier"), r.supplier_name],
            [t("rec.unit"), r.unit],
            [t("rec.vat"), r.vat],
            [t("rec.tnved"), r.tnved_code],
            [t("rec.weight"), r.weight],
            [t("rec.volume"), r.volume],
            [t("rec.archived"), t(r.is_archived ? "ui.yes" : "ui.no")],
            [t("rec.lastImport"), `${fmtDate(r.last_seen_at)}${r.last_import_job_id ? ` (#${r.last_import_job_id})` : ""}`],
            ...(r.purchase_terms
              ? ([
                  [restricted(t("rec.purchase"), t("prod.restricted")), fmtMoney(r.purchase_terms.purchase_price, r.purchase_terms.purchase_currency ?? "")],
                  [restricted(t("rec.min"), t("prod.restricted")), fmtMoney(r.purchase_terms.min_price, r.purchase_terms.min_currency ?? "")],
                ] as [React.ReactNode, React.ReactNode][])
              : []),
          ]}
        />
      </div>
    </Card>
  ));
}

function restricted(name: string, note: string) {
  return (
    <span>
      {name} <Badge tone="violet">{note}</Badge>
    </span>
  );
}
