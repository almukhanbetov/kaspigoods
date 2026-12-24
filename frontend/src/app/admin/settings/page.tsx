"use client";

import { KeyRound } from "lucide-react";
import { useState } from "react";
import { useSettings } from "@/components/settings";
import { Badge, Button, Card, CardHeader, Code, Field, Input, KV, Notice, PageHeader } from "@/components/ui";
import type { Lang } from "@/lib/api";

export default function SettingsPage() {
  const { token, setToken, me, meError, lang, setLang, refreshMe } = useSettings();
  const [t, setT] = useState(token);
  return (
    <div className="max-w-3xl space-y-4">
      <PageHeader title="Настройки" sub="Доступ к административному API и язык данных" />
      <Card>
        <CardHeader title="Токен администратора" sub="Изменение данных идёт через защищённые endpoints /api/v1/admin (Bearer-токен с правами роли)" />
        <div className="space-y-3 p-4">
          <Notice>
            Токен хранится только в этом браузере (localStorage) и передаётся в заголовке <Code>Authorization: Bearer</Code>. Выпуск токена:{" "}
            <Code>go run ./cmd/importer clients create --name ui-operator --role admin</Code>. Без токена интерфейс работает в режиме просмотра.
          </Notice>
          <Field label="API-токен">
            <Input type="password" autoComplete="off" value={t} onChange={(e) => setT(e.target.value)} placeholder="kg_…" />
          </Field>
          <div className="flex gap-2">
            <Button variant="primary" onClick={() => setToken(t)}>
              <KeyRound className="h-4 w-4" /> Сохранить и проверить
            </Button>
            <Button
              onClick={() => {
                setT("");
                setToken("");
              }}
            >
              Удалить токен
            </Button>
            <Button variant="ghost" onClick={refreshMe}>
              Проверить снова
            </Button>
          </div>
          {me && (
            <KV
              items={[
                ["Клиент", me.name],
                ["Роль", <Badge tone="green">{me.role}</Badge>],
                ["Права", <span className="text-xs">{me.permissions.join(", ")}</span>],
              ]}
            />
          )}
          {meError && <Notice tone="amber">{meError}</Notice>}
        </div>
      </Card>
      <Card>
        <CardHeader title="Язык данных" sub="Названия категорий, характеристик и значений показываются на выбранном языке (если перевода нет — ru)" />
        <div className="flex gap-2 p-4">
          {(["ru", "kk", "en"] as Lang[]).map((l) => (
            <Button key={l} variant={lang === l ? "primary" : "secondary"} onClick={() => setLang(l)}>
              {l === "ru" ? "Русский" : l === "kk" ? "Қазақша" : "English"}
            </Button>
          ))}
        </div>
      </Card>
      <Card>
        <CardHeader title="Подключение" />
        <div className="p-4 text-sm">
          <KV
            items={[
              ["API", <Code>/api/v1 → BACKEND_URL (по умолчанию http://127.0.0.1:18088)</Code>],
              ["Проверка", <Code>/health/ready</Code>],
            ]}
          />
        </div>
      </Card>
    </div>
  );
}
