# KASPIGOODS — словарь данных

> Сгенерировано `scripts/gen_data_dictionary.sh` из комментариев БД (версия схемы 19, 2026-12-24 19:13 UTC). Не редактировать вручную.

Таблиц: 67

## `admin_auth_events`

Журнал авторизации: входы, отказы, выходы, отзыв сессий, изменения учётных записей; паролей и токенов нет

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `occurred_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `event` | `text` | NOT NULL |  |  |
| `user_id` | `bigint` |  |  |  |
| `login` | `text` |  |  | Логин существующей учётной записи; введённый неизвестный логин не записывается |
| `session_id` | `bigint` |  |  |  |
| `ip` | `text` |  |  |  |
| `user_agent` | `text` |  |  |  |
| `actor` | `text` | NOT NULL |  |  |
| `details` | `jsonb` | NOT NULL | '{}'::jsonb |  |

## `admin_login_attempts`

Неудачные попытки входа за последние сутки: ограничение по логину и адресу

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `login_sha256` | `bytea` | NOT NULL |  | Хеш введённого логина: в поле могли ошибочно ввести пароль |
| `ip_key` | `text` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `admin_sessions`

Серверные сессии: SHA-256 токена из HttpOnly-cookie, срок, простой, отзыв

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `user_id` | `bigint` | NOT NULL |  |  |
| `token_sha256` | `bytea` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `last_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `expires_at` | `timestamp with time zone` | NOT NULL |  |  |
| `ip` | `text` |  |  |  |
| `user_agent` | `text` |  |  |  |
| `revoked_at` | `timestamp with time zone` |  |  |  |
| `revoke_reason` | `text` |  |  |  |

## `admin_users`

Учётные записи интерфейса управления: логин, роль, дополнительные полномочия, Argon2id-хеш пароля

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `login` | `text` | NOT NULL |  |  |
| `display_name` | `text` | NOT NULL |  |  |
| `role` | `text` | NOT NULL |  |  |
| `permissions` | `text[]` | NOT NULL | '{}'::text[] | Дополнительные полномочия сверх роли (role_permissions()); назначаются только явно |
| `password_hash` | `text` | NOT NULL |  | PHC-строка Argon2id с солью; открытый пароль не хранится |
| `password_changed_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `last_login_at` | `timestamp with time zone` |  |  |  |
| `created_by` | `text` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `api_clients`

Клиенты административного API: роль, полномочия, SHA-256 токена или OIDC-субъект

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `name` | `text` | NOT NULL |  |  |
| `role` | `text` | NOT NULL |  |  |
| `permissions` | `text[]` | NOT NULL | '{}'::text[] | Дополнительные полномочия сверх роли (role_permissions()) |
| `auth_type` | `text` | NOT NULL | 'api_token'::text | api_token — Bearer-токен (хранится SHA-256); oidc — JWT от внешнего провайдера |
| `token_sha256` | `bytea` |  |  |  |
| `token_prefix` | `text` |  |  |  |
| `oidc_issuer` | `text` |  |  |  |
| `oidc_subject` | `text` |  |  |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `expires_at` | `timestamp with time zone` |  |  |  |
| `last_used_at` | `timestamp with time zone` |  |  |  |
| `created_by` | `text` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_external_mappings`

Сопоставление характеристик источников с характеристиками KASPIGOODS: proposed (сопоставитель) → confirmed/rejected (оператор)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `external_attribute_id` | `bigint` | NOT NULL |  |  |
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `status` | `text` | NOT NULL | 'proposed'::text |  |
| `match_method` | `text` | NOT NULL |  |  |
| `confidence` | `numeric(5,4)` |  |  |  |
| `evidence` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `value_transform` | `jsonb` | NOT NULL | '{}'::jsonb | Преобразование значений: {"from_unit_id": …} для пересчёта единиц |
| `confirmed_by` | `text` |  |  |  |
| `confirmed_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_group_translations`

Названия групп характеристик по языкам с методом перевода и статусом проверки

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `group_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `translation_method` | `text` | NOT NULL | 'source'::text |  |
| `translation_provider` | `text` |  |  |  |
| `translated_from` | `character varying(8)` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_groups`

Группы характеристик для отображения карточки

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `code` | `text` | NOT NULL |  |  |
| `names` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `metadata` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_option_synonyms`

Синонимы значений справочных характеристик («чёрный» = «black» = «қара»)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `option_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `term` | `text` | NOT NULL |  |  |
| `term_normalized` | `text` |  | catalog_normalize_title(term) |  |
| `kind` | `text` | NOT NULL | 'synonym'::text |  |
| `translation_method` | `text` | NOT NULL | 'manual'::text |  |
| `translation_provider` | `text` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_by` | `text` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_option_translations`

Названия значений характеристик на ru/kk/en

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `option_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `translation_method` | `text` | NOT NULL | 'source'::text |  |
| `translation_provider` | `text` |  |  |  |
| `translated_from` | `character varying(8)` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_options`

Допустимые значения enum/multi_enum (category_id — ограничение поддеревом категории)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `category_id` | `bigint` |  |  |  |
| `code` | `text` | NOT NULL |  |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `metadata` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_synonyms`

Синонимы названий характеристик (в т.ч. термины поставщиков) для сопоставления и поиска

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `term` | `text` | NOT NULL |  |  |
| `term_normalized` | `text` |  | catalog_normalize_title(term) |  |
| `kind` | `text` | NOT NULL | 'synonym'::text |  |
| `translation_method` | `text` | NOT NULL | 'manual'::text |  |
| `translation_provider` | `text` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_by` | `text` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attribute_translations`

Названия характеристик на ru/kk/en со статусом перевода

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `description` | `text` |  |  |  |
| `hint` | `text` |  |  |  |
| `is_derived` | `boolean` | NOT NULL | false |  |
| `translation_method` | `text` | NOT NULL | 'source'::text |  |
| `translation_provider` | `text` |  |  |  |
| `translated_from` | `character varying(8)` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `attributes`

Характеристики (динамические атрибуты) с типом данных и единицей

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `code` | `text` | NOT NULL |  |  |
| `data_type` | `text` | NOT NULL |  |  |
| `unit_id` | `bigint` |  |  |  |
| `options_policy` | `text` | NOT NULL | 'none'::text | closed — только из списка; recommended — список рекомендован источником; open — допускается расширение |
| `is_localizable` | `boolean` | NOT NULL | false |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `metadata` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `status` | `text` | NOT NULL | 'confirmed'::text | proposed — импортирована/создана автоматически, ждёт оператора; confirmed — подтверждена; deprecated — выведена |
| `confirmed_by` | `text` |  |  |  |
| `confirmed_at` | `timestamp with time zone` |  |  |  |

## `brand_categories`

Присутствие брендов в категориях

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `brand_id` | `bigint` | NOT NULL |  |  |
| `category_id` | `bigint` | NOT NULL |  |  |
| `is_confirmed` | `boolean` | NOT NULL | false |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `brand_translations`

Описания брендов на ru/kk/en

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `brand_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `display_name` | `text` |  |  |  |
| `description` | `text` |  |  |  |
| `translation_method` | `text` | NOT NULL | 'source'::text |  |
| `translation_provider` | `text` |  |  |  |
| `translated_from` | `character varying(8)` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `brands`

Бренды (торговые марки)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `name` | `text` | NOT NULL |  |  |
| `normalized_name` | `text` |  | lower(btrim(name)) |  |
| `slug` | `text` | NOT NULL |  |  |
| `manufacturer_id` | `bigint` |  |  |  |
| `country_code` | `character(2)` |  |  |  |
| `logo_url` | `text` |  |  |  |
| `website` | `text` |  |  |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `metadata` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `catalog_audit_logs` (партиционирована)

Аудит изменений каталога (партиционирование по месяцам)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `occurred_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `actor_type` | `text` | NOT NULL |  |  |
| `actor_id` | `text` |  |  |  |
| `action` | `text` | NOT NULL |  |  |
| `entity_type` | `text` | NOT NULL |  |  |
| `entity_id` | `bigint` | NOT NULL |  |  |
| `import_job_id` | `bigint` |  |  |  |
| `changes` | `jsonb` | NOT NULL | '{}'::jsonb |  |

## `categories`

Иерархия категорий неограниченной глубины (parent_id — источник истины)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `parent_id` | `bigint` |  |  |  |
| `code` | `text` | NOT NULL |  |  |
| `slug` | `text` | NOT NULL |  |  |
| `level` | `smallint` | NOT NULL | 0 | Глубина узла (0 — корень); ведётся триггером |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `is_leaf` | `boolean` | NOT NULL | true | Нет дочерних категорий; ведётся триггером |
| `is_system` | `boolean` | NOT NULL | false |  |
| `placement_status` | `text` | NOT NULL | 'confirmed'::text | unplaced — категория из плоского источника ещё не размещена в дереве; proposed — есть предложение; confirmed — размещение подтверждено |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `metadata` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `category_attributes`

Набор характеристик категории с флагами и правилами; наследуется потомками

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `category_id` | `bigint` | NOT NULL |  |  |
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `group_id` | `bigint` |  |  |  |
| `is_required` | `boolean` | NOT NULL | false |  |
| `is_filterable` | `boolean` | NOT NULL | false |  |
| `is_searchable` | `boolean` | NOT NULL | false |  |
| `is_comparable` | `boolean` | NOT NULL | false |  |
| `is_variant` | `boolean` | NOT NULL | false |  |
| `is_multiple` | `boolean` | NOT NULL | false |  |
| `display_order` | `integer` | NOT NULL | 0 |  |
| `validation_rules` | `jsonb` | NOT NULL | '{}'::jsonb | JSON: min, max, step, min_length, max_length, pattern, date_min, date_max, min_items, max_items |
| `applies_to_descendants` | `boolean` | NOT NULL | true | Характеристика наследуется всеми потомками категории |
| `is_excluded` | `boolean` | NOT NULL | false | Отменяет унаследованную характеристику для этой категории и её потомков |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `status` | `text` | NOT NULL | 'confirmed'::text | proposed — привязка из импорта, синхронизируется с источником; confirmed — подтверждена оператором, импортом не меняется |
| `confirmed_by` | `text` |  |  |  |
| `confirmed_at` | `timestamp with time zone` |  |  |  |

## `category_closure`

Closure table: все пары предок-потомок с глубиной; ведётся триггерами

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `ancestor_id` | `bigint` | NOT NULL |  |  |
| `descendant_id` | `bigint` | NOT NULL |  |  |
| `depth` | `smallint` | NOT NULL |  |  |

## `category_external_mappings`

Сопоставление категорий внешних классификаторов с внутренним деревом (автоматически proposed, оператор confirmed)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `external_code` | `text` | NOT NULL |  |  |
| `external_title` | `text` |  |  |  |
| `external_parent_code` | `text` |  |  |  |
| `external_path` | `text` |  |  |  |
| `external_level` | `smallint` |  |  |  |
| `category_id` | `bigint` |  |  |  |
| `mapping_type` | `text` | NOT NULL | 'exact'::text |  |
| `status` | `text` | NOT NULL | 'proposed'::text |  |
| `match_method` | `text` |  |  | Как найдено сопоставление: one_to_one_import, source_hierarchy, exact_title, fuzzy_title, ... manual |
| `confidence` | `numeric(5,4)` |  |  | Уверенность автоматического сопоставителя 0..1 |
| `evidence` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `confirmed_by` | `text` |  |  |  |
| `confirmed_at` | `timestamp with time zone` |  |  |  |
| `is_present_in_source` | `boolean` | NOT NULL | true |  |
| `first_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `last_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `category_synonyms`

Синонимы, сокращения и поисковые формы названий категорий (ru/kk/en) для поиска и сопоставления

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `category_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `term` | `text` | NOT NULL |  |  |
| `term_normalized` | `text` |  | catalog_normalize_title(term) |  |
| `kind` | `text` | NOT NULL | 'synonym'::text |  |
| `translation_method` | `text` | NOT NULL | 'manual'::text |  |
| `translation_provider` | `text` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_by` | `text` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `category_translations`

Названия и SEO категорий на ru/kk/en со статусом перевода

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `category_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `description` | `text` |  |  |  |
| `seo_title` | `text` |  |  |  |
| `seo_description` | `text` |  |  |  |
| `translation_method` | `text` | NOT NULL | 'source'::text | source — от источника; manual — переводчик; machine — автоматический перевод |
| `translation_provider` | `text` |  |  |  |
| `translated_from` | `character varying(8)` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text | Статус проверки перевода: unreviewed, approved, rejected |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `cities`

Населённые пункты

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `region_id` | `bigint` | NOT NULL |  |  |
| `code` | `text` | NOT NULL |  |  |
| `kato_code` | `text` |  |  |  |
| `names` | `jsonb` | NOT NULL |  |  |
| `latitude` | `numeric(9,6)` |  |  |  |
| `longitude` | `numeric(9,6)` |  |  |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `countries`

Страны ISO 3166-1

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `code` | `character(2)` | NOT NULL |  |  |
| `iso3` | `character(3)` |  |  |  |
| `numeric_code` | `smallint` |  |  |  |
| `names` | `jsonb` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `data_sources`

Источники данных; у каждой импортируемой строки есть data_source_id. is_demo=true — демо-данные

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `code` | `text` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `kind` | `text` | NOT NULL |  |  |
| `base_url` | `text` |  |  |  |
| `is_demo` | `boolean` | NOT NULL | false |  |
| `is_authorized` | `boolean` | NOT NULL | false |  |
| `license_notes` | `text` |  |  |  |
| `config` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `license_status` | `text` | NOT NULL | 'not_stated'::text | Условия использования: verified — проверены; not_required — собственные/стандартные данные; not_stated — не указаны источником; restricted — ограничены |
| `usage_scope` | `text` | NOT NULL | 'development'::text | production — данные могут считаться утверждёнными после проверки оператором; development — только разработка и сопоставление; demo — демонстрация |

## `delivery_methods`

Способы доставки

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `code` | `text` | NOT NULL |  |  |
| `names` | `jsonb` | NOT NULL |  |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `external_attribute_bindings`

Где действует характеристика источника: категория внешнего классификатора (того же или другого источника), обязательность, фильтр

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `external_attribute_id` | `bigint` | NOT NULL |  |  |
| `category_source_id` | `bigint` | NOT NULL |  |  |
| `external_category_code` | `text` | NOT NULL |  |  |
| `is_required` | `boolean` | NOT NULL | false |  |
| `is_filterable` | `boolean` |  |  |  |
| `is_variant` | `boolean` | NOT NULL | false |  |
| `is_excluded` | `boolean` | NOT NULL | false |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `is_present_in_source` | `boolean` | NOT NULL | true |  |
| `last_import_job_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `external_attribute_values`

Значения справочных характеристик источника и их сопоставление с attribute_options

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `external_attribute_id` | `bigint` | NOT NULL |  |  |
| `external_code` | `text` | NOT NULL |  |  |
| `names` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `option_id` | `bigint` |  |  |  |
| `mapping_status` | `text` | NOT NULL | 'unmapped'::text |  |
| `match_method` | `text` |  |  |  |
| `confidence` | `numeric(5,4)` |  |  |  |
| `is_present_in_source` | `boolean` | NOT NULL | true |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `external_attributes`

Характеристики внешних источников как есть (Kaspi, поставщики, маркетплейсы, файлы): одна строка на код характеристики источника

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `external_code` | `text` | NOT NULL |  |  |
| `names` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `descriptions` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `group_code` | `text` |  |  |  |
| `group_names` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `data_type_raw` | `text` | NOT NULL |  |  |
| `data_type` | `text` | NOT NULL |  | Тип, приведённый к типам KASPIGOODS (Kaspi: number→decimal, enum+multiValued→multi_enum) |
| `is_multiple` | `boolean` | NOT NULL | false |  |
| `unit_raw` | `text` |  |  |  |
| `unit_id` | `bigint` |  |  |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `extra` | `jsonb` | NOT NULL | '{}'::jsonb | Прочие поля источника; derived_* — значения, вычисленные из кода, а не полученные от источника |
| `payload_sha256` | `bytea` |  |  |  |
| `raw_import_record_id` | `bigint` |  |  |  |
| `last_import_job_id` | `bigint` |  |  |  |
| `is_present_in_source` | `boolean` | NOT NULL | true |  |
| `first_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `last_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `external_categories`

Узлы внешних классификаторов как есть (код, родитель, названия по языкам, путь); основа для сопоставления и принятия во внутреннее дерево

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `external_code` | `text` | NOT NULL |  |  |
| `parent_code` | `text` |  |  |  |
| `names` | `jsonb` | NOT NULL | '{}'::jsonb | Названия по языкам источника: {"ru": "...", "en": "...", "kk": "..."} |
| `path_codes` | `text[]` | NOT NULL | '{}'::text[] | Коды предков от корня до узла включительно |
| `level` | `smallint` | NOT NULL | 0 |  |
| `is_leaf` | `boolean` | NOT NULL | true |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `extra` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `payload_sha256` | `bytea` |  |  |  |
| `raw_import_record_id` | `bigint` |  |  |  |
| `last_import_job_id` | `bigint` |  |  |  |
| `is_present_in_source` | `boolean` | NOT NULL | true | false — узел отсутствует в последней полной выгрузке источника |
| `first_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `last_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `external_identifiers`

Соответствие внешних ключей источника внутренним id (идемпотентный UPSERT)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `entity_type` | `text` | NOT NULL |  |  |
| `external_id` | `text` | NOT NULL |  |  |
| `entity_id` | `bigint` | NOT NULL |  |  |
| `last_payload_sha256` | `bytea` |  |  |  |
| `is_present_in_source` | `boolean` | NOT NULL | true |  |
| `first_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `last_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `import_batches`

Пакеты внутри задания импорта; единица транзакции, повтора и статистики

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `import_job_id` | `bigint` | NOT NULL |  |  |
| `stage` | `text` | NOT NULL |  |  |
| `seq` | `integer` | NOT NULL |  |  |
| `status` | `text` | NOT NULL | 'pending'::text |  |
| `attempt` | `smallint` | NOT NULL | 0 |  |
| `input_ref` | `text` |  |  |  |
| `records_total` | `integer` | NOT NULL | 0 |  |
| `records_inserted` | `integer` | NOT NULL | 0 |  |
| `records_updated` | `integer` | NOT NULL | 0 |  |
| `records_unchanged` | `integer` | NOT NULL | 0 |  |
| `records_failed` | `integer` | NOT NULL | 0 |  |
| `started_at` | `timestamp with time zone` |  |  |  |
| `finished_at` | `timestamp with time zone` |  |  |  |
| `last_error` | `text` |  |  |  |

## `import_errors`

Журнал ошибок и предупреждений импорта

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `import_job_id` | `bigint` | NOT NULL |  |  |
| `import_batch_id` | `bigint` |  |  |  |
| `raw_import_record_id` | `bigint` |  |  |  |
| `stage` | `text` |  |  |  |
| `severity` | `text` | NOT NULL |  |  |
| `error_code` | `text` | NOT NULL |  |  |
| `message` | `text` | NOT NULL |  |  |
| `entity_type` | `text` |  |  |  |
| `external_key` | `text` |  |  |  |
| `details` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `is_retryable` | `boolean` | NOT NULL | false |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `import_jobs`

Задания импорта и синхронизации (очередь для importer, SKIP LOCKED)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `job_type` | `text` | NOT NULL |  |  |
| `status` | `text` | NOT NULL | 'queued'::text |  |
| `is_dry_run` | `boolean` | NOT NULL | false |  |
| `params` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `stats` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `triggered_by` | `text` | NOT NULL |  |  |
| `started_at` | `timestamp with time zone` |  |  |  |
| `finished_at` | `timestamp with time zone` |  |  |  |
| `heartbeat_at` | `timestamp with time zone` |  |  |  |
| `error_message` | `text` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `languages`

Справочник языков интерфейса и переводов (ru, kk, en)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `code` | `character varying(8)` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `sort_order` | `smallint` | NOT NULL | 0 |  |

## `manufacturers`

Производители

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `name` | `text` | NOT NULL |  |  |
| `normalized_name` | `text` |  | lower(btrim(name)) |  |
| `legal_name` | `text` |  |  |  |
| `country_code` | `character(2)` |  |  |  |
| `website` | `text` |  |  |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `metadata` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `offer_delivery`

Условия доставки предложения по городам

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `offer_id` | `bigint` | NOT NULL |  |  |
| `delivery_method_id` | `bigint` | NOT NULL |  |  |
| `city_id` | `bigint` |  |  |  |
| `price` | `numeric(14,2)` | NOT NULL | 0 |  |
| `currency` | `character(3)` | NOT NULL | 'KZT'::bpchar |  |
| `min_days` | `smallint` |  |  |  |
| `max_days` | `smallint` |  |  |  |
| `is_available` | `boolean` | NOT NULL | true |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `offer_prices`

Текущие цены предложения по городам и периодам действия

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `offer_id` | `bigint` | NOT NULL |  |  |
| `city_id` | `bigint` |  |  |  |
| `price_type` | `text` | NOT NULL | 'regular'::text |  |
| `amount` | `numeric(14,2)` | NOT NULL |  |  |
| `currency` | `character(3)` | NOT NULL | 'KZT'::bpchar |  |
| `valid_from` | `timestamp with time zone` | NOT NULL | now() |  |
| `valid_to` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `offers`

Предложение продавца по варианту товара

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `seller_product_id` | `bigint` | NOT NULL |  |  |
| `condition` | `text` | NOT NULL | 'new'::text |  |
| `status` | `text` | NOT NULL | 'active'::text |  |
| `min_order_qty` | `integer` | NOT NULL | 1 |  |
| `max_order_qty` | `integer` |  |  |  |
| `warranty_months` | `smallint` |  |  |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `price_history` (партиционирована)

История изменения цен (только вставка, партиционирование по месяцам)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `recorded_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `offer_id` | `bigint` | NOT NULL |  |  |
| `city_id` | `bigint` |  |  |  |
| `price_type` | `text` | NOT NULL |  |  |
| `old_amount` | `numeric(14,2)` |  |  |  |
| `new_amount` | `numeric(14,2)` | NOT NULL |  |  |
| `currency` | `character(3)` | NOT NULL |  |  |
| `import_job_id` | `bigint` |  |  |  |

## `product_attribute_values`

Типизированный EAV: значения характеристик товара

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `product_id` | `bigint` | NOT NULL |  |  |
| `id` | `bigint` | NOT NULL | identity |  |
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `data_type` | `text` | NOT NULL |  |  |
| `locale` | `character varying(8)` |  |  |  |
| `option_id` | `bigint` |  |  |  |
| `value_string` | `text` |  |  |  |
| `value_integer` | `bigint` |  |  |  |
| `value_decimal` | `numeric` |  |  |  |
| `value_boolean` | `boolean` |  |  |  |
| `value_date` | `date` |  |  |  |
| `value_range` | `numrange` |  |  |  |
| `unit_id` | `bigint` |  |  |  |
| `value_numeric` | `numeric` |  |  | integer/decimal в единице характеристики (attributes.unit_id); вычисляется триггером |
| `raw_value` | `text` |  |  | Значение в исходном виде из источника |
| `position` | `smallint` | NOT NULL | 0 |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_barcodes`

Штрихкоды GTIN/EAN/UPC/ISBN с нормализацией в GTIN-14

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `product_id` | `bigint` | NOT NULL |  |  |
| `variant_id` | `bigint` |  |  |  |
| `barcode_type` | `text` | NOT NULL |  |  |
| `value` | `text` | NOT NULL |  |  |
| `gtin14` | `text` |  | 
CASE
    WHEN (barcode_type = ANY (ARRAY['EAN13'::text, 'EAN8'::text, 'UPCA'::text, 'GTIN14'::text, 'ISBN13'::text])) THEN lpad(value, 14, '0'::text)
    ELSE NULL::text
END |  |
| `check_digit_valid` | `boolean` |  | 
CASE
    WHEN (barcode_type = ANY (ARRAY['EAN13'::text, 'EAN8'::text, 'UPCA'::text, 'GTIN14'::text, 'ISBN13'::text])) THEN gtin_is_valid(value)
    ELSE NULL::boolean
END |  |
| `is_primary` | `boolean` | NOT NULL | false |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_categories`

Дополнительные категории товара (основная — products.primary_category_id)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `product_id` | `bigint` | NOT NULL |  |  |
| `category_id` | `bigint` | NOT NULL |  |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_documents`

Документы и сертификаты товара

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `product_id` | `bigint` | NOT NULL |  |  |
| `doc_type` | `text` | NOT NULL |  |  |
| `title` | `text` |  |  |  |
| `document_number` | `text` |  |  |  |
| `issued_by` | `text` |  |  |  |
| `issued_at` | `date` |  |  |  |
| `valid_until` | `date` |  |  |  |
| `country_code` | `character(2)` |  |  |  |
| `locale` | `character varying(8)` |  |  |  |
| `file_url` | `text` |  |  |  |
| `storage_key` | `text` |  |  |  |
| `sha256` | `bytea` |  |  |  |
| `rights_confirmed` | `boolean` | NOT NULL | false |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_identifiers`

Идентификаторы товара: MPN, SKU поставщика, внешние коды

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `product_id` | `bigint` | NOT NULL |  |  |
| `variant_id` | `bigint` |  |  |  |
| `id_type` | `text` | NOT NULL |  |  |
| `scope` | `text` | NOT NULL | ''::text |  |
| `value` | `text` | NOT NULL |  |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_import_reviews`

Очередь ручной проверки импорта товаров: отсутствующие, неоднозначные и конфликтующие значения

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `external_id` | `text` | NOT NULL |  |  |
| `product_id` | `bigint` |  |  |  |
| `reason_code` | `text` | NOT NULL |  |  |
| `field` | `text` | NOT NULL | ''::text |  |
| `source_value` | `text` | NOT NULL | ''::text |  |
| `source_line` | `integer` |  |  |  |
| `status` | `text` | NOT NULL | 'open'::text |  |
| `note` | `text` |  |  |  |
| `resolved_by` | `text` |  |  |  |
| `resolved_at` | `timestamp with time zone` |  |  |  |
| `last_import_job_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_media`

Изображения и видео товара с правами использования

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `product_id` | `bigint` | NOT NULL |  |  |
| `variant_id` | `bigint` |  |  |  |
| `media_type` | `text` | NOT NULL |  |  |
| `source_url` | `text` |  |  |  |
| `storage_key` | `text` |  |  |  |
| `mime_type` | `text` |  |  |  |
| `width` | `integer` |  |  |  |
| `height` | `integer` |  |  |  |
| `size_bytes` | `bigint` |  |  |  |
| `sha256` | `bytea` |  |  |  |
| `alt` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `is_primary` | `boolean` | NOT NULL | false |  |
| `license_type` | `text` | NOT NULL | 'unknown'::text |  |
| `rights_holder` | `text` |  |  |  |
| `rights_confirmed` | `boolean` | NOT NULL | false |  |
| `rights_evidence` | `text` |  |  |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_relations`

Связи товаров: аксессуары, аналоги, запчасти, комплекты

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `product_id` | `bigint` | NOT NULL |  |  |
| `related_product_id` | `bigint` | NOT NULL |  |  |
| `relation_type` | `text` | NOT NULL |  |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_search_documents`

Денормализованный поисковый документ товара (GIN-фильтры, FTS)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `product_id` | `bigint` | NOT NULL |  |  |
| `primary_category_id` | `bigint` | NOT NULL |  |  |
| `category_ids` | `bigint[]` | NOT NULL |  |  |
| `brand_id` | `bigint` |  |  |  |
| `status` | `text` | NOT NULL |  |  |
| `option_ids` | `bigint[]` | NOT NULL | '{}'::bigint[] |  |
| `true_flag_attr_ids` | `bigint[]` | NOT NULL | '{}'::bigint[] |  |
| `search_vector` | `tsvector` | NOT NULL |  |  |
| `name_ru` | `text` |  |  |  |
| `min_price` | `numeric(14,2)` |  |  |  |
| `offers_count` | `integer` | NOT NULL | 0 |  |
| `has_stock` | `boolean` | NOT NULL | false |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_source_records`

Товар в источнике импорта: внешний UUID, поля поставщика, последние записанные импортом значения (applied)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `external_id` | `text` | NOT NULL |  |  |
| `product_id` | `bigint` | NOT NULL |  |  |
| `external_category_code` | `text` |  |  |  |
| `record_type` | `text` |  |  |  |
| `supplier_code` | `text` |  |  |  |
| `supplier_article` | `text` |  |  |  |
| `external_code` | `text` |  |  |  |
| `supplier_name` | `text` |  |  | Поставщик из исходного файла; не продавец (sellers) |
| `unit_id` | `bigint` |  |  |  |
| `unit_raw` | `text` |  |  |  |
| `vat_raw` | `text` |  |  |  |
| `tnved_code` | `text` |  |  |  |
| `weight` | `numeric` |  |  |  |
| `volume` | `numeric` |  |  |  |
| `barcodes_raw` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `is_archived` | `boolean` | NOT NULL | false |  |
| `applied` | `jsonb` | NOT NULL | '{}'::jsonb | Значения, записанные импортом последними: если текущее значение каталога отличается — его изменил редактор |
| `record_sha256` | `bytea` | NOT NULL |  |  |
| `raw_import_record_id` | `bigint` |  |  |  |
| `first_import_job_id` | `bigint` |  |  |  |
| `last_import_job_id` | `bigint` |  |  |  |
| `last_seen_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_translations`

Название и описание товара на ru/kk/en со статусом перевода

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `product_id` | `bigint` | NOT NULL |  |  |
| `locale` | `character varying(8)` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `short_description` | `text` |  |  |  |
| `description` | `text` |  |  |  |
| `translation_method` | `text` | NOT NULL | 'source'::text |  |
| `translation_provider` | `text` |  |  |  |
| `translated_from` | `character varying(8)` |  |  |  |
| `review_status` | `text` | NOT NULL | 'unreviewed'::text |  |
| `reviewed_by` | `text` |  |  |  |
| `reviewed_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `product_variants`

Варианты товара (цвет, размер, ...); у каждого товара есть вариант по умолчанию

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `product_id` | `bigint` | NOT NULL |  |  |
| `sku` | `text` |  |  |  |
| `variant_key` | `text` |  |  | Канонический ключ значений осей варианта; вычисляется триггером |
| `is_default` | `boolean` | NOT NULL | false |  |
| `status` | `text` | NOT NULL | 'active'::text |  |
| `sort_order` | `integer` | NOT NULL | 0 |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `products`

Карточка товара (без коммерческих условий продавцов)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `sku` | `text` |  |  |  |
| `slug` | `text` | NOT NULL |  |  |
| `brand_id` | `bigint` |  |  |  |
| `manufacturer_id` | `bigint` |  |  |  |
| `model` | `text` |  |  |  |
| `manufacturer_part_number` | `text` |  |  |  |
| `primary_category_id` | `bigint` | NOT NULL |  |  |
| `country_of_origin` | `character(2)` |  |  |  |
| `status` | `text` | NOT NULL | 'draft'::text |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `extra_attributes` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `version` | `integer` | NOT NULL | 1 |  |
| `published_at` | `timestamp with time zone` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `raw_import_records`

Исходные записи источника (payload) с sha256 для дедупликации и повторной обработки

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `fetched_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `import_job_id` | `bigint` |  |  |  |
| `import_batch_id` | `bigint` |  |  |  |
| `entity_type` | `text` | NOT NULL |  |  |
| `external_key` | `text` | NOT NULL |  |  |
| `payload` | `jsonb` | NOT NULL |  |  |
| `payload_sha256` | `bytea` | NOT NULL |  |  |
| `request_meta` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `process_status` | `text` | NOT NULL | 'pending'::text |  |
| `processed_at` | `timestamp with time zone` |  |  |  |

## `regions`

Регионы (области, города республиканского значения)

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `country_code` | `character(2)` | NOT NULL |  |  |
| `code` | `text` | NOT NULL |  |  |
| `kato_code` | `text` |  |  |  |
| `names` | `jsonb` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `seller_products`

SKU продавца и его сопоставление с вариантом каталога

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `seller_id` | `bigint` | NOT NULL |  |  |
| `seller_sku` | `text` | NOT NULL |  |  |
| `seller_title` | `text` |  |  |  |
| `product_id` | `bigint` |  |  |  |
| `variant_id` | `bigint` |  |  |  |
| `match_status` | `text` | NOT NULL | 'pending'::text |  |
| `match_method` | `text` |  |  |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `sellers`

Продавцы

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `code` | `text` | NOT NULL |  |  |
| `name` | `text` | NOT NULL |  |  |
| `legal_name` | `text` |  |  |  |
| `bin` | `character(12)` |  |  |  |
| `status` | `text` | NOT NULL | 'active'::text |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `source_volume_snapshots`

Подтверждённый объём источника — знаменатель процента покрытия каталога

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `entity_type` | `text` | NOT NULL |  |  |
| `scope` | `text` | NOT NULL | ''::text |  |
| `expected_count` | `bigint` | NOT NULL |  |  |
| `confirmation_method` | `text` | NOT NULL |  |  |
| `evidence` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `import_job_id` | `bigint` |  |  |  |
| `observed_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `stock_items`

Остатки предложения на складах

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `warehouse_id` | `bigint` | NOT NULL |  |  |
| `offer_id` | `bigint` | NOT NULL |  |  |
| `quantity` | `integer` | NOT NULL | 0 |  |
| `reserved` | `integer` | NOT NULL | 0 |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `supplier_purchase_terms`

ОГРАНИЧЕННЫЙ ДОСТУП: закупочные и минимальные цены поставщика; выдаются только с правом purchase:read

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `source_record_id` | `bigint` | NOT NULL |  |  |
| `purchase_price` | `numeric(14,2)` |  |  |  |
| `purchase_currency` | `character(3)` |  |  |  |
| `min_price` | `numeric(14,2)` |  |  |  |
| `min_currency` | `character(3)` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `sync_checkpoints`

Контрольные точки потоков синхронизации для возобновления после сбоя

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `data_source_id` | `bigint` | NOT NULL |  |  |
| `stream` | `text` | NOT NULL |  |  |
| `cursor` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `import_job_id` | `bigint` |  |  |  |
| `last_success_at` | `timestamp with time zone` |  |  |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `unit_conversions`

Коэффициенты пересчёта единиц: to = from * factor + offset

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `from_unit_id` | `bigint` | NOT NULL |  |  |
| `to_unit_id` | `bigint` | NOT NULL |  |  |
| `factor` | `numeric(38,18)` | NOT NULL |  |  |
| `offset` | `numeric(38,18)` | NOT NULL | 0 |  |

## `units`

Единицы измерения; одна базовая единица на физическую величину

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `code` | `text` | NOT NULL |  |  |
| `quantity` | `text` | NOT NULL |  |  |
| `is_base` | `boolean` | NOT NULL | false |  |
| `symbols` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `names` | `jsonb` | NOT NULL | '{}'::jsonb |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `variant_attribute_values`

Типизированный EAV: значения осей варианта

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `variant_id` | `bigint` | NOT NULL |  |  |
| `id` | `bigint` | NOT NULL | identity |  |
| `attribute_id` | `bigint` | NOT NULL |  |  |
| `data_type` | `text` | NOT NULL |  |  |
| `locale` | `character varying(8)` |  |  |  |
| `option_id` | `bigint` |  |  |  |
| `value_string` | `text` |  |  |  |
| `value_integer` | `bigint` |  |  |  |
| `value_decimal` | `numeric` |  |  |  |
| `value_boolean` | `boolean` |  |  |  |
| `value_date` | `date` |  |  |  |
| `value_range` | `numrange` |  |  |  |
| `unit_id` | `bigint` |  |  |  |
| `value_numeric` | `numeric` |  |  |  |
| `raw_value` | `text` |  |  |  |
| `position` | `smallint` | NOT NULL | 0 |  |
| `data_source_id` | `bigint` |  |  |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |

## `warehouses`

Склады и пункты выдачи продавцов

| Колонка | Тип | Null | Default | Описание |
|---|---|---|---|---|
| `id` | `bigint` | NOT NULL | identity |  |
| `seller_id` | `bigint` | NOT NULL |  |  |
| `code` | `text` | NOT NULL |  |  |
| `name` | `text` |  |  |  |
| `city_id` | `bigint` | NOT NULL |  |  |
| `address` | `text` |  |  |  |
| `is_pickup_point` | `boolean` | NOT NULL | false |  |
| `is_active` | `boolean` | NOT NULL | true |  |
| `created_at` | `timestamp with time zone` | NOT NULL | now() |  |
| `updated_at` | `timestamp with time zone` | NOT NULL | now() |  |
