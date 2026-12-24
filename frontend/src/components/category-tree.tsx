"use client";

import { ChevronDown, ChevronRight, Folder, FolderOpen, Loader2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type Page } from "@/lib/api";
import { useDebounced } from "@/lib/hooks";
import type { CategoryNode } from "@/lib/types";
import { useSettings } from "./settings";
import { Badge, ClassBadge, cx, ErrorBox, SearchInput, Select, Spinner, useTr } from "./ui";

export interface TreeFilter {
  cls: string; // "" | real | license_pending | unconfirmed | demo
  source: string;
  inactive: boolean;
}

function params(f: TreeFilter, extra: Record<string, unknown> = {}) {
  const p: Record<string, unknown> = { limit: 500, ...extra };
  if (f.cls) p.class = f.cls;
  if (f.source) p.source = f.source;
  if (f.inactive) p.active = false;
  return p;
}

function Node({
  node,
  depth,
  selected,
  onSelect,
  filter,
  version,
}: {
  node: CategoryNode;
  depth: number;
  selected?: number | null;
  onSelect: (n: CategoryNode) => void;
  filter: TreeFilter;
  version: number;
}) {
  const [open, setOpen] = useState(false);
  const [children, setChildren] = useState<CategoryNode[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState<string>();

  const load = useCallback(() => {
    setLoading(true);
    setErr(undefined);
    api
      .get<Page<CategoryNode>>(`/categories/${node.id}/children`, { params: params(filter) })
      .then((r) => setChildren(r.data.items))
      .catch((e) => setErr(errorMessage(e)))
      .finally(() => setLoading(false));
  }, [node.id, filter]);

  // перезагрузка открытых веток после изменения дерева (добавление, редактирование)
  useEffect(() => {
    if (open) load();
    else setChildren(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [version, filter]);

  const t = useTr();
  const toggle = () => {
    if (!open && children === null) load();
    setOpen(!open);
  };
  const hasChildren = node.children_count > 0;

  return (
    <li>
      <div
        className={cx(
          "group flex cursor-pointer items-center gap-1 rounded px-1 py-0.5 text-sm",
          selected === node.id ? "bg-sky-100 text-sky-900" : "hover:bg-slate-100",
          !node.is_active && "opacity-60",
        )}
        style={{ paddingLeft: depth * 14 + 4 }}
        onClick={() => onSelect(node)}
      >
        <button
          type="button"
          className={cx("flex h-5 w-5 shrink-0 items-center justify-center rounded text-slate-400 hover:bg-slate-200", !hasChildren && "invisible")}
          onClick={(e) => {
            e.stopPropagation();
            toggle();
          }}
          aria-label={t(open ? "tree.collapse" : "tree.expand")}
        >
          {loading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
        </button>
        {open ? <FolderOpen className="h-4 w-4 shrink-0 text-amber-500" /> : <Folder className={cx("h-4 w-4 shrink-0", hasChildren ? "text-amber-500" : "text-slate-300")} />}
        <span className="min-w-0 flex-1 truncate" title={`${node.name} · ${node.code}`}>
          {node.name}
        </span>
        {hasChildren && <span className="text-[10px] tabular-nums text-slate-400">{node.children_count}</span>}
        {node.data_class === "demo" && <Badge tone="violet">{t("ui.demo")}</Badge>}
      </div>
      {err && <div className="pl-8 text-xs text-rose-600">{err}</div>}
      {open && children && (
        <ul>
          {children.map((c) => (
            <Node key={c.id} node={c} depth={depth + 1} selected={selected} onSelect={onSelect} filter={filter} version={version} />
          ))}
        </ul>
      )}
    </li>
  );
}

/** Многоуровневое дерево категорий: корни и ветки подгружаются по запросу, поиск — по названиям и синонимам. */
export function CategoryTree({
  selected,
  onSelect,
  version = 0,
  sources,
  className,
}: {
  selected?: number | null;
  onSelect: (n: CategoryNode) => void;
  version?: number;
  sources?: string[];
  className?: string;
}) {
  const { lang } = useSettings();
  const t = useTr();
  const [q, setQ] = useState("");
  const dq = useDebounced(q.trim(), 300);
  const [filter, setFilter] = useState<TreeFilter>({ cls: "", source: "", inactive: false });
  const [roots, setRoots] = useState<CategoryNode[] | null>(null);
  const [found, setFound] = useState<{ items: CategoryNode[]; total: number } | null>(null);
  const [err, setErr] = useState<string>();
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    setLoading(true);
    setErr(undefined);
    const req = dq
      ? api.get<Page<CategoryNode>>("/categories", { params: params(filter, { q: dq, limit: 100 }) }).then((r) => {
          setFound(r.data);
        })
      : api.get<Page<CategoryNode>>("/categories", { params: params(filter) }).then((r) => {
          setFound(null);
          setRoots(r.data.items);
        });
    req.catch((e) => setErr(errorMessage(e))).finally(() => setLoading(false));
  }, [dq, filter, version, lang]);

  return (
    <div className={cx("flex min-h-0 flex-col", className)}>
      <div className="space-y-2 border-b border-slate-100 p-2">
        <SearchInput value={q} onChange={setQ} placeholder={t("tree.search")} />
        <div className="flex gap-2">
          <Select value={filter.cls} onChange={(e) => setFilter({ ...filter, cls: e.target.value })} aria-label={t("tree.class")} className="text-xs">
            <option value="">{t("tree.allClasses")}</option>
            <option value="real">{t("tree.real")}</option>
            <option value="license_pending">{t("tree.licensePending")}</option>
            <option value="unconfirmed">{t("tree.unconfirmed")}</option>
            <option value="demo">{t("class.demo")}</option>
          </Select>
          {sources && (
            <Select value={filter.source} onChange={(e) => setFilter({ ...filter, source: e.target.value })} aria-label={t("col.source")} className="text-xs">
              <option value="">{t("tree.allSources")}</option>
              {sources.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </Select>
          )}
        </div>
        <label className="flex items-center gap-1.5 text-xs text-slate-500">
          <input type="checkbox" checked={filter.inactive} onChange={(e) => setFilter({ ...filter, inactive: e.target.checked })} className="accent-sky-600" />
          {t("tree.inactive")}
        </label>
      </div>
      <ErrorBox error={err} />
      <div className="scroll-thin min-h-0 flex-1 overflow-y-auto p-1">
        {loading && !roots && !found && <Spinner />}
        {found ? (
          <div>
            <div className="px-2 py-1 text-xs text-slate-500">
              {t("tree.found")}: {found.total}
              {found.total > found.items.length && ` (${t("tree.first", { n: found.items.length })})`}
            </div>
            <ul>
              {found.items.map((n) => (
                <li
                  key={n.id}
                  onClick={() => onSelect(n)}
                  className={cx("cursor-pointer rounded px-2 py-1 text-sm", selected === n.id ? "bg-sky-100" : "hover:bg-slate-100")}
                >
                  <div className="flex items-center gap-1.5">
                    <span className="truncate">{n.name}</span>
                    <ClassBadge value={n.data_class} />
                  </div>
                  <div className="truncate font-mono text-[10px] text-slate-400">
                    {n.code} · {t("tree.level")} {n.level}
                    {n.is_leaf ? ` · ${t("tree.leaf")}` : ""}
                  </div>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          roots && (
            <ul>
              {roots.map((n) => (
                <Node key={n.id} node={n} depth={0} selected={selected} onSelect={onSelect} filter={filter} version={version} />
              ))}
            </ul>
          )
        )}
      </div>
    </div>
  );
}
