"use client";

import { AlertTriangle, ChevronLeft, ChevronRight, Loader2, Search, X } from "lucide-react";
import { createContext, useContext, useEffect } from "react";
import type { Lang } from "@/lib/api";
import { dataClassLabels, label, statusLabels } from "@/lib/format";
import { translator, type Tr } from "@/lib/i18n";

type Div = React.HTMLAttributes<HTMLDivElement>;

/** Язык общих компонентов. По умолчанию русский; переведённые разделы оборачиваются в <UiLang>. */
const UiLangCtx = createContext<Lang>("ru");

export function UiLang({ lang, children }: { lang: Lang; children: React.ReactNode }) {
  return <UiLangCtx.Provider value={lang}>{children}</UiLangCtx.Provider>;
}

export function useTr(): Tr {
  return translator(useContext(UiLangCtx));
}

export function cx(...c: (string | false | null | undefined)[]) {
  return c.filter(Boolean).join(" ");
}

export function Card({ className, ...p }: Div) {
  return <div className={cx("rounded-lg border border-slate-200 bg-white shadow-sm", className)} {...p} />;
}

export function CardHeader({ title, actions, sub }: { title: React.ReactNode; actions?: React.ReactNode; sub?: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-2 border-b border-slate-100 px-4 py-3">
      <div>
        <h3 className="text-sm font-semibold text-slate-800">{title}</h3>
        {sub && <p className="mt-0.5 text-xs text-slate-500">{sub}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

export function PageHeader({ title, sub, actions }: { title: string; sub?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <div className="mb-4 flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold text-slate-900">{title}</h1>
        {sub && <p className="mt-1 text-sm text-slate-500">{sub}</p>}
      </div>
      {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
    </div>
  );
}

type BtnVariant = "primary" | "secondary" | "danger" | "ghost" | "success";
export function Button({
  variant = "secondary",
  size = "md",
  loading,
  className,
  children,
  disabled,
  ...p
}: React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: BtnVariant; size?: "sm" | "md"; loading?: boolean }) {
  const v: Record<BtnVariant, string> = {
    primary: "bg-sky-600 text-white hover:bg-sky-700 border-sky-600",
    success: "bg-emerald-600 text-white hover:bg-emerald-700 border-emerald-600",
    secondary: "bg-white text-slate-700 hover:bg-slate-50 border-slate-300",
    danger: "bg-white text-rose-700 hover:bg-rose-50 border-rose-300",
    ghost: "bg-transparent text-slate-600 hover:bg-slate-100 border-transparent",
  };
  return (
    <button
      type="button"
      disabled={disabled || loading}
      className={cx(
        "inline-flex items-center gap-1.5 rounded-md border font-medium transition disabled:cursor-not-allowed disabled:opacity-50",
        size === "sm" ? "px-2 py-1 text-xs" : "px-3 py-1.5 text-sm",
        v[variant],
        className,
      )}
      {...p}
    >
      {loading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
      {children}
    </button>
  );
}

type Tone = "slate" | "green" | "amber" | "red" | "sky" | "violet" | "orange";
export function Badge({ tone = "slate", children, title }: { tone?: Tone; children: React.ReactNode; title?: string }) {
  const t: Record<Tone, string> = {
    slate: "bg-slate-100 text-slate-700 ring-slate-200",
    green: "bg-emerald-50 text-emerald-700 ring-emerald-200",
    amber: "bg-amber-50 text-amber-800 ring-amber-200",
    red: "bg-rose-50 text-rose-700 ring-rose-200",
    sky: "bg-sky-50 text-sky-700 ring-sky-200",
    violet: "bg-violet-50 text-violet-700 ring-violet-200",
    orange: "bg-orange-50 text-orange-700 ring-orange-200",
  };
  return (
    <span title={title} className={cx("inline-flex items-center whitespace-nowrap rounded px-1.5 py-0.5 text-[11px] font-medium ring-1 ring-inset", t[tone])}>
      {children}
    </span>
  );
}

const classTone: Record<string, Tone> = {
  real: "green",
  confirmed: "green",
  license_pending: "amber",
  unconfirmed: "orange",
  imported: "orange",
  demo: "violet",
  system: "slate",
  deprecated: "red",
};

/** Класс данных: подтверждено / импортировано / демо. Демо-записи всегда помечены. */
export function ClassBadge({ value }: { value: string | null | undefined }) {
  const t = useTr();
  if (!value) return null;
  return <Badge tone={classTone[value] ?? "slate"}>{t.maybe(`class.${value}`) ?? label(dataClassLabels, value)}</Badge>;
}

const statusTone: Record<string, Tone> = {
  published: "green",
  confirmed: "green",
  succeeded: "green",
  approved: "green",
  active: "green",
  matched: "green",
  draft: "slate",
  proposed: "amber",
  pending_review: "amber",
  unreviewed: "amber",
  partially_succeeded: "amber",
  running: "sky",
  queued: "sky",
  rejected: "red",
  failed: "red",
  blocked: "red",
  deprecated: "red",
  archived: "slate",
};

export function StatusBadge({ value }: { value: string | null | undefined }) {
  const t = useTr();
  if (!value) return null;
  return <Badge tone={statusTone[value] ?? "slate"}>{t.maybe(`status.${value}`) ?? label(statusLabels, value)}</Badge>;
}

export function DemoBadge({ demo }: { demo: boolean }) {
  const t = useTr();
  return demo ? <Badge tone="violet" title={t("ui.demoTitle")}>{t("ui.demo")}</Badge> : null;
}

export function Spinner({ text }: { text?: string }) {
  const t = useTr();
  return (
    <div className="flex items-center gap-2 p-4 text-sm text-slate-500">
      <Loader2 className="h-4 w-4 animate-spin" /> {text ?? t("ui.loading")}
    </div>
  );
}

export function ErrorBox({ error, detail, onRetry }: { error?: string | null; detail?: string; onRetry?: () => void }) {
  const t = useTr();
  if (!error) return null;
  return (
    <div className="m-2 rounded-md border border-rose-200 bg-rose-50 p-3 text-sm text-rose-800" role="alert">
      <div className="flex items-start gap-2">
        <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
        <div className="min-w-0 flex-1">
          <div className="break-words">{error}</div>
          {detail && <pre className="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-all text-xs text-rose-700">{detail}</pre>}
        </div>
        {onRetry && (
          <Button size="sm" onClick={onRetry}>
            {t("ui.retry")}
          </Button>
        )}
      </div>
    </div>
  );
}

export function Notice({ tone = "sky", children }: { tone?: "sky" | "amber" | "green" | "violet"; children: React.ReactNode }) {
  const t = {
    sky: "border-sky-200 bg-sky-50 text-sky-900",
    amber: "border-amber-200 bg-amber-50 text-amber-900",
    green: "border-emerald-200 bg-emerald-50 text-emerald-900",
    violet: "border-violet-200 bg-violet-50 text-violet-900",
  }[tone];
  return <div className={cx("rounded-md border p-3 text-sm", t)}>{children}</div>;
}

export function Empty({ children }: { children?: React.ReactNode }) {
  const t = useTr();
  return <div className="p-6 text-center text-sm text-slate-400">{children ?? t("ui.empty")}</div>;
}

export function SearchInput({ value, onChange, placeholder, className }: { value: string; onChange: (v: string) => void; placeholder?: string; className?: string }) {
  const t = useTr();
  return (
    <div className={cx("relative", className)}>
      <Search className="pointer-events-none absolute left-2.5 top-2 h-4 w-4 text-slate-400" />
      <input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder ?? t("ui.search")}
        className="w-full rounded-md border border-slate-300 bg-white py-1.5 pl-8 pr-7 text-sm outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-100"
      />
      {value && (
        <button type="button" onClick={() => onChange("")} className="absolute right-2 top-2 text-slate-400 hover:text-slate-600" aria-label={t("ui.clear")}>
          <X className="h-4 w-4" />
        </button>
      )}
    </div>
  );
}

export const inputCls =
  "w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-100 disabled:bg-slate-50 disabled:text-slate-500";

/** Поле формы. group — для составного содержимого (кнопки, несколько элементов): рендерится как div, не как label. */
export function Field({
  label: l,
  hint,
  children,
  required,
  className,
  group,
}: {
  label: React.ReactNode;
  hint?: React.ReactNode;
  children: React.ReactNode;
  required?: boolean;
  className?: string;
  group?: boolean;
}) {
  const Tag = group ? "div" : "label";
  return (
    <Tag className={cx("block", className)} role={group ? "group" : undefined}>
      <span className="mb-1 block text-xs font-medium text-slate-600">
        {l}
        {required && <span className="ml-0.5 text-rose-600">*</span>}
      </span>
      {children}
      {hint && <span className="mt-1 block text-[11px] text-slate-400">{hint}</span>}
    </Tag>
  );
}

export function Input(p: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input {...p} className={cx(inputCls, p.className)} />;
}

export function Select(p: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...p} className={cx(inputCls, "pr-7", p.className)} />;
}

export function Textarea(p: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea rows={3} {...p} className={cx(inputCls, p.className)} />;
}

export function Checkbox({ checked, onChange, children, disabled }: { checked: boolean; onChange: (v: boolean) => void; children: React.ReactNode; disabled?: boolean }) {
  return (
    <label className={cx("inline-flex cursor-pointer items-center gap-1.5 text-sm text-slate-700", disabled && "opacity-50")}>
      <input type="checkbox" className="h-4 w-4 rounded border-slate-300 accent-sky-600" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      {children}
    </label>
  );
}

export function Pagination({ total, limit, offset, onChange }: { total: number; limit: number; offset: number; onChange: (offset: number) => void }) {
  const t = useTr();
  const page = Math.floor(offset / limit) + 1;
  const pages = Math.max(1, Math.ceil(total / limit));
  return (
    <div className="flex items-center justify-between gap-2 border-t border-slate-100 px-4 py-2 text-xs text-slate-500">
      <span>
        {total === 0 ? "0" : `${offset + 1}–${Math.min(offset + limit, total)}`} {t("ui.of")} {total.toLocaleString("ru-RU")}
      </span>
      <div className="flex items-center gap-1">
        <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => onChange(Math.max(0, offset - limit))} aria-label={t("ui.back")}>
          <ChevronLeft className="h-4 w-4" />
        </Button>
        <span>
          {page} / {pages}
        </span>
        <Button size="sm" variant="ghost" disabled={page >= pages} onClick={() => onChange(offset + limit)} aria-label={t("ui.forward")}>
          <ChevronRight className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

export function Tabs<T extends string>({ tabs, value, onChange }: { tabs: { id: T; label: React.ReactNode }[]; value: T; onChange: (v: T) => void }) {
  return (
    <div className="flex gap-1 overflow-x-auto border-b border-slate-200" role="tablist">
      {tabs.map((t) => (
        <button
          key={t.id}
          role="tab"
          type="button"
          aria-selected={value === t.id}
          onClick={() => onChange(t.id)}
          className={cx(
            "-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium transition",
            value === t.id ? "border-sky-600 text-sky-700" : "border-transparent text-slate-500 hover:text-slate-800",
          )}
        >
          {t.label}
        </button>
      ))}
    </div>
  );
}

export function Modal({ open, onClose, title, children, footer, wide }: { open: boolean; onClose: () => void; title: string; children: React.ReactNode; footer?: React.ReactNode; wide?: boolean }) {
  const t = useTr();
  useEffect(() => {
    if (!open) return;
    const h = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-slate-900/40 p-4 pt-[8vh]" onMouseDown={onClose}>
      <div className={cx("w-full rounded-lg bg-white shadow-xl", wide ? "max-w-3xl" : "max-w-lg")} onMouseDown={(e) => e.stopPropagation()} role="dialog" aria-modal="true">
        <div className="flex items-center justify-between border-b border-slate-100 px-4 py-3">
          <h2 className="text-sm font-semibold text-slate-800">{title}</h2>
          <button type="button" onClick={onClose} className="text-slate-400 hover:text-slate-700" aria-label={t("ui.close")}>
            <X className="h-4 w-4" />
          </button>
        </div>
        <div className="max-h-[70vh] overflow-y-auto p-4">{children}</div>
        {footer && <div className="flex justify-end gap-2 border-t border-slate-100 px-4 py-3">{footer}</div>}
      </div>
    </div>
  );
}

export function KV({ items }: { items: [React.ReactNode, React.ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[minmax(120px,max-content)_1fr] gap-x-4 gap-y-1.5 text-sm">
      {items.map(([k, v], i) => (
        <div key={i} className="contents">
          <dt className="text-slate-500">{k}</dt>
          <dd className="min-w-0 break-words text-slate-800">{v ?? "—"}</dd>
        </div>
      ))}
    </dl>
  );
}

export function Table({ head, children, empty }: { head: React.ReactNode[]; children: React.ReactNode; empty?: boolean }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b border-slate-200 bg-slate-50 text-left text-xs font-medium uppercase tracking-wide text-slate-500">
            {head.map((h, i) => (
              <th key={i} className="whitespace-nowrap px-3 py-2">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100">{children}</tbody>
      </table>
      {empty && <Empty />}
    </div>
  );
}

export function Td({ children, className, ...p }: React.TdHTMLAttributes<HTMLTableCellElement>) {
  return (
    <td className={cx("px-3 py-2 align-top", className)} {...p}>
      {children}
    </td>
  );
}

export function Code({ children }: { children: React.ReactNode }) {
  return <code className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[11px] text-slate-700">{children}</code>;
}

export function Stat({ label: l, value, sub, icon }: { label: string; value: React.ReactNode; sub?: React.ReactNode; icon?: React.ReactNode }) {
  return (
    <Card className="p-4">
      <div className="flex items-center justify-between text-xs font-medium text-slate-500">
        {l}
        {icon && <span className="text-slate-400">{icon}</span>}
      </div>
      <div className="mt-1 text-2xl font-semibold tabular-nums text-slate-900">{value}</div>
      {sub && <div className="mt-1 text-xs text-slate-500">{sub}</div>}
    </Card>
  );
}
