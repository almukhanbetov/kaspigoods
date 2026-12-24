# Интеграция с API Kaspi Магазина (классификатор)

> Статус: **STAGE 01 — результаты анализа документации**. Реализация клиента — STAGE 03–05.
> Источник: официальные страницы guide.kaspi.kz (обновлены 12.06.2024), прочитаны 2026-12-23:
> - https://guide.kaspi.kz/partner/ru/shop/api/goods/q3216 — список категорий
> - https://guide.kaspi.kz/partner/ru/shop/api/goods/q3217 — характеристики категории
> - https://guide.kaspi.kz/partner/ru/shop/api/goods/q3218 — значения характеристики

## 1. Endpoints (только чтение)

Базовый URL: `https://kaspi.kz`. Обязательные заголовки: `Accept: application/json`, `X-Auth-Token: <token>`.

| # | Метод и путь | Параметры | Ответ (массив объектов) |
|---|---|---|---|
| 1 | `GET /shop/api/products/classification/categories` | — | `{ code, title }` |
| 2 | `GET /shop/api/products/classification/attributes?c={category_code}` | `c`: код категории | `{ code, type, multiValued, mandatory }` |
| 3 | `GET /shop/api/products/classification/attribute/values?c={category_code}&a={attribute_code}` | `c`, `a` | `{ code, name }` |

Примеры данных из документации (структура, не наши данные):

```text
categories:  code = "Master - Exercise notebooks", title = "Тетради"
attributes:  code = "Exercise notebooks*Obsie harakteristiki.exercise notebooks*cover",
             type = "enum", multiValued = false, mandatory = true
values:      [{"code":"мягкая","name":"мягкая"},{"code":"твердая","name":"твердая"}]
```

Типы характеристик по документации: `boolean`, `enum`, `string`, `number`.

## 2. Что API даёт и чего НЕ даёт — выводы для архитектуры

| Факт из документации | Следствие для KASPIGOODS |
|---|---|
| Категории — **плоский список** `code + title`. Нет `parent`, нет уровней. | Иерархию из API получить нельзя. Kaspi-категории импортируются как конечные (leaf) внутренние категории со статусом размещения `unplaced`. Место в дереве задаётся только подтверждённым сопоставлением (`category_external_mappings`, `categories.placement_status`). Родителей не выдумываем. |
| `title` только на русском. | Названия на kk/en из API недоступны. Колонки переводов kk/en остаются пустыми, отчёт покрытия показывает их отсутствие. Машинный перевод — только с `translation_method = 'machine'`, указанием провайдера и статусом проверки. |
| `code` категории — строка с пробелами (`Master - ...`). | Внешний код хранится как `text`; при запросе обязательно URL-кодирование (`url.Values`). Внутренний `id` — `BIGINT`, внешний код — в `category_external_mappings` / `external_identifiers`. |
| Характеристика: только `code, type, multiValued, mandatory`. **Нет отображаемого названия, единиц, группы, диапазонов.** | Название характеристики из API не получено. Группа и имя закодированы в `code` транслитом (`Obsie harakteristiki` ≈ «Общие характеристики»). Разбор кода — эвристика: результат помечается как производный, не как данные Kaspi. `unit_id` = NULL, пока единица не подтверждена. |
| Код характеристики содержит имя категории (`Exercise notebooks*...`). | Характеристики Kaspi фактически привязаны к категории. Импортируем 1:1, **не объединяем** «цвет» разных категорий в один атрибут без подтверждения. |
| `type = number` без различия целое/дробное. | Отображается в `decimal`. Сужение до `integer` — только по подтверждённым данным. |
| `enum` + `multiValued=true`. | Отображается в `multi_enum`, `category_attributes.is_multiple = true`. |
| `string` + `multiValued=true` (возможно). | `string`, `is_multiple = true`. |
| `mandatory`. | `category_attributes.is_required`. |
| Значения названы «рекомендацией, какую информацию добавить». | Неизвестно, закрыт ли список. `attributes.options_policy = 'recommended'` до подтверждения. Значение вне списка — предупреждение, не ошибка. |
| Опции запрашиваются по паре `(c, a)`. | Опции могут зависеть от категории. В `attribute_options` есть необязательная колонка `category_id`. |
| Нет данных о лимитах запросов, пагинации, кодах ошибок. | Консервативный лимит по умолчанию (1 запрос/с, настраивается). Экспоненциальная задержка с jitter, учёт `Retry-After`. На 401/403 — немедленная остановка без повторов. Каждый ответ рассматривается как полный список (пагинации нет): число элементов фиксируется в `source_volume_snapshots`. |
| **Эти API не отдают товары.** | Полный ассортимент Kaspi через эти endpoints недоступен. Товары загружаются только из разрешённых источников: собственные товары продавца, авторизованные выгрузки поставщиков, файлы. Охват товаров Kaspi = «недоступно», а не 0 %. |

## 3. Объём запросов

`1` (категории) + `N` (атрибуты по каждой категории) + `Σ` (значения по каждой enum/multi_enum-характеристике).
При тысячах категорий это десятки тысяч запросов, поэтому:

- контрольная точка (`sync_checkpoints`) после каждой категории — импорт возобновляется с места сбоя;
- неизменённые ответы отсекаются по `sha256(payload)` в `raw_import_records`;
- лимит запросов и параллелизм задаются в конфигурации, по умолчанию 1 поток.

## 4. Безопасность и законность

- Токен только в переменной окружения `KASPI_API_TOKEN`. Он не пишется в БД, логи, `raw_import_records.request_meta` или ошибки (маскируется).
- Клиент реализует **только GET**. В пакете `internal/integrations/kaspi` нет методов POST/PUT/DELETE; тест проверяет это.
- Без токена интеграция работает в режиме `fixtures`: ответы читаются из `data/raw/kaspi/fixtures/*.json` и пишутся в отдельный демо-источник `kaspi_fixtures` (`is_demo = true`). Данные фикстур никогда не попадают в источник `kaspi_api`.
- Нет обхода авторизации, CAPTCHA и лимитов, нет парсинга HTML-страниц kaspi.kz.

## 5. Открытые вопросы (проверить на реальном токене)

1. Возвращает ли реальный API дополнительные поля (например, название характеристики)? Полный payload сохраняется в `raw_import_records`, поэтому новые поля не потеряются.
2. Фактические лимиты и коды ошибок.
3. Значения `enum` — закрытый или рекомендательный список.
4. Где в кабинете продавца выпускается токен: уточнить по актуальной документации Kaspi перед STAGE 03.

## 6. Реализация (STAGE 03)

| Что | Где |
|---|---|
| Клиент (только GET, лимит запросов, повторы с `Retry-After`, остановка на 401/403, маскирование токена) | `internal/integrations/kaspi/client.go` |
| Фикстуры для работы без токена | `data/raw/kaspi/fixtures/` (см. README там же) |
| Импорт списка категорий как полной выгрузки источника | `importer kaspi categories [--match] [--adopt]`, `classifier.ImportKaspiCategories` |
| Характеристики и значения → `raw_import_records` (`kaspi.attributes`, `kaspi.attribute_values`), контрольная точка `sync_checkpoints(stream = attributes)` | `importer kaspi attributes [--values] [--restart] [--limit N]`, `classifier.StageKaspiAttributes` |

Категории Kaspi плоские. Поэтому при принятии (`--adopt`) они помещаются под системный узел `system.unplaced.kaspi` со статусом `unplaced`, а место в дереве задаётся только подтверждённым сопоставлением. Подробности — в [STAGE_03_REPORT.md](STAGE_03_REPORT.md).

Подключение токена: задать `KASPI_API_TOKEN` в окружении (режим `auto` переключится на API), затем `make kaspi-categories`, проверить очередь `importer categories mappings --source kaspi_api` и выполнить `make kaspi-attributes`. Признак `data_sources.is_authorized` для `kaspi_api` выставляется после первого успешного ответа вручную оператором, после проверки условий использования.

## 7. Характеристики Kaspi (STAGE 04)

`importer kaspi load-attributes [--match] [--adopt] [--full]` (`classifier.LoadKaspiAttributes`, `POST /api/v1/admin/sources/kaspi_api/kaspi-attributes/load`) превращает уже сохранённые ответы GET-запросов (`raw_import_records`: `kaspi.attributes`, `kaspi.attribute_values`) во внешние характеристики. Новых запросов к Kaspi эта команда не делает.

| Поле Kaspi | KASPIGOODS |
|---|---|
| `code` | `external_attributes.external_code`; принятая характеристика получает код `kaspi_api:<code>` |
| `type`: `number` / `enum` / `string` / `boolean` | `decimal` / `enum` (`multi_enum` при `multiValued`) / `string` / `boolean` |
| `mandatory` | `external_attribute_bindings.is_required` → `category_attributes.is_required` |
| категория запроса `c` | привязка к `external_categories` того же источника |
| значения `{code, name}` | `external_attribute_values` (имя — ru), опции с `options_policy = recommended` |

Kaspi не публикует названия характеристик, поэтому KASPIGOODS их не придумывает. Хвост кода после последней «*» сохраняется как `extra.derived_code_label`, сегмент группы — как код группы. Оба помечены как вычисленные из кода (`derived_*`). Характеристики без названий показываются по коду (`name_is_code = true`), пока оператор не задаст название. Сопоставление по метке кода (`code_label`) идёт с пониженным весом, а предложения подтверждает оператор.

Без токена используются фикстуры (`kaspi_fixtures`, класс `demo`): одна категория документации с одной характеристикой и двумя значениями.

Порядок после получения токена:

1. `make kaspi-categories`.
2. Подтвердить сопоставления категорий.
3. `make kaspi-attributes`.
4. `make kaspi-load-attributes`.
5. Проверить `importer attributes mappings --source kaspi_api`.
