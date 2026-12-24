"use client";

import { ExternalLink, FolderTree, ImageOff, Save, Star, X } from "lucide-react";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import { SourceRecords } from "@/components/source-records";
import { api, errorDetail, errorMessage, type Page } from "@/lib/api";
import { fmtDate, fmtMoney, label, methodLabels, statusLabels } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import type { Brand, CategoryRef, Country, Manufacturer, ProductCard, ProductInput, Unit } from "@/lib/types";
import { AttributeValuesForm, formFromCard, isFilled, toValueInputs, useEffectiveAttributes, type FormState } from "./attribute-values";
import { CategoryPicker } from "./category-picker";
import { useSettings } from "./settings";
import {
  Badge,
  Button,
  Card,
  ClassBadge,
  Code,
  DemoBadge,
  Empty,
  ErrorBox,
  Field,
  Input,
  KV,
  Notice,
  Select,
  StatusBadge,
  Table,
  Tabs,
  Td,
  Textarea,
} from "./ui";

type Tab = "general" | "categories" | "attributes" | "media" | "variants" | "identifiers" | "offers" | "sources";

interface Draft {
  sku: string;
  slug: string;
  brand_id: string;
  manufacturer_id: string;
  model: string;
  mpn: string;
  country: string;
  status: string;
  source: string;
  names: Record<string, string>;
  short: Record<string, string>;
  descr: Record<string, string>;
  primary: CategoryRef | null;
  extra: CategoryRef[];
}

function draftFromCard(c?: ProductCard): Draft {
  const t = (l: string) => c?.translations.find((x) => x.locale === l);
  const m = (k: "name" | "short_description" | "description") =>
    Object.fromEntries(["ru", "kk", "en"].map((l) => [l, (t(l)?.[k] as string | null | undefined) ?? ""]));
  return {
    sku: c?.sku ?? "",
    slug: c?.slug ?? "",
    brand_id: c?.brand_id?.toString() ?? "",
    manufacturer_id: c?.manufacturer_id?.toString() ?? "",
    model: c?.model ?? "",
    mpn: c?.manufacturer_part_number ?? "",
    country: c?.country_of_origin ?? "",
    status: c?.status ?? "draft",
    source: c?.source ?? "kaspigoods_core",
    names: m("name"),
    short: m("short_description"),
    descr: m("description"),
    primary: c?.primary_category ?? null,
    extra: c?.categories.filter((x) => !x.is_primary) ?? [],
  };
}

function toInput(d: Draft, version?: number): ProductInput {
  const n = (s: string) => (s.trim() ? s.trim() : null);
  return {
    sku: d.sku.trim(), // "" clears the SKU; null/omitted keeps it
    slug: n(d.slug),
    brand_id: d.brand_id ? Number(d.brand_id) : null,
    manufacturer_id: d.manufacturer_id ? Number(d.manufacturer_id) : null,
    model: n(d.model),
    manufacturer_part_number: n(d.mpn),
    country_of_origin: n(d.country),
    primary_category_id: d.primary?.id ?? 0,
    extra_category_ids: d.extra.map((c) => c.id),
    status: d.status,
    source: d.source,
    names: d.names,
    short_descriptions: d.short,
    descriptions: d.descr,
    version,
  };
}

/** Редактор товара: создание (card не задан) и карточка существующего товара с вкладками. */
export function ProductEditor({ card, onSaved }: { card?: ProductCard; onSaved?: () => void }) {
  const router = useRouter();
  const { can } = useSettings();
  const isNew = !card;
  const [tab, setTab] = useState<Tab>("general");
  const [draft, setDraft] = useState<Draft>(() => draftFromCard(card));
  const [values, setValues] = useState<FormState>(() => (card ? formFromCard(card) : {}));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const [ok, setOk] = useState<string>();
  const [picker, setPicker] = useState<"" | "primary" | "extra">("");

  useEffect(() => {
    setDraft(draftFromCard(card));
    setValues(card ? formFromCard(card) : {});
  }, [card]);

  const brands = useLoad(() => api.get<Page<Brand>>("/brands", { params: { limit: 500 } }).then((r) => r.data.items), []);
  const makers = useLoad(() => api.get<Page<Manufacturer>>("/manufacturers", { params: { limit: 500 } }).then((r) => r.data.items), []);
  const countries = useLoad(() => api.get<{ items: Country[] }>("/countries").then((r) => r.data.items), []);
  const units = useLoad(() => api.get<{ items: Unit[] }>("/units").then((r) => r.data.items), []);

  const catIds = useMemo(() => (draft.primary ? [draft.primary.id, ...draft.extra.map((c) => c.id)] : []), [draft.primary, draft.extra]);
  const eff = useEffectiveAttributes(catIds);
  const variantsCount = card?.variants.length ?? 1;

  // значения, которые пропадут из-за смены категории
  const orphanNames = useMemo(() => {
    if (!card || !eff.groups) return [];
    const inSet = new Set(eff.attrs.map((a) => a.id));
    const rows = [...card.values, ...(card.variants.length === 1 ? card.variants[0].values : [])];
    return [...new Set(rows.filter((v) => !inSet.has(v.attribute_id)).map((v) => v.attribute_name))];
  }, [card, eff.groups, eff.attrs]);

  const generalChanged = useMemo(() => {
    if (!card) return true;
    return JSON.stringify(toInput(draft)) !== JSON.stringify(toInput(draftFromCard(card)));
  }, [draft, card]);
  const valuesChanged = useMemo(() => {
    if (!card) return Object.values(values).some(isFilled);
    return JSON.stringify(toValueInputs(values, eff.attrs, variantsCount)) !== JSON.stringify(toValueInputs(formFromCard(card), eff.attrs, variantsCount)) || orphanNames.length > 0;
  }, [values, card, eff.attrs, variantsCount, orphanNames]);

  const write = can("catalog:write");
  const canSave = write && !!draft.primary && !!draft.names.ru.trim() && !eff.loading && (isNew || generalChanged || valuesChanged);

  const save = async () => {
    const msgs: string[] = [];
    setBusy(true);
    setErr(undefined);
    setOk(undefined);
    try {
      if (isNew) {
        const r = await api.post<{ id: number; version: number }>("/admin/products", toInput(draft));
        const vals = toValueInputs(values, eff.attrs, 1);
        try {
          if (vals.length) await api.put(`/admin/products/${r.data.id}/attributes`, { version: r.data.version, values: vals });
        } catch (e) {
          // товар создан; характеристики не прошли проверку — открываем карточку, ошибку покажем там
          router.push(`/admin/products/${r.data.id}?saved=created&values_error=${encodeURIComponent(errorMessage(e))}`);
          return;
        }
        router.push(`/admin/products/${r.data.id}?saved=created`);
        return;
      }
      const vals = toValueInputs(values, eff.attrs, variantsCount);
      if (generalChanged) {
        // одна транзакция: категории, общие данные и характеристики — либо всё, либо ничего
        const r = await api.put<{ version: number; removed_values: number; product_values?: number; variant_values?: number }>(
          `/admin/products/${card.id}`,
          { ...toInput(draft, card.version), values: vals },
        );
        msgs.push(`Сохранено: общие данные и характеристики (${r.data.product_values ?? 0} на товаре, ${r.data.variant_values ?? 0} на варианте)`);
        if (r.data.removed_values > 0) msgs.push(`удалено значений вне новых категорий: ${r.data.removed_values}`);
      } else {
        const r = await api.put<{ product_values: number; variant_values: number; version: number }>(`/admin/products/${card.id}/attributes`, {
          version: card.version,
          values: vals,
        });
        msgs.push(`Характеристики сохранены (${r.data.product_values} на товаре, ${r.data.variant_values} на варианте)`);
      }
      setOk(msgs.join("; "));
      onSaved?.();
    } catch (e) {
      setErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy(false);
    }
  };

  const tabs: { id: Tab; label: React.ReactNode }[] = [
    { id: "general", label: "Общая информация" },
    { id: "categories", label: "Категории" },
    { id: "attributes", label: `Характеристики${eff.groups ? ` (${eff.attrs.length})` : ""}` },
    ...(card
      ? ([
          { id: "media", label: `Изображения (${card.media.length})` },
          { id: "variants", label: `Варианты (${card.variants.length})` },
          { id: "identifiers", label: `Идентификаторы (${card.identifiers.length})` },
          { id: "offers", label: `Продавцы и цены (${card.offers.length})` },
          { id: "sources", label: "Источники данных" },
        ] as { id: Tab; label: string }[])
      : []),
  ];
  const set = (p: Partial<Draft>) => setDraft((d) => ({ ...d, ...p }));

  return (
    <div className="space-y-3">
      <div className="sticky top-12 z-20 -mx-1 flex flex-wrap items-center gap-2 rounded-md border border-slate-200 bg-white/95 px-3 py-2 shadow-sm backdrop-blur">
        {card ? (
          <>
            <StatusBadge value={card.status} />
            <DemoBadge demo={card.is_demo} />
            <span className="text-xs text-slate-500">
              версия {card.version} · изменён {fmtDate(card.updated_at)}
            </span>
          </>
        ) : (
          <span className="text-sm text-slate-600">Новый товар создаётся как черновик с вариантом по умолчанию</span>
        )}
        <div className="ml-auto flex items-center gap-2">
          {!write && <span className="text-xs text-amber-700">нужен токен с правом catalog:write</span>}
          {card && (generalChanged || valuesChanged) && <Badge tone="amber">есть несохранённые изменения</Badge>}
          {card && (generalChanged || valuesChanged) && (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setDraft(draftFromCard(card));
                setValues(formFromCard(card));
              }}
            >
              Отменить
            </Button>
          )}
          <Button variant="primary" loading={busy} disabled={!canSave} onClick={save}>
            <Save className="h-4 w-4" /> {isNew ? "Создать товар" : "Сохранить"}
          </Button>
        </div>
      </div>
      {err && <ErrorBox error={err.msg} detail={err.detail} />}
      {ok && <Notice tone="green">{ok}</Notice>}

      <Card>
        <Tabs tabs={tabs} value={tab} onChange={setTab} />
        <div className="p-4">
          {tab === "general" && (
            <div className="space-y-4">
              {card && card.validation.length > 0 && (
                <Notice tone="amber">
                  <div className="mb-1 font-medium">Проверка карточки (validate_product): {card.validation.length} замечаний — опубликовать нельзя, пока они есть</div>
                  <ul className="list-disc pl-5 text-xs">
                    {card.validation.slice(0, 12).map((v, i) => (
                      <li key={i}>
                        <Code>{v.error_code}</Code> {v.message}
                      </li>
                    ))}
                  </ul>
                </Notice>
              )}
              <div className="grid gap-3 md:grid-cols-3">
                <Field label="Название (RU)" required className="md:col-span-3">
                  <Input value={draft.names.ru} onChange={(e) => set({ names: { ...draft.names, ru: e.target.value } })} />
                </Field>
                <Field label="Название (KK)" className="md:col-span-3" hint="Ввод оператора сохраняется как ручной перевод (manual), не проверенный">
                  <Input value={draft.names.kk} onChange={(e) => set({ names: { ...draft.names, kk: e.target.value } })} />
                </Field>
                <Field label="Название (EN)" className="md:col-span-3">
                  <Input value={draft.names.en} onChange={(e) => set({ names: { ...draft.names, en: e.target.value } })} />
                </Field>
                <Field label="Основная категория" required className="md:col-span-3" group>
                  <div className="flex flex-wrap items-center gap-2">
                    {draft.primary ? (
                      <span className="flex flex-wrap items-center gap-2 text-sm">
                        <b>{draft.primary.name}</b>
                        <span className="text-xs text-slate-500">{draft.primary.path}</span>
                        <ClassBadge value={draft.primary.data_class} />
                        {!draft.primary.is_leaf && <Badge tone="amber">не конечная</Badge>}
                      </span>
                    ) : (
                      <span className="text-sm text-slate-400">не выбрана</span>
                    )}
                    <Button size="sm" onClick={() => setPicker("primary")}>
                      <FolderTree className="h-3.5 w-3.5" /> {draft.primary ? "Сменить" : "Выбрать"}
                    </Button>
                  </div>
                </Field>
                <Field label="Бренд">
                  <Select value={draft.brand_id} onChange={(e) => set({ brand_id: e.target.value })}>
                    <option value="">— не указан —</option>
                    {brands.data?.map((b) => (
                      <option key={b.id} value={b.id}>
                        {b.name}
                        {b.is_demo ? " (демо)" : ""}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Производитель">
                  <Select value={draft.manufacturer_id} onChange={(e) => set({ manufacturer_id: e.target.value })}>
                    <option value="">— не указан —</option>
                    {makers.data?.map((m) => (
                      <option key={m.id} value={m.id}>
                        {m.name}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Страна происхождения">
                  <Select value={draft.country} onChange={(e) => set({ country: e.target.value })}>
                    <option value="">— не указана —</option>
                    {countries.data?.map((c) => (
                      <option key={c.code} value={c.code}>
                        {c.name} ({c.code})
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Модель">
                  <Input value={draft.model} onChange={(e) => set({ model: e.target.value })} />
                </Field>
                <Field label="Артикул производителя (MPN)">
                  <Input value={draft.mpn} onChange={(e) => set({ mpn: e.target.value })} />
                </Field>
                <Field label="SKU" hint="Уникальный; пусто — без SKU">
                  <Input value={draft.sku} onChange={(e) => set({ sku: e.target.value })} />
                </Field>
                <Field label="Slug" hint="Пусто — из названия">
                  <Input value={draft.slug} onChange={(e) => set({ slug: e.target.value })} />
                </Field>
                <Field label="Статус" hint={isNew ? "Новый товар — черновик; публикация после заполнения характеристик" : "Публикацию проверяет БД (validate_product)"}>
                  <Select value={draft.status} disabled={isNew} onChange={(e) => set({ status: e.target.value })}>
                    {["draft", "pending_review", "published", "archived", "blocked"].map((s) => (
                      <option key={s} value={s}>
                        {label(statusLabels, s)}
                      </option>
                    ))}
                  </Select>
                </Field>
                {isNew ? (
                  <Field label="Источник данных">
                    <Select value={draft.source} onChange={(e) => set({ source: e.target.value })}>
                      <option value="kaspigoods_core">kaspigoods_core — данные оператора KASPIGOODS</option>
                      <option value="demo">demo — демонстрационный товар</option>
                    </Select>
                  </Field>
                ) : (
                  <Field label="Источник данных" group>
                    <div className="flex items-center gap-2 py-1.5 text-sm">
                      <Code>{card.source}</Code> <DemoBadge demo={card.is_demo} />
                    </div>
                  </Field>
                )}
                <Field label="Краткое описание (RU)" className="md:col-span-3">
                  <Input value={draft.short.ru} onChange={(e) => set({ short: { ...draft.short, ru: e.target.value } })} />
                </Field>
                <Field label="Описание (RU)" className="md:col-span-3">
                  <Textarea rows={4} value={draft.descr.ru} onChange={(e) => set({ descr: { ...draft.descr, ru: e.target.value } })} />
                </Field>
              </div>
              {card && (
                <div className="border-t border-slate-100 pt-3">
                  <KV
                    items={[
                      ["ID", card.id],
                      ["Создан", fmtDate(card.created_at)],
                      ["Опубликован", fmtDate(card.published_at)],
                      [
                        "Переводы",
                        card.translations.map((t) => (
                          <span key={t.locale} className="mr-2 text-xs">
                            {t.locale.toUpperCase()}: {label(methodLabels, t.translation_method)}, <StatusBadge value={t.review_status} />
                          </span>
                        )),
                      ],
                    ]}
                  />
                </div>
              )}
            </div>
          )}

          {tab === "categories" && (
            <div className="space-y-4">
              <Notice>
                Набор характеристик товара — объединение характеристик основной и дополнительных категорий (с наследованием от родительских). При смене
                категории форма характеристик перестраивается.
              </Notice>
              <Table head={["Категория", "Путь", "Роль", "Класс", ""]}>
                {draft.primary && (
                  <tr>
                    <Td className="font-medium">{draft.primary.name}</Td>
                    <Td className="text-xs text-slate-500">{draft.primary.path}</Td>
                    <Td>
                      <Badge tone="sky">основная</Badge>
                    </Td>
                    <Td>
                      <ClassBadge value={draft.primary.data_class} />
                    </Td>
                    <Td>
                      <Button size="sm" onClick={() => setPicker("primary")}>
                        Сменить
                      </Button>
                    </Td>
                  </tr>
                )}
                {draft.extra.map((c) => (
                  <tr key={c.id}>
                    <Td>{c.name}</Td>
                    <Td className="text-xs text-slate-500">{c.path}</Td>
                    <Td>
                      <Badge>дополнительная</Badge>
                    </Td>
                    <Td>
                      <ClassBadge value={c.data_class} />
                    </Td>
                    <Td>
                      <Button size="sm" variant="ghost" onClick={() => set({ extra: draft.extra.filter((x) => x.id !== c.id) })} aria-label="Убрать">
                        <X className="h-3.5 w-3.5 text-rose-600" />
                      </Button>
                    </Td>
                  </tr>
                ))}
              </Table>
              <Button size="sm" disabled={!draft.primary} onClick={() => setPicker("extra")}>
                <FolderTree className="h-3.5 w-3.5" /> Добавить дополнительную категорию
              </Button>
            </div>
          )}

          {tab === "attributes" &&
            (!draft.primary ? (
              <Empty>Сначала выберите основную категорию — набор характеристик зависит от неё</Empty>
            ) : (
              <AttributeValuesForm
                groups={eff.groups}
                loading={eff.loading}
                error={eff.error}
                state={values}
                onChange={setValues}
                variantsCount={variantsCount}
                units={units.data ?? []}
                violations={card?.validation}
                orphanNames={orphanNames}
              />
            ))}

          {tab === "media" && card && <MediaTab card={card} />}
          {tab === "variants" && card && <VariantsTab card={card} />}
          {tab === "identifiers" && card && <IdentifiersTab card={card} />}
          {tab === "offers" && card && <OffersTab card={card} />}
          {tab === "sources" && card && <SourcesTab card={card} />}
        </div>
      </Card>

      <CategoryPicker
        open={picker !== ""}
        title={picker === "primary" ? "Основная категория товара" : "Дополнительная категория"}
        onClose={() => setPicker("")}
        onPick={(n) => {
          const ref: CategoryRef = {
            id: n.id,
            code: n.code,
            name: n.name,
            path: n.code,
            is_leaf: n.is_leaf,
            is_active: n.is_active,
            is_primary: picker === "primary",
            data_class: n.data_class,
            source: n.source,
          };
          // путь категории для отображения
          api
            .get<{ path: { name: string }[] }>(`/categories/${n.id}`)
            .then((r) => {
              ref.path = r.data.path.map((p) => p.name).join(" › ");
            })
            .catch(() => undefined)
            .finally(() => {
              const asPrimary = ref.is_primary;
              setDraft((d) => {
                if (asPrimary) return { ...d, primary: ref, extra: d.extra.filter((x) => x.id !== n.id) };
                if (n.id === d.primary?.id || d.extra.some((x) => x.id === n.id)) return d;
                return { ...d, extra: [...d.extra, ref] };
              });
            });
        }}
      />
    </div>
  );
}

function MediaTab({ card }: { card: ProductCard }) {
  if (card.media.length === 0)
    return (
      <Empty>
        <ImageOff className="mx-auto mb-2 h-8 w-8 text-slate-300" />
        Изображений нет. Медиа загружаются импортом с подтверждёнными правами (license_type, rights_confirmed).
      </Empty>
    );
  return (
    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      {card.media.map((m) => (
        <Card key={m.id} className="overflow-hidden">
          <div className="flex aspect-square items-center justify-center bg-slate-100">
            {m.source_url && m.media_type === "image" ? (
              // eslint-disable-next-line @next/next/no-img-element
              <img src={m.source_url} alt={m.alt?.ru ?? ""} className="h-full w-full object-contain" />
            ) : (
              <ImageOff className="h-8 w-8 text-slate-300" />
            )}
          </div>
          <div className="space-y-1 p-2 text-xs">
            <div className="flex items-center gap-1">
              {m.is_primary && <Star className="h-3.5 w-3.5 text-amber-500" />} {m.media_type} · {m.width && m.height ? `${m.width}×${m.height}` : "размер не указан"}
            </div>
            <div>
              Лицензия: {m.license_type} {m.rights_confirmed ? <Badge tone="green">права подтверждены</Badge> : <Badge tone="amber">права не подтверждены</Badge>}
            </div>
            {m.source_url && (
              <a href={m.source_url} target="_blank" rel="noreferrer" className="flex items-center gap-1 truncate text-sky-700 hover:underline">
                <ExternalLink className="h-3 w-3" /> {m.source_url}
              </a>
            )}
            <div>
              <Code>{m.source ?? "—"}</Code>
            </div>
          </div>
        </Card>
      ))}
    </div>
  );
}

function VariantsTab({ card }: { card: ProductCard }) {
  return (
    <Table head={["SKU варианта", "Оси варианта", "Ключ", "По умолчанию", "Статус", "Штрихкоды"]}>
      {card.variants.map((v) => (
        <tr key={v.id}>
          <Td className="font-mono text-xs">{v.sku ?? `#${v.id}`}</Td>
          <Td>
            {v.values.length === 0 ? (
              <span className="text-xs text-slate-400">нет значений осей</span>
            ) : (
              <div className="flex flex-wrap gap-1">
                {v.values.map((x) => (
                  <Badge key={x.id} tone={x.in_category ? "sky" : "red"}>
                    {x.attribute_name}: {x.display}
                  </Badge>
                ))}
              </div>
            )}
          </Td>
          <Td className="font-mono text-[10px] text-slate-500">{v.variant_key || "—"}</Td>
          <Td>{v.is_default ? <Badge tone="green">да</Badge> : "—"}</Td>
          <Td>
            <StatusBadge value={v.status} />
          </Td>
          <Td className="font-mono text-xs">{v.barcodes.join(", ") || "—"}</Td>
        </tr>
      ))}
    </Table>
  );
}

function IdentifiersTab({ card }: { card: ProductCard }) {
  if (card.identifiers.length === 0) return <Empty>Идентификаторов и штрихкодов нет</Empty>;
  return (
    <Table head={["Вид", "Тип", "Значение", "Область", "Вариант", "Проверка", "Источник"]}>
      {card.identifiers.map((i) => (
        <tr key={`${i.kind}-${i.id}`}>
          <Td>{i.kind === "barcode" ? "Штрихкод" : "Идентификатор"}</Td>
          <Td>
            <Code>{i.type}</Code> {i.is_primary && <Badge tone="green">основной</Badge>}
          </Td>
          <Td className="font-mono text-xs">
            {i.value}
            {i.gtin14 && <div className="text-[10px] text-slate-400">GTIN-14 {i.gtin14}</div>}
          </Td>
          <Td className="text-xs">{i.scope || "—"}</Td>
          <Td className="font-mono text-xs">{i.variant_sku ?? "—"}</Td>
          <Td>{i.check_digit_valid === undefined || i.check_digit_valid === null ? "—" : i.check_digit_valid ? <Badge tone="green">контр. цифра верна</Badge> : <Badge tone="red">ошибка контр. цифры</Badge>}</Td>
          <Td>
            <Code>{i.source ?? "—"}</Code>
          </Td>
        </tr>
      ))}
    </Table>
  );
}

function OffersTab({ card }: { card: ProductCard }) {
  if (card.offers.length === 0) return <Empty>Предложений продавцов нет</Empty>;
  return (
    <Table head={["Продавец", "SKU продавца", "Сопоставление", "Предложение", "Остаток", "Цены"]}>
      {card.offers.map((o, i) => (
        <tr key={i}>
          <Td>
            {o.seller} <DemoBadge demo={o.source_is_demo} />
            <div className="font-mono text-[10px] text-slate-400">{o.seller_code}</div>
          </Td>
          <Td className="font-mono text-xs">
            {o.seller_sku}
            {o.seller_title && <div className="font-sans text-[10px] text-slate-500">{o.seller_title}</div>}
          </Td>
          <Td>
            <StatusBadge value={o.match_status} /> {o.match_method && <span className="text-xs text-slate-500">{o.match_method}</span>}
            {o.variant_sku && <div className="font-mono text-[10px] text-slate-400">{o.variant_sku}</div>}
          </Td>
          <Td className="text-xs">
            {o.offer_id ? (
              <>
                <StatusBadge value={o.status} /> {o.condition}
                {o.warranty_months !== null && <div>гарантия {o.warranty_months} мес.</div>}
              </>
            ) : (
              "—"
            )}
          </Td>
          <Td className="tabular-nums">{o.stock_available}</Td>
          <Td>
            {o.prices.length === 0
              ? "—"
              : o.prices.map((p, j) => (
                  <div key={j} className={p.is_current ? "" : "text-slate-400 line-through"}>
                    {fmtMoney(p.amount, p.currency)} <span className="text-xs text-slate-500">{p.price_type === "sale" ? "скидка" : ""} {p.city ?? "все города"}</span>
                  </div>
                ))}
          </Td>
        </tr>
      ))}
    </Table>
  );
}

const entityLabels: Record<string, string> = {
  product: "Карточка товара",
  attribute_values: "Значения характеристик",
  variant_values: "Значения осей вариантов",
  identifiers: "Идентификаторы",
  barcodes: "Штрихкоды",
  media: "Медиа",
  categories: "Дополнительные категории",
  seller_products: "Товары продавцов",
  external_identifiers: "Внешние идентификаторы",
};

function SourcesTab({ card }: { card: ProductCard }) {
  return (
    <div className="space-y-3">
      {card.is_demo && <Notice tone="violet">Демонстрационный товар: вымышленные данные, не данные Kaspi.</Notice>}
      <Table head={["Источник", "Название", "Вид", "Что получено", "Записей"]}>
        {card.sources.map((s, i) => (
          <tr key={i}>
            <Td>
              <Code>{s.source}</Code> <DemoBadge demo={s.is_demo} />
            </Td>
            <Td>{s.name}</Td>
            <Td className="text-xs">{s.kind}</Td>
            <Td>{entityLabels[s.entity] ?? s.entity}</Td>
            <Td className="tabular-nums">{s.count}</Td>
          </tr>
        ))}
      </Table>
      <SourceRecords productId={card.id} />
    </div>
  );
}
