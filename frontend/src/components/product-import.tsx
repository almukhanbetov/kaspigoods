"use client";

import { Download, FileUp, Play, RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { CategoryPicker } from "@/components/category-picker";
import { ImportStats, IssueTable } from "@/components/import-parts";
import { useSettings } from "@/components/settings";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  Checkbox,
  Code,
  Empty,
  ErrorBox,
  Field,
  Input,
  Modal,
  Notice,
  Pagination,
  Select,
  Spinner,
  StatusBadge,
  Table,
  Tabs,
  Td,
  useTr,
} from "@/components/ui";
import { api, errorDetail, errorMessage } from "@/lib/api";
import { downloadFile, saveBlob } from "@/lib/download";
import { useLoad } from "@/lib/hooks";
import {
  defaultOptions,
  formProblems,
  importSellers,
  issuesCSV,
  setColumn,
  supplierSources,
  type Analysis,
  type GroupStat,
  type ProductOptions,
  type ProductResponse,
} from "@/lib/product-import";
import type { CategoryNode, DataSource, Seller } from "@/lib/types";

const actionTone = { create: "green", update: "sky", unchanged: "slate", skip: "amber", error: "red" } as const;
const PAGE = 50;

/** Импорт товаров поставщика из Excel: структура файла, сопоставление столбцов, проверка, запись. */
export function ProductImport({ kindField, onDone }: { kindField: React.ReactNode; onDone: () => void }) {
  const { can, lang } = useSettings();
  const t = useTr();
  const [file, setFile] = useState<File | null>(null);
  const [a, setA] = useState<Analysis>();
  const [reading, setReading] = useState(false);
  const [o, setO] = useState<ProductOptions>(defaultOptions);
  const [busy, setBusy] = useState<"" | "dry" | "run">("");
  const [res, setRes] = useState<ProductResponse>();
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const [confirm, setConfirm] = useState(false);
  const seq = useRef(0);
  const sources = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => supplierSources(r.data.items)), []);
  const sellers = useLoad(() => api.get<{ items: Seller[] }>("/sellers", { params: { limit: 500 } }).then((r) => importSellers(r.data.items)), []);
  const runOk = can("import:run");
  const write = can("catalog:write");

  // DIDAR — основной поставщик: источник предлагается сразу и создаётся только один раз
  const suggested = useRef(false);
  useEffect(() => {
    if (!sources.data || suggested.current) return;
    suggested.current = true;
    const known = sources.data.some((s) => s.code === "didar");
    setO((p) => (p.source ? p : { ...p, source: "didar", create_source: !known, source_name: known ? "" : "DIDAR" }));
  }, [sources.data]);

  // любое изменение настроек отменяет проверку: записать можно только то, что проверено
  const set = (p: Partial<ProductOptions>) => {
    setO((x) => ({ ...x, ...p }));
    setRes(undefined);
    setErr(undefined);
  };
  const fail = (e: unknown) => setErr({ msg: errorMessage(e, lang), detail: errorDetail(e) });

  const analyze = async (f: File, sheet = "", header = 0) => {
    const my = ++seq.current;
    setReading(true);
    set({});
    const fd = new FormData();
    fd.append("file", f);
    if (sheet) fd.append("sheet", sheet);
    if (header) fd.append("header_row", String(header));
    try {
      const r = (await api.post<Analysis>("/admin/imports/products/analyze", fd)).data;
      if (my !== seq.current) return;
      setA(r);
      set({ sheet: r.sheet, header_row: r.header_row, mapping: r.mapping });
    } catch (e) {
      if (my !== seq.current) return;
      if (!header) setA(undefined); // неверная строка заголовков не сбрасывает уже разобранный файл
      fail(e);
    } finally {
      if (my === seq.current) setReading(false);
    }
  };

  const run = async (dry: boolean) => {
    if (!file) return;
    setConfirm(false);
    setBusy(dry ? "dry" : "run");
    setErr(undefined);
    const fd = new FormData();
    fd.append("file", file);
    fd.append("options", JSON.stringify(o));
    fd.append("dry_run", String(dry));
    if (!dry) fd.append("confirm_token", res?.result.confirm_token ?? "");
    try {
      const r = (await api.post<ProductResponse>("/admin/imports/products", fd, { timeout: 600_000 })).data;
      setRes(r);
      if (!dry) {
        // источник и продавец уже существуют: следующий запуск выбирает их из списков
        setO((x) => ({ ...x, create_source: false, source_name: "", create_seller: false, seller_name: "" }));
        sources.reload();
        sellers.reload();
      }
    } catch (e) {
      const data = (e as { response?: { data?: ProductResponse } }).response?.data;
      setRes(data?.result ? { ...data, issues: data.issues ?? [], rows: data.rows ?? [] } : undefined);
      fail(e);
    } finally {
      setBusy("");
      onDone();
    }
  };

  const problems = a ? formProblems(o, a.fields, lang) : [];
  const ready = !!file && !!a && !reading && problems.length === 0 && runOk && !busy;
  const checked = !!res?.result.dry_run && !!res.result.confirm_token && !err;
  const fieldLabel = (k: string) => a?.fields.find((f) => f.key === k)?.labels[lang] ?? k;
  const used = new Set(Object.values(o.mapping));
  const unused = a?.columns.filter((c) => !used.has(c.index) && c.header) ?? [];
  const shownFields = a?.fields.filter((f) => o.mapping[f.key] !== undefined) ?? [];

  const report = async () => {
    if (!res) return;
    try {
      if (res.result.job_id) await downloadFile(`/admin/import-jobs/${res.result.job_id}/report.csv`, `import-${res.result.job_id}-report.csv`);
      else saveBlob(issuesCSV(res.issues, a?.fields ?? [], lang), "import-check-report.csv");
    } catch (e) {
      fail(e);
    }
  };

  return (
    <>
      <div className="grid gap-4 xl:grid-cols-2">
        <Card>
          <CardHeader
            title={t("imp.params")}
            actions={
              <Button size="sm" disabled={!can("import:read")} onClick={() => downloadFile("/admin/imports/products/template.xlsx", "products-import-template.xlsx").catch(fail)}>
                <Download className="h-3.5 w-3.5" /> {t("prod.template")}
              </Button>
            }
          />
          <div className="space-y-3 p-4">
            {kindField}
            <Field label={t("imp.file")} group>
              <label className="flex cursor-pointer items-center gap-2 rounded-md border border-dashed border-slate-300 px-3 py-3 text-sm text-slate-600 hover:border-sky-400 hover:bg-sky-50">
                <FileUp className="h-4 w-4" />
                {file ? `${file.name} (${(file.size / 1024).toFixed(1)} ${t("imp.kb")})` : t("prod.pickFile")}
                <input
                  type="file"
                  className="hidden"
                  accept=".xlsx"
                  disabled={!runOk || !!busy}
                  onChange={(e) => {
                    const f = e.target.files?.[0] ?? null;
                    e.target.value = ""; // тот же файл после исправления можно выбрать снова
                    if (!f) return;
                    setFile(f);
                    setA(undefined);
                    void analyze(f);
                  }}
                />
              </label>
            </Field>
            <fieldset disabled={!!busy} className="space-y-3">
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("imp.source")} required>
                  {o.create_source ? (
                    <Input value={o.source} onChange={(e) => set({ source: e.target.value.toLowerCase().trim() })} placeholder="supplier_x" />
                  ) : (
                    <Select value={o.source} onChange={(e) => set({ source: e.target.value })}>
                      <option value="">{t("ui.choose")}</option>
                      {sources.data?.map((s) => (
                        <option key={s.code} value={s.code}>
                          {s.name} ({s.code})
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
                <Field label={t("prod.seller")} required>
                  {o.create_seller ? (
                    <Input value={o.seller} onChange={(e) => set({ seller: e.target.value.toLowerCase().trim() })} placeholder="seller-code" />
                  ) : (
                    <Select value={o.seller} onChange={(e) => set({ seller: e.target.value })}>
                      <option value="">{t("ui.choose")}</option>
                      {sellers.data?.map((s) => (
                        <option key={s.code} value={s.code}>
                          {s.name} ({s.code})
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
                {o.create_source ? (
                  <Field label={t("imp.sourceName")} hint={`${t("prod.sourceCode")}: ${t("prod.codeHint")}`}>
                    <Input value={o.source_name} onChange={(e) => set({ source_name: e.target.value })} />
                  </Field>
                ) : (
                  <span />
                )}
                {o.create_seller && (
                  <Field label={t("prod.sellerName")} required hint={`${t("prod.sellerCode")}: ${t("prod.codeHint")}`}>
                    <Input value={o.seller_name} onChange={(e) => set({ seller_name: e.target.value })} />
                  </Field>
                )}
              </div>
              <div className="flex flex-wrap gap-4">
                <Checkbox checked={o.create_source} onChange={(v) => set({ create_source: v, source: "", source_name: "" })}>
                  {t("imp.newSource")}
                </Checkbox>
                <Checkbox checked={o.create_seller} disabled={!write} onChange={(v) => set({ create_seller: v, seller: "", seller_name: "" })}>
                  {t("prod.newSeller")}
                </Checkbox>
              </div>
              <p className="text-[11px] text-slate-500">{t("prod.sellerHint")}</p>
              <ErrorBox error={sources.error ?? sellers.error} onRetry={() => { sources.reload(); sellers.reload(); }} />
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("prod.sheet")}>
                  <Select value={o.sheet} disabled={!a || reading} onChange={(e) => file && analyze(file, e.target.value)}>
                    {!a && <option value="">—</option>}
                    {a?.sheets.map((s) => (
                      <option key={s} value={s}>
                        {s}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label={t("prod.headerRow")}>
                  <Select value={o.header_row} disabled={!a || reading} onChange={(e) => file && analyze(file, o.sheet, Number(e.target.value))}>
                    {!a && <option value={0}>—</option>}
                    {a &&
                      Array.from({ length: Math.max(20, a.header_row) }, (_, i) => i + 1).map((n) => (
                        <option key={n} value={n}>
                          {n}
                        </option>
                      ))}
                  </Select>
                </Field>
                <Field label={t("prod.existing")}>
                  <Select value={o.on_existing} onChange={(e) => set({ on_existing: e.target.value as ProductOptions["on_existing"] })}>
                    <option value="update">{t("prod.existing.update")}</option>
                    <option value="skip">{t("prod.existing.skip")}</option>
                  </Select>
                </Field>
                <Field label={t("prod.duplicate")}>
                  <Select value={o.on_duplicate} onChange={(e) => set({ on_duplicate: e.target.value as ProductOptions["on_duplicate"] })}>
                    <option value="review">{t("prod.duplicate.review")}</option>
                    <option value="skip">{t("prod.duplicate.skip")}</option>
                  </Select>
                </Field>
                <Field label={t("prod.archived")}>
                  <Select value={o.archived} onChange={(e) => set({ archived: e.target.value as ProductOptions["archived"] })}>
                    <option value="archive">{t("prod.archived.archive")}</option>
                    <option value="skip">{t("prod.archived.skip")}</option>
                    <option value="draft">{t("prod.archived.draft")}</option>
                  </Select>
                </Field>
              </div>
              <div className="flex flex-wrap gap-4">
                <Checkbox checked={o.match} onChange={(v) => set({ match: v })}>
                  {t("prod.matchGroups")}
                </Checkbox>
                <Checkbox checked={o.overwrite_edited} disabled={!write} onChange={(v) => set({ overwrite_edited: v })}>
                  {t("prod.overwrite")}
                </Checkbox>
              </div>
              {o.overwrite_edited && <Notice tone="amber">{t("prod.overwriteWarn")}</Notice>}
            </fieldset>
            <div className="space-y-2 border-t border-slate-100 pt-3">
              {problems.length > 0 && (
                <ul className="list-disc pl-5 text-xs text-amber-800">
                  {problems.map((p) => (
                    <li key={p}>{p}</li>
                  ))}
                </ul>
              )}
              <div className="flex flex-wrap items-center gap-2">
                <Button disabled={!ready} loading={busy === "dry"} onClick={() => run(true)}>
                  <RefreshCw className="h-4 w-4" /> {t("imp.dry")}
                </Button>
                <Button variant="primary" disabled={!ready || !checked} loading={busy === "run"} onClick={() => setConfirm(true)}>
                  <Play className="h-4 w-4" /> {t("imp.run")}
                </Button>
              </div>
              {!checked && <p className="text-[11px] text-slate-500">{t("prod.needDry")}</p>}
            </div>
          </div>
        </Card>

        <Card>
          <CardHeader
            title={t("prod.mapping")}
            sub={a ? t("prod.structure", { r: a.rows, c: a.columns.length, d: a.actual_dimension }) : t("prod.mappingSub")}
            actions={
              a && (
                <Button size="sm" disabled={!!busy} onClick={() => set({ mapping: a.mapping })}>
                  {t("prod.auto")}
                </Button>
              )
            }
          />
          {reading && <Spinner text={t("prod.analyzing")} />}
          {!a && !reading && <Empty>{t("imp.noFile")}</Empty>}
          {a && (
            <div className="space-y-2">
              <div className="max-h-[560px] overflow-y-auto" data-testid="mapping">
                <Table head={[t("col.field"), t("col.column"), t("col.samples"), t("col.filled")]}>
                  {a.fields.map((f) => {
                    const c = a.columns.find((x) => x.index === o.mapping[f.key]);
                    return (
                      <tr key={f.key} data-field={f.key}>
                        <Td className="text-xs">
                          {f.labels[lang]}
                          {f.required && <span className="ml-0.5 text-rose-600">*</span>}{" "}
                          {f.restricted && (
                            <Badge tone="violet" title={t("prod.restrictedHint")}>
                              {t("prod.restricted")}
                            </Badge>
                          )}
                        </Td>
                        <Td>
                          <Select
                            aria-label={f.labels[lang]}
                            className="min-w-[180px] text-xs"
                            disabled={!!busy}
                            value={o.mapping[f.key] ?? ""}
                            onChange={(e) => set({ mapping: setColumn(o.mapping, f.key, e.target.value === "" ? null : Number(e.target.value)) })}
                          >
                            <option value="">{t("prod.notUsed")}</option>
                            {a.columns.map((x) => (
                              <option key={x.index} value={x.index}>
                                {x.letter}: {x.header || "—"}
                              </option>
                            ))}
                          </Select>
                        </Td>
                        <Td className="max-w-[220px] truncate text-xs text-slate-500">{c?.samples.join(" · ") || "—"}</Td>
                        <Td className="whitespace-nowrap text-xs tabular-nums">{c ? `${c.filled} / ${a.rows}` : "—"}</Td>
                      </tr>
                    );
                  })}
                </Table>
              </div>
              <div className="space-y-1 px-4 pb-3 text-[11px] text-slate-500">
                <p>{t("prod.mappingSub")}</p>
                <p>{t("prod.restrictedHint")}</p>
                {unused.length > 0 && (
                  <details>
                    <summary className="cursor-pointer">{t("prod.unmappedCols", { n: unused.length })}</summary>
                    {unused.map((c) => `${c.letter}: ${c.header}`).join("; ")}
                  </details>
                )}
              </div>
            </div>
          )}
        </Card>
      </div>

      {a && !res && (
        <Card>
          <CardHeader title={t("imp.preview")} sub={t("prod.previewSub")} />
          <Table head={[t("col.line"), ...shownFields.map((f) => f.labels[lang])]} empty={a.preview.length === 0}>
            {a.preview.map((r) => (
              <tr key={r.line}>
                <Td className="tabular-nums">{r.line}</Td>
                {shownFields.map((f) => (
                  <Td key={f.key} className="max-w-[220px] truncate text-xs">
                    {r.cells[o.mapping[f.key]] || "—"}
                  </Td>
                ))}
              </tr>
            ))}
          </Table>
        </Card>
      )}

      {err && <ErrorBox error={err.msg} detail={err.detail} />}
      {res && (
        <Card>
          <CardHeader
            title={
              <span className="flex items-center gap-2">
                {res.result.dry_run || err ? t("imp.result") : t("prod.done")}
                {res.result.dry_run && <Badge tone="sky">{t("imp.nothing")}</Badge>}
                <StatusBadge value={res.result.status} />
              </span>
            }
            sub={res.result.job_id ? `${t("imp.job")} #${res.result.job_id}` : undefined}
            actions={
              <Button size="sm" onClick={report} disabled={!!res.result.job_id && !can("import:read")}>
                <Download className="h-3.5 w-3.5" /> {t("prod.report")}
              </Button>
            }
          />
          <Outcome key={`${res.result.job_id}-${res.result.dry_run}-${res.result.duration_ms}`} res={res} fieldLabel={fieldLabel} />
        </Card>
      )}

      <Modal
        open={confirm}
        onClose={() => setConfirm(false)}
        title={t("prod.confirmTitle")}
        footer={
          <>
            <Button onClick={() => setConfirm(false)}>{t("ui.cancel")}</Button>
            <Button variant="primary" onClick={() => run(false)}>
              {t("imp.run")}
            </Button>
          </>
        }
      >
        {res && (
          <div className="space-y-2 text-sm">
            <p>{t("prod.confirmText", { i: res.result.inserted, u: res.result.updated, r: res.result.rejected, s: res.result.source, v: res.result.seller })}</p>
            <p className="text-slate-500">{t("prod.confirmNote")}</p>
            {o.overwrite_edited && <Notice tone="amber">{t("prod.overwriteWarn")}</Notice>}
          </div>
        )}
      </Modal>
    </>
  );
}

function Outcome({ res, fieldLabel }: { res: ProductResponse; fieldLabel: (k: string) => string }) {
  const t = useTr();
  const [tab, setTab] = useState<"rows" | "issues" | "groups">("rows");
  const [action, setAction] = useState("");
  const [code, setCode] = useState("");
  const [offset, setOffset] = useState(0);
  const codes = Object.entries(res.result.issue_codes ?? {}).sort((x, y) => y[1] - x[1]);
  const rows = (res.rows ?? []).filter((r) => (!action || r.action === action) && (!code || r.issues?.includes(code)));
  const issues = res.issues.filter((i) => !code || i.code === code);
  const total = tab === "rows" ? rows.length : issues.length;
  return (
    <div className="grid gap-4 p-4 xl:grid-cols-[minmax(240px,320px)_1fr]">
      <ImportStats s={res.result} />
      <div className="min-w-0 space-y-3">
        <Tabs
          value={tab}
          onChange={(v) => {
            setTab(v);
            setOffset(0);
          }}
          tabs={[
            { id: "rows", label: `${t("prod.tab.rows")} (${res.rows?.length ?? 0})` },
            { id: "issues", label: `${t("prod.tab.issues")} (${res.issues.length})` },
            { id: "groups", label: `${t("prod.tab.groups")} (${res.result.groups?.length ?? 0})` },
          ]}
        />
        {tab !== "groups" && (
          <div className="flex flex-wrap gap-2">
            {tab === "rows" && (
              <Select className="max-w-[200px]" aria-label={t("col.action")} value={action} onChange={(e) => { setAction(e.target.value); setOffset(0); }}>
                <option value="">{t("prod.allActions")}</option>
                {Object.keys(actionTone).map((k) => (
                  <option key={k} value={k}>
                    {t.maybe(`action.${k}`)}
                  </option>
                ))}
              </Select>
            )}
            <Select className="max-w-[320px]" aria-label={t("col.issues")} value={code} onChange={(e) => { setCode(e.target.value); setOffset(0); }}>
              <option value="">{t("prod.allIssues")}</option>
              {codes.map(([k, n]) => (
                <option key={k} value={k}>
                  {k} ({n})
                </option>
              ))}
            </Select>
          </div>
        )}
        {tab === "rows" && (
          <Table
            head={[t("col.line"), t("col.name"), t("col.action"), t("col.status"), t("col.article"), t("col.group"), t("col.category"), t("col.price"), t("col.issues")]}
            empty={rows.length === 0}
          >
            {rows.slice(offset, offset + PAGE).map((r) => (
              <tr key={r.line}>
                <Td className="tabular-nums">{r.line}</Td>
                <Td className="min-w-[200px] text-xs" title={r.uuid}>
                  {r.name || "—"}
                </Td>
                <Td>
                  <Badge tone={actionTone[r.action as keyof typeof actionTone] ?? "slate"}>{t.maybe(`action.${r.action}`) ?? r.action}</Badge>
                </Td>
                <Td>{r.status ? <StatusBadge value={r.status} /> : "—"}</Td>
                <Td className="text-xs">{r.article || "—"}</Td>
                <Td className="text-xs">{r.group || "—"}</Td>
                <Td className="text-xs">{r.category || <span className="text-amber-700">{t("prod.manual")}</span>}</Td>
                <Td className="whitespace-nowrap text-xs tabular-nums">{r.price ? `${r.price} ${r.currency}` : "—"}</Td>
                <Td>
                  <div className="flex flex-wrap gap-1">
                    {(r.issues ?? []).map((c, i) => (
                      <Badge key={i} tone={r.action === "error" ? "red" : "amber"}>
                        {c}
                      </Badge>
                    ))}
                  </div>
                </Td>
              </tr>
            ))}
          </Table>
        )}
        {tab === "issues" && <IssueTable issues={issues.slice(offset, offset + PAGE)} fieldLabel={fieldLabel} />}
        {tab !== "groups" && <Pagination total={total} limit={PAGE} offset={offset} onChange={setOffset} />}
        {tab === "groups" && <Groups source={res.result.source} initial={res.result.groups ?? []} imported={!res.result.dry_run} />}
      </div>
    </div>
  );
}

/** Группы поставщика и подтверждённые для них категории. Сопоставление возможно после импорта, когда группы уже в базе. */
function Groups({ source, initial, imported }: { source: string; initial: GroupStat[]; imported: boolean }) {
  const { can, lang } = useSettings();
  const t = useTr();
  const [groups, setGroups] = useState(initial);
  const [pick, setPick] = useState<GroupStat>();
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const act = async (fn: () => Promise<string>) => {
    setBusy(true);
    setErr(undefined);
    setMsg("");
    try {
      setMsg(await fn());
    } catch (e) {
      setErr({ msg: errorMessage(e, lang), detail: errorDetail(e) });
    } finally {
      setBusy(false);
    }
  };
  const map = (g: GroupStat, n: CategoryNode) =>
    act(async () => {
      await api.post("/admin/external-categories/map", { source, external_code: g.external_code, category_id: n.id, mapping_type: "exact", replace: g.category_id != null });
      setGroups((x) => x.map((y) => (y.external_code === g.external_code ? { ...y, category_id: n.id, category: n.name } : y)));
      return t("prod.mapped", { c: `${g.external_code} → ${n.name}` });
    });
  const classify = () =>
    act(async () => t("prod.classified", { n: (await api.post<{ moved: number }>(`/admin/sources/${encodeURIComponent(source)}/products/classify`)).data.moved }));
  return (
    <div className="space-y-3">
      <Notice>{t("prod.groupsNote")}</Notice>
      {err && <ErrorBox error={err.msg} detail={err.detail} />}
      {msg && <Notice tone="green">{msg}</Notice>}
      <Table head={[t("col.group"), t("col.products"), t("col.category"), ""]} empty={groups.length === 0}>
        {groups.map((g) => (
          <tr key={g.external_code}>
            <Td>{g.external_code ? <Code>{g.external_code}</Code> : t("prod.noGroup")}</Td>
            <Td className="tabular-nums">{g.products}</Td>
            <Td className="text-xs">{g.category || <span className="text-amber-700">{t("prod.manual")}</span>}</Td>
            <Td className="text-right">
              {imported && g.external_code && (
                <Button size="sm" disabled={busy || !can("mapping:confirm")} onClick={() => setPick(g)}>
                  {t(g.category_id == null ? "prod.map" : "prod.remap")}
                </Button>
              )}
            </Td>
          </tr>
        ))}
      </Table>
      {imported && (
        <Button variant="primary" loading={busy} disabled={!can("import:run") || !groups.some((g) => g.category_id != null)} onClick={classify}>
          {t("prod.classify")}
        </Button>
      )}
      <CategoryPicker key={pick?.external_code} open={!!pick} title={pick?.external_code} onClose={() => setPick(undefined)} onPick={(n) => pick && map(pick, n)} />
    </div>
  );
}
