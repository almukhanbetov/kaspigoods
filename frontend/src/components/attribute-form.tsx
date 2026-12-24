"use client";

import { useState } from "react";
import { api, errorDetail, errorMessage } from "@/lib/api";
import { dataTypeLabels, names } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import type { AttributeDetail, Unit } from "@/lib/types";
import { Button, Checkbox, ErrorBox, Field, Input, Modal, Notice, Select, Textarea } from "./ui";

/** Создание и редактирование характеристики (название ru/kk/en, тип, единица, политика значений). */
export function AttributeFormModal({ attr, onClose, onSaved }: { attr?: AttributeDetail; onClose: () => void; onSaved: (a: AttributeDetail) => void }) {
  const units = useLoad(() => api.get<{ items: Unit[] }>("/units").then((r) => r.data.items), []);
  const [n, setN] = useState<Record<string, string>>(attr ? names(attr.translations) : { ru: "", kk: "", en: "" });
  const [descr, setDescr] = useState(attr?.translations.find((t) => t.locale === "ru")?.description ?? "");
  const [code, setCode] = useState("");
  const [dataType, setDataType] = useState(attr?.data_type ?? "string");
  const [unit, setUnit] = useState(attr?.unit ?? "");
  const [policy, setPolicy] = useState(attr?.options_policy && attr.options_policy !== "none" ? attr.options_policy : "closed");
  const [localizable, setLocalizable] = useState(false);
  const [source, setSource] = useState("kaspigoods_core");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const enumType = dataType === "enum" || dataType === "multi_enum";
  const numeric = dataType === "integer" || dataType === "decimal" || dataType === "range";

  const save = async () => {
    setBusy(true);
    setErr(undefined);
    try {
      const body = {
        names: n,
        descriptions: descr ? { ru: descr } : {},
        unit: numeric ? unit : "",
        options_policy: enumType ? policy : "",
      };
      const r = attr
        ? await api.patch<AttributeDetail>(`/admin/attributes/${attr.id}`, body)
        : await api.post<AttributeDetail>("/admin/attributes", { ...body, code, data_type: dataType, is_localizable: localizable, source });
      onSaved(r.data);
    } catch (e) {
      setErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy(false);
    }
  };

  const byQty = new Map<string, Unit[]>();
  for (const u of units.data ?? []) byQty.set(u.quantity, [...(byQty.get(u.quantity) ?? []), u]);

  return (
    <Modal
      open
      onClose={onClose}
      title={attr ? `Изменить характеристику «${attr.name}»` : "Новая характеристика"}
      footer={
        <>
          <Button onClick={onClose}>Отмена</Button>
          <Button variant="primary" loading={busy} onClick={save} disabled={!n.ru.trim()}>
            Сохранить
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {err && <ErrorBox error={err.msg} detail={err.detail} />}
        {!attr && <Notice>Новая характеристика создаётся со статусом «Предложено». Тип данных после создания меняется только правилами БД (если нет значений и опций).</Notice>}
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
        <Field label="Описание (RU)">
          <Textarea rows={2} value={descr} onChange={(e) => setDescr(e.target.value)} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          {!attr && (
            <Field label="Код" hint="Пусто — core.<название>">
              <Input value={code} onChange={(e) => setCode(e.target.value)} placeholder="core.screen_size" />
            </Field>
          )}
          <Field label="Тип данных">
            <Select value={dataType} disabled={!!attr} onChange={(e) => setDataType(e.target.value)}>
              {Object.entries(dataTypeLabels).map(([k, v]) => (
                <option key={k} value={k}>
                  {v} ({k})
                </option>
              ))}
            </Select>
          </Field>
          {numeric && (
            <Field label="Единица измерения" hint="Значения в других единицах той же величины пересчитываются автоматически">
              <Select value={unit} onChange={(e) => setUnit(e.target.value)}>
                <option value="">— без единицы —</option>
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
          )}
          {enumType && (
            <Field label="Допустимые значения">
              <Select value={policy} onChange={(e) => setPolicy(e.target.value)}>
                <option value="closed">Закрытый список</option>
                <option value="recommended">Рекомендуемый список</option>
                <option value="open">Открытый список</option>
              </Select>
            </Field>
          )}
          {!attr && (
            <Field label="Источник данных">
              <Select value={source} onChange={(e) => setSource(e.target.value)}>
                <option value="kaspigoods_core">kaspigoods_core</option>
                <option value="demo">demo</option>
              </Select>
            </Field>
          )}
        </div>
        {!attr && dataType === "string" && (
          <Checkbox checked={localizable} onChange={setLocalizable}>
            Значение на нескольких языках (ru/kk/en)
          </Checkbox>
        )}
      </div>
    </Modal>
  );
}
