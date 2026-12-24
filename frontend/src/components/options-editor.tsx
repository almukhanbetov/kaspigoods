"use client";

import { Plus } from "lucide-react";
import { useState } from "react";
import { api, errorDetail, errorMessage } from "@/lib/api";
import type { OptionInfo } from "@/lib/types";
import { useSettings } from "./settings";
import { Badge, Button, Code, Empty, ErrorBox, Field, Input, Modal, StatusBadge, Table, Td } from "./ui";

/** Допустимые значения enum/multi_enum-характеристики: список, переводы, добавление, включение/отключение. */
export function OptionsEditor({ attributeId, options, policy, onChanged }: { attributeId: number; options: OptionInfo[]; policy: string; onChanged: () => void }) {
  const { can } = useSettings();
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState<number | null>(null);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const write = can("catalog:write");

  const toggle = async (o: OptionInfo) => {
    setBusy(o.id);
    setErr(undefined);
    try {
      await api.patch(`/admin/attribute-options/${o.id}`, { is_active: !o.is_active });
      onChanged();
    } catch (e) {
      setErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy(null);
    }
  };

  return (
    <div>
      <div className="flex items-center justify-between px-3 py-2">
        <span className="text-xs text-slate-500">
          Значений: {options.length}
          {policy === "closed" && " · закрытый список: другие значения не принимаются"}
        </span>
        <Button size="sm" disabled={!write} onClick={() => setAdding(true)}>
          <Plus className="h-3.5 w-3.5" /> Добавить значение
        </Button>
      </div>
      {err && <ErrorBox error={err.msg} detail={err.detail} />}
      {options.length === 0 ? (
        <Empty>Нет допустимых значений</Empty>
      ) : (
        <Table head={["Код", "RU", "KK", "EN", "Ограничено категорией", "Источник", "Статус", ""]}>
          {options.map((o) => {
            const t = (l: string) => o.translations?.find((x) => x.locale === l);
            return (
              <tr key={o.id} className={o.is_active ? "" : "opacity-60"}>
                <Td>
                  <Code>{o.code}</Code>
                </Td>
                {["ru", "kk", "en"].map((l) => (
                  <Td key={l}>
                    {t(l)?.name ?? (l === "ru" ? o.name : <span className="text-xs text-rose-500">—</span>)}
                    {t(l) && t(l)!.review_status !== "approved" && t(l)!.translation_method === "machine" && (
                      <div>
                        <Badge tone="amber">машинный, не проверен</Badge>
                      </div>
                    )}
                  </Td>
                ))}
                <Td className="text-xs">{o.category_id ?? "—"}</Td>
                <Td>
                  <Code>{o.source}</Code>
                </Td>
                <Td>
                  <StatusBadge value={o.is_active ? "active" : "inactive"} />
                </Td>
                <Td>
                  <Button size="sm" variant="ghost" disabled={!write} loading={busy === o.id} onClick={() => toggle(o)}>
                    {o.is_active ? "Отключить" : "Включить"}
                  </Button>
                </Td>
              </tr>
            );
          })}
        </Table>
      )}
      {adding && (
        <AddOption
          attributeId={attributeId}
          onClose={() => setAdding(false)}
          onSaved={() => {
            setAdding(false);
            onChanged();
          }}
        />
      )}
    </div>
  );
}

function AddOption({ attributeId, onClose, onSaved }: { attributeId: number; onClose: () => void; onSaved: () => void }) {
  const [n, setN] = useState({ ru: "", kk: "", en: "" });
  const [code, setCode] = useState("");
  const [source, setSource] = useState("kaspigoods_core");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const save = async () => {
    setBusy(true);
    setErr(undefined);
    try {
      await api.post(`/admin/attributes/${attributeId}/options`, { code, names: n, source });
      onSaved();
    } catch (e) {
      setErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title="Новое допустимое значение"
      footer={
        <>
          <Button onClick={onClose}>Отмена</Button>
          <Button variant="primary" loading={busy} disabled={!n.ru.trim()} onClick={save}>
            Добавить
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {err && <ErrorBox error={err.msg} detail={err.detail} />}
        <Field label="Название (RU)" required>
          <Input value={n.ru} onChange={(e) => setN({ ...n, ru: e.target.value })} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Название (KK)">
            <Input value={n.kk} onChange={(e) => setN({ ...n, kk: e.target.value })} />
          </Field>
          <Field label="Название (EN)">
            <Input value={n.en} onChange={(e) => setN({ ...n, en: e.target.value })} />
          </Field>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Код" hint="Пусто — из названия">
            <Input value={code} onChange={(e) => setCode(e.target.value)} />
          </Field>
          <Field label="Источник">
            <select className="w-full rounded-md border border-slate-300 px-2 py-1.5 text-sm" value={source} onChange={(e) => setSource(e.target.value)}>
              <option value="kaspigoods_core">kaspigoods_core</option>
              <option value="demo">demo</option>
            </select>
          </Field>
        </div>
      </div>
    </Modal>
  );
}
