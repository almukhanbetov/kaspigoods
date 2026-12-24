"use client";

import { Check, X } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { useSettings } from "@/components/settings";
import { Button, Card, Code, DemoBadge, ErrorBox, Notice, PageHeader, Pagination, Select, Spinner, StatusBadge, Table, Tabs, Td } from "@/components/ui";
import { api, errorDetail, errorMessage, type Page } from "@/lib/api";
import { dataTypeLabels, label } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import type { AttrMapping, CategoryMapping, DataSource } from "@/lib/types";

const LIMIT = 50;

export default function MappingsPage() {
  const { lang, can, me } = useSettings();
  const [tab, setTab] = useState<"categories" | "attributes">("categories");
  const [status, setStatus] = useState("proposed");
  const [source, setSource] = useState("");
  const [offset, setOffset] = useState(0);
  const [busy, setBusy] = useState<number | null>(null);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const sources = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => r.data.items), []);
  const cats = useLoad(
    () =>
      me && tab === "categories"
        ? api.get<Page<CategoryMapping>>("/admin/mappings", { params: { status, source: source || undefined, limit: LIMIT, offset } }).then((r) => r.data)
        : Promise.resolve(undefined),
    [tab, status, source, offset, lang, me],
  );
  const attrs = useLoad(
    () =>
      me && tab === "attributes"
        ? api.get<Page<AttrMapping>>("/admin/attribute-mappings", { params: { status, source: source || undefined, limit: LIMIT, offset } }).then((r) => r.data)
        : Promise.resolve(undefined),
    [tab, status, source, offset, lang, me],
  );
  const confirm = can("mapping:confirm");

  const act = async (id: number, url: string, body: object) => {
    setBusy(id);
    setErr(undefined);
    try {
      await api.post(url, body);
      if (tab === "categories") cats.reload();
      else attrs.reload();
    } catch (e) {
      setErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy(null);
    }
  };
  const cur = tab === "categories" ? cats : attrs;

  return (
    <div>
      <PageHeader title="Сопоставление категорий" sub="Предложения автосопоставления внешних классификаторов с каталогом KASPIGOODS; решение принимает оператор" />
      {!me && (
        <div className="mb-3">
          <Notice tone="amber">
            Очередь сопоставлений доступна через защищённый API: укажите токен в разделе <Link href="/admin/settings" className="underline">«Настройки»</Link>.
          </Notice>
        </div>
      )}
      <Card>
        <Tabs
          tabs={[
            { id: "categories", label: "Категории" },
            { id: "attributes", label: "Характеристики" },
          ]}
          value={tab}
          onChange={(t) => {
            setTab(t);
            setOffset(0);
          }}
        />
        <div className="flex flex-wrap gap-2 border-b border-slate-100 p-3">
          <Select value={status} onChange={(e) => { setStatus(e.target.value); setOffset(0); }} className="w-48" aria-label="Статус">
            <option value="proposed">Предложенные</option>
            <option value="confirmed">Подтверждённые</option>
            <option value="rejected">Отклонённые</option>
          </Select>
          <Select value={source} onChange={(e) => { setSource(e.target.value); setOffset(0); }} className="w-64" aria-label="Источник">
            <option value="">Все источники</option>
            {sources.data?.map((s) => (
              <option key={s.code} value={s.code}>
                {s.code}
                {s.is_demo ? " (демо)" : ""}
              </option>
            ))}
          </Select>
        </div>
        {err && <ErrorBox error={err.msg} detail={err.detail} />}
        <ErrorBox error={cur.error} onRetry={cur.reload} />
        {me && cur.loading && !cur.data && <Spinner />}
        {tab === "categories" && cats.data && (
          <>
            <Table head={["Внешняя категория", "Категория KASPIGOODS", "Метод", "Уверенность", "Статус", ""]} empty={cats.data.items.length === 0}>
              {cats.data.items.map((m) => (
                <tr key={m.id}>
                  <Td>
                    <div>{m.external_names?.ru ?? m.external_names?.en ?? m.external_code}</div>
                    <div className="text-[10px] text-slate-400">{m.external_path}</div>
                    <Code>{m.source}</Code> <DemoBadge demo={m.source_is_demo} />
                  </Td>
                  <Td>
                    {m.category_id ? (
                      <Link href={`/admin/categories?id=${m.category_id}`} className="text-sky-700 hover:underline">
                        {m.category_name}
                      </Link>
                    ) : (
                      "—"
                    )}
                    <div className="text-[10px] text-slate-400">{m.category_path}</div>
                  </Td>
                  <Td className="text-xs">
                    {m.match_method} · {m.mapping_type}
                  </Td>
                  <Td className="tabular-nums">{m.confidence?.toFixed(2) ?? "—"}</Td>
                  <Td>
                    <StatusBadge value={m.status} />
                  </Td>
                  <Td className="whitespace-nowrap">
                    {m.status === "proposed" && (
                      <>
                        <Button size="sm" variant="success" disabled={!confirm} loading={busy === m.id} onClick={() => act(m.id, `/admin/mappings/${m.id}/confirm`, { mapping_type: "exact" })}>
                          <Check className="h-3.5 w-3.5" /> Подтвердить
                        </Button>{" "}
                        <Button size="sm" variant="danger" disabled={!confirm} onClick={() => act(m.id, `/admin/mappings/${m.id}/reject`, { reason: "отклонено оператором в UI" })}>
                          <X className="h-3.5 w-3.5" />
                        </Button>
                      </>
                    )}
                  </Td>
                </tr>
              ))}
            </Table>
            <Pagination total={cats.data.total} limit={LIMIT} offset={offset} onChange={setOffset} />
          </>
        )}
        {tab === "attributes" && attrs.data && (
          <>
            <Table head={["Внешняя характеристика", "Характеристика KASPIGOODS", "Метод", "Уверенность", "Пересчёт", "Статус", ""]} empty={attrs.data.items.length === 0}>
              {attrs.data.items.map((m) => (
                <tr key={m.id}>
                  <Td>
                    <div>{m.external_names?.ru ?? m.derived_code_label ?? m.external_code}</div>
                    <div className="text-[10px] text-slate-400">
                      {m.external_code} · {m.external_type}
                      {m.external_unit ? ` · ${m.external_unit}` : ""}
                    </div>
                    <Code>{m.source}</Code>
                  </Td>
                  <Td>
                    <Link href={`/admin/attributes/${m.attribute_id}`} className="text-sky-700 hover:underline">
                      {m.attribute_name}
                    </Link>
                    <div className="text-[10px] text-slate-400">
                      {m.attribute_code} · {label(dataTypeLabels, m.attribute_type)}
                    </div>
                  </Td>
                  <Td className="text-xs">{m.match_method}</Td>
                  <Td className="tabular-nums">{m.confidence?.toFixed(2) ?? "—"}</Td>
                  <Td className="font-mono text-[10px]">{m.value_transform && Object.keys(m.value_transform as object).length ? JSON.stringify(m.value_transform) : "—"}</Td>
                  <Td>
                    <StatusBadge value={m.status} />
                  </Td>
                  <Td className="whitespace-nowrap">
                    {m.status === "proposed" && (
                      <>
                        <Button size="sm" variant="success" disabled={!confirm} loading={busy === m.id} onClick={() => act(m.id, `/admin/attribute-mappings/${m.id}/confirm`, {})}>
                          <Check className="h-3.5 w-3.5" /> Подтвердить
                        </Button>{" "}
                        <Button size="sm" variant="danger" disabled={!confirm} onClick={() => act(m.id, `/admin/attribute-mappings/${m.id}/reject`, { reason: "отклонено оператором в UI" })}>
                          <X className="h-3.5 w-3.5" />
                        </Button>
                      </>
                    )}
                  </Td>
                </tr>
              ))}
            </Table>
            <Pagination total={attrs.data.total} limit={LIMIT} offset={offset} onChange={setOffset} />
          </>
        )}
      </Card>
    </div>
  );
}
