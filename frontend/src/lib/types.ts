// Типы ответов backend KASPIGOODS (internal/classifier, internal/catalog).

export interface Translation {
  locale: string;
  name: string;
  description?: string | null;
  translation_method: string;
  translation_provider?: string | null;
  translated_from?: string | null;
  review_status: string;
  reviewed_by?: string | null;
}

export interface CategoryNode {
  id: number;
  parent_id: number | null;
  code: string;
  slug: string;
  level: number;
  is_leaf: boolean;
  is_active: boolean;
  placement_status: string;
  data_class: string;
  source: string;
  name: string;
  name_locale: string;
  name_translation_method: string;
  name_review_status: string;
  children_count: number;
}

export interface Synonym {
  id: number;
  entity_id: number;
  locale: string;
  term: string;
  kind: string;
  translation_method: string;
  review_status: string;
  source: string;
}

export interface CategoryMapping {
  id: number;
  source: string;
  source_is_demo: boolean;
  external_code: string;
  external_names: Record<string, string> | null;
  external_path?: string | null;
  category_id: number | null;
  category_name?: string | null;
  category_path?: string | null;
  mapping_type: string;
  status: string;
  match_method: string | null;
  confidence: number | null;
  evidence: unknown;
  confirmed_by?: string | null;
  is_present_in_source: boolean;
}

export interface CategoryDetail extends CategoryNode {
  translations: Translation[];
  missing_locales: string[];
  path: CategoryNode[];
  external_mappings: CategoryMapping[];
  synonyms: Synonym[];
  metadata: Record<string, unknown>;
  products_count: number;
  effective_attributes_count: number;
}

export interface OptionInfo {
  id: number;
  code: string;
  name: string;
  category_id?: number | null;
  sort_order: number;
  is_active: boolean;
  source: string;
  translations?: Translation[];
}

export interface CategoryAttribute {
  id: number;
  code: string;
  name: string;
  name_is_code: boolean;
  data_type: string;
  unit: string | null;
  options_policy: string;
  is_localizable: boolean;
  defined_in_category_id: number;
  defined_in_category_code: string;
  inherited_depth: number;
  is_inherited: boolean;
  is_required: boolean;
  is_filterable: boolean;
  is_searchable: boolean;
  is_comparable: boolean;
  is_variant: boolean;
  is_multiple: boolean;
  validation_rules: Record<string, unknown>;
  binding_status: string;
  attribute_status: string;
  data_class: string;
  source: string;
  options?: OptionInfo[];
}

export interface AttributeGroupView {
  id: number | null;
  code: string;
  name: string;
  required: CategoryAttribute[];
  optional: CategoryAttribute[];
}

export interface CategoryAttributesResponse {
  category_id: number;
  locale: string;
  total: number;
  required: number;
  groups: AttributeGroupView[];
  items: CategoryAttribute[];
}

export interface AttributeRef {
  id: number;
  code: string;
  name: string;
  name_is_code: boolean;
  data_type: string;
  unit: string | null;
  options_policy: string;
  status: string;
  data_class: string;
  source: string;
  bound_categories: number;
  options_count: number;
}

export interface AttrMapping {
  id: number;
  source: string;
  external_attribute_id: number;
  external_code: string;
  external_names: Record<string, string> | null;
  external_type: string;
  external_unit: string | null;
  derived_code_label?: string | null;
  attribute_id: number;
  attribute_code: string;
  attribute_name: string;
  attribute_type: string;
  status: string;
  match_method: string;
  confidence: number | null;
  evidence: unknown;
  value_transform: unknown;
  confirmed_by?: string | null;
}

export interface AttributeDetail extends AttributeRef {
  metadata: Record<string, unknown>;
  translations: Translation[];
  synonyms: Synonym[];
  options: OptionInfo[];
  mappings: AttrMapping[];
}

export interface Binding {
  id: number;
  category_id: number;
  category_code: string;
  category_name: string;
  category_path: string;
  group: string | null;
  group_id: number | null;
  is_required: boolean;
  is_filterable: boolean;
  is_variant: boolean;
  is_multiple: boolean;
  is_excluded: boolean;
  applies_to_descendants: boolean;
  status: string;
  source: string;
  is_demo: boolean;
  effective_in_categories: number;
  products_with_values: number;
}

export interface AttributeGroup {
  id: number;
  code: string;
  name: string;
  sort_order: number;
  source: string;
  is_demo: boolean;
  bindings: number;
  translations: Translation[];
}

export interface Unit {
  id: number;
  code: string;
  quantity: string;
  is_base: boolean;
  symbols: Record<string, string>;
  names: Record<string, string>;
}

export interface StatusCount {
  entity: string;
  label: string;
  confirmed: number;
  unconfirmed: number;
  demo: number;
  total: number;
}

export interface ImportJob {
  id: number;
  source: string;
  source_is_demo: boolean;
  job_type: string;
  status: string;
  is_dry_run: boolean;
  params: Record<string, unknown>;
  stats: Record<string, unknown>;
  triggered_by: string;
  error_message: string | null;
  errors: number;
  warnings: number;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
}

export interface Issue {
  severity: string;
  code: string;
  message: string;
  external_code?: string;
  line?: number;
  field?: string;
  value?: string;
}

export interface JobDetail {
  id: number;
  source: string;
  job_type: string;
  status: string;
  is_dry_run: boolean;
  params: Record<string, unknown>;
  stats: Record<string, unknown>;
  error_message: string | null;
  started_at: string | null;
  finished_at: string | null;
  issues: Issue[];
}

export interface Overview {
  categories: number;
  root_categories: number;
  subcategories: number;
  leaf_categories: number;
  attributes: number;
  attribute_groups: number;
  attribute_options: number;
  products: number;
  products_by_status: Record<string, number>;
  variants: number;
  brands: number;
  manufacturers: number;
  sellers: number;
  offers: number;
  sources: number;
  units: number;
  categories_by_class: Record<string, number>;
  confirmation: StatusCount[];
  recent_imports: ImportJob[];
}

export interface Brand {
  id: number;
  name: string;
  slug: string;
  display_name: string | null;
  manufacturer: string | null;
  country_code: string | null;
  website: string | null;
  is_active: boolean;
  source: string;
  is_demo: boolean;
  products: number;
  categories: number;
}

export interface Manufacturer {
  id: number;
  name: string;
  legal_name: string | null;
  country_code: string | null;
  website: string | null;
  source: string;
  is_demo: boolean;
  brands: number;
  products: number;
}

export interface Seller {
  id: number;
  code: string;
  name: string;
  legal_name: string | null;
  bin: string | null;
  status: string;
  source: string;
  is_demo: boolean;
  seller_products: number;
  matched_products: number;
  active_offers: number;
  warehouses: number;
}

export interface Country {
  code: string;
  name: string;
}

export interface DataSource {
  id: number;
  code: string;
  name: string;
  kind: string;
  base_url: string | null;
  is_demo: boolean;
  is_authorized: boolean;
  is_active: boolean;
  usage_scope: string;
  license_status: string;
  license_notes: string | null;
  config: Record<string, unknown>;
  counts: Record<string, number>;
  last_import: ImportJob | null;
}

export interface ProductListItem {
  id: number;
  sku: string | null;
  slug: string;
  name: string | null;
  brand: string | null;
  model: string | null;
  primary_category_id: number;
  primary_category_code: string;
  primary_category_name: string;
  status: string;
  variants: number;
  attribute_values: number;
  min_price: number | null;
  offers: number;
  source: string;
  is_demo: boolean;
  updated_at: string;
}

export interface CategoryRef {
  id: number;
  code: string;
  name: string;
  path: string;
  is_leaf: boolean;
  is_active: boolean;
  is_primary: boolean;
  data_class: string;
  source: string;
}

export interface ProductTranslation {
  locale: string;
  name: string;
  short_description: string | null;
  description: string | null;
  translation_method: string;
  translation_provider: string | null;
  review_status: string;
}

export interface AttrValue {
  id: number;
  attribute_id: number;
  attribute_code: string;
  attribute_name: string;
  data_type: string;
  locale: string | null;
  option_id: number | null;
  option_code: string | null;
  value_string: string | null;
  value_integer: number | null;
  value_decimal: string | null;
  value_boolean: boolean | null;
  value_date: string | null;
  value_range: string | null;
  unit: string | null;
  value_normalized: string | null;
  attribute_unit: string | null;
  display: string;
  position: number;
  source: string | null;
  in_category: boolean;
  group_name: string | null;
}

export interface Variant {
  id: number;
  sku: string | null;
  variant_key: string | null;
  is_default: boolean;
  status: string;
  sort_order: number;
  values: AttrValue[];
  barcodes: string[];
}

export interface Media {
  id: number;
  variant_id: number | null;
  media_type: string;
  source_url: string | null;
  storage_key: string | null;
  mime_type: string | null;
  width: number | null;
  height: number | null;
  alt: Record<string, string>;
  is_primary: boolean;
  sort_order: number;
  license_type: string;
  rights_holder: string | null;
  rights_confirmed: boolean;
  source: string | null;
}

export interface Identifier {
  id: number;
  kind: "identifier" | "barcode";
  type: string;
  scope: string;
  value: string;
  gtin14?: string | null;
  check_digit_valid?: boolean | null;
  is_primary: boolean;
  variant_id: number | null;
  variant_sku: string | null;
  source: string | null;
}

export interface Price {
  city: string | null;
  price_type: string;
  amount: number;
  currency: string;
  valid_from: string;
  valid_to: string | null;
  is_current: boolean;
}

export interface Offer {
  seller_id: number;
  seller_code: string;
  seller: string;
  seller_sku: string;
  seller_title: string | null;
  match_status: string;
  match_method: string | null;
  variant_sku: string | null;
  offer_id: number | null;
  condition: string | null;
  status: string | null;
  warranty_months: number | null;
  stock_available: number;
  prices: Price[];
  source: string;
  source_is_demo: boolean;
}

export interface SourceUse {
  source: string;
  name: string;
  kind: string;
  is_demo: boolean;
  entity: string;
  count: number;
}

export interface Violation {
  error_code: string;
  attribute_id: number | null;
  variant_id: number | null;
  message: string;
}

export interface ProductCard {
  id: number;
  sku: string | null;
  slug: string;
  brand_id: number | null;
  brand: string | null;
  manufacturer_id: number | null;
  manufacturer: string | null;
  model: string | null;
  manufacturer_part_number: string | null;
  country_of_origin: string | null;
  status: string;
  version: number;
  source: string;
  source_name: string;
  is_demo: boolean;
  extra_attributes: Record<string, unknown>;
  published_at: string | null;
  created_at: string;
  updated_at: string;
  name: string | null;
  primary_category: CategoryRef;
  categories: CategoryRef[];
  translations: ProductTranslation[];
  values: AttrValue[];
  variants: Variant[];
  media: Media[];
  identifiers: Identifier[];
  offers: Offer[];
  sources: SourceUse[];
  validation: Violation[];
}

export interface ValueInput {
  attribute_id: number;
  option_ids?: number[];
  string?: string;
  locale?: string;
  number?: string;
  unit?: string;
  boolean?: boolean;
  date?: string;
  range_min?: string;
  range_max?: string;
}

export interface ProductInput {
  sku?: string | null;
  slug?: string | null;
  brand_id?: number | null;
  manufacturer_id?: number | null;
  model?: string | null;
  manufacturer_part_number?: string | null;
  country_of_origin?: string | null;
  primary_category_id: number;
  extra_category_ids: number[];
  status: string;
  source?: string;
  names: Record<string, string>;
  short_descriptions: Record<string, string>;
  descriptions: Record<string, string>;
  version?: number;
  values?: ValueInput[];
}
