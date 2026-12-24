"use client";

import { Download, FileUp, Play, RefreshCw } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { ImportStats, IssueTable } from "@/components/import-parts";
import { ProductImport } from "@/components/product-import";
import { ProductReviews } from "@/components/product-reviews";
import { useSettings } from "@/components/settings";
import {
  Badge,
  Button,
  Card,
  CardHeader,
  Checkbox,
  Code,
  DemoBadge,
  Empty,
  ErrorBox,
  Field,
  Input,
  KV,
  Notice,
  PageHeader,
  Pagination,
  Select,
  Spinner,
  StatusBadge,
  Table,
  Td,
  UiLang,
  useTr,
} from "@/components/ui";
import { api, errorDetail, errorMessage, type Page } from "@/lib/api";
import { downloadFile } from "@/lib/download";
import { fmtDate } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import { detectFormat, parseCSV, summarizeJSON, type PreviewFormat } from "@/lib/preview";
import type { DataSource, ImportJob, Issue, JobDetail } from "@/lib/types";

type Kind = "categories" | "attributes" | "products";

interface ImportResponse {
  result: Record<string, unknown>;
  issues_sample: Issue[];
  error?: string;
}

export default function ImportPage() {
  const { lang } = useSettings();
  return (
    <UiLang lang={lang}>
      <ImportView />
    </UiLang>
  );
}

function ImportView() {
  const { can, lang } = useSettings();
  const t = useTr();
  const [productRuns, setProductRuns] = useState(0);
  const [kind, setKind] = useState<Kind>("categories");
  const [file, setFile] = useState<File | null>(null);
  const [fmt, setFmt] = useState<string>("");
  const [preview, setPreview] = useState<React.ReactNode>(null);
  const [source, setSource] = useState("");
  const [newSource, setNewSource] = useState(false);
  const [sourceName, setSourceName] = useState("");
  const [demo, setDemo] = useState(false);
  const [opt, setOpt] = useState({ match: true, adopt: false, full: false, strict: false, bind: false });
  const [categorySource, setCategorySource] = useState("");
  const [locale, setLocale] = useState("ru");
  const [busy, setBusy] = useState<"" | "dry" | "run">("");
  const [res, setRes] = useState<ImportResponse>();
  const [err, setErr] = useState<{ msg: string; detail?: string }>();
  const [offset, setOffset] = useState(0);
  const [jobId, setJobId] = useState<number | null>(null);
  const [jobErr, setJobErr] = useState<string>();
  const sources = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => r.data.items), []);
  const history = useLoad(
    () => (can("import:read") ? api.get<Page<ImportJob>>("/admin/import-jobs", { params: { limit: 20, offset } }).then((r) => r.data) : Promise.resolve(undefined)),
    [offset, can("import:read"), res, productRuns],
  );
  const job = useLoad(() => (jobId ? api.get<JobDetail>(`/admin/import-jobs/${jobId}`).then((r) => r.data) : Promise.resolve(undefined)), [jobId, lang]);
  const detected: PreviewFormat = file ? detectFormat(file.name) : "unknown";
  const effFmt = fmt || detected;

  useEffect(() => {
    setPreview(null);
    if (!file) return;
    if (effFmt === "xlsx") {
      setPreview(<Notice>{t("imp.xlsxNotice")}</Notice>);
      return;
    }
    file
      .slice(0, 2_000_000)
      .text()
      .then((text) => {
        if (effFmt === "csv") {
          const p = parseCSV(text, 21);
          const [h, ...rows] = p.rows;
          setPreview(
            <div>
              <div className="mb-1 text-xs text-slate-500">
                {t("imp.csvInfo", { d: p.delimiter === "\t" ? "TAB" : p.delimiter, c: h?.length ?? 0, r: rows.length })}
                {p.truncated ? ` ${t("imp.longer")}` : ""}
              </div>
              <Table head={h ?? []}>
                {rows.map((r, i) => (
                  <tr key={i}>
                    {r.map((c, j) => (
                      <Td key={j} className="max-w-[220px] truncate text-xs">
                        {c}
                      </Td>
                    ))}
                  </tr>
                ))}
              </Table>
            </div>,
          );
        } else if (effFmt === "json") {
          const s = summarizeJSON(text);
          setPreview(
            s.ok ? (
              <div className="space-y-2 text-sm">
                <KV
                  items={[
                    [t("imp.structure"), <Code key="k">{s.kind}</Code>],
                    [t("imp.items"), s.count ?? "—"],
                    [t("imp.fields"), <span key="f" className="text-xs">{s.keys?.join(", ") || "—"}</span>],
                  ]}
                />
                {s.sample && <pre className="max-h-64 overflow-auto rounded bg-slate-50 p-2 text-[11px]">{JSON.stringify(s.sample, null, 2)}</pre>}
              </div>
            ) : (
              <ErrorBox error={`${t("imp.badJson")}: ${s.error}`} />
            ),
          );
        } else {
          setPreview(<pre className="max-h-64 overflow-auto rounded bg-slate-50 p-2 text-[11px]">{text.split("\n").slice(0, 40).join("\n")}</pre>);
        }
      })
      .catch((e) => setPreview(<ErrorBox error={errorMessage(e, lang)} />));
  }, [file, effFmt, t, lang]);

  const run = async (dry: boolean) => {
    if (!file || !source) return;
    setBusy(dry ? "dry" : "run");
    setErr(undefined);
    setRes(undefined);
    const fd = new FormData();
    fd.append("file", file);
    fd.append("source", source);
    if (fmt) fd.append("format", fmt);
    fd.append("locale", locale);
    fd.append("dry_run", String(dry));
    fd.append("match", String(opt.match));
    fd.append("adopt", String(opt.adopt));
    fd.append("full", String(opt.full));
    fd.append("strict", String(opt.strict));
    if (newSource) {
      fd.append("create_source", "true");
      fd.append("source_name", sourceName || source);
      fd.append("demo", String(demo));
    }
    if (kind === "attributes") {
      fd.append("bind", String(opt.bind));
      if (categorySource) fd.append("category_source", categorySource);
    }
    try {
      const r = await api.post<ImportResponse>(`/admin/imports/${kind}`, fd, { timeout: 600_000 });
      setRes(r.data);
    } catch (e) {
      const data = (e as { response?: { data?: ImportResponse } }).response?.data;
      if (data?.result) setRes(data);
      setErr({ msg: errorMessage(e, lang), detail: errorDetail(e) });
    } finally {
      setBusy("");
    }
  };

  const formats = kind === "categories" ? ["json", "csv", "xml", "xlsx"] : ["json", "csv", "xlsx"];
  const runOk = can("import:run");

  const kindField = (
    <Field label={t("imp.kind")}>
      <Select
        value={kind}
        onChange={(e) => {
          setKind(e.target.value as Kind);
          setRes(undefined);
          setErr(undefined);
        }}
      >
        <option value="categories">{t("imp.kind.categories")}</option>
        <option value="attributes">{t("imp.kind.attributes")}</option>
        <option value="products">{t("imp.kind.products")}</option>
      </Select>
    </Field>
  );

  return (
    <div className="space-y-4">
      <PageHeader title={t("imp.title")} sub={t("imp.sub")} />
      {!runOk && (
        <Notice tone="amber">
          {t("imp.needRun")} <Code>import:run</Code> — <Link href="/admin/settings" className="underline">{t("imp.settings")}</Link>.
        </Notice>
      )}
      {kind === "products" && (
        <>
          <ProductImport kindField={kindField} onDone={() => setProductRuns((n) => n + 1)} />
          {can("import:read") && <ProductReviews version={productRuns} />}
        </>
      )}
      {kind !== "products" && (<div className="grid gap-4 xl:grid-cols-2">
        <Card>
          <CardHeader title={t("imp.params")} />
          <div className="space-y-3 p-4">
            <div className="grid grid-cols-2 gap-3">
              {kindField}
              <Field label={t("imp.format")} hint={file ? `${t("imp.byExt")}: ${detected}` : undefined}>
                <Select value={fmt} onChange={(e) => setFmt(e.target.value)}>
                  <option value="">{t("imp.detect")}</option>
                  {formats.map((f) => (
                    <option key={f} value={f}>
                      {f.toUpperCase()}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Field label={t("imp.file")} group>
              <label className="flex cursor-pointer items-center gap-2 rounded-md border border-dashed border-slate-300 px-3 py-3 text-sm text-slate-600 hover:border-sky-400 hover:bg-sky-50">
                <FileUp className="h-4 w-4" />
                {file ? `${file.name} (${(file.size / 1024).toFixed(1)} ${t("imp.kb")})` : t("imp.pickFile")}
                <input
                  type="file"
                  className="hidden"
                  accept=".json,.csv,.tsv,.txt,.xml,.xlsx"
                  onChange={(e) => {
                    setFile(e.target.files?.[0] ?? null);
                    setRes(undefined);
                    setErr(undefined);
                  }}
                />
              </label>
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label={t("imp.source")} required>
                {newSource ? (
                  <Input value={source} onChange={(e) => setSource(e.target.value.toLowerCase())} placeholder="supplier_x" />
                ) : (
                  <Select value={source} onChange={(e) => setSource(e.target.value)}>
                    <option value="">{t("ui.choose")}</option>
                    {sources.data
                      ?.filter((s) => s.kind !== "system" && s.kind !== "official_api")
                      .map((s) => (
                        <option key={s.code} value={s.code}>
                          {s.code}
                          {s.is_demo ? ` (${t("ui.demo")})` : ""}
                        </option>
                      ))}
                  </Select>
                )}
              </Field>
              <Field label={t("imp.locale")}>
                <Select value={locale} onChange={(e) => setLocale(e.target.value)}>
                  <option value="ru">ru</option>
                  <option value="kk">kk</option>
                  <option value="en">en</option>
                </Select>
              </Field>
            </div>
            <Checkbox checked={newSource} onChange={(v) => { setNewSource(v); setSource(""); }}>
              {t("imp.newSource")}
            </Checkbox>
            {newSource && (
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("imp.sourceName")}>
                  <Input value={sourceName} onChange={(e) => setSourceName(e.target.value)} />
                </Field>
                <div className="pt-6">
                  <Checkbox checked={demo} onChange={setDemo}>
                    {t("imp.demo")}
                  </Checkbox>
                </div>
              </div>
            )}
            {kind === "attributes" && (
              <Field label={t("imp.catSource")} hint={t("imp.catSourceHint")}>
                <Select value={categorySource} onChange={(e) => setCategorySource(e.target.value)}>
                  <option value="">{t("imp.sameSource")}</option>
                  {sources.data
                    ?.filter((s) => s.counts.external_categories > 0)
                    .map((s) => (
                      <option key={s.code} value={s.code}>
                        {s.code}
                      </option>
                    ))}
                </Select>
              </Field>
            )}
            <div className="flex flex-wrap gap-4">
              <Checkbox checked={opt.match} onChange={(v) => setOpt({ ...opt, match: v })}>
                {t("imp.match")}
              </Checkbox>
              <Checkbox checked={opt.adopt} onChange={(v) => setOpt({ ...opt, adopt: v })}>
                {t("imp.adopt")}
              </Checkbox>
              {kind === "attributes" && (
                <Checkbox checked={opt.bind} onChange={(v) => setOpt({ ...opt, bind: v })}>
                  {t("imp.bind")}
                </Checkbox>
              )}
              <Checkbox checked={opt.full} onChange={(v) => setOpt({ ...opt, full: v })}>
                {t("imp.full")}
              </Checkbox>
              <Checkbox checked={opt.strict} onChange={(v) => setOpt({ ...opt, strict: v })}>
                {t("imp.strict")}
              </Checkbox>
            </div>
            <div className="flex flex-wrap gap-2 border-t border-slate-100 pt-3">
              <Button variant="secondary" disabled={!file || !source || !runOk} loading={busy === "dry"} onClick={() => run(true)}>
                <RefreshCw className="h-4 w-4" /> {t("imp.dry")}
              </Button>
              <Button variant="primary" disabled={!file || !source || !runOk} loading={busy === "run"} onClick={() => run(false)}>
                <Play className="h-4 w-4" /> {t("imp.run")}
              </Button>
            </div>
          </div>
        </Card>
        <Card>
          <CardHeader title={t("imp.preview")} sub={t("imp.previewSub")} />
          <div className="p-4">{preview ?? <Empty>{t("imp.noFile")}</Empty>}</div>
        </Card>
      </div>)}

      {kind !== "products" && (res || err) && (
        <Card>
          <CardHeader
            title={
              <span className="flex items-center gap-2">
                {t("imp.result")} {res?.result?.dry_run ? <Badge tone="sky">{t("imp.nothing")}</Badge> : null}
                {typeof res?.result?.status === "string" && <StatusBadge value={res.result.status as string} />}
              </span>
            }
            sub={res?.result?.job_id ? `${t("imp.job")} #${res.result.job_id}` : undefined}
          />
          {err && <ErrorBox error={err.msg} detail={err.detail} />}
          {res && (
            <div className="grid gap-4 p-4 xl:grid-cols-[minmax(240px,320px)_1fr]">
              <ImportStats s={res.result} />
              <IssueTable issues={res.issues_sample} />
            </div>
          )}
        </Card>
      )}

      <Card>
        <CardHeader title={t("imp.history")} />
        {!can("import:read") ? (
          <Empty>{t("imp.needRead")}</Empty>
        ) : (
          <>
            <ErrorBox error={history.error} onRetry={history.reload} />
            {history.loading && !history.data && <Spinner />}
            {history.data && (
              <>
                <Table head={["#", t("col.source"), t("col.type"), t("col.mode"), t("col.status"), t("stat.read"), t("col.errors"), t("col.by"), t("col.start"), t("col.end")]} empty={history.data.items.length === 0}>
                  {history.data.items.map((j) => (
                    <tr key={j.id} className={`cursor-pointer hover:bg-slate-50 ${jobId === j.id ? "bg-sky-50" : ""}`} onClick={() => setJobId(j.id)}>
                      <Td className="tabular-nums">{j.id}</Td>
                      <Td>
                        <Code>{j.source}</Code> <DemoBadge demo={j.source_is_demo} />
                      </Td>
                      <Td className="text-xs">
                        {j.job_type}
                        {typeof j.params?.stage === "string" && <div className="text-slate-400">{j.params.stage as string}</div>}
                      </Td>
                      <Td>{j.is_dry_run ? <Badge tone="sky">dry-run</Badge> : <Badge>{t("imp.write")}</Badge>}</Td>
                      <Td>
                        <StatusBadge value={j.status} />
                      </Td>
                      <Td className="tabular-nums">{(j.stats?.read as number | undefined) ?? (j.stats?.total as number | undefined) ?? "—"}</Td>
                      <Td className="tabular-nums">
                        <span className={j.errors ? "text-rose-700" : ""}>{j.errors}</span>
                        {j.warnings > 0 && <span className="text-amber-700"> / {j.warnings}</span>}
                      </Td>
                      <Td className="text-xs">{j.triggered_by}</Td>
                      <Td className="whitespace-nowrap text-xs">{fmtDate(j.started_at ?? j.created_at)}</Td>
                      <Td className="whitespace-nowrap text-xs">{fmtDate(j.finished_at)}</Td>
                    </tr>
                  ))}
                </Table>
                <Pagination total={history.data.total} limit={20} offset={offset} onChange={setOffset} />
              </>
            )}
          </>
        )}
      </Card>

      {jobId && (
        <Card>
          <CardHeader title={`${t("imp.job")} #${jobId}`} actions={<Button size="sm" variant="ghost" onClick={() => setJobId(null)}>{t("ui.close")}</Button>} />
          <ErrorBox error={job.error ?? jobErr} />
          {job.loading && !job.data && <Spinner />}
          {job.data && (
            <div className="grid gap-4 p-4 xl:grid-cols-[minmax(240px,320px)_1fr]">
              <div className="space-y-2">
                <KV
                  items={[
                    [t("col.source"), <Code key="s">{job.data.source}</Code>],
                    [t("col.type"), job.data.job_type],
                    [t("col.status"), <StatusBadge key="st" value={job.data.status} />],
                    [t("col.error"), job.data.error_message ?? "—"],
                  ]}
                />
                <ImportStats s={job.data.stats} />
              </div>
              <div className="min-w-0 space-y-2">
                {job.data.job_type === "product_xlsx" && job.data.issues.length > 0 && (
                  <div className="flex justify-end">
                    <Button size="sm" onClick={() => downloadFile(`/admin/import-jobs/${jobId}/report.csv`, `import-${jobId}-report.csv`).catch((e) => setJobErr(errorMessage(e, lang)))}>
                      <Download className="h-3.5 w-3.5" /> {t("prod.report")}
                    </Button>
                  </div>
                )}
                <IssueTable issues={job.data.issues} />
                {job.data.issues.length >= 200 && job.data.job_type === "product_xlsx" && (
                  <p className="text-xs text-slate-500">{t("imp.shown", { n: job.data.issues.length, t: Number(job.data.stats.errors ?? 0) + Number(job.data.stats.warnings ?? 0) })}</p>
                )}
              </div>
            </div>
          )}
        </Card>
      )}
    </div>
  );
}
