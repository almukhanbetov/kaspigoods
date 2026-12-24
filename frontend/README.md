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

Витрине вход не нужен: она читает только публичные endpoint'ы и показывает только опубликованные товары.

В **/admin** входят по логину и паролю на странице **/admin/login**. Учётную запись создаёт команда; пароль она
спрашивает в терминале:

```bash
make migrate-up                                       # миграция 00019
make admin-create LOGIN=ivanova NAME="Иванова А."     # роль admin; другие: ROLE=operator, ROLE=viewer
```

Сессия хранится в HttpOnly-cookie. В `localStorage` лежат только язык и город. API-токены (`make ui-token`) остаются для
интеграций и тестов, в интерфейсе они не вводятся. Подробнее — `docs/STAGE06_ADMIN_AUTHENTICATION_REPORT.md`.

## Структура

- `src/app/(store)/*` — страницы витрины; `src/app/admin/*` — страницы управления (по одной на пункт меню);
- `src/components/store/` — шапка витрины, дерево категорий, фильтры, список и карточки товаров;
- `src/components/` — оболочка управления, дерево категорий, редактор товара, формы;
- `src/lib/store.ts` — клиент публичного API (без входа), типы, словарь ru/kk/en, параметры фильтров в URL;
- `src/lib/` — клиент API, типы ответов, разбор файлов для предпросмотра, преобразование значений характеристик.

## Тесты

```bash
make ui-test                                   # unit (node --test)
KG_UI_LOGIN=… KG_UI_PASSWORD=… KG_UI_TOKEN=<API-токен admin> make ui-e2e
                                               # браузер (playwright-core + системный Chrome):
                                               # ui — управление, store — витрина, auth — вход (KG_E2E_AUTH=1),
                                               # product-import — импорт (KG_E2E_PRODUCT_IMPORT=1)
```

Тесты `auth` и `product-import` меняют данные, их запускают только на копии БД; условия описаны в начале файлов.
`ui.e2e.mjs` создаёт товар-образец `DEMO-UI-E2E-<время>` в демо-источнике `demo`, с пометкой demo.
