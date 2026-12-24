"use client";

import { Card, Code, DemoBadge, ErrorBox, Notice, PageHeader, Spinner, StatusBadge, Table, Td, Badge } from "@/components/ui";
import { api } from "@/lib/api";
import { fmtDate, fmtNum } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import type { DataSource } from "@/lib/types";

const scopeLabels: Record<string, string> = { production: "рабочие данные", development: "разработка и сопоставление", demo: "демо" };
const licenseLabels: Record<string, string> = {
  verified: "условия проверены",
  not_required: "не требуется",
  not_stated: "условия не указаны / не проверены",
  restricted: "ограничено",
};
const countLabels: Record<string, string> = {
  categories: "категорий",
  external_categories: "внешн. категорий",
  attributes: "характеристик",
  external_attributes: "внешн. характеристик",
  attribute_options: "значений",
  products: "товаров",
  brands: "брендов",
  sellers: "продавцов",
  import_jobs: "импортов",
};

export default function SourcesPage() {
  const list = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => r.data.items), []);
  return (
    <div>
      <PageHeader title="Источники данных" sub="Откуда получены записи каталога, условия использования и объём данных" />
      <div className="mb-3">
        <Notice tone="amber">
          Google Product Taxonomy используется как внешний классификатор для разработки и сопоставления; это не утверждённый коммерческий классификатор,
          пока не проверены условия использования. Kaspi API подключается только с токеном продавца (сейчас токена нет).
        </Notice>
      </div>
      <Card>
        <ErrorBox error={list.error} onRetry={list.reload} />
        {list.loading && !list.data && <Spinner />}
        {list.data && (
          <Table head={["Источник", "Вид", "Область использования", "Лицензия", "Доступ", "Записи", "Последний импорт"]}>
            {list.data.map((s) => (
              <tr key={s.id}>
                <Td>
                  <div className="font-medium">
                    {s.name} <DemoBadge demo={s.is_demo} />
                  </div>
                  <Code>{s.code}</Code>
                  {s.license_notes && <div className="mt-1 max-w-sm text-[11px] text-slate-500">{s.license_notes}</div>}
                </Td>
                <Td className="text-xs">{s.kind}</Td>
                <Td>
                  <Badge tone={s.usage_scope === "production" ? "green" : s.usage_scope === "demo" ? "violet" : "amber"}>{scopeLabels[s.usage_scope] ?? s.usage_scope}</Badge>
                </Td>
                <Td>
                  <Badge tone={s.license_status === "verified" || s.license_status === "not_required" ? "green" : "amber"}>
                    {licenseLabels[s.license_status] ?? s.license_status}
                  </Badge>
                </Td>
                <Td className="text-xs">
                  {s.is_authorized ? <Badge tone="green">авторизован</Badge> : <Badge tone="red">нет авторизации</Badge>}
                  {!s.is_active && <div className="mt-1 text-slate-500">неактивен</div>}
                </Td>
                <Td className="text-xs">
                  {Object.entries(s.counts)
                    .filter(([, v]) => v > 0)
                    .map(([k, v]) => (
                      <div key={k}>
                        {fmtNum(v)} {countLabels[k] ?? k}
                      </div>
                    ))}
                </Td>
                <Td className="text-xs">
                  {s.last_import ? (
                    <>
                      #{s.last_import.id} <StatusBadge value={s.last_import.status} />
                      <div className="text-slate-500">{fmtDate(s.last_import.started_at ?? s.last_import.created_at)}</div>
                    </>
                  ) : (
                    "—"
                  )}
                </Td>
              </tr>
            ))}
          </Table>
        )}
      </Card>
    </div>
  );
}
