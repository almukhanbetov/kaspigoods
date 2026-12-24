"use client";

import { ArrowRight } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, CardHeader, Code, ErrorBox, Field, Input, PageHeader, Select, Spinner, Table, Td } from "@/components/ui";
import { api, errorMessage } from "@/lib/api";
import { useLoad } from "@/lib/hooks";
import type { Unit } from "@/lib/types";

export default function UnitsPage() {
  const list = useLoad(() => api.get<{ items: Unit[] }>("/units").then((r) => r.data.items), []);
  const [v, setV] = useState("1");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [res, setRes] = useState<string>();
  const [err, setErr] = useState<string>();
  const byQty = new Map<string, Unit[]>();
  for (const u of list.data ?? []) byQty.set(u.quantity, [...(byQty.get(u.quantity) ?? []), u]);
  const fromUnit = list.data?.find((u) => u.code === from);
  const targets = fromUnit ? byQty.get(fromUnit.quantity) ?? [] : [];

  const convert = async () => {
    setErr(undefined);
    setRes(undefined);
    try {
      const r = await api.get<{ result: number; from: Unit; to: Unit }>("/units/convert", { params: { value: v, from, to } });
      setRes(`${v} ${from} = ${r.data.result.toLocaleString("ru-RU", { maximumFractionDigits: 10 })} ${to}`);
    } catch (e) {
      setErr(errorMessage(e));
    }
  };

  return (
    <div className="space-y-4">
      <PageHeader title="Единицы измерения" sub="Справочник единиц по физическим величинам и пересчёт (unit_convert в PostgreSQL)" />
      <Card>
        <CardHeader title="Пересчёт" />
        <div className="flex flex-wrap items-end gap-3 p-4">
          <Field label="Значение">
            <Input value={v} onChange={(e) => setV(e.target.value)} className="w-28" />
          </Field>
          <Field label="Из">
            <Select value={from} onChange={(e) => { setFrom(e.target.value); setTo(""); }} className="w-56">
              <option value="">— единица —</option>
              {[...byQty.entries()].map(([q, us]) => (
                <optgroup key={q} label={q}>
                  {us.map((u) => (
                    <option key={u.code} value={u.code}>
                      {u.names?.ru ?? u.code} ({u.symbols?.ru ?? u.code})
                    </option>
                  ))}
                </optgroup>
              ))}
            </Select>
          </Field>
          <ArrowRight className="mb-2 h-4 w-4 text-slate-400" />
          <Field label="В">
            <Select value={to} onChange={(e) => setTo(e.target.value)} className="w-56" disabled={!from}>
              <option value="">— единица той же величины —</option>
              {targets.map((u) => (
                <option key={u.code} value={u.code}>
                  {u.names?.ru ?? u.code} ({u.symbols?.ru ?? u.code})
                </option>
              ))}
            </Select>
          </Field>
          <Button variant="primary" disabled={!from || !to} onClick={convert}>
            Пересчитать
          </Button>
          {res && <span className="mb-1.5 text-sm font-medium text-emerald-700">{res}</span>}
        </div>
        {err && <ErrorBox error={err} />}
      </Card>
      <Card>
        <ErrorBox error={list.error} onRetry={list.reload} />
        {list.loading && !list.data && <Spinner />}
        {[...byQty.entries()].map(([q, us]) => (
          <div key={q} className="border-b border-slate-100 last:border-0">
            <div className="bg-slate-50 px-3 py-1.5 text-xs font-semibold text-slate-600">{q}</div>
            <Table head={["Код", "Название RU", "KK", "EN", "Обозначение", "Базовая"]}>
              {us.map((u) => (
                <tr key={u.code}>
                  <Td>
                    <Code>{u.code}</Code>
                  </Td>
                  <Td>{u.names?.ru ?? "—"}</Td>
                  <Td>{u.names?.kk ?? "—"}</Td>
                  <Td>{u.names?.en ?? "—"}</Td>
                  <Td>{Object.values(u.symbols ?? {}).filter((x, i, a) => a.indexOf(x) === i).join(" / ") || "—"}</Td>
                  <Td>{u.is_base && <Badge tone="green">базовая</Badge>}</Td>
                </tr>
              ))}
            </Table>
          </div>
        ))}
      </Card>
    </div>
  );
}
