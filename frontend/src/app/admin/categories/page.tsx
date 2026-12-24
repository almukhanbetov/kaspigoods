"use client";

import { CheckCheck, CheckCircle2, Link2, Pencil, Plus, RotateCcw, Trash2 } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { CategoryTree } from "@/components/category-tree";
import { useSettings } from "@/components/settings";
import { useCrumbs } from "@/components/shell";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  Checkbox,
  ClassBadge,
  Code,
  Empty,
  ErrorBox,
  Field,
  Input,
  KV,
  Modal,
  Notice,
  PageHeader,
  SearchInput,
  Select,
  Spinner,
  StatusBadge,
  Table,
  Td,
  Textarea,
} from "@/components/ui";
import { api, errorDetail, errorMessage, type Page } from "@/lib/api";
import { dataTypeLabels, label, methodLabels, names, statusLabels } from "@/lib/format";
import { useDebounced, useLoad } from "@/lib/hooks";
import type { AttributeGroup, AttributeRef, CategoryAttributesResponse, CategoryDetail, CategoryNode, DataSource } from "@/lib/types";

export default function CategoriesPage() {
  const { lang } = useSettings();
  const [sel, setSel] = useState<number | null>(null);
  const [version, setVersion] = useState(0);
  const sources = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => r.data.items), []);

  useEffect(() => {
    const id = Number(new URLSearchParams(window.location.search).get("id"));
    if (id > 0) setSel(id);
  }, []);
  const select = (n: CategoryNode | number) => {
    const id = typeof n === "number" ? n : n.id;
    setSel(id);
    window.history.replaceState(null, "", `/admin/categories?id=${id}`);
  };

  return (
    <div>
      <PageHeader title="Категории" sub="Многоуровневое дерево категорий: Google Product Taxonomy (внешний классификатор), демо-дерево и категории, созданные оператором" />
      <div className="grid gap-4 lg:grid-cols-[minmax(300px,380px)_1fr]">
        <Card className="flex h-[calc(100vh-12rem)] min-h-[420px] flex-col overflow-hidden">
          <CategoryTree
            selected={sel}
            onSelect={select}
            version={version}
            sources={sources.data?.filter((s) => s.counts.categories > 0).map((s) => s.code)}
            className="min-h-0 flex-1"
          />
        </Card>
        <div className="min-w-0">
          {sel ? (
            <CategoryPanel id={sel} lang={lang} onChanged={() => setVersion((v) => v + 1)} onSelect={select} />
          ) : (
            <Card>
              <Empty>Выберите категорию в дереве слева</Empty>
            </Card>
          )}
        </div>
      </div>
    </div>
  );
}

function CategoryPanel({ id, lang, onChanged, onSelect }: { id: number; lang: string; onChanged: () => void; onSelect: (id: number) => void }) {
  const { can } = useSettings();
  const [tick, setTick] = useState(0);
  const detail = useLoad(() => api.get<CategoryDetail>(`/categories/${id}`).then((r) => r.data), [id, lang, tick]);
  const children = useLoad(
    () => api.get<Page<CategoryNode>>(`/categories/${id}/children`, { params: { limit: 500, active: false } }).then((r) => r.data),
    [id, lang, tick],
  );
  const attrs = useLoad(() => api.get<CategoryAttributesResponse>(`/categories/${id}/attributes`).then((r) => r.data), [id, lang, tick]);
  const stats = useLoad(() => api.get<{ products: number; products_in_subtree: number }>(`/categories/${id}/stats`).then((r) => r.data), [id, tick]);
  const [modal, setModal] = useState<"" | "edit" | "add" | "bind">("");
  const [busy, setBusy] = useState("");
  const [actionErr, setActionErr] = useState<{ msg: string; detail?: string }>();
  const [actionOk, setActionOk] = useState<string>();
  const d = detail.data;
  useCrumbs(d ? d.path.map((p) => ({ label: p.name, href: `/admin/categories?id=${p.id}` })) : []);

  const refresh = () => {
    setTick((t) => t + 1);
    onChanged();
  };
  const act = async (key: string, fn: () => Promise<string>) => {
    setBusy(key);
    setActionErr(undefined);
    setActionOk(undefined);
    try {
      setActionOk(await fn());
      refresh();
    } catch (e) {
      setActionErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy("");
    }
  };
  const write = can("catalog:write");

  if (detail.error) return <ErrorBox error={detail.error} onRetry={detail.reload} />;
  if (!d) return <Spinner />;
  const parent = d.path.length > 1 ? d.path[d.path.length - 2] : null;
  const tr = names(d.translations);

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title={
            <span className="flex flex-wrap items-center gap-2 text-base">
              {d.name} <ClassBadge value={d.data_class} /> <StatusBadge value={d.placement_status} />
              {!d.is_active && <Badge tone="red">неактивна</Badge>}
            </span>
          }
          sub={d.path.map((p) => p.name).join(" › ")}
          actions={
            <>
              <Button size="sm" disabled={!write || d.data_class === "system"} onClick={() => setModal("edit")} title={write ? "" : "Нужен токен с правом catalog:write"}>
                <Pencil className="h-3.5 w-3.5" /> Изменить
              </Button>
              <Button size="sm" disabled={!write} onClick={() => setModal("add")}>
                <Plus className="h-3.5 w-3.5" /> Подкатегория
              </Button>
              {d.placement_status !== "confirmed" ? (
                <>
                  <Button
                    size="sm"
                    variant="success"
                    disabled={!write}
                    loading={busy === "confirm"}
                    onClick={() =>
                      act("confirm", async () => {
                        const r = await api.post(`/admin/categories/${id}/confirm-placement`, { subtree: false });
                        return `Подтверждено категорий: ${r.data.confirmed}`;
                      })
                    }
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" /> Подтвердить
                  </Button>
                  {!d.is_leaf && (
                    <Button
                      size="sm"
                      variant="success"
                      disabled={!write}
                      loading={busy === "confirm-branch"}
                      onClick={() =>
                        act("confirm-branch", async () => {
                          const r = await api.post(`/admin/categories/${id}/confirm-placement`, { subtree: true });
                          return `Подтверждено категорий в ветке: ${r.data.confirmed}`;
                        })
                      }
                    >
                      <CheckCheck className="h-3.5 w-3.5" /> Подтвердить ветку
                    </Button>
                  )}
                </>
              ) : (
                <Button
                  size="sm"
                  variant="danger"
                  disabled={!write || d.data_class === "demo"}
                  loading={busy === "revoke"}
                  onClick={() =>
                    act("revoke", async () => {
                      const r = await api.post(`/admin/categories/${id}/revoke-placement`, { subtree: false });
                      return `Подтверждение снято: ${r.data.revoked ?? r.data.count ?? "ok"}`;
                    })
                  }
                >
                  <RotateCcw className="h-3.5 w-3.5" /> Снять подтверждение
                </Button>
              )}
            </>
          }
        />
        <div className="space-y-3 p-4">
          {actionErr && <ErrorBox error={actionErr.msg} detail={actionErr.detail} />}
          {actionOk && <Notice tone="green">{actionOk}</Notice>}
          {d.data_class === "license_pending" && (
            <Notice tone="amber">Размещение подтверждено, но условия использования источника не проверены — категория не считается утверждённой коммерческой.</Notice>
          )}
          <div className="grid gap-4 xl:grid-cols-2">
            <KV
              items={[
                ["ID", <span className="tabular-nums">{d.id}</span>],
                ["Код (внешний)", <Code>{d.code}</Code>],
                ["Slug", <Code>{d.slug}</Code>],
                ["Уровень", d.level],
                [
                  "Родитель",
                  parent ? (
                    <button type="button" className="text-sky-700 hover:underline" onClick={() => onSelect(parent.id)}>
                      {parent.name}
                    </button>
                  ) : (
                    "корневая"
                  ),
                ],
                ["Источник", <Code>{d.source}</Code>],
                ["Статус", label(statusLabels, d.placement_status)],
                ["Конечная", d.is_leaf ? "да" : "нет"],
                [
                  "Товары",
                  <span>
                    {stats.data ? (
                      <>
                        <Link className="text-sky-700 hover:underline" href={`/admin/products?category=${d.id}`}>
                          {stats.data.products_in_subtree}
                        </Link>{" "}
                        в ветке, {stats.data.products} напрямую
                      </>
                    ) : (
                      d.products_count
                    )}
                  </span>,
                ],
              ]}
            />
            <div>
              <div className="mb-1 text-xs font-medium text-slate-500">Названия</div>
              <Table head={["Язык", "Название", "Метод", "Проверка"]}>
                {["ru", "kk", "en"].map((l) => {
                  const t = d.translations.find((x) => x.locale === l);
                  return (
                    <tr key={l}>
                      <Td className="uppercase text-slate-500">{l}</Td>
                      <Td>{t ? tr[l] : <span className="text-rose-600">нет перевода</span>}</Td>
                      <Td className="text-xs text-slate-500">
                        {t ? label(methodLabels, t.translation_method) : "—"}
                        {t?.translation_provider && <div className="text-[10px]">{t.translation_provider}</div>}
                      </Td>
                      <Td>{t && <StatusBadge value={t.review_status} />}</Td>
                    </tr>
                  );
                })}
              </Table>
            </div>
          </div>
          {d.synonyms?.length > 0 && (
            <div className="text-sm">
              <span className="text-xs font-medium text-slate-500">Синонимы: </span>
              {d.synonyms.map((s) => (
                <span key={s.id} className="mr-1 inline-block">
                  <Badge tone={s.review_status === "rejected" ? "red" : "slate"}>
                    {s.locale}: {s.term}
                  </Badge>
                </span>
              ))}
            </div>
          )}
          {d.external_mappings.length > 0 && (
            <div>
              <div className="mb-1 text-xs font-medium text-slate-500">Сопоставления с внешними классификаторами</div>
              <Table head={["Источник", "Внешний код", "Тип", "Статус", "Метод", "Уверенность"]}>
                {d.external_mappings.map((m) => (
                  <tr key={m.id}>
                    <Td>
                      <Code>{m.source}</Code>
                    </Td>
                    <Td className="font-mono text-xs">{m.external_code}</Td>
                    <Td>{m.mapping_type}</Td>
                    <Td>
                      <StatusBadge value={m.status} />
                    </Td>
                    <Td className="text-xs">{m.match_method}</Td>
                    <Td className="tabular-nums">{m.confidence ?? "—"}</Td>
                  </tr>
                ))}
              </Table>
            </div>
          )}
        </div>
      </Card>

      <Card>
        <CardHeader title={`Дочерние категории (${children.data?.total ?? "…"})`} />
        <ErrorBox error={children.error} />
        {children.data && children.data.items.length === 0 && <Empty>Нет дочерних категорий</Empty>}
        {children.data && children.data.items.length > 0 && (
          <ul className="grid gap-1 p-3 sm:grid-cols-2 xl:grid-cols-3">
            {children.data.items.map((c) => (
              <li key={c.id}>
                <button
                  type="button"
                  onClick={() => onSelect(c.id)}
                  className="flex w-full items-center justify-between gap-2 rounded border border-slate-200 px-2 py-1.5 text-left text-sm hover:border-sky-300 hover:bg-sky-50"
                >
                  <span className="truncate">{c.name}</span>
                  <span className="flex shrink-0 items-center gap-1">
                    {c.children_count > 0 && <span className="text-xs text-slate-400">{c.children_count}</span>}
                    <ClassBadge value={c.data_class} />
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Card>
        <CardHeader
          title={`Характеристики категории (${attrs.data?.total ?? "…"}, обязательных ${attrs.data?.required ?? "…"})`}
          sub="Действующий набор с учётом наследования от родительских категорий"
          actions={
            <Button size="sm" disabled={!write} onClick={() => setModal("bind")}>
              <Link2 className="h-3.5 w-3.5" /> Привязать характеристику
            </Button>
          }
        />
        <ErrorBox error={attrs.error} />
        {attrs.data && attrs.data.items.length === 0 && <Empty>Нет характеристик</Empty>}
        {attrs.data?.groups.map((g) => (
          <div key={g.code} className="border-t border-slate-100">
            <div className="bg-slate-50 px-3 py-1.5 text-xs font-semibold text-slate-600">{g.name}</div>
            <Table head={["Характеристика", "Тип", "Ед.", "Флаги", "Определена в", "Привязка", ""]}>
              {[...g.required, ...g.optional].map((a) => (
                <tr key={a.id}>
                  <Td>
                    <Link href={`/admin/attributes/${a.id}`} className="text-sky-700 hover:underline">
                      {a.name}
                    </Link>
                    <div className="font-mono text-[10px] text-slate-400">{a.code}</div>
                  </Td>
                  <Td className="text-xs">{label(dataTypeLabels, a.data_type)}</Td>
                  <Td className="text-xs">{a.unit ?? "—"}</Td>
                  <Td>
                    <div className="flex flex-wrap gap-1">
                      {a.is_required ? <Badge tone="red">обязательная</Badge> : <Badge>необязательная</Badge>}
                      {a.is_filterable && <Badge tone="sky">фильтр</Badge>}
                      {a.is_multiple && <Badge tone="sky">множественная</Badge>}
                      {a.is_variant && <Badge tone="violet">ось варианта</Badge>}
                    </div>
                  </Td>
                  <Td className="text-xs">
                    {a.is_inherited ? (
                      <button type="button" className="text-sky-700 hover:underline" onClick={() => onSelect(a.defined_in_category_id)}>
                        унаследована ({a.defined_in_category_code})
                      </button>
                    ) : (
                      "в этой категории"
                    )}
                  </Td>
                  <Td>
                    <StatusBadge value={a.binding_status} /> <ClassBadge value={a.data_class} />
                  </Td>
                  <Td>
                    {!a.is_inherited && write && (
                      <Button
                        size="sm"
                        variant="ghost"
                        title="Отвязать от категории"
                        loading={busy === `unbind-${a.id}`}
                        onClick={() =>
                          act(`unbind-${a.id}`, async () => {
                            await api.delete(`/admin/categories/${id}/attributes/${a.id}`);
                            return `Характеристика «${a.name}» отвязана`;
                          })
                        }
                      >
                        <Trash2 className="h-3.5 w-3.5 text-rose-600" />
                      </Button>
                    )}
                  </Td>
                </tr>
              ))}
            </Table>
          </div>
        ))}
      </Card>

      {modal === "edit" && (
        <CategoryForm
          mode="edit"
          detail={d}
          onClose={() => setModal("")}
          onSaved={() => {
            setModal("");
            refresh();
          }}
        />
      )}
      {modal === "add" && (
        <CategoryForm
          mode="add"
          parent={d}
          onClose={() => setModal("")}
          onSaved={(newId) => {
            setModal("");
            refresh();
            if (newId) onSelect(newId);
          }}
        />
      )}
      {modal === "bind" && (
        <BindForm
          categoryId={id}
          onClose={() => setModal("")}
          onSaved={() => {
            setModal("");
            refresh();
          }}
        />
      )}
    </div>
  );
}

function CategoryForm({
  mode,
  detail,
  parent,
  onClose,
  onSaved,
}: {
  mode: "edit" | "add";
  detail?: CategoryDetail;
  parent?: CategoryDetail;
  onClose: () => void;
  onSaved: (id?: number) => void;
}) {
  const init = detail ? names(detail.translations) : { ru: "", kk: "", en: "" };
  const [n, setN] = useState<Record<string, string>>(init);
  const [descr, setDescr] = useState(detail?.translations.find((t) => t.locale === "ru")?.description ?? "");
  const [slug, setSlug] = useState(detail?.slug ?? "");
  const [code, setCode] = useState("");
  const [active, setActive] = useState(detail?.is_active ?? true);
  const [source, setSource] = useState("kaspigoods_core");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();

  const save = async () => {
    setBusy(true);
    setErr(undefined);
    try {
      const body = { names: n, descriptions: descr ? { ru: descr } : {}, slug, is_active: active };
      if (mode === "edit" && detail) {
        await api.patch(`/admin/categories/${detail.id}`, body);
        onSaved();
      } else {
        const r = await api.post<CategoryDetail>("/admin/categories", { ...body, parent_id: parent?.id ?? null, code, source });
        onSaved(r.data.id);
      }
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
      title={mode === "edit" ? `Изменить категорию «${detail?.name}»` : `Новая подкатегория в «${parent?.name}»`}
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
        {mode === "add" && (
          <Notice>
            Категория создаётся со статусом «Предложено»; подтвердите её после проверки. Источник по умолчанию — редакционные данные KASPIGOODS
            (<Code>kaspigoods_core</Code>).
          </Notice>
        )}
        <Field label="Название (RU)" required>
          <Input value={n.ru} onChange={(e) => setN({ ...n, ru: e.target.value })} />
        </Field>
        <Field label="Название (KK)" hint="Ввод оператора сохраняется как ручной перевод (manual), ожидающий проверки">
          <Input value={n.kk} onChange={(e) => setN({ ...n, kk: e.target.value })} />
        </Field>
        <Field label="Название (EN)">
          <Input value={n.en} onChange={(e) => setN({ ...n, en: e.target.value })} />
        </Field>
        <Field label="Описание (RU)">
          <Textarea value={descr} onChange={(e) => setDescr(e.target.value)} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Slug" hint="Пусто — из названия">
            <Input value={slug} onChange={(e) => setSlug(e.target.value)} />
          </Field>
          {mode === "add" && (
            <Field label="Код" hint="Пусто — core.<slug>">
              <Input value={code} onChange={(e) => setCode(e.target.value)} placeholder="core.my_category" />
            </Field>
          )}
        </div>
        {mode === "add" && (
          <Field label="Источник данных">
            <Select value={source} onChange={(e) => setSource(e.target.value)}>
              <option value="kaspigoods_core">kaspigoods_core — редакционные данные KASPIGOODS</option>
              <option value="demo">demo — демонстрационные данные</option>
            </Select>
          </Field>
        )}
        <Checkbox checked={active} onChange={setActive}>
          Активна
        </Checkbox>
      </div>
    </Modal>
  );
}

function BindForm({ categoryId, onClose, onSaved }: { categoryId: number; onClose: () => void; onSaved: () => void }) {
  const [q, setQ] = useState("");
  const dq = useDebounced(q, 300);
  const list = useLoad(() => api.get<Page<AttributeRef>>("/attributes", { params: { q: dq, limit: 20 } }).then((r) => r.data.items), [dq]);
  const groups = useLoad(() => api.get<{ items: AttributeGroup[] }>("/attribute-groups").then((r) => r.data.items), []);
  const [attr, setAttr] = useState<AttributeRef | null>(null);
  const [f, setF] = useState({ group_id: "", is_required: false, is_filterable: true, is_multiple: false, is_variant: false, is_excluded: false, status: "confirmed" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();

  const save = async () => {
    if (!attr) return;
    setBusy(true);
    setErr(undefined);
    try {
      await api.post(`/admin/categories/${categoryId}/attributes`, {
        attribute_id: attr.id,
        group_id: f.group_id ? Number(f.group_id) : null,
        is_required: f.is_required,
        is_filterable: f.is_filterable,
        is_multiple: f.is_multiple,
        is_variant: f.is_variant,
        is_excluded: f.is_excluded,
        status: f.status,
      });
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
      title="Привязать характеристику к категории"
      wide
      footer={
        <>
          <Button onClick={onClose}>Отмена</Button>
          <Button variant="primary" loading={busy} disabled={!attr} onClick={save}>
            Привязать
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {err && <ErrorBox error={err.msg} detail={err.detail} />}
        <SearchInput value={q} onChange={setQ} placeholder="Найти характеристику…" />
        <div className="max-h-56 overflow-y-auto rounded border border-slate-200">
          {list.loading && <Spinner />}
          {list.data?.map((a) => (
            <button
              key={a.id}
              type="button"
              onClick={() => setAttr(a)}
              className={`flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left text-sm ${attr?.id === a.id ? "bg-sky-100" : "hover:bg-slate-50"}`}
            >
              <span>
                {a.name} <span className="font-mono text-[10px] text-slate-400">{a.code}</span>
              </span>
              <span className="flex items-center gap-1 text-xs text-slate-500">
                {label(dataTypeLabels, a.data_type)} <ClassBadge value={a.data_class} />
              </span>
            </button>
          ))}
        </div>
        {attr && (
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label="Группа">
              <Select value={f.group_id} onChange={(e) => setF({ ...f, group_id: e.target.value })}>
                <option value="">— без группы («Прочие») —</option>
                {groups.data?.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name} ({g.code})
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Статус привязки">
              <Select value={f.status} onChange={(e) => setF({ ...f, status: e.target.value })}>
                <option value="confirmed">Подтверждена оператором</option>
                <option value="proposed">Предложена</option>
              </Select>
            </Field>
            <div className="flex flex-wrap gap-4 sm:col-span-2">
              <Checkbox checked={f.is_required} onChange={(v) => setF({ ...f, is_required: v, is_excluded: v ? false : f.is_excluded })}>
                Обязательная
              </Checkbox>
              <Checkbox checked={f.is_filterable} onChange={(v) => setF({ ...f, is_filterable: v })}>
                В фильтрах
              </Checkbox>
              <Checkbox checked={f.is_multiple} onChange={(v) => setF({ ...f, is_multiple: v, is_variant: v ? false : f.is_variant })}>
                Множественная
              </Checkbox>
              <Checkbox checked={f.is_variant} onChange={(v) => setF({ ...f, is_variant: v, is_multiple: v ? false : f.is_multiple })}>
                Ось варианта
              </Checkbox>
              <Checkbox checked={f.is_excluded} onChange={(v) => setF({ ...f, is_excluded: v, is_required: v ? false : f.is_required })}>
                Исключить (не наследовать)
              </Checkbox>
            </div>
            <p className="text-xs text-slate-500 sm:col-span-2">
              Правила БД проверяют совместимость: enum не может быть множественным (нужен multi_enum), multi_enum не может быть осью варианта.
            </p>
          </div>
        )}
      </div>
    </Modal>
  );
}
