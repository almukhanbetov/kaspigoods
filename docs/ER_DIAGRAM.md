# KASPIGOODS — ER-диаграмма

> Формат: Mermaid `erDiagram` (рендерится в GitHub, GitLab и VS Code с расширением Markdown Preview Mermaid).
> Все 51 таблица, разбитые на 5 доменных диаграмм. В каждой показаны PK, FK и ключевые колонки, полный список полей — в [DATABASE_SCHEMA.md](DATABASE_SCHEMA.md).
> Таблицы из других доменов показаны с минимальным набором колонок, чтобы были видны межмодульные связи.
> `data_sources` связана FK `data_source_id` почти со всеми таблицами. На диаграммах показаны только основные из этих связей, чтобы их не перегружать.

## 0. Обзор доменов

```mermaid
flowchart LR
  subgraph REF[Справочники]
    languages; data_sources; countries; units; regions; cities
  end
  subgraph CLS[Классификатор]
    categories; category_closure; category_attributes; attributes; attribute_options
  end
  subgraph CAT[Каталог]
    products; product_variants; product_attribute_values; product_search_documents
  end
  subgraph COM[Коммерция]
    sellers; seller_products; offers; offer_prices; stock_items
  end
  subgraph IMP[Импорт]
    import_jobs; raw_import_records; external_identifiers; sync_checkpoints
  end
  CLS --> CAT --> COM
  IMP -. пишет .-> CLS & CAT & COM
  REF --> CLS & CAT & COM
```

## 1. Классификатор

```mermaid
erDiagram
  languages ||--o{ category_translations : locale
  languages ||--o{ attribute_translations : locale
  languages ||--o{ attribute_option_translations : locale
  data_sources ||--o{ categories : data_source_id
  data_sources ||--o{ attributes : data_source_id
  data_sources ||--o{ category_external_mappings : data_source_id

  categories ||--o{ categories : parent_id
  categories ||--o{ category_translations : category_id
  categories ||--o{ category_closure : ancestor_id
  categories ||--o{ category_closure : descendant_id
  categories ||--o{ category_external_mappings : category_id
  categories ||--o{ category_attributes : category_id
  categories ||--o{ attribute_options : category_id
  attributes ||--o{ category_attributes : attribute_id
  attribute_groups ||--o{ category_attributes : group_id
  attributes ||--o{ attribute_translations : attribute_id
  attributes ||--o{ attribute_options : attribute_id
  attribute_options ||--o{ attribute_option_translations : option_id
  units ||--o{ attributes : unit_id
  units ||--o{ unit_conversions : from_unit_id
  units ||--o{ unit_conversions : to_unit_id

  languages {
    varchar code PK
    text name
  }
  data_sources {
    bigint id PK
    text code UK
    text kind
    bool is_demo
    bool is_authorized
  }
  categories {
    bigint id PK
    bigint parent_id FK
    text code UK
    text slug UK
    smallint level
    int sort_order
    bool is_active
    bool is_leaf
    text placement_status
    bigint data_source_id FK
  }
  category_translations {
    bigint category_id PK,FK
    varchar locale PK,FK
    text name
    bool is_machine_translated
  }
  category_closure {
    bigint ancestor_id PK,FK
    bigint descendant_id PK,FK
    smallint depth
  }
  category_external_mappings {
    bigint id PK
    bigint data_source_id FK
    text external_code
    bigint category_id FK
    text mapping_type
    text status
    jsonb evidence
  }
  attribute_groups {
    bigint id PK
    text code UK
    jsonb names
    bigint data_source_id FK
  }
  attributes {
    bigint id PK
    text code UK
    text data_type UK "UK(id,data_type)"
    bigint unit_id FK
    text options_policy
    bigint data_source_id FK
  }
  attribute_translations {
    bigint attribute_id PK,FK
    varchar locale PK,FK
    text name
    bool is_derived
  }
  category_attributes {
    bigint id PK
    bigint category_id FK "UK(category_id,attribute_id)"
    bigint attribute_id FK
    bigint group_id FK
    bool is_required
    bool is_filterable
    bool is_variant
    bool is_multiple
    jsonb validation_rules
    bool applies_to_descendants
    bool is_excluded
  }
  attribute_options {
    bigint id PK "UK(id,attribute_id)"
    bigint attribute_id FK
    bigint category_id FK
    text code
  }
  attribute_option_translations {
    bigint option_id PK,FK
    varchar locale PK,FK
    text name
  }
  units {
    bigint id PK
    text code UK
    text quantity
    bool is_base
  }
  unit_conversions {
    bigint from_unit_id PK,FK
    bigint to_unit_id PK,FK
    numeric factor
    numeric offset
  }
```

## 2. Бренды, производители, страны

```mermaid
erDiagram
  countries ||--o{ manufacturers : country_code
  countries ||--o{ brands : country_code
  manufacturers ||--o{ brands : manufacturer_id
  brands ||--o{ brand_translations : brand_id
  languages ||--o{ brand_translations : locale
  brands ||--o{ brand_categories : brand_id
  categories ||--o{ brand_categories : category_id
  data_sources ||--o{ brands : data_source_id
  data_sources ||--o{ manufacturers : data_source_id

  countries {
    char code PK
    char iso3 UK
    jsonb names
  }
  manufacturers {
    bigint id PK
    text name
    text normalized_name UK
    char country_code FK
    bigint data_source_id FK
  }
  brands {
    bigint id PK
    text name
    text normalized_name UK
    text slug UK
    bigint manufacturer_id FK
    char country_code FK
    bigint data_source_id FK
  }
  brand_translations {
    bigint brand_id PK,FK
    varchar locale PK,FK
    text description
  }
  brand_categories {
    bigint brand_id PK,FK
    bigint category_id PK,FK
    bool is_confirmed
  }
  categories {
    bigint id PK
  }
  languages {
    varchar code PK
  }
  data_sources {
    bigint id PK
  }
```

## 3. Товарный каталог

```mermaid
erDiagram
  categories ||--o{ products : primary_category_id
  brands ||--o{ products : brand_id
  manufacturers ||--o{ products : manufacturer_id
  countries ||--o{ products : country_of_origin
  data_sources ||--o{ products : data_source_id
  products ||--o{ product_translations : product_id
  languages ||--o{ product_translations : locale
  products ||--o{ product_categories : product_id
  categories ||--o{ product_categories : category_id
  products ||--|{ product_variants : product_id
  products ||--o{ product_identifiers : product_id
  product_variants ||--o{ product_identifiers : "variant_id,product_id"
  products ||--o{ product_barcodes : product_id
  product_variants ||--o{ product_barcodes : "variant_id,product_id"
  products ||--o{ product_attribute_values : product_id
  attributes ||--o{ product_attribute_values : "attribute_id,data_type"
  attribute_options ||--o{ product_attribute_values : "option_id,attribute_id"
  units ||--o{ product_attribute_values : unit_id
  product_variants ||--o{ variant_attribute_values : variant_id
  attributes ||--o{ variant_attribute_values : "attribute_id,data_type"
  attribute_options ||--o{ variant_attribute_values : "option_id,attribute_id"
  products ||--o{ product_media : product_id
  product_variants ||--o{ product_media : "variant_id,product_id"
  products ||--o{ product_documents : product_id
  products ||--o{ product_relations : product_id
  products ||--o{ product_relations : related_product_id
  products ||--|| product_search_documents : product_id
  categories ||--o{ product_search_documents : primary_category_id
  brands ||--o{ product_search_documents : brand_id

  products {
    bigint id PK
    text sku UK
    text slug UK
    bigint brand_id FK
    bigint manufacturer_id FK
    text model
    text manufacturer_part_number
    bigint primary_category_id FK
    char country_of_origin FK
    text status
    bigint data_source_id FK
    jsonb extra_attributes
    int version
  }
  product_translations {
    bigint product_id PK,FK
    varchar locale PK,FK
    text name
    text description
  }
  product_categories {
    bigint product_id PK,FK
    bigint category_id PK,FK
  }
  product_variants {
    bigint id PK "UK(id,product_id)"
    bigint product_id FK
    text sku UK
    text variant_key "UK(product_id,variant_key)"
    bool is_default
    text status
  }
  product_identifiers {
    bigint id PK
    bigint product_id FK
    bigint variant_id FK
    text id_type "UK(id_type,scope,value)"
    text scope
    text value
  }
  product_barcodes {
    bigint id PK
    bigint product_id FK
    bigint variant_id FK
    text barcode_type
    text value
    text gtin14 UK
  }
  product_attribute_values {
    bigint product_id PK,FK
    bigint id PK
    bigint attribute_id FK
    text data_type FK
    varchar locale FK
    bigint option_id FK
    text value_string
    bigint value_integer
    numeric value_decimal
    bool value_boolean
    date value_date
    numrange value_range
    bigint unit_id FK
    numeric value_numeric_base
    smallint position
  }
  variant_attribute_values {
    bigint variant_id PK,FK
    bigint id PK
    bigint attribute_id FK
    text data_type FK
    bigint option_id FK
    text value_string
    numeric value_decimal
  }
  product_media {
    bigint id PK
    bigint product_id FK
    bigint variant_id FK
    text media_type
    text source_url
    text license_type
    bool rights_confirmed
  }
  product_documents {
    bigint id PK
    bigint product_id FK
    text doc_type
    text document_number
    date valid_until
  }
  product_relations {
    bigint product_id PK,FK
    bigint related_product_id PK,FK
    text relation_type PK
  }
  product_search_documents {
    bigint product_id PK,FK
    bigint primary_category_id FK
    bigint_array category_ids
    bigint brand_id FK
    bigint_array option_ids
    tsvector search_vector
    numeric min_price
  }
  categories {
    bigint id PK
  }
  brands {
    bigint id PK
  }
  manufacturers {
    bigint id PK
  }
  countries {
    char code PK
  }
  attributes {
    bigint id PK
    text data_type
  }
  attribute_options {
    bigint id PK
    bigint attribute_id
  }
  units {
    bigint id PK
  }
  languages {
    varchar code PK
  }
  data_sources {
    bigint id PK
  }
```

## 4. Коммерческие данные

```mermaid
erDiagram
  countries ||--o{ regions : country_code
  regions ||--o{ cities : region_id
  data_sources ||--o{ sellers : data_source_id
  sellers ||--o{ seller_products : seller_id
  products ||--o{ seller_products : product_id
  product_variants ||--o{ seller_products : "variant_id,product_id"
  seller_products ||--o{ offers : seller_product_id
  offers ||--o{ offer_prices : offer_id
  cities ||--o{ offer_prices : city_id
  offers ||--o{ price_history : offer_id
  cities ||--o{ price_history : city_id
  import_jobs ||--o{ price_history : import_job_id
  sellers ||--o{ warehouses : seller_id
  cities ||--o{ warehouses : city_id
  warehouses ||--o{ stock_items : warehouse_id
  offers ||--o{ stock_items : offer_id
  offers ||--o{ offer_delivery : offer_id
  delivery_methods ||--o{ offer_delivery : delivery_method_id
  cities ||--o{ offer_delivery : city_id

  regions {
    bigint id PK
    char country_code FK
    text code UK
    text kato_code UK
    jsonb names
  }
  cities {
    bigint id PK
    bigint region_id FK
    text code UK
    text kato_code UK
    jsonb names
  }
  sellers {
    bigint id PK
    text code UK
    text name
    char bin UK
    text status
    bigint data_source_id FK
  }
  seller_products {
    bigint id PK
    bigint seller_id FK "UK(seller_id,seller_sku)"
    text seller_sku
    bigint product_id FK
    bigint variant_id FK
    text match_status
    text match_method
  }
  offers {
    bigint id PK
    bigint seller_product_id FK "UK(seller_product_id,condition)"
    text condition
    text status
  }
  offer_prices {
    bigint id PK
    bigint offer_id FK
    bigint city_id FK
    text price_type
    numeric amount
    char currency
    timestamptz valid_from
    timestamptz valid_to
  }
  price_history {
    timestamptz recorded_at PK
    bigint id PK
    bigint offer_id FK
    bigint city_id FK
    numeric old_amount
    numeric new_amount
    bigint import_job_id FK
  }
  warehouses {
    bigint id PK
    bigint seller_id FK "UK(seller_id,code)"
    text code
    bigint city_id FK
  }
  stock_items {
    bigint id PK
    bigint warehouse_id FK "UK(warehouse_id,offer_id)"
    bigint offer_id FK
    int quantity
    int reserved
  }
  delivery_methods {
    bigint id PK
    text code UK
    jsonb names
  }
  offer_delivery {
    bigint id PK
    bigint offer_id FK
    bigint delivery_method_id FK
    bigint city_id FK
    numeric price
    smallint min_days
    smallint max_days
  }
  countries {
    char code PK
  }
  products {
    bigint id PK
  }
  product_variants {
    bigint id PK
    bigint product_id
  }
  data_sources {
    bigint id PK
  }
  import_jobs {
    bigint id PK
  }
```

## 5. Импорт, синхронизация, аудит, доступ

```mermaid
erDiagram
  data_sources ||--o{ import_jobs : data_source_id
  import_jobs ||--o{ import_batches : import_job_id
  import_jobs ||--o{ import_errors : import_job_id
  import_batches ||--o{ import_errors : import_batch_id
  raw_import_records ||--o{ import_errors : raw_import_record_id
  data_sources ||--o{ raw_import_records : data_source_id
  import_jobs ||--o{ raw_import_records : import_job_id
  import_batches ||--o{ raw_import_records : import_batch_id
  data_sources ||--o{ sync_checkpoints : data_source_id
  import_jobs ||--o{ sync_checkpoints : import_job_id
  data_sources ||--o{ external_identifiers : data_source_id
  data_sources ||--o{ source_volume_snapshots : data_source_id
  import_jobs ||--o{ source_volume_snapshots : import_job_id
  import_jobs ||--o{ catalog_audit_logs : import_job_id

  data_sources {
    bigint id PK
    text code UK
    text kind
    bool is_demo
    bool is_authorized
  }
  import_jobs {
    bigint id PK
    bigint data_source_id FK
    text job_type
    text status
    bool is_dry_run
    jsonb params
    jsonb stats
    timestamptz heartbeat_at
  }
  import_batches {
    bigint id PK
    bigint import_job_id FK "UK(import_job_id,stage,seq)"
    text stage
    int seq
    text status
    smallint attempt
    text input_ref
  }
  raw_import_records {
    bigint id PK
    bigint data_source_id FK
    bigint import_job_id FK
    bigint import_batch_id FK
    text entity_type
    text external_key
    jsonb payload
    bytea payload_sha256 "UK(source,entity,key,sha)"
    text process_status
  }
  import_errors {
    bigint id PK
    bigint import_job_id FK
    bigint import_batch_id FK
    bigint raw_import_record_id FK
    text severity
    text error_code
    bool is_retryable
  }
  sync_checkpoints {
    bigint id PK
    bigint data_source_id FK "UK(data_source_id,stream)"
    text stream
    jsonb cursor
    bigint import_job_id FK
  }
  external_identifiers {
    bigint id PK
    bigint data_source_id FK "UK(source,entity_type,external_id)"
    text entity_type
    text external_id
    bigint entity_id "polymorphic"
  }
  source_volume_snapshots {
    bigint id PK
    bigint data_source_id FK
    text entity_type
    text scope
    bigint expected_count
    text confirmation_method
    bigint import_job_id FK
  }
  catalog_audit_logs {
    timestamptz occurred_at PK
    bigint id PK
    text actor_type
    text action
    text entity_type
    bigint entity_id
    bigint import_job_id FK
    jsonb changes
  }
  api_clients {
    bigint id PK
    text name UK
    text role
    bytea token_sha256 UK
    bool is_active
  }
```

`api_clients` не связана FK с другими таблицами. Действия клиента попадают в `catalog_audit_logs` как `actor_type = 'api_client'`, `actor_id = api_clients.id`.
