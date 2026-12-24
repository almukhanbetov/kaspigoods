"use client";

import { Badge, Code, Empty, KV, Table, Td, useTr } from "@/components/ui";
import type { Issue } from "@/lib/types";

const statKeys = [
  "read", "total", "accepted", "inserted", "updated", "unchanged", "skipped", "rejected", "archived", "absent", "unclassified",
  "offers_created", "prices_created", "prices_updated", "errors", "warnings", "rows_with_warnings", "proposals", "marked_absent",
  "values", "bindings", "units_resolved", "duration_ms",
];

export function ImportStats({ s }: { s: Record<string, unknown> }) {
  const t = useTr();
  const num = (k: string, v: unknown) => <span key={k} className="tabular-nums">{(v as number).toLocaleString("ru-RU")}</span>;
  const items = statKeys.filter((k) => typeof s[k] === "number").map((k) => [t.maybe(`stat.${k}`), num(k, s[k])] as [React.ReactNode, React.ReactNode]);
  for (const [k, v] of Object.entries((s.barcodes as Record<string, number> | null | undefined) ?? {})) {
    items.push([t.maybe(`stat.${k}`) ?? k, num(k, v)]);
  }
  const cur = Object.entries((s.currencies as Record<string, number> | null | undefined) ?? {});
  if (cur.length) items.push([t("stat.currencies"), cur.map(([k, v]) => `${k}: ${v}`).join(", ")]);
  return items.length ? <KV items={items} /> : <pre className="text-xs">{JSON.stringify(s, null, 2)}</pre>;
}

export function IssueTable({ issues, fieldLabel }: { issues: Issue[]; fieldLabel?: (key: string) => string }) {
  const t = useTr();
  if (!issues?.length) return <Empty>{t("imp.noIssues")}</Empty>;
  const src = issues.some((i) => i.field || i.value); // товары: поле и исходное значение
  return (
    <Table head={[t("col.severity"), t("col.code"), t("col.message"), ...(src ? [t("col.field"), t("col.value")] : []), t("col.record"), t("col.line")]}>
      {issues.map((i, n) => (
        <tr key={n}>
          <Td>
            <Badge tone={i.severity === "warning" ? "amber" : "red"}>{t.maybe(`severity.${i.severity}`) ?? i.severity}</Badge>
          </Td>
          <Td>
            <Code>{i.code}</Code>
          </Td>
          <Td className="text-xs">{i.message}</Td>
          {src && <Td className="text-xs">{i.field ? (fieldLabel?.(i.field) ?? i.field) : "—"}</Td>}
          {src && <Td className="max-w-[260px] break-words text-xs">{i.value || "—"}</Td>}
          <Td className="font-mono text-[11px]">{i.external_code || "—"}</Td>
          <Td className="tabular-nums">{i.line || "—"}</Td>
        </tr>
      ))}
    </Table>
  );
}
