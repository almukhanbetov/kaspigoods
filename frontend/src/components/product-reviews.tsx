"use client";

import Link from "next/link";
import { useState } from "react";
import { useSettings } from "@/components/settings";
import { Badge, Button, Card, CardHeader, Code, ErrorBox, Pagination, Select, Spinner, StatusBadge, Table, Td, useTr } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";

interface Review {
  id: number;
  source: string;
  external_id: string;
  product_id: number | null;
  product_name: string | null;
  reason_code: string;
  message: string;
  field: string;
  source_value: string;
  line: number | null;
  status: string;
}

const PAGE = 20;

/** Очередь ручной проверки: всё, что импорт не смог определить однозначно. */
export function ProductReviews({ version }: { version: unknown }) {
  const { can, lang } = useSettings();
  const t = useTr();
  const [status, setStatus] = useState("open");
  const [reason, setReason] = useState("");
  const [offset, setOffset] = useState(0);
  const [err, setErr] = useState<string>();
  const [busy, setBusy] = useState(0);
  const q = useLoad(
    () =>
      api
        .get<{ items: Review[]; total: number; reasons: Record<string, number> }>("/admin/product-reviews", { params: { status, reason, limit: PAGE, offset } })
        .then((r) => r.data),
    [status, reason, offset, version, lang],
  );
  const resolve = async (id: number, to: string) => {
    setBusy(id);
    setErr(undefined);
    try {
      await api.post(`/admin/product-reviews/${id}/resolve`, { status: to });
      if (q.data?.items.length === 1 && offset > 0) setOffset(offset - PAGE);
      else q.reload();
    } catch (e) {
      setErr(errorMessage(e, lang));
    } finally {
      setBusy(0);
    }
  };
  return (
    <Card>
      <CardHeader
        title={t("rev.title")}
        sub={t("rev.sub")}
        actions={
          <>
            <Select aria-label={t("col.status")} className="w-auto text-xs" value={status} onChange={(e) => { setStatus(e.target.value); setOffset(0); }}>
              {(["open", "resolved", "ignored"] as const).map((s) => (
                <option key={s} value={s}>
                  {t(`status.${s}`)}
                </option>
              ))}
              <option value="all">{t("rev.all")}</option>
            </Select>
            <Select aria-label={t("col.reason")} className="w-auto text-xs" value={reason} onChange={(e) => { setReason(e.target.value); setOffset(0); }}>
              <option value="">{t("rev.allReasons")}</option>
              {Object.entries(q.data?.reasons ?? {}).map(([k, n]) => (
                <option key={k} value={k}>
                  {k} ({n})
                </option>
              ))}
            </Select>
          </>
        }
      />
      <ErrorBox error={err ?? q.error} onRetry={q.reload} />
      {q.loading && !q.data && <Spinner />}
      {q.data && (
        <>
          <Table head={[t("col.source"), t("col.product"), t("col.reason"), t("col.value"), t("col.line"), t("col.status"), ""]} empty={q.data.items.length === 0}>
            {q.data.items.map((r) => (
              <tr key={r.id}>
                <Td>
                  <Code>{r.source}</Code>
                </Td>
                <Td className="min-w-[200px] text-xs">
                  {r.product_id ? (
                    <Link href={`/admin/products/${r.product_id}`} className="text-sky-700 hover:underline">
                      {r.product_name ?? r.external_id}
                    </Link>
                  ) : (
                    r.external_id
                  )}
                </Td>
                <Td className="text-xs">
                  <Badge tone="amber">{r.reason_code}</Badge>
                  <div className="mt-0.5 text-slate-500">{r.message}</div>
                </Td>
                <Td className="max-w-[240px] break-words text-xs">{r.source_value || "—"}</Td>
                <Td className="tabular-nums">{r.line ?? "—"}</Td>
                <Td>
                  <StatusBadge value={r.status} />
                </Td>
                <Td>
                  <div className="flex justify-end gap-1">
                    {r.status === "open" ? (
                      <>
                        <Button size="sm" disabled={!can("mapping:confirm") || busy === r.id} onClick={() => resolve(r.id, "resolved")}>
                          {t("rev.resolve")}
                        </Button>
                        <Button size="sm" variant="ghost" disabled={!can("mapping:confirm") || busy === r.id} onClick={() => resolve(r.id, "ignored")}>
                          {t("rev.ignore")}
                        </Button>
                      </>
                    ) : (
                      <Button size="sm" variant="ghost" disabled={!can("mapping:confirm") || busy === r.id} onClick={() => resolve(r.id, "open")}>
                        {t("rev.reopen")}
                      </Button>
                    )}
                  </div>
                </Td>
              </tr>
            ))}
          </Table>
          <Pagination total={q.data.total} limit={PAGE} offset={offset} onChange={setOffset} />
        </>
      )}
    </Card>
  );
}
