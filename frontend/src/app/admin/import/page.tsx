"use client";

import { FileUp, Play, RefreshCw } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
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
} from "@/components/ui";
import { api, errorDetail, errorMessage, type Page } from "@/lib/api";
import { fmtDate } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import { detectFormat, parseCSV, summarizeJSON, type PreviewFormat } from "@/lib/preview";
import type { DataSource, ImportJob, Issue, JobDetail } from "@/lib/types";

type Kind = "categories" | "attributes";

interface ImportResponse {
  result: Record<string, unknown>;
  issues_sample: Issue[];
  error?: string;
}

const statKeys: [string, string][] = [
  ["read", "Прочитано"],
  ["total", "Всего"],
  ["accepted", "Принято"],
  ["inserted", "Добавлено"],
  ["updated", "Обновлено"],
  ["unchanged", "Без изменений"],
  ["rejected", "Отклонено"],
  ["errors", "Ошибок"],
  ["warnings", "Предупреждений"],
  ["proposals", "Предложений сопоставления"],
  ["marked_absent", "Отсутствуют в источнике"],
  ["values", "Значений"],
  ["bindings", "Привязок"],
  ["units_resolved", "Единиц распознано"],
  ["duration_ms", "Время, мс"],
];

function Stats({ s }: { s: Record<string, unknown> }) {
  const items = statKeys.filter(([k]) => typeof s[k] === "number").map(([k, l]) => [l, <span key={k} className="tabular-nums">{(s[k] as number).toLocaleString("ru-RU")}</span>] as [string, React.ReactNode]);
  return items.length ? <KV items={items} /> : <pre className="text-xs">{JSON.stringify(s, null, 2)}</pre>;
}

function Issues({ issues }: { issues: Issue[] }) {
  if (!issues?.length) return <Empty>Ошибок и предупреждений нет</Empty>;
  return (
    <Table head={["Уровень", "Код", "Сообщение", "Запись", "Строка"]}>
      {issues.map((i, n) => (
        <tr key={n}>
          <Td>
            <Badge tone={i.severity === "warning" ? "amber" : "red"}>{i.severity}</Badge>
          </Td>
          <Td>
            <Code>{i.code}</Code>
          </Td>
          <Td className="text-xs">{i.message}</Td>
          <Td className="font-mono text-[11px]">{i.external_code || "—"}</Td>
          <Td className="tabular-nums">{i.line || "—"}</Td>
        </tr>
      ))}
    </Table>
  );
}

export default function ImportPage() {
  const { can } = useSettings();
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
  const sources = useLoad(() => api.get<{ items: DataSource[] }>("/data-sources").then((r) => r.data.items), []);
  const history = useLoad(
    () => (can("import:read") ? api.get<Page<ImportJob>>("/admin/import-jobs", { params: { limit: 20, offset } }).then((r) => r.data) : Promise.resolve(undefined)),
    [offset, can("import:read"), res],
  );
  const job = useLoad(() => (jobId ? api.get<JobDetail>(`/admin/import-jobs/${jobId}`).then((r) => r.data) : Promise.resolve(undefined)), [jobId]);
  const detected: PreviewFormat = file ? detectFormat(file.name) : "unknown";
  const effFmt = fmt || detected;

  useEffect(() => {
    setPreview(null);
    if (!file) return;
    if (effFmt === "xlsx") {
      setPreview(<Notice>XLSX разбирается на backend: запустите проверку (dry-run), чтобы увидеть количество записей и ошибки без записи в базу.</Notice>);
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
                Разделитель «{p.delimiter === "\t" ? "TAB" : p.delimiter}», колонок {h?.length ?? 0}, показаны первые {rows.length} строк
                {p.truncated ? " (файл длиннее)" : ""}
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
                    ["Структура", <Code key="k">{s.kind}</Code>],
                    ["Элементов", s.count ?? "—"],
                    ["Поля", <span key="f" className="text-xs">{s.keys?.join(", ") || "—"}</span>],
                  ]}
                />
                {s.sample && <pre className="max-h-64 overflow-auto rounded bg-slate-50 p-2 text-[11px]">{JSON.stringify(s.sample, null, 2)}</pre>}
              </div>
            ) : (
              <ErrorBox error={`JSON не разобран: ${s.error}`} />
            ),
          );
        } else {
          setPreview(<pre className="max-h-64 overflow-auto rounded bg-slate-50 p-2 text-[11px]">{text.split("\n").slice(0, 40).join("\n")}</pre>);
        }
      })
      .catch((e) => setPreview(<ErrorBox error={errorMessage(e)} />));
  }, [file, effFmt]);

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
      setErr({ msg: errorMessage(e), detail: errorDetail(e) });
    } finally {
      setBusy("");
    }
  };

  const formats = kind === "categories" ? ["json", "csv", "xml", "xlsx"] : ["json", "csv", "xlsx"];
  const runOk = can("import:run");

  return (
    <div className="space-y-4">
      <PageHeader title="Импорт" sub="Загрузка классификаторов категорий и характеристик из JSON, CSV, XML и XLSX; предварительный просмотр, проверка без записи (dry-run), история" />
      {!runOk && (
        <Notice tone="amber">
          Запуск импорта требует токена с правом <Code>import:run</Code> — <Link href="/admin/settings" className="underline">Настройки</Link>.
        </Notice>
      )}
      <div className="grid gap-4 xl:grid-cols-2">
        <Card>
          <CardHeader title="Файл и параметры" />
          <div className="space-y-3 p-4">
            <div className="grid grid-cols-2 gap-3">
              <Field label="Что импортируем">
                <Select value={kind} onChange={(e) => setKind(e.target.value as Kind)}>
                  <option value="categories">Дерево категорий</option>
                  <option value="attributes">Характеристики категорий</option>
                </Select>
              </Field>
              <Field label="Формат" hint={file ? `по расширению: ${detected}` : undefined}>
                <Select value={fmt} onChange={(e) => setFmt(e.target.value)}>
                  <option value="">Определить по расширению</option>
                  {formats.map((f) => (
                    <option key={f} value={f}>
                      {f.toUpperCase()}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Field label="Файл" group>
              <label className="flex cursor-pointer items-center gap-2 rounded-md border border-dashed border-slate-300 px-3 py-3 text-sm text-slate-600 hover:border-sky-400 hover:bg-sky-50">
                <FileUp className="h-4 w-4" />
                {file ? `${file.name} (${(file.size / 1024).toFixed(1)} КБ)` : "Выберите файл JSON, CSV, XML или XLSX"}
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
              <Field label="Источник данных" required>
                {newSource ? (
                  <Input value={source} onChange={(e) => setSource(e.target.value.toLowerCase())} placeholder="supplier_x" />
                ) : (
                  <Select value={source} onChange={(e) => setSource(e.target.value)}>
                    <option value="">— выберите —</option>
                    {sources.data
                      ?.filter((s) => s.kind !== "system" && s.kind !== "official_api")
                      .map((s) => (
                        <option key={s.code} value={s.code}>
                          {s.code}
                          {s.is_demo ? " (демо)" : ""}
                        </option>
                      ))}
                  </Select>
                )}
              </Field>
              <Field label="Язык названий в файле">
                <Select value={locale} onChange={(e) => setLocale(e.target.value)}>
                  <option value="ru">ru</option>
                  <option value="kk">kk</option>
                  <option value="en">en</option>
                </Select>
              </Field>
            </div>
            <Checkbox checked={newSource} onChange={(v) => { setNewSource(v); setSource(""); }}>
              Новый источник
            </Checkbox>
            {newSource && (
              <div className="grid grid-cols-2 gap-3">
                <Field label="Название источника">
                  <Input value={sourceName} onChange={(e) => setSourceName(e.target.value)} />
                </Field>
                <div className="pt-6">
                  <Checkbox checked={demo} onChange={setDemo}>
                    Демонстрационные данные
                  </Checkbox>
                </div>
              </div>
            )}
            {kind === "attributes" && (
              <Field label="Классификатор категорий в файле" hint="Источник кодов категорий, к которым привязаны характеристики (по умолчанию — сам источник)">
                <Select value={categorySource} onChange={(e) => setCategorySource(e.target.value)}>
                  <option value="">— тот же источник —</option>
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
                Автосопоставление
              </Checkbox>
              <Checkbox checked={opt.adopt} onChange={(v) => setOpt({ ...opt, adopt: v })}>
                Принять несопоставленные
              </Checkbox>
              {kind === "attributes" && (
                <Checkbox checked={opt.bind} onChange={(v) => setOpt({ ...opt, bind: v })}>
                  Привязать к категориям
                </Checkbox>
              )}
              <Checkbox checked={opt.full} onChange={(v) => setOpt({ ...opt, full: v })}>
                Полная выгрузка (отметить отсутствующие)
              </Checkbox>
              <Checkbox checked={opt.strict} onChange={(v) => setOpt({ ...opt, strict: v })}>
                Строго (ошибка — отмена)
              </Checkbox>
            </div>
            <div className="flex flex-wrap gap-2 border-t border-slate-100 pt-3">
              <Button variant="secondary" disabled={!file || !source || !runOk} loading={busy === "dry"} onClick={() => run(true)}>
                <RefreshCw className="h-4 w-4" /> Проверить (dry-run)
              </Button>
              <Button variant="primary" disabled={!file || !source || !runOk} loading={busy === "run"} onClick={() => run(false)}>
                <Play className="h-4 w-4" /> Импортировать
              </Button>
            </div>
          </div>
        </Card>
        <Card>
          <CardHeader title="Предварительный просмотр" sub="Разбор в браузере, до отправки на сервер" />
          <div className="p-4">{preview ?? <Empty>Выберите файл</Empty>}</div>
        </Card>
      </div>

      {(res || err) && (
        <Card>
          <CardHeader
            title={
              <span className="flex items-center gap-2">
                Результат {res?.result?.dry_run ? <Badge tone="sky">dry-run: в базу ничего не записано</Badge> : null}
                {typeof res?.result?.status === "string" && <StatusBadge value={res.result.status as string} />}
              </span>
            }
            sub={res?.result?.job_id ? `Задание импорта #${res.result.job_id}` : undefined}
          />
          {err && <ErrorBox error={err.msg} detail={err.detail} />}
          {res && (
            <div className="grid gap-4 p-4 xl:grid-cols-[minmax(240px,320px)_1fr]">
              <Stats s={res.result} />
              <Issues issues={res.issues_sample} />
            </div>
          )}
        </Card>
      )}

      <Card>
        <CardHeader title="История импорта" />
        {!can("import:read") ? (
          <Empty>Нужен токен с правом import:read</Empty>
        ) : (
          <>
            <ErrorBox error={history.error} onRetry={history.reload} />
            {history.loading && !history.data && <Spinner />}
            {history.data && (
              <>
                <Table head={["#", "Источник", "Тип", "Режим", "Статус", "Прочитано", "Ошибки", "Запустил", "Начало", "Конец"]} empty={history.data.items.length === 0}>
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
                      <Td>{j.is_dry_run ? <Badge tone="sky">dry-run</Badge> : <Badge>запись</Badge>}</Td>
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
          <CardHeader title={`Задание импорта #${jobId}`} actions={<Button size="sm" variant="ghost" onClick={() => setJobId(null)}>Закрыть</Button>} />
          <ErrorBox error={job.error} />
          {job.loading && !job.data && <Spinner />}
          {job.data && (
            <div className="grid gap-4 p-4 xl:grid-cols-[minmax(240px,320px)_1fr]">
              <div className="space-y-2">
                <KV
                  items={[
                    ["Источник", <Code key="s">{job.data.source}</Code>],
                    ["Тип", job.data.job_type],
                    ["Статус", <StatusBadge key="st" value={job.data.status} />],
                    ["Ошибка", job.data.error_message ?? "—"],
                  ]}
                />
                <Stats s={job.data.stats} />
              </div>
              <Issues issues={job.data.issues} />
            </div>
          )}
        </Card>
      )}
    </div>
  );
}
