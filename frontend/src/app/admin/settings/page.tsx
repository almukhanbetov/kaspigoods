"use client";

import { LogOut } from "lucide-react";
import { useState } from "react";
import { useSettings, type Principal } from "@/components/settings";
import { Badge, Button, Card, CardHeader, Code, ErrorBox, Field, Input, KV, Notice, PageHeader, Spinner, Table, Td, UiLang } from "@/components/ui";
import { api, errorMessage, type Lang } from "@/lib/api";
import { fmtDate } from "@/lib/format";
import { useLoad } from "@/lib/hooks";
import { translator } from "@/lib/i18n";

interface SessionInfo {
  id: number;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
  ip: string | null;
  user_agent: string | null;
  current: boolean;
}

export default function SettingsPage() {
  const { me, lang, setLang } = useSettings();
  const t = translator(lang);
  return (
    <UiLang lang={lang}>
      <div className="max-w-4xl space-y-4">
        <PageHeader title={t("set.title")} sub={t("set.sub")} />
        <Card>
          <CardHeader title={t("set.account")} />
          <div className="p-4">
            {me && (
              <KV
                items={[
                  [t("login.login"), <Code key="l">{me.login}</Code>],
                  [t("set.name"), me.name],
                  [t("set.role"), <Badge key="r" tone="green">{t.maybe(`role.${me.role}`) ?? me.role}</Badge>],
                  [t("set.permissions"), <span key="p" className="text-xs">{me.permissions.join(", ")}</span>],
                  [t("set.until"), fmtDate(me.expires_at)],
                ]}
              />
            )}
          </div>
        </Card>
        <PasswordCard />
        <SessionsCard />
        <Card>
          <CardHeader title={t("set.lang")} sub={t("set.langSub")} />
          <div className="flex gap-2 p-4">
            {(["ru", "kk", "en"] as Lang[]).map((l) => (
              <Button key={l} variant={lang === l ? "primary" : "secondary"} onClick={() => setLang(l)}>
                {l === "ru" ? "Русский" : l === "kk" ? "Қазақша" : "English"}
              </Button>
            ))}
          </div>
        </Card>
      </div>
    </UiLang>
  );
}

function PasswordCard() {
  const { lang, me, accept } = useSettings();
  const t = translator(lang);
  const [f, setF] = useState({ current: "", next: "", repeat: "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [ok, setOk] = useState(false);
  const mismatch = f.repeat !== "" && f.next !== f.repeat;
  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    setOk(false);
    try {
      accept((await api.post<Principal>("/auth/password", { current_password: f.current, new_password: f.next })).data);
      setF({ current: "", next: "", repeat: "" });
      setOk(true);
    } catch (x) {
      setErr(errorMessage(x, lang));
    } finally {
      setBusy(false);
    }
  };
  const input = (k: keyof typeof f, label: string, auto: string) => (
    <Field label={label}>
      <Input type="password" name={k} autoComplete={auto} maxLength={256} value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} />
    </Field>
  );
  return (
    <Card>
      <CardHeader title={t("set.password")} sub={t("set.passwordSub")} />
      <form method="post" onSubmit={save} className="space-y-3 p-4">
        <input type="text" name="username" autoComplete="username" value={me?.login ?? ""} readOnly hidden />
        <div className="grid gap-3 sm:grid-cols-3">
          {input("current", t("set.current"), "current-password")}
          {input("next", t("set.new"), "new-password")}
          {input("repeat", t("set.repeat"), "new-password")}
        </div>
        <p className="text-xs text-slate-500">{t("set.policy")}</p>
        {mismatch && <p className="text-xs text-rose-700">{t("set.mismatch")}</p>}
        <ErrorBox error={err} />
        {ok && <Notice tone="green">{t("set.passwordDone")}</Notice>}
        <Button type="submit" variant="primary" loading={busy} disabled={!f.current || !f.next || f.next !== f.repeat}>
          {t("set.change")}
        </Button>
      </form>
    </Card>
  );
}

function SessionsCard() {
  const { lang, me } = useSettings();
  const t = translator(lang);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const q = useLoad(() => api.get<{ items: SessionInfo[] }>("/auth/sessions").then((r) => r.data.items), [me?.csrf_token]);
  const end = async (path: string) => {
    setBusy(true);
    setErr("");
    try {
      await api.delete(path);
      q.reload();
    } catch (e) {
      setErr(errorMessage(e, lang));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card>
      <CardHeader
        title={t("set.sessions")}
        sub={t("set.sessionsSub")}
        actions={
          <Button size="sm" variant="danger" disabled={busy || !q.data || q.data.length < 2} onClick={() => end("/auth/sessions")}>
            <LogOut className="h-3.5 w-3.5" /> {t("set.endOthers")}
          </Button>
        }
      />
      <ErrorBox error={err || q.error} onRetry={q.reload} />
      {q.loading && !q.data && <Spinner />}
      {q.data && (
        <Table head={[t("set.device"), "IP", t("set.started"), t("set.lastSeen"), ""]}>
          {q.data.map((s) => (
            <tr key={s.id}>
              <Td className="max-w-[320px] truncate text-xs" title={s.user_agent ?? ""}>
                {s.current && <Badge tone="green">{t("set.thisDevice")}</Badge>} {s.user_agent ?? "—"}
              </Td>
              <Td className="text-xs">{s.ip ?? "—"}</Td>
              <Td className="whitespace-nowrap text-xs">{fmtDate(s.created_at)}</Td>
              <Td className="whitespace-nowrap text-xs">{fmtDate(s.last_seen_at)}</Td>
              <Td className="text-right">
                {!s.current && (
                  <Button size="sm" disabled={busy} onClick={() => end(`/auth/sessions/${s.id}`)}>
                    {t("set.end")}
                  </Button>
                )}
              </Td>
            </tr>
          ))}
        </Table>
      )}
    </Card>
  );
}
