# STAGE 01 — отчёт: архитектура и ER-диаграмма

Дата: 2026-12-23. Статус: **готово, ожидает подтверждения перед STAGE 02.**

## 1. Исходное состояние

- Директория проекта была пустой: нет кода, нет git-репозитория.
- Окружение: Go 1.25.0, Docker 29.5, клиент psql.
- Изучены 3 страницы официальной документации Kaspi API (q3216, q3217, q3218). Все доступны без входа, обновлены 12.06.2024.
- Токен Kaspi (`X-Auth-Token`) **не предоставлен**. Реальные данные Kaspi не загружались.

## 2. Результаты этапа

| Документ | Содержание |
|---|---|
| [ARCHITECTURE.md](ARCHITECTURE.md) | принципы, контекст, структура кода, библиотеки, Import Engine, API, безопасность, ADR |
| [DATABASE_SCHEMA.md](DATABASE_SCHEMA.md) | 51 таблица с полями, типами, PK/FK/UNIQUE/CHECK, индексами; триггеры и функции целостности; наследование; масштабирование |
| [ER_DIAGRAM.md](ER_DIAGRAM.md) | обзор и 5 доменных Mermaid ER-диаграмм со всеми таблицами, PK и FK |
| [KASPI_API_INTEGRATION.md](KASPI_API_INTEGRATION.md) | разбор трёх endpoints, ограничения API и их следствия для схемы |

`DATA_DICTIONARY.md`, `CATALOG_IMPORT.md` и `DATA_COVERAGE_REPORT.md` будут подготовлены на этапах, где появляются их данные (STAGE 02, 07, 10).

## 3. Главные выводы из документации Kaspi (влияют на схему)

1. **Классификатор плоский.** API отдаёт `code + title` без родителя. Иерархию из API получить нельзя. Kaspi-категории станут конечными узлами со статусом `unplaced`, а размещение в дереве требует подтверждённого сопоставления.
2. **У характеристик нет названия, единиц и группы**: только `code, type, multiValued, mandatory`. Группа и имя закодированы в `code` транслитом. Их разбор будет помечен как производный (`is_derived`).
3. **Названия только на русском.** kk/en из API недоступны.
4. **Типы Kaspi:** `boolean, enum, string, number`. Наши 8 типов — надмножество. `number` → `decimal` (без подтверждения не сужаем до `integer`).
5. **Значения характеристик названы «рекомендацией»**: неизвестно, закрыт ли список (`options_policy = 'recommended'`).
6. **Товары эти API не отдают.** Полный ассортимент Kaspi через авторизованный API классификатора недоступен. Товары появятся только из собственных и авторизованных источников.
7. Лимиты и коды ошибок не документированы. Отсюда консервативный rate limit по умолчанию и остановка при 401/403.

## 4. Таблицы: состав

| Домен | Таблицы | Кол-во |
|---|---|---|
| Справочники и источники | languages*, data_sources | 2 |
| Классификатор | categories, category_translations, category_closure, category_external_mappings, attribute_groups, attributes, attribute_translations, category_attributes, attribute_options, attribute_option_translations, units, unit_conversions | 12 |
| Бренды и производители | brands, brand_translations, manufacturers, countries, brand_categories | 5 |
| Каталог | products, product_translations, product_categories, product_variants, product_identifiers, product_barcodes, product_attribute_values, variant_attribute_values, product_media, product_documents, product_relations, product_search_documents* | 12 |
| Коммерция | sellers, seller_products, offers, offer_prices, price_history, warehouses, stock_items, regions, cities, delivery_methods, offer_delivery | 11 |
| Импорт, аудит, доступ | data_sources (см. выше), external_identifiers, import_jobs, import_batches, import_errors, sync_checkpoints, raw_import_records, catalog_audit_logs, source_volume_snapshots*, api_clients* | 9 |
| **Итого** | 47 по ТЗ + 4 дополнительные (*) | **51** |

Обоснование дополнительных таблиц — в DATABASE_SCHEMA.md, §8.

## 5. Как выполнены требования ТЗ §5–§7 на уровне схемы

| Требование | Решение |
|---|---|
| Новая характеристика без DDL | строки в `attributes` / `category_attributes` / `attribute_options` |
| Тип значения = тип характеристики | составной FK `(attribute_id, data_type)` + CHECK |
| Допустимые enum | FK `(option_id, attribute_id)` + ограничение опции категорией |
| Характеристика соответствует категории | set-based триггер по `category_effective_attributes` |
| Обязательные перед публикацией | `validate_product()` в триггере смены статуса на `published` |
| Единичные и множественные | `is_multiple` + уникальные индексы + триггер |
| Числовые диапазоны | `validation_rules` (min, max, step, ...) — SQL-функция и Go-валидатор |
| Наследование от родителей | closure + `applies_to_descendants` / `is_excluded`, ближайший предок побеждает |
| Неограниченная глубина, без циклов | `parent_id` + closure, триггер против циклов + advisory lock |
| Карточка отделена от предложений | products → variants ← seller_products → offers → prices / stock / delivery |
| GTIN/EAN/UPC | `product_barcodes` с нормализацией в GTIN-14 и уникальностью |
| Медиа с правами | `license_type`, `rights_confirmed` (наружу отдаются только подтверждённые) |
| Деньги / время / ID | NUMERIC(14,2) / TIMESTAMPTZ / BIGINT |

## 6. План реализации

| Этап | Результат | Критерий приёмки |
|---|---|---|
| **02** PostgreSQL, Docker, миграции | `docker-compose.yml` (postgres:17, api, importer), Dockerfile (multi-stage, distroless), Makefile, `.env.example`, go.mod, структура директорий из §12. Goose-миграции: таблицы, индексы, триггеры (closure, циклы, updated_at, price_history), функции валидации, роли БД. `DATA_DICTIONARY.md`. | `make up && make migrate` на чистой машине; `goose down`/`up` обратимы; тесты триггеров (цикл отклоняется, closure = CTE). |
| **03** Классификатор Kaspi | Kaspi-клиент (только GET, rate limit, retry, маскирование токена, fixtures). Стадии `categories`, `category_tree`. Очередь сопоставлений и admin-endpoint подтверждения. | Импорт из fixtures идемпотентен (2-й прогон: 0 изменений); `source_volume_snapshots` записан; без токена команда понятно сообщает, что делать. |
| **04** Характеристики | Стадии `attribute_groups`, `attributes`: отображение типов Kaspi, разбор кода (`is_derived`), checkpoint по категориям. | Прерванный импорт возобновляется с последней категории; ни одна характеристика не потеряна и не задублирована. |
| **05** Значения | Стадия `attribute_options` (`options_policy`, опции в рамках категории), `units`. | Ошибки по отдельным атрибутам не останавливают весь импорт и попадают в `import_errors`. |
| **06** Карточка товара | Сервисы и репозитории карточки, варианты, EAV-запись/чтение, валидатор публикации, `product_search_documents`. Seeds по 11 демо-типам + сценарий «новая категория без изменения DDL». | Публикация без обязательной характеристики отклоняется; тест новой категории проходит без миграции. |
| **07** Import Engine | Источники JSON/XML/CSV/XLSX, стадии 7–11, staging + CopyFrom + UPSERT, dry-run, retry, дедупликация. `CATALOG_IMPORT.md`. | Импорт 1 млн синтетических товаров; повторный прогон без изменений; dry-run не меняет БД. |
| **08** API и поиск | Все endpoints §9, admin API с ролями, курсорная пагинация, фильтры, FTS + trgm, OpenAPI 3.1 + Swagger UI. | Контрактные тесты по `openapi.yaml`; нет N+1 (число SQL-запросов на страницу фиксировано). |
| **09** Тесты и производительность | Генератор 10–20 млн товаров / 200–300 млн значений; `EXPLAIN (ANALYZE, BUFFERS)` эталонных запросов; решение о партиционировании EAV. | p95 фильтрации по категории + 3 характеристикам < 200 мс на целевом объёме (цель уточняется по железу). |
| **10** Аудит | `DATA_COVERAGE_REPORT.md` (ТЗ §14), `catalog_check_closure()`, проверки дубликатов и сирот, финальный аудит индексов. | Отчёт разделяет реальные, демонстрационные и недоступные данные; процент покрытия считается только относительно подтверждённого объёма. |

## 7. Статус данных (на текущий момент)

| Категория данных | Статус |
|---|---|
| Реально получено из Kaspi | **ничего** (токена нет) |
| Демонстрационные | пока нет (seeds — STAGE 06, источник `demo`) |
| Недоступно через изученные API | иерархия категорий, названия на kk/en, названия и единицы характеристик, товары Kaspi, предложения других продавцов |

## 8. Вопросы, которые нужно решить до или во время STAGE 02–03

1. **Токен Kaspi.** Есть ли кабинет продавца и токен? Без него STAGE 03–05 выполняются на fixtures, а на реальный API переключение делается одной переменной `KASPI_API_TOKEN`.
2. **Источник верхних уровней дерева** («Строительство и ремонт → Электрика → …»). Kaspi API их не даёт. Варианты: (a) курируемое дерево, которое создаёт оператор (источник `manual`), а Kaspi-категории привязываются к нему через подтверждение; (b) таксономия авторизованного поставщика. Без решения Kaspi-категории останутся в узле «Неразмещённые».
3. **Переводы kk/en.** Допустим ли машинный перевод с флагом `is_machine_translated`, или только ручной и полученный от источника?
4. **Административная авторизация.** Предложены токены в `api_clients` (SHA-256, роли). Нужен ли вместо этого JWT/OIDC от внешнего провайдера?
5. **Дополнительные таблицы** (`languages`, `product_search_documents`, `source_volume_snapshots`, `api_clients`) — подтвердить.
