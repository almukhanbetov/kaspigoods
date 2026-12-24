# KASPIGOODS — витрина и интерфейс управления каталогом

Next.js (App Router) + TypeScript + Tailwind + Axios + Lucide. Все данные приходят из API KASPIGOODS
(`/api/v1`), в коде нет списков товаров или категорий.

| Часть | Адреса |
|---|---|
| Публичная витрина | `/`, `/catalog`, `/catalog/[slug]`, `/product/[slug]`, `/search`, `/brands`, `/brand/[slug]` |
| Интерфейс управления | `/admin` и разделы `/admin/...` |

## Запуск

```bash
make up                       # PostgreSQL 17 (данные сохраняются)
make api HTTP_ADDR=127.0.0.1:18088   # API (переменная make важнее значения из .env)
make ui-install               # один раз
make ui-build && make ui-start       # http://127.0.0.1:3001
# или режим разработки:
make ui-dev
```

Next проксирует `/api/v1/*` и `/health*` на `BACKEND_URL` (по умолчанию `http://127.0.0.1:18088`, см. `.env.example`).
Браузер обращается только к адресу frontend, поэтому CORS не нужен.

## Доступ на запись

Витрине токен не нужен: она читает только публичные endpoint'ы и показывает только опубликованные товары.
Чтение публичное (`API_PUBLIC_READ=true`). Для записи нужен токен с правами `catalog:write` и других:

```bash
make ui-token        # токен показывается один раз
```

Вставьте токен в **/admin/settings → Токен API**. Он хранится только в `localStorage` этого браузера и уходит
в заголовке `Authorization: Bearer`. Отозвать токен: `go run ./cmd/importer clients revoke ...`.

## Структура

- `src/app/(store)/*` — страницы витрины; `src/app/admin/*` — страницы управления (по одной на пункт меню);
- `src/components/store/` — шапка витрины, дерево категорий, фильтры, список и карточки товаров;
- `src/components/` — оболочка управления, дерево категорий, редактор товара, формы;
- `src/lib/store.ts` — клиент публичного API (без токена), типы, словарь ru/kk/en, параметры фильтров в URL;
- `src/lib/` — клиент API, типы ответов, разбор файлов для предпросмотра, преобразование значений характеристик.

## Тесты

```bash
make ui-test                                   # unit (node --test)
KG_UI_TOKEN=<токен admin> make ui-e2e          # браузер (playwright-core + системный Chrome):
                                               # tests/e2e/ui.e2e.mjs — управление, store.e2e.mjs — витрина
```

e2e-тесты создают товар-образец `DEMO-UI-E2E-<время>` в демо-источнике `demo`, с пометкой demo.
