"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { ChevronDown, ChevronRight, Loader2 } from "lucide-react";
import { cx } from "@/components/ui";
import { storeApi, type StoreCategory } from "@/lib/store";
import { DemoTag, useStore } from "./shell";

type Children = Record<string, StoreCategory[] | "loading">;

/**
 * Многоуровневое дерево категорий витрины: ленивое раскрытие подкатегорий, число опубликованных товаров
 * в поддереве. Ветка текущей категории раскрывается автоматически.
 */
export function StoreCategoryTree({ currentId, pathIds = [] }: { currentId?: number; pathIds?: number[] }) {
  const { t, lang } = useStore();
  const [nonEmpty, setNonEmpty] = useState(true);
  const [kids, setKids] = useState<Children>({});
  const [open, setOpen] = useState<Set<number>>(new Set(pathIds));

  const load = (parent: number | 0, ne: boolean) => {
    const key = `${parent}:${ne}`;
    setKids((k) => (k[key] ? k : { ...k, [key]: "loading" }));
    storeApi
      .get<{ items: StoreCategory[] }>("/storefront/categories", { params: { parent: parent || undefined, nonempty: ne } })
      .then((r) => setKids((k) => ({ ...k, [key]: r.data.items })))
      .catch(() => setKids((k) => ({ ...k, [key]: [] })));
  };

  useEffect(() => {
    setKids({});
  }, [lang]);
  const pathKey = pathIds.join(",");
  useEffect(() => {
    setOpen((o) => new Set([...o, ...pathIds]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pathKey]);
  useEffect(() => {
    // при «все категории» корни и ветки грузятся заново (в них появляются пустые узлы)
    const need = [0, ...open];
    for (const id of need) if (!kids[`${id}:${nonEmpty}`]) load(id, nonEmpty);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, nonEmpty, kids]);

  const toggle = (id: number) =>
    setOpen((o) => {
      const n = new Set(o);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const render = (parent: number, depth: number): React.ReactNode => {
    const list = kids[`${parent}:${nonEmpty}`];
    if (list === undefined || list === "loading")
      return (
        <div className="flex items-center gap-1 py-1 text-xs text-slate-400" style={{ paddingLeft: depth * 14 + 8 }}>
          <Loader2 className="h-3 w-3 animate-spin" /> {t("loading")}
        </div>
      );
    // текущая категория показывается, даже если в ней нет товаров
    return (
      <ul>
        {list.map((c) => {
          const isOpen = open.has(c.id);
          const cur = c.id === currentId;
          return (
            <li key={c.id} data-cat={c.slug}>
              <div
                className={cx("flex items-center gap-1 rounded-md pr-2 text-sm", cur ? "bg-sky-50 font-semibold text-sky-800" : "text-slate-700 hover:bg-slate-50")}
                style={{ paddingLeft: depth * 14 }}
              >
                {c.children_count > 0 ? (
                  <button
                    type="button"
                    onClick={() => toggle(c.id)}
                    aria-expanded={isOpen}
                    aria-label={c.name}
                    className="rounded p-1 text-slate-400 hover:bg-slate-200/60 hover:text-slate-600"
                  >
                    {isOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
                  </button>
                ) : (
                  <span className="w-[22px]" />
                )}
                <Link href={`/catalog/${c.slug}`} className={cx("flex min-w-0 flex-1 items-center gap-1.5 py-1.5", !c.product_count && !cur && "text-slate-400")}>
                  <span className="truncate">{c.name}</span>
                  {c.is_demo && <DemoTag />}
                </Link>
                <span className="text-xs tabular-nums text-slate-400">{c.product_count || ""}</span>
              </div>
              {isOpen && c.children_count > 0 && render(c.id, depth + 1)}
            </li>
          );
        })}
      </ul>
    );
  };

  return (
    <div>
      <div className="mb-2 flex items-center justify-between">
        <h2 className="text-sm font-semibold text-slate-900">{t("categories")}</h2>
        <label className="flex cursor-pointer items-center gap-1.5 text-xs text-slate-500">
          <input type="checkbox" checked={nonEmpty} onChange={(e) => setNonEmpty(e.target.checked)} className="accent-sky-600" />
          {t("onlyWithProducts")}
        </label>
      </div>
      <div className="scroll-thin max-h-[60vh] overflow-y-auto">{render(0, 0)}</div>
    </div>
  );
}
