"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { OptionsEditor } from "@/components/options-editor";
import { useSettings } from "@/components/settings";
import { Card, CardHeader, ClassBadge, cx, Empty, ErrorBox, PageHeader, Pagination, SearchInput, Select, Spinner } from "@/components/ui";
import { api, type Page } from "@/lib/api";
import { dataTypeLabels, label, optionsPolicyLabels } from "@/lib/format";
import { useDebounced, useLoad } from "@/lib/hooks";
import type { AttributeDetail, AttributeRef } from "@/lib/types";

const LIMIT = 40;

export default function OptionsPage() {
  const { lang } = useSettings();
  const [q, setQ] = useState("");
  const dq = useDebounced(q, 300);
  const [type, setType] = useState("enum");
  const [offset, setOffset] = useState(0);
  const [sel, setSel] = useState<number | null>(null);
  const list = useLoad(
    () => api.get<Page<AttributeRef>>("/attributes", { params: { q: dq, type, limit: LIMIT, offset } }).then((r) => r.data),
    [dq, type, offset, lang],
  );
  useEffect(() => {
    if (!sel && list.data?.items.length) setSel(list.data.items[0].id);
  }, [list.data, sel]);
  const detail = useLoad(() => (sel ? api.get<AttributeDetail>(`/attributes/${sel}`).then((r) => r.data) : Promise.resolve(undefined)), [sel, lang]);

  return (
    <div>
      <PageHeader title="Допустимые значения" sub="Справочные значения характеристик типа «список»: коды, названия ru/kk/en, активность" />
      <div className="grid gap-4 lg:grid-cols-[minmax(280px,360px)_1fr]">
        <Card className="flex flex-col">
          <div className="space-y-2 border-b border-slate-100 p-2">
            <SearchInput value={q} onChange={(v) => { setQ(v); setOffset(0); }} placeholder="Характеристика…" />
            <Select value={type} onChange={(e) => { setType(e.target.value); setOffset(0); setSel(null); }} aria-label="Тип">
              <option value="enum">{dataTypeLabels.enum}</option>
              <option value="multi_enum">{dataTypeLabels.multi_enum}</option>
            </Select>
          </div>
          <ErrorBox error={list.error} />
          {list.loading && !list.data && <Spinner />}
          <ul className="max-h-[60vh] flex-1 overflow-y-auto p-1">
            {list.data?.items.map((a) => (
              <li key={a.id}>
                <button
                  type="button"
                  onClick={() => setSel(a.id)}
                  className={cx("flex w-full items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-sm", sel === a.id ? "bg-sky-100" : "hover:bg-slate-50")}
                >
                  <span className="min-w-0">
                    <span className="block truncate">{a.name}</span>
                    <span className="block truncate font-mono text-[10px] text-slate-400">{a.code}</span>
                  </span>
                  <span className="flex shrink-0 items-center gap-1">
                    <span className="text-xs tabular-nums text-slate-500">{a.options_count}</span>
                    <ClassBadge value={a.data_class} />
                  </span>
                </button>
              </li>
            ))}
            {list.data && list.data.items.length === 0 && <Empty />}
          </ul>
          {list.data && <Pagination total={list.data.total} limit={LIMIT} offset={offset} onChange={setOffset} />}
        </Card>
        <Card>
          {!sel && <Empty>Выберите характеристику</Empty>}
          {detail.error && <ErrorBox error={detail.error} />}
          {sel && !detail.data && !detail.error && <Spinner />}
          {detail.data && (
            <>
              <CardHeader
                title={
                  <Link href={`/admin/attributes/${detail.data.id}`} className="text-sky-700 hover:underline">
                    {detail.data.name}
                  </Link>
                }
                sub={`${detail.data.code} · ${label(dataTypeLabels, detail.data.data_type)} · ${label(optionsPolicyLabels, detail.data.options_policy)}`}
              />
              <OptionsEditor attributeId={detail.data.id} options={detail.data.options} policy={detail.data.options_policy} onChanged={detail.reload} />
            </>
          )}
        </Card>
      </div>
    </div>
  );
}
