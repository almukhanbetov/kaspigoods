# KASPIGOODS — архитектура

> STAGE 01. Схема данных: [DATABASE_SCHEMA.md](DATABASE_SCHEMA.md). ER: [ER_DIAGRAM.md](ER_DIAGRAM.md). Kaspi API: [KASPI_API_INTEGRATION.md](KASPI_API_INTEGRATION.md).

## 1. Цель и границы

KASPIGOODS — самостоятельная база товарного каталога, структурно аналогичная каталогу Kaspi Магазина: иерархия категорий, динамические характеристики по категориям, карточки товаров, отделённые от предложений продавцов, и движок импорта.

**В области этапа:** БД, классификатор, характеристики, карточка товара, импорт, REST API только для чтения, административный API импорта.
**Вне области:** frontend, корзина, оплата, заказы, запись в Kaspi.

## 2. Ключевые принципы

1. **Происхождение у каждого факта.** Каждая строка знает свой `data_source_id`. Демо-данные относятся к источнику с `is_demo = true` и никогда не выдаются за данные Kaspi.
2. **Не выдумывать.** Отсутствующие в источнике связи, родители категорий, переводы и единицы измерения остаются пустыми и попадают в отчёт покрытия. Производные значения (например, имя характеристики, разобранное из кода) помечаются флагом `is_derived`.
3. **Схема без DDL на новую характеристику.** Гибрид: реляционное ядро + типизированный EAV + JSONB для исходных payload.
4. **Целостность в БД, удобство в Go.** Всё, что можно выразить декларативно (тип значения, принадлежность опции, уникальность, циклы), проверяет PostgreSQL. Go-валидатор дублирует проверки, чтобы давать понятные ошибки и работать в режиме dry-run.
5. **Идемпотентность.** Повторный запуск импорта с теми же данными не меняет БД: стабильные внешние ключи, `UPSERT ... WHERE IS DISTINCT FROM`, дедупликация по `sha256`.
6. **Только законные источники.** Официальный API с токеном, авторизованные выгрузки, файлы с правами. Без парсинга сайта и обхода ограничений.

## 3. Контекст системы

```mermaid
flowchart LR
  KASPI[(Kaspi Shop API<br/>GET classification)]
  FILES[[JSON / XML / CSV / XLSX<br/>выгрузки поставщиков]]
  subgraph KASPIGOODS
    IMP[cmd/importer<br/>Catalog Import Engine]
    API[cmd/api<br/>Gin REST API]
    PG[(PostgreSQL 17)]
  end
  ADMIN([Администратор])
  CLIENT([Клиенты API])

  KASPI -- X-Auth-Token, rate limit --> IMP
  FILES --> IMP
  IMP -- pgx CopyFrom / UPSERT --> PG
  API -- pgxpool --> PG
  CLIENT -- GET /api/v1/* --> API
  ADMIN -- Bearer admin-token<br/>/api/v1/admin/* --> API
  API -- ставит import_jobs --> PG
  IMP -- забирает import_jobs --> PG
```

Два бинарника используют общие пакеты `internal/*` (модульный монолит):

- **`cmd/api`** — HTTP-сервер. Публичные endpoints только читают данные. Административные endpoints создают задания импорта (строки в `import_jobs`), подтверждают сопоставления категорий и показывают ошибки.
- **`cmd/importer`** — выполняет задания. Запускается как CLI (`importer run --source kaspi_api --stages categories,attributes --dry-run`) или как воркер, который забирает `import_jobs` через `SELECT ... FOR UPDATE SKIP LOCKED`. Долгий импорт не блокирует API, и его можно масштабировать отдельно.

## 4. Структура кода

```text
cmd/api/                    main: конфиг, pgxpool, роутер Gin, graceful shutdown
cmd/importer/               main: CLI (run, resume, status, coverage) и режим воркера
internal/config/            чтение env (caarlos0/env), проверка; секреты только из env
internal/domain/            сущности и value objects: Category, Attribute, DataType, Product, Offer, ...
internal/catalog/           доменная логика без HTTP и SQL:
                              tree (перемещение, проверка цикла), attributes (наследование),
                              values (парсинг и нормализация, единицы), validation (правила публикации)
internal/repository/        pgx/v5: SQL-запросы, batch/copy, транзакции (TxManager), курсоры
internal/service/           сценарии: CategoryService, ProductService, SearchService, ImportAdminService
internal/handler/           Gin: DTO, валидация запросов, middleware (auth, request-id, rate limit), ошибки RFC 7807
internal/importer/          Import Engine: pipeline, stages, sources, staging, checkpoint, retry, dry-run
  source/                     адаптеры: kaspi, json, xml, csv, xlsx (единый интерфейс Source)
  stage/                      11 стадий в порядке ТЗ §8
internal/integrations/kaspi/ HTTP-клиент: только GET, rate limiter, retry, маскирование токена, fixtures
migrations/                 Goose SQL (встраиваются через embed)
seeds/                      демо-данные (источник demo)
tests/                      интеграционные тесты (testcontainers-go, Postgres 17), e2e API, нагрузочные
scripts/                    explain.sh, coverage.sh, bench, генератор синтетических данных
docs/                       документация
data/raw/, data/processed/  входные файлы и fixtures (в .gitignore, кроме fixtures)
```

Зависимости только сверху вниз: `handler → service → (catalog, repository) → domain`. `importer` использует `catalog` (валидация и нормализация) и `repository`. `domain` ни от чего не зависит.

### Библиотеки

| Задача | Выбор | Причина |
|---|---|---|
| HTTP | `gin-gonic/gin` | по ТЗ |
| БД | `jackc/pgx/v5`, `pgxpool` | по ТЗ; `CopyFrom`, `SendBatch`, нативные типы (`numeric`, `numrange`, массивы) |
| Миграции | `pressly/goose/v3` | по ТЗ; SQL-миграции, `embed` |
| Конфиг | `caarlos0/env` | только переменные окружения |
| Логи | `log/slog` (JSON) | стандартная библиотека |
| Rate limit | `golang.org/x/time/rate` | token bucket для Kaspi API |
| XLSX | `xuri/excelize/v2` | потоковое чтение (`Rows()`) больших файлов |
| XML / CSV | `encoding/xml` (потоковый `Decoder.Token`), `encoding/csv` | без загрузки файла целиком в память |
| Decimal | `shopspring/decimal` ↔ `pgtype.Numeric` | без float для денег и чисел |
| OpenAPI | `docs/openapi.yaml` (spec-first, OpenAPI 3.1) + Swagger UI на `/swagger` | один контракт для документации и тестов |
| Тесты | `testcontainers-go`, `stretchr/testify` | реальный PostgreSQL 17 в тестах |

## 5. Модель данных — ключевые решения

Подробно — в [DATABASE_SCHEMA.md](DATABASE_SCHEMA.md).

| Решение | Суть |
|---|---|
| Дерево категорий | `parent_id` как источник истины + `category_closure`, которую ведут триггеры. Цикл запрещён триггером, гонки исключает advisory lock. Recursive CTE — эталон для проверки closure. |
| Плоский классификатор Kaspi | Каждая Kaspi-категория становится внутренней конечной категорией (1:1, `exact`, `confirmed`) под служебным узлом «Неразмещённые категории Kaspi» (`placement_status = unplaced`). Перенос в дерево — только по подтверждённому сопоставлению, с записью `evidence` и аудитом. |
| Typed EAV | `product_attribute_values`: отдельная колонка на каждый тип. Составные FK гарантируют, что тип значения совпадает с типом характеристики и что опция принадлежит характеристике. `value_numeric_base` позволяет фильтровать по значениям в разных единицах. |
| Наследование характеристик | Характеристика, заданная у предка, действует на потомков (`applies_to_descendants`). Потомок может переопределить её или исключить (`is_excluded`). Действующий набор — представление `category_effective_attributes`. |
| Карточка ≠ предложение | `products → product_variants ← seller_products → offers → offer_prices / stock_items / offer_delivery`. У каждого товара есть вариант по умолчанию, поэтому предложение всегда ссылается на конкретный вариант. |
| Поиск и фильтры | `product_search_documents`: одна строка на товар с массивами `category_ids` (включая предков) и `option_ids`, `tsvector`, ценой. GIN-индексы. Источник истины — EAV, документ пересобирается после изменения карточки или предложений. |
| Языки | Поиск: `russian` для ru; для kk — `simple` + `pg_trgm` (готовой конфигурации казахского в PostgreSQL нет); для en — `english`. |

## 6. Catalog Import Engine

```mermaid
flowchart TB
  SRC[Source adapter<br/>kaspi / json / xml / csv / xlsx] -->|stream records| RAW[raw_import_records<br/>payload + sha256]
  RAW -->|новый или изменённый| MAP[Mapper<br/>внешний формат → domain]
  RAW -->|sha256 не изменился| SKIP[unchanged]
  MAP --> VAL[Validator<br/>internal/catalog]
  VAL -->|ошибка| ERR[import_errors]
  VAL -->|ok| STG[staging: temp table через CopyFrom]
  STG --> UPS[UPSERT ... ON CONFLICT<br/>WHERE IS DISTINCT FROM]
  UPS --> EXT[external_identifiers]
  UPS --> CP[sync_checkpoints]
  UPS --> AUD[catalog_audit_logs]
```

| Свойство | Механизм |
|---|---|
| Порядок | 11 стадий из ТЗ §8. Каждая стадия зависит только от предыдущих. Можно запустить одну стадию: `--stages`. |
| Пакетность | Пакеты по N записей (по умолчанию 1000), каждый пакет — отдельная транзакция и строка `import_batches`. |
| Идемпотентность | Ключ `(data_source_id, entity_type, external_id)` в `external_identifiers` → внутренний `id`. Повторный импорт обновляет ту же строку. |
| Дедупликация | Неизменённый payload (`sha256`) не обрабатывается повторно. Товары: GTIN (уникальный `gtin14`), затем бренд + MPN, затем код источника. Конфликты пишутся в `import_errors` (`DUPLICATE_CANDIDATE`), без автоматического слияния. |
| Возобновление | `sync_checkpoints.cursor` (например, последний обработанный код категории) обновляется в той же транзакции, что и данные пакета. `importer resume <job_id>`. |
| Повторы | Сетевые ошибки и 429/5xx: экспоненциальная задержка с jitter, учёт `Retry-After`, до K попыток (`import_batches.attempt`). 400/401/403/404: без повтора, ошибка в журнал. |
| Лимит запросов | Token bucket, `KASPI_RPS` (по умолчанию 1), `KASPI_CONCURRENCY` (по умолчанию 1). |
| Dry-run | Каждый пакет выполняется по полному пути (валидация, staging, UPSERT, триггеры БД), затем его транзакция откатывается (`ROLLBACK`). Ссылки последующих стадий на ещё не созданные сущности (например, товар на новую категорию) разрешаются по набору внешних ключей, который собирается в памяти по ходу dry-run. В `import_jobs.stats` и `import_errors` остаётся отчёт: сколько строк было бы вставлено, обновлено или отклонено. Одной гигантской транзакции нет. |
| Полнота | После стадии фиксируется `source_volume_snapshots` (например, «API вернул 1 234 категории»). Каталог считается полным только при совпадении `loaded = expected` и отсутствии ошибок `fatal`. |
| Удаления в источнике | Сущность, которой нет в полной выгрузке, получает `is_present_in_source = false`. Физически ничего не удаляется. |

## 7. REST API

Публичные (только GET): все endpoints из ТЗ §9, `/health` (liveness) и `/health/ready` (проверка БД).

Административные (`/api/v1/admin/*`, роль `admin` или `importer`):

| Endpoint | Назначение |
|---|---|
| `POST /admin/import/jobs` | создать задание (источник, стадии, dry-run) — локальная операция, в Kaspi не пишет |
| `GET /admin/import/jobs`, `GET /admin/import/jobs/:id` | статус, статистика |
| `GET /admin/import/jobs/:id/errors` | журнал ошибок с курсорной пагинацией |
| `POST /admin/import/jobs/:id/cancel`, `POST /admin/import/jobs/:id/resume` | управление |
| `GET /admin/category-mappings?status=proposed` | очередь сопоставлений |
| `POST /admin/category-mappings/:id/confirm` и `/reject` | подтверждение с evidence |
| `GET /admin/coverage` | отчёт о полноте каталога |

Соглашения:

- Пагинация по курсору: `?limit=50&cursor=<opaque base64 {sort_key, id}>`, ответ `{items, next_cursor}`. OFFSET не используется.
- Язык ответа: `?lang=ru|kk|en` или `Accept-Language`. Если перевода нет, отдаётся `ru`, а поле `"lang"` сообщает, какой язык фактически отдан.
- Ошибки в формате RFC 7807 (`application/problem+json`).
- Фильтры: `GET /products?category_id=..&brand_id=..&f[<attr_id>]=<opt1>,<opt2>&r[<attr_id>]=10..20&price=..`.
- N+1 исключён: характеристики, переводы и медиа загружаются одним запросом на страницу (`WHERE product_id = ANY($1)`).

## 8. Безопасность

- Секреты (`KASPI_API_TOKEN`, `DATABASE_URL`, `ADMIN_BOOTSTRAP_TOKEN`) хранятся только в env. `.env` добавлен в `.gitignore`, в репозитории лежит `.env.example` без значений.
- Токен Kaspi маскируется в логах и `request_meta`. Kaspi-клиент технически умеет только GET.
- Административные токены хранятся в `api_clients` только как SHA-256. Сравнение выполняется за постоянное время, есть срок действия и отзыв.
- В приложении две роли PostgreSQL: `kaspigoods_api` (SELECT, плюс INSERT в `import_jobs`) и `kaspigoods_importer` (DML). Миграции выполняет отдельный владелец схемы.
- Публичный API: ограничение частоты запросов по IP, лимиты `limit ≤ 200`, таймауты запросов (`statement_timeout`).

## 9. Конфигурация (env)

```text
DATABASE_URL, DB_MAX_CONNS, DB_MIN_CONNS, DB_STATEMENT_TIMEOUT
HTTP_ADDR, HTTP_READ_TIMEOUT, HTTP_WRITE_TIMEOUT, LOG_LEVEL
KASPI_API_BASE_URL=https://kaspi.kz, KASPI_API_TOKEN, KASPI_RPS=1, KASPI_CONCURRENCY=1,
KASPI_MAX_RETRIES=5, KASPI_MODE=api|fixtures
IMPORT_BATCH_SIZE=1000, IMPORT_WORKER_POLL_INTERVAL
ADMIN_BOOTSTRAP_TOKEN   # создаёт первого admin-клиента при старте, если таблица пуста
```

## 10. Наблюдаемость и эксплуатация

- JSON-логи `slog` с `request_id` и `import_job_id`.
- `pg_stat_statements` включён в docker-compose. `scripts/explain.sh` прогоняет эталонные запросы через `EXPLAIN (ANALYZE, BUFFERS)` и сохраняет планы в `docs/perf/`.
- Ключевые метрики (лог или `/metrics` в будущем): длительность стадий, записей в секунду, ошибок по кодам, HTTP-статусы Kaspi.

## 11. Архитектурные решения (ADR, кратко)

| # | Решение | Альтернатива | Почему так |
|---|---|---|---|
| 1 | Модульный монолит, 2 бинарника | Микросервисы | Один домен и одна БД. Микросервисы добавили бы сложность без выгоды на этом этапе. |
| 2 | Typed EAV + JSONB | Только JSONB на товаре | В JSONB нельзя задать FK на опции и ограничения типа; статистика планировщика по JSONB слабая. JSONB остаётся для raw-данных и неформализованных атрибутов. |
| 3 | Closure table + parent_id | ltree / nested sets | Closure: O(1) запрос поддерева и предков индексом, вставка и перенос дешёвые (дерево меняется редко). ltree неудобен при переименовании slug, nested sets дороги при вставке. |
| 4 | text + CHECK вместо ENUM | PG ENUM | Значения проще добавлять и удалять миграцией. |
| 5 | Вариант по умолчанию у каждого товара | Предложение ссылается на товар или вариант | Одна модель предложений без условных NULL. |
| 6 | Денормализованный `product_search_documents` | Elasticsearch / OpenSearch | В рамках этапа хватает PostgreSQL (GIN + FTS + trgm). Внешний поисковый движок можно добавить позже, тот же документ станет его источником. |
| 7 | Импорт как задания в БД | Очередь (Kafka/RabbitMQ) | Меньше инфраструктуры. `SKIP LOCKED` даёт надёжную очередь, а состояние и checkpoint и так хранятся в БД. |
