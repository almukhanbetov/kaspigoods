# STAGE 04: универсальный классификатор характеристик товаров — отчёт

Статус: реализовано и проверено, **не закоммичено** (ждёт вашего решения). STAGE 03 закоммичен локально (`d62e835`, без push).

## 1. Решения по замечаниям к STAGE 03

| № | Требование | Как сделано |
|---|---|---|
| 1 | Коммит STAGE 03 без push | `d62e835 feat: stage 03 category classifier`. Push не выполнялся. |
| 2 | Google Product Taxonomy — внешний классификатор, не утверждённый коммерческий | Поля источника `usage_scope = development` и `license_status = not_stated`. Новый класс данных `license_pending`: подтверждённая категория Google не становится `real`, пока у источника нет `license_status = verified` и `usage_scope = production`. Проверено тестом `TestAPI_*`. |
| 3 | Подтверждение категорий веткой и по одной | `importer categories review <ref> [--subtree] --action confirm\|reject`; `POST /admin/categories/:id/review` (`subtree`, `include_mappings`). Также: `revoke-placement` (снять подтверждение), `set-active` (веткой) и сводка ветки `GET /admin/categories/:id/review`. Тест `TestAttrClassifier_CategoryBranchReview`. |
| 4 | Машинный перевод на kk с проверкой оператором | Пакет `internal/translate`: интерфейс провайдера и Google Cloud Translation v2. Ключ берётся только из `GOOGLE_TRANSLATE_API_KEY` и маскируется в логах и ошибках. Перевод записывается как `machine` / `unreviewed` и никогда не перезаписывает существующие строки. Очередь проверки: `translations queue`, `translations review --action approve\|reject\|edit` (исправление → `manual` / `approved`). Охват: категории, характеристики, значения, группы. Ключа нет, поэтому реальный перевод не запускался; dry-run показывает объём. |
| 5 | Синонимы категорий ru, kk, en | Таблица `category_synonyms` (+ `attribute_synonyms`, `attribute_option_synonyms`). Синонимы участвуют в поиске `/categories?q=` и в автосопоставлении (`synonym`, 0.88). Импорт и экспорт CSV, проверка оператором. Файл `data/catalog/category_synonyms.csv`: 22 синонима для 10 категорий Google; kk — черновики на проверку. |
| 6 | Токена Kaspi нет | Работа ведётся по фикстурам (`kaspi_fixtures`, класс `demo`). POST-запросы к Kaspi не выполняются. |

## 2. Требования STAGE 04

| Требование | Реализация |
|---|---|
| Импорт характеристик для всех конечных категорий | `importer attributes import` и `POST /admin/imports/attributes`: JSON (структурный и плоский), CSV, XLSX. Характеристики и значения пишутся в `external_attributes` / `external_attribute_values`, привязки к категориям любого классификатора — в `external_attribute_bindings`. Исходник сохраняется в `raw_import_records` (дедуп по SHA). Валидация: 16 кодов проблем. Режим `--full` помечает отсутствующие записи. Повторный импорт идемпотентен. |
| Группы | `attribute_groups` + `attribute_group_translations`. Группы источника принимаются с кодом `<source>:<code>`. |
| Обязательные и необязательные | `category_attributes.is_required`. Карточка категории делит группы на `required` / `optional`. |
| Наследование | Привязка задаётся на верхнем уровне, ниже вычисляется через `category_effective_attributes`, и её можно переопределить или исключить. Синхронизация не создаёт привязки, которые уже наследуются с теми же флагами. |
| Единицы и пересчёт | Распознавание единиц `catalog_resolve_unit` (ru, kk, en, словоформы). Пересчёт `unit_convert`. Сопоставление характеристик с разными единицами одной величины записывает `value_transform` (г → кг). Фильтр `min.weight=500&u.weight=g`. API `/units`, `/units/convert`. |
| Типы | string, text, integer, decimal, boolean, enum, multi_enum, date, ranges. Таблица псевдонимов типов источников (`number`, `select`, `bool`, `multiselect`…). |
| Множественные значения | `multi_enum` / `is_multiple`. В фильтрах значения одной характеристики объединяются через OR. |
| Синонимы характеристик | `attribute_synonyms` и `attribute_option_synonyms` используются при сопоставлении характеристик и значений. |
| Сопоставление поставщиков и маркетплейсов | `catalog_match_external_attributes`: код, названия, синонимы, похожесть, метка кода. Учитываются совместимость типов и величины единиц, плюс бонус за категорию. `catalog_match_external_values` сопоставляет значения. Действия оператора: confirm, reject, map вручную; принятие новых (adopt); синхронизация привязок (bind). |
| Переводы ru, kk, en | `attribute_translations`, `attribute_option_translations`, `attribute_group_translations` со статусом метода и проверки. Машинный перевод и очередь проверки (п. 1.4). |
| Динамические фильтры | `GET /categories/:ref/filters` — фасеты по действующим характеристикам категории с подсчётом; disjunctive: выбор внутри фасета не обнуляет его варианты. `GET /products`: `f.<attr>=a,b`, `b.<attr>=true`, `min.`/`max.` с `u.`, `s.`; сортировки. |
| Подготовка к API характеристик Kaspi | `kaspi load-attributes` строит внешние характеристики из сохранённых GET-ответов: `mandatory` → обязательность, `multiValued` → multi_enum, значения → опции (`recommended`). Названия не придумываются (код + вычисленная метка с пометкой `derived`). См. `docs/KASPI_API_INTEGRATION.md` §7. |
| Разделение confirmed / imported / demo | Представление `attribute_data_classes`: `demo` / `deprecated` / `confirmed` / `imported`. Статусы характеристик и привязок `proposed` / `confirmed`. `category_data_classes` + `license_pending`. Проверки `importer check` (15). |
| Интеграционные тесты | 9 новых тестов (раздел 5). |

## 3. Что загружено в рабочую БД

Ничего не удалялось. Миграция 00017 применена; `reset` и `down` на рабочей БД не запускались.

| Данные | Класс | Количество |
|---|---|---|
| Базовый набор `kaspigoods_core` (`data/catalog/core_attributes.json`) — **редакционный, не Kaspi** | `imported`, статус `proposed` | 8 характеристик, 3 группы, 17 значений цвета, 113 привязок к корням Google (все необязательные, на подтверждение) |
| kk-названия базового набора | `machine` / `unreviewed` (черновики) | 8 характеристик, 3 группы, 17 значений |
| Синонимы категорий | ru, en; kk — `machine` / `unreviewed` | 22 |
| Фикстуры Kaspi | `demo` | 1 характеристика, 2 значения, 1 группа. Привязка ждёт сопоставления категории. |
| Демо-поставщик (`data/catalog/demo/`) — **вымышленный** | `demo` | 7 внешних характеристик, 7 предложений сопоставления. Показаны вес г → кг и цвет (2 значения подтверждены автоматически, 1 через синоним предложен). |

Итоговая статистика (`importer stats`):

- **Характеристики:** demo 82, imported 8.
- **Привязки:** confirmed 98 (демо), proposed 113.
- **Внешние характеристики:** demo_supplier 7, kaspi_fixtures 1, kaspigoods_core 8.
- **Очередь оператора:** 6 предложенных сопоставлений характеристик, 1 сопоставление значения.
- **Категории:** demo 45, system 1, unconfirmed 5 595.
- **kk-охват:** 45 категорий переведены, у 5 595 категорий Google перевода нет (нужен ключ машинного перевода).

Схема: 60 таблиц (+8), 46 функций, 4 представления.

## 4. Интерфейсы

**Публичный API** (`/api/v1`):

- `/attributes`, `/attributes/:ref`, `/attributes/:ref/options`, `/attribute-groups`;
- `/units`, `/units/convert`;
- `/categories/:ref/attributes` (группы и `items`);
- `/categories/:ref/filters`;
- `/products`.

**Admin API:**

- **Категории:** `categories/:id/review`, `revoke-placement`, `active`, `confirm-bindings`.
- **Импорт:** `imports/attributes`.
- **Источники:** `sources/:code/attributes/match|adopt|bind`, `sources/:code/kaspi-attributes/load`.
- **Сопоставления:** `attribute-mappings` (+ `confirm` / `reject`), `external-attributes` (+ `map`), `external-values` (+ `review`).
- **Статус характеристики:** `attributes/:id/status`.
- **Синонимы:** `synonyms` (список, добавление, импорт, проверка, удаление).
- **Переводы:** `translations`, `translations/machine` (без провайдера → 503, кроме `dry_run`), `translations/:entity/:id/:locale/review`.

**CLI** (`importer`):

- `attributes`: import, match, adopt, bind, mappings, confirm, reject, map, external, status, confirm-bindings, list, card;
- `synonyms`: import, export, add, list, review;
- `translations`: machine, queue, review, import --entity;
- `categories`: review, revoke-placement, set-active;
- `kaspi load-attributes`.

**Make:** `core-attributes`, `core-synonyms`, `kaspi-load-attributes`, `demo-supplier`, `mt-dry-run`.

## 5. Тестирование

- `go vet ./...`, `gofmt` — без замечаний.
- `go test -count=1 ./...` — **74 PASS, 0 FAIL**: модульные classifier, kaspi, translate и интеграционные. Интеграционные тесты идут на временных БД `kg_test_*`; после прогона их не осталось.
- Новые интеграционные тесты:
  - `ImportValidateIdempotent`;
  - `AdoptBindInheritance`;
  - `MatchSynonymsUnitsValues`;
  - `KaspiFixturesLoad`;
  - `CategorySynonymsMatchAndSearch`;
  - `MachineTranslationAndReview` (фейковый провайдер);
  - `CategoryBranchReview`;
  - `ProductFiltersAndFacets`;
  - `TestAPI_AttributeEndpoints`.
- Проверка API на локальном сервере: все ответы 200 за 10–25 мс.
  - Карточка категории на kk.
  - Фильтры.
  - Товары с пересчётом МБ → ГБ.
  - 15.6 дюйма = 39.624 см.
  - Поиск «смартфоны» по синониму находит категорию Google 267.
- `importer check`: 15 из 15 OK.

## 6. Ограничения

1. **Нет токена Kaspi.** Реальных характеристик Kaspi в базе нет. Данные фикстур помечены как demo. API Kaspi не отдаёт названия характеристик, поэтому их задаёт оператор.
2. **Нет ключа машинного перевода.** У 5 595 категорий Google нет kk-названий (в источнике kk нет).
3. **Условия Google Product Taxonomy не проверены.** Её категории остаются в классе `license_pending`.
4. **Базовый набор характеристик — редакционное предложение KASPIGOODS** (`proposed`), а не официальный стандарт. kk-названия и kk-синонимы подготовлены ИИ-ассистентом как черновики и требуют проверки носителем казахского языка.
5. GS1 GPC и UNSPSC не загружались (сайты вернули 403).

## 7. Нужны ваши решения перед STAGE 05

1. **Коммит STAGE 04.** Сделать ли локальный коммит (без push)?
2. **Машинный перевод.** Будет ли ключ Google Cloud Translation (или другой провайдер) для kk-перевода 5 595 категорий?
3. **Оператор kk.** Кто проверит kk-черновики?
4. **Базовый набор характеристик.** Утвердить, расширить или заменить его?
5. **Условия Google Product Taxonomy.** Кто и когда их проверяет?
6. **Токен Kaspi.** Ожидаемый срок получения.

К STAGE 05 не перехожу без вашего подтверждения.
