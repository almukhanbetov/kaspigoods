-- KASPIGOODS: описания таблиц и ключевых колонок (источник для docs/DATA_DICTIONARY.md).

-- +goose Up
COMMENT ON TABLE languages IS 'Справочник языков интерфейса и переводов (ru, kk, en)';
COMMENT ON TABLE data_sources IS 'Источники данных; у каждой импортируемой строки есть data_source_id. is_demo=true — демо-данные';
COMMENT ON TABLE import_jobs IS 'Задания импорта и синхронизации (очередь для importer, SKIP LOCKED)';
COMMENT ON TABLE import_batches IS 'Пакеты внутри задания импорта; единица транзакции, повтора и статистики';
COMMENT ON TABLE raw_import_records IS 'Исходные записи источника (payload) с sha256 для дедупликации и повторной обработки';
COMMENT ON TABLE import_errors IS 'Журнал ошибок и предупреждений импорта';
COMMENT ON TABLE sync_checkpoints IS 'Контрольные точки потоков синхронизации для возобновления после сбоя';
COMMENT ON TABLE external_identifiers IS 'Соответствие внешних ключей источника внутренним id (идемпотентный UPSERT)';
COMMENT ON TABLE source_volume_snapshots IS 'Подтверждённый объём источника — знаменатель процента покрытия каталога';
COMMENT ON TABLE catalog_audit_logs IS 'Аудит изменений каталога (партиционирование по месяцам)';
COMMENT ON TABLE api_clients IS 'Клиенты административного API: роль, полномочия, SHA-256 токена или OIDC-субъект';
COMMENT ON TABLE categories IS 'Иерархия категорий неограниченной глубины (parent_id — источник истины)';
COMMENT ON TABLE category_translations IS 'Названия и SEO категорий на ru/kk/en со статусом перевода';
COMMENT ON TABLE category_closure IS 'Closure table: все пары предок-потомок с глубиной; ведётся триггерами';
COMMENT ON TABLE category_external_mappings IS 'Сопоставление категорий внешних классификаторов с внутренним деревом (автоматически proposed, оператор confirmed)';
COMMENT ON TABLE attribute_groups IS 'Группы характеристик для отображения карточки';
COMMENT ON TABLE units IS 'Единицы измерения; одна базовая единица на физическую величину';
COMMENT ON TABLE unit_conversions IS 'Коэффициенты пересчёта единиц: to = from * factor + offset';
COMMENT ON TABLE attributes IS 'Характеристики (динамические атрибуты) с типом данных и единицей';
COMMENT ON TABLE attribute_translations IS 'Названия характеристик на ru/kk/en со статусом перевода';
COMMENT ON TABLE category_attributes IS 'Набор характеристик категории с флагами и правилами; наследуется потомками';
COMMENT ON TABLE attribute_options IS 'Допустимые значения enum/multi_enum (category_id — ограничение поддеревом категории)';
COMMENT ON TABLE attribute_option_translations IS 'Названия значений характеристик на ru/kk/en';
COMMENT ON TABLE countries IS 'Страны ISO 3166-1';
COMMENT ON TABLE manufacturers IS 'Производители';
COMMENT ON TABLE brands IS 'Бренды (торговые марки)';
COMMENT ON TABLE brand_translations IS 'Описания брендов на ru/kk/en';
COMMENT ON TABLE brand_categories IS 'Присутствие брендов в категориях';
COMMENT ON TABLE products IS 'Карточка товара (без коммерческих условий продавцов)';
COMMENT ON TABLE product_translations IS 'Название и описание товара на ru/kk/en со статусом перевода';
COMMENT ON TABLE product_categories IS 'Дополнительные категории товара (основная — products.primary_category_id)';
COMMENT ON TABLE product_variants IS 'Варианты товара (цвет, размер, ...); у каждого товара есть вариант по умолчанию';
COMMENT ON TABLE product_identifiers IS 'Идентификаторы товара: MPN, SKU поставщика, внешние коды';
COMMENT ON TABLE product_barcodes IS 'Штрихкоды GTIN/EAN/UPC/ISBN с нормализацией в GTIN-14';
COMMENT ON TABLE product_attribute_values IS 'Типизированный EAV: значения характеристик товара';
COMMENT ON TABLE variant_attribute_values IS 'Типизированный EAV: значения осей варианта';
COMMENT ON TABLE product_media IS 'Изображения и видео товара с правами использования';
COMMENT ON TABLE product_documents IS 'Документы и сертификаты товара';
COMMENT ON TABLE product_relations IS 'Связи товаров: аксессуары, аналоги, запчасти, комплекты';
COMMENT ON TABLE product_search_documents IS 'Денормализованный поисковый документ товара (GIN-фильтры, FTS)';
COMMENT ON TABLE regions IS 'Регионы (области, города республиканского значения)';
COMMENT ON TABLE cities IS 'Населённые пункты';
COMMENT ON TABLE sellers IS 'Продавцы';
COMMENT ON TABLE seller_products IS 'SKU продавца и его сопоставление с вариантом каталога';
COMMENT ON TABLE offers IS 'Предложение продавца по варианту товара';
COMMENT ON TABLE offer_prices IS 'Текущие цены предложения по городам и периодам действия';
COMMENT ON TABLE price_history IS 'История изменения цен (только вставка, партиционирование по месяцам)';
COMMENT ON TABLE warehouses IS 'Склады и пункты выдачи продавцов';
COMMENT ON TABLE stock_items IS 'Остатки предложения на складах';
COMMENT ON TABLE delivery_methods IS 'Способы доставки';
COMMENT ON TABLE offer_delivery IS 'Условия доставки предложения по городам';

COMMENT ON COLUMN categories.placement_status IS 'unplaced — категория из плоского источника ещё не размещена в дереве; proposed — есть предложение; confirmed — размещение подтверждено';
COMMENT ON COLUMN categories.level IS 'Глубина узла (0 — корень); ведётся триггером';
COMMENT ON COLUMN categories.is_leaf IS 'Нет дочерних категорий; ведётся триггером';
COMMENT ON COLUMN category_external_mappings.match_method IS 'Как найдено сопоставление: one_to_one_import, source_hierarchy, exact_title, fuzzy_title, ... manual';
COMMENT ON COLUMN category_external_mappings.confidence IS 'Уверенность автоматического сопоставителя 0..1';
COMMENT ON COLUMN attributes.options_policy IS 'closed — только из списка; recommended — список рекомендован источником; open — допускается расширение';
COMMENT ON COLUMN category_attributes.applies_to_descendants IS 'Характеристика наследуется всеми потомками категории';
COMMENT ON COLUMN category_attributes.is_excluded IS 'Отменяет унаследованную характеристику для этой категории и её потомков';
COMMENT ON COLUMN category_attributes.validation_rules IS 'JSON: min, max, step, min_length, max_length, pattern, date_min, date_max, min_items, max_items';
COMMENT ON COLUMN product_attribute_values.value_numeric IS 'integer/decimal в единице характеристики (attributes.unit_id); вычисляется триггером';
COMMENT ON COLUMN product_attribute_values.raw_value IS 'Значение в исходном виде из источника';
COMMENT ON COLUMN product_variants.variant_key IS 'Канонический ключ значений осей варианта; вычисляется триггером';
COMMENT ON COLUMN category_translations.translation_method IS 'source — от источника; manual — переводчик; machine — автоматический перевод';
COMMENT ON COLUMN category_translations.review_status IS 'Статус проверки перевода: unreviewed, approved, rejected';
COMMENT ON COLUMN api_clients.permissions IS 'Дополнительные полномочия сверх роли (role_permissions())';
COMMENT ON COLUMN api_clients.auth_type IS 'api_token — Bearer-токен (хранится SHA-256); oidc — JWT от внешнего провайдера';

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT c.oid::regclass AS t FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
           WHERE n.nspname = current_schema() AND c.relkind IN ('r','p') AND obj_description(c.oid, 'pg_class') IS NOT NULL
  LOOP
    EXECUTE format('COMMENT ON TABLE %s IS NULL', r.t);
  END LOOP;
END $$;
-- +goose StatementEnd
