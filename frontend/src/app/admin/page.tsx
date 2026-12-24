"use client";

import { Boxes, Database, FolderTree, Package, SlidersHorizontal, Tag } from "lucide-react";
import Link from "next/link";
import { useSettings } from "@/components/settings";
import { Card, CardHeader, ClassBadge, Code, DemoBadge, ErrorBox, PageHeader, Spinner, Stat, StatusBadge, Table, Td } from "@/components/ui";
import { api } from "@/lib/api";
import { fmtDate, fmtNum, label, statusLabels } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import type { Overview } from "@/lib/types";

export default function Dashboard() {
  const { lang } = useSettings();
  const { data, error, loading, reload } = useLoad(() => api.get<Overview>("/overview").then((r) => r.data), [lang]);

  return (
    <div>
      <PageHeader title="Главная" sub="Фактическая статистика каталога из PostgreSQL" />
      <ErrorBox error={error} onRetry={reload} />
      {loading && !data && <Spinner />}
      {data && (
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
            <Stat label="Категории" value={fmtNum(data.categories)} sub={`корневых ${fmtNum(data.root_categories)}`} icon={<FolderTree className="h-4 w-4" />} />
            <Stat label="Подкатегории" value={fmtNum(data.subcategories)} sub={`конечных ${fmtNum(data.leaf_categories)}`} icon={<FolderTree className="h-4 w-4" />} />
            <Stat
              label="Характеристики"
              value={fmtNum(data.attributes)}
              sub={`групп ${data.attribute_groups}, значений ${fmtNum(data.attribute_options)}`}
              icon={<SlidersHorizontal className="h-4 w-4" />}
            />
            <Stat
              label="Товары"
              value={fmtNum(data.products)}
              sub={Object.entries(data.products_by_status)
                .map(([k, v]) => `${label(statusLabels, k).toLowerCase()} ${v}`)
                .join(", ")}
              icon={<Package className="h-4 w-4" />}
            />
            <Stat label="Бренды" value={fmtNum(data.brands)} sub={`производителей ${data.manufacturers}, продавцов ${data.sellers}`} icon={<Tag className="h-4 w-4" />} />
            <Stat label="Источники" value={fmtNum(data.sources)} sub={`единиц измерения ${data.units}`} icon={<Database className="h-4 w-4" />} />
          </div>

          <div className="grid gap-4 xl:grid-cols-5">
            <Card className="xl:col-span-3">
              <CardHeader
                title="Подтверждённые и неподтверждённые записи"
                sub="Демо-записи считаются отдельно и не входят в «подтверждено»"
              />
              <Table head={["Записи", "Подтверждено", "Не подтверждено", "Демо", "Всего"]}>
                {data.confirmation.map((c) => (
                  <tr key={c.entity}>
                    <Td>{c.label}</Td>
                    <Td className="tabular-nums text-emerald-700">{fmtNum(c.confirmed)}</Td>
                    <Td className="tabular-nums text-orange-700">{fmtNum(c.unconfirmed)}</Td>
                    <Td className="tabular-nums text-violet-700">{fmtNum(c.demo)}</Td>
                    <Td className="tabular-nums">{fmtNum(c.total)}</Td>
                  </tr>
                ))}
              </Table>
            </Card>
            <Card className="xl:col-span-2">
              <CardHeader title="Категории по классам данных" />
              <div className="space-y-2 p-4">
                {Object.entries(data.categories_by_class).map(([k, v]) => (
                  <div key={k} className="flex items-center justify-between text-sm">
                    <ClassBadge value={k} />
                    <span className="tabular-nums">{fmtNum(v)}</span>
                  </div>
                ))}
                <p className="pt-2 text-xs text-slate-500">
                  «Не подтверждено» — категории внешнего классификатора (Google Product Taxonomy) до проверки оператором.
                </p>
              </div>
            </Card>
          </div>

          <Card>
            <CardHeader
              title="Последние операции импорта"
              actions={
                <Link href="/admin/import" className="text-xs text-sky-700 hover:underline">
                  Вся история
                </Link>
              }
            />
            <Table head={["#", "Источник", "Тип", "Статус", "Обработано", "Ошибки", "Начало"]} empty={data.recent_imports.length === 0}>
              {data.recent_imports.map((j) => (
                <tr key={j.id}>
                  <Td className="tabular-nums text-slate-500">{j.id}</Td>
                  <Td>
                    <Code>{j.source}</Code> <DemoBadge demo={j.source_is_demo} />
                  </Td>
                  <Td>
                    {j.job_type}
                    {j.is_dry_run && <span className="ml-1 text-xs text-slate-400">(dry-run)</span>}
                  </Td>
                  <Td>
                    <StatusBadge value={j.status} />
                  </Td>
                  <Td className="tabular-nums">{fmtNum((j.stats?.read as number | undefined) ?? (j.stats?.total as number | undefined) ?? null)}</Td>
                  <Td className="tabular-nums">
                    {j.errors > 0 ? <span className="text-rose-700">{j.errors}</span> : 0}
                    {j.warnings > 0 && <span className="ml-1 text-amber-700">/ {j.warnings} пред.</span>}
                  </Td>
                  <Td className="whitespace-nowrap text-slate-500">{fmtDate(j.started_at ?? j.created_at)}</Td>
                </tr>
              ))}
            </Table>
          </Card>
          <p className="flex items-center gap-1 text-xs text-slate-400">
            <Boxes className="h-3.5 w-3.5" /> Все значения получены из базы данных через Backend API; во frontend нет встроенных данных.
          </p>
        </div>
      )}
    </div>
  );
}
