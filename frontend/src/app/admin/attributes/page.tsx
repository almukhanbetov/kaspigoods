"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { AttributeFormModal } from "@/components/attribute-form";
import { useSettings } from "@/components/settings";
import { Button, Card, ClassBadge, Code, ErrorBox, PageHeader, Pagination, SearchInput, Select, Spinner, StatusBadge, Table, Td } from "@/components/ui";
import { api, type Page } from "@/lib/api";
import { dataTypeLabels, label, optionsPolicyLabels } from "@/lib/format";
import { useDebounced, useLoad } from "@/lib/hooks";
import type { AttributeRef, DataSource } from "@/lib/types";

const LIMIT = 50;

export default function AttributesPage() {
  const { lang, can } = useSettings();
  const router = useRouter();
  const [q, setQ] = useState("");
  const dq = useDebounced(q, 300);
  const [type, setType] = useState("");
  const [status, setStatus] = useState("");
  const [cls, setCls] = useState("");
  const [source, setSource] = useState("");
  const [offset, setOffset] = useState(0);
  const [create, setCreate] = useState(false);
  const sources = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => r.data.items), []);
  const list = useLoad(
    () =>
      api
        .get<Page<AttributeRef>>("/attributes", {
          params: { q: dq, type: type || undefined, status: status || undefined, class: cls || undefined, source: source || undefined, limit: LIMIT, offset },
        })
        .then((r) => r.data),
    [dq, type, status, cls, source, offset, lang],
  );
  const reset = (fn: () => void) => {
    fn();
    setOffset(0);
  };

  return (
    <div>
      <PageHeader
        title="Характеристики"
        sub="Справочник характеристик: тип данных, единица, допустимые значения, привязка к категориям и источник"
        actions={
          <Button variant="primary" disabled={!can("catalog:write")} onClick={() => setCreate(true)}>
            <Plus className="h-4 w-4" /> Новая характеристика
          </Button>
        }
      />
      <Card>
        <div className="grid gap-2 border-b border-slate-100 p-3 md:grid-cols-5">
          <SearchInput value={q} onChange={(v) => reset(() => setQ(v))} placeholder="Название, код, синоним…" className="md:col-span-2" />
          <Select value={type} onChange={(e) => reset(() => setType(e.target.value))} aria-label="Тип">
            <option value="">Все типы</option>
            {Object.entries(dataTypeLabels).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </Select>
          <Select value={cls} onChange={(e) => reset(() => setCls(e.target.value))} aria-label="Класс данных">
            <option value="">Все классы</option>
            <option value="confirmed">Подтверждённые</option>
            <option value="imported">Импортированные</option>
            <option value="demo">Демо</option>
            <option value="deprecated">Устаревшие</option>
          </Select>
          <div className="flex gap-2">
            <Select value={status} onChange={(e) => reset(() => setStatus(e.target.value))} aria-label="Статус">
              <option value="">Любой статус</option>
              <option value="proposed">Предложено</option>
              <option value="confirmed">Подтверждено</option>
              <option value="deprecated">Устарело</option>
            </Select>
            <Select value={source} onChange={(e) => reset(() => setSource(e.target.value))} aria-label="Источник">
              <option value="">Все источники</option>
              {sources.data
                ?.filter((s) => s.counts.attributes > 0)
                .map((s) => (
                  <option key={s.code} value={s.code}>
                    {s.code}
                  </option>
                ))}
            </Select>
          </div>
        </div>
        <ErrorBox error={list.error} onRetry={list.reload} />
        {list.loading && !list.data && <Spinner />}
        {list.data && (
          <>
            <Table head={["Название", "Тип данных", "Ед.", "Допустимые значения", "Категорий", "Статус", "Класс", "Источник"]} empty={list.data.items.length === 0}>
              {list.data.items.map((a) => (
                <tr key={a.id} className="cursor-pointer hover:bg-slate-50" onClick={() => router.push(`/admin/attributes/${a.id}`)}>
                  <Td>
                    <Link href={`/admin/attributes/${a.id}`} className="font-medium text-sky-700 hover:underline" onClick={(e) => e.stopPropagation()}>
                      {a.name}
                    </Link>
                    <div className="font-mono text-[10px] text-slate-400">{a.code}</div>
                  </Td>
                  <Td className="text-xs">{label(dataTypeLabels, a.data_type)}</Td>
                  <Td className="text-xs">{a.unit ?? "—"}</Td>
                  <Td className="text-xs">
                    {a.options_policy === "none" ? "—" : `${label(optionsPolicyLabels, a.options_policy)}: ${a.options_count}`}
                  </Td>
                  <Td className="tabular-nums">{a.bound_categories}</Td>
                  <Td>
                    <StatusBadge value={a.status} />
                  </Td>
                  <Td>
                    <ClassBadge value={a.data_class} />
                  </Td>
                  <Td>
                    <Code>{a.source}</Code>
                  </Td>
                </tr>
              ))}
            </Table>
            <Pagination total={list.data.total} limit={LIMIT} offset={offset} onChange={setOffset} />
          </>
        )}
      </Card>
      {create && <AttributeFormModal onClose={() => setCreate(false)} onSaved={(a) => router.push(`/admin/attributes/${a.id}`)} />}
    </div>
  );
}
