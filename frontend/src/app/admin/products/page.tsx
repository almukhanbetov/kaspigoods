"use client";

import { FolderTree, Plus, X } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { CategoryPicker } from "@/components/category-picker";
import { useSettings } from "@/components/settings";
import { Button, Card, Code, DemoBadge, ErrorBox, PageHeader, Pagination, SearchInput, Select, Spinner, StatusBadge, Table, Td } from "@/components/ui";
import { api, type Page } from "@/lib/api";
import { fmtDate, fmtMoney, label, statusLabels } from "@/lib/format";
import { useDebounced, useLoad } from "@/lib/hooks";
import type { Brand, CategoryDetail, ProductListItem } from "@/lib/types";

const LIMIT = 25;

export default function ProductsPage() {
  const { lang, can } = useSettings();
  const router = useRouter();
  const [q, setQ] = useState("");
  const dq = useDebounced(q, 300);
  const [status, setStatus] = useState("");
  const [brand, setBrand] = useState("");
  const [demo, setDemo] = useState("");
  const [sort, setSort] = useState("updated");
  const [offset, setOffset] = useState(0);
  const [category, setCategory] = useState<{ id: number; name: string } | null>(null);
  const [picker, setPicker] = useState(false);

  useEffect(() => {
    const sp = new URLSearchParams(window.location.search);
    if (sp.get("brand")) setBrand(sp.get("brand") ?? "");
    const id = Number(sp.get("category"));
    if (id > 0)
      api
        .get<CategoryDetail>(`/categories/${id}`)
        .then((r) => setCategory({ id, name: r.data.name }))
        .catch(() => setCategory({ id, name: `#${id}` }));
  }, []);

  const brands = useLoad(() => api.get<Page<Brand>>("/brands", { params: { limit: 500 } }).then((r) => r.data.items), []);
  const list = useLoad(
    () =>
      api
        .get<Page<ProductListItem>>("/admin/products", {
          params: {
            q: dq,
            status: status || undefined,
            brand_id: brand || undefined,
            demo: demo || undefined,
            category: category?.id,
            sort,
            limit: LIMIT,
            offset,
          },
        })
        .then((r) => r.data),
    [dq, status, brand, demo, category?.id, sort, offset, lang],
  );
  const reset = (fn: () => void) => {
    fn();
    setOffset(0);
  };

  return (
    <div>
      <PageHeader
        title="Товары"
        sub="Товарный каталог: все статусы (черновики, на проверке, опубликованные)"
        actions={
          <Link href="/admin/products/new">
            <Button variant="primary" disabled={!can("catalog:write")}>
              <Plus className="h-4 w-4" /> Новый товар
            </Button>
          </Link>
        }
      />
      <Card>
        <div className="grid gap-2 border-b border-slate-100 p-3 md:grid-cols-6">
          <SearchInput value={q} onChange={(v) => reset(() => setQ(v))} placeholder="Название, SKU, модель, MPN, штрихкод…" className="md:col-span-2" />
          <Select value={status} onChange={(e) => reset(() => setStatus(e.target.value))} aria-label="Статус">
            <option value="">Все статусы</option>
            {["draft", "pending_review", "published", "archived", "blocked"].map((s) => (
              <option key={s} value={s}>
                {label(statusLabels, s)}
              </option>
            ))}
          </Select>
          <Select value={brand} onChange={(e) => reset(() => setBrand(e.target.value))} aria-label="Бренд">
            <option value="">Все бренды</option>
            {brands.data?.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </Select>
          <Select value={demo} onChange={(e) => reset(() => setDemo(e.target.value))} aria-label="Демо">
            <option value="">Демо и не демо</option>
            <option value="false">Без демо</option>
            <option value="true">Только демо</option>
          </Select>
          <Select value={sort} onChange={(e) => setSort(e.target.value)} aria-label="Сортировка">
            <option value="updated">Сначала изменённые</option>
            <option value="name">По названию</option>
            <option value="sku">По SKU</option>
            <option value="id">По ID</option>
          </Select>
          <div className="flex flex-wrap items-center gap-2 md:col-span-6">
            <Button size="sm" onClick={() => setPicker(true)}>
              <FolderTree className="h-3.5 w-3.5" /> {category ? "Сменить категорию" : "Фильтр по категории"}
            </Button>
            {category && (
              <span className="flex items-center gap-1 rounded bg-sky-50 px-2 py-0.5 text-xs text-sky-800">
                {category.name} (с подкатегориями)
                <button type="button" onClick={() => reset(() => setCategory(null))} aria-label="Сбросить категорию">
                  <X className="h-3.5 w-3.5" />
                </button>
              </span>
            )}
          </div>
        </div>
        <ErrorBox error={list.error} onRetry={list.reload} />
        {list.loading && !list.data && <Spinner />}
        {list.data && (
          <>
            <Table head={["Товар", "SKU", "Бренд", "Категория", "Статус", "Вар.", "Значений", "Цена от", "Изменён"]} empty={list.data.items.length === 0}>
              {list.data.items.map((p) => (
                <tr key={p.id} className="cursor-pointer hover:bg-slate-50" onClick={() => router.push(`/admin/products/${p.id}`)}>
                  <Td>
                    <Link href={`/admin/products/${p.id}`} className="font-medium text-sky-700 hover:underline" onClick={(e) => e.stopPropagation()}>
                      {p.name ?? p.slug}
                    </Link>{" "}
                    <DemoBadge demo={p.is_demo} />
                    {p.model && <div className="text-[11px] text-slate-500">модель {p.model}</div>}
                  </Td>
                  <Td className="font-mono text-xs">{p.sku ?? "—"}</Td>
                  <Td>{p.brand ?? "—"}</Td>
                  <Td>
                    {p.primary_category_name}
                    <div className="font-mono text-[10px] text-slate-400">{p.primary_category_code}</div>
                  </Td>
                  <Td>
                    <StatusBadge value={p.status} />
                  </Td>
                  <Td className="tabular-nums">{p.variants}</Td>
                  <Td className="tabular-nums">{p.attribute_values}</Td>
                  <Td className="whitespace-nowrap tabular-nums">{fmtMoney(p.min_price)}</Td>
                  <Td className="whitespace-nowrap text-xs text-slate-500">{fmtDate(p.updated_at)}</Td>
                </tr>
              ))}
            </Table>
            <Pagination total={list.data.total} limit={LIMIT} offset={offset} onChange={setOffset} />
          </>
        )}
      </Card>
      <p className="mt-2 text-xs text-slate-400">
        Источник: <Code>/api/v1/admin/products</Code> (PostgreSQL). Демо-товары помечены «демо».
      </p>
      <CategoryPicker open={picker} leafHint={false} title="Фильтр по категории" onClose={() => setPicker(false)} onPick={(n) => reset(() => setCategory({ id: n.id, name: n.name }))} />
    </div>
  );
}
