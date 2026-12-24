"use client";

import { Plus } from "lucide-react";
import { useState } from "react";
import { useSettings } from "@/components/settings";
import { Button, Card, Code, DemoBadge, ErrorBox, Field, Input, Modal, PageHeader, SearchInput, Spinner, StatusBadge, Table, Td } from "@/components/ui";
import { api, errorDetail, errorMessage } from "@/lib/api";
import { label, methodLabels } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import type { AttributeGroup } from "@/lib/types";

export default function GroupsPage() {
  const { lang, can } = useSettings();
  const [q, setQ] = useState("");
  const [create, setCreate] = useState(false);
  const list = useLoad(() => api.get<{ items: AttributeGroup[] }>("/attribute-groups").then((r) => r.data.items), [lang]);
  const items = (list.data ?? []).filter((g) => {
    const s = q.trim().toLowerCase();
    return !s || g.name.toLowerCase().includes(s) || g.code.toLowerCase().includes(s);
  });

  return (
    <div>
      <PageHeader
        title="Группы характеристик"
        sub="Группы объединяют характеристики в карточке товара и в карточке категории (например, «Экран», «Габариты»)"
        actions={
          <Button variant="primary" disabled={!can("catalog:write")} onClick={() => setCreate(true)}>
            <Plus className="h-4 w-4" /> Новая группа
          </Button>
        }
      />
      <Card>
        <div className="border-b border-slate-100 p-3">
          <SearchInput value={q} onChange={setQ} placeholder="Название или код группы…" className="max-w-md" />
        </div>
        <ErrorBox error={list.error} onRetry={list.reload} />
        {list.loading && !list.data && <Spinner />}
        {list.data && (
          <Table head={["Группа", "Код", "RU", "KK", "EN", "Привязок", "Порядок", "Источник"]} empty={items.length === 0}>
            {items.map((g) => (
              <tr key={g.id}>
                <Td className="font-medium">{g.name}</Td>
                <Td>
                  <Code>{g.code}</Code>
                </Td>
                {["ru", "kk", "en"].map((l) => {
                  const t = g.translations?.find((x) => x.locale === l);
                  return (
                    <Td key={l}>
                      {t ? (
                        <>
                          {t.name}
                          <div className="flex items-center gap-1 text-[10px] text-slate-400">
                            {label(methodLabels, t.translation_method)} <StatusBadge value={t.review_status} />
                          </div>
                        </>
                      ) : (
                        <span className="text-xs text-rose-500">нет</span>
                      )}
                    </Td>
                  );
                })}
                <Td className="tabular-nums">{g.bindings}</Td>
                <Td className="tabular-nums">{g.sort_order}</Td>
                <Td>
                  <Code>{g.source}</Code> <DemoBadge demo={g.is_demo} />
                </Td>
              </tr>
            ))}
          </Table>
        )}
      </Card>
      {create && (
        <CreateGroup
          onClose={() => setCreate(false)}
          onSaved={() => {
            setCreate(false);
            list.reload();
          }}
        />
      )}
    </div>
  );
}

function CreateGroup({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [n, setN] = useState({ ru: "", kk: "", en: "" });
  const [code, setCode] = useState("");
  const [sort, setSort] = useState("100");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const save = async () => {
    setBusy(true);
    setErr(undefined);
    try {
      await api.post("/admin/attribute-groups", { code, names: n, sort_order: Number(sort) || 0 });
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
      title="Новая группа характеристик"
      footer={
        <>
          <Button onClick={onClose}>Отмена</Button>
          <Button variant="primary" loading={busy} disabled={!n.ru.trim()} onClick={save}>
            Создать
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
          <Field label="Код" hint="Пусто — core.<название>">
            <Input value={code} onChange={(e) => setCode(e.target.value)} />
          </Field>
          <Field label="Порядок">
            <Input type="number" value={sort} onChange={(e) => setSort(e.target.value)} />
          </Field>
        </div>
      </div>
    </Modal>
  );
}
