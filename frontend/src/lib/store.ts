import axios from "axios";
import { getLang, type Lang } from "./api";

/**
 * Публичная витрина: клиент без токена администратора (только публичное чтение), типы ответов
 * storefront-endpoint'ов, словарь интерфейса ru/kk/en и разбор параметров фильтров из URL.
 */
export const storeApi = axios.create({ baseURL: "/api/v1", timeout: 60_000 });

export const CITY_KEY = "kaspigoods.city";

storeApi.interceptors.request.use((cfg) => {
  const p = (cfg.params ?? {}) as Record<string, unknown>;
  if (p.lang === undefined) cfg.params = { ...p, lang: getLang() };
  return cfg;
});

// ---------- types ----------

export interface StoreCategory {
  id: number;
  parent_id: number | null;
  code: string;
  slug: string;
  name: string;
  level: number;
  is_leaf: boolean;
  children_count: number;
  product_count: number;
  data_class: string;
  is_demo: boolean;
}

export interface KeySpec {
  code: string;
  name: string;
  value: string;
}

export interface ProductTile {
  id: number;
  slug: string;
  name: string | null;
  brand: string | null;
  brand_slug: string | null;
  primary_category_id: number;
  min_price: number | null;
  currency: string | null;
  offers_count: number;
  has_stock: boolean;
  source: string;
  is_demo: boolean;
  image_url: string | null;
  key_specs: KeySpec[];
}

export interface FacetValue {
  option_id: number;
  code: string;
  name: string;
  count: number;
  selected: boolean;
}

export interface Facet {
  attribute_id: number;
  code: string;
  name: string;
  data_type: string;
  kind: "options" | "boolean" | "number" | "range";
  unit?: string;
  values?: FacetValue[];
  true_count?: number;
  false_count?: number;
  min?: number;
  max?: number;
  products_with_value: number;
  selected: boolean;
  data_class: string;
}

export interface BrandFacet {
  id: number;
  slug: string;
  name: string;
  count: number;
  selected: boolean;
}

export interface ProductPage {
  category_id?: number;
  total: number;
  items: ProductTile[];
  facets?: Facet[];
  brands?: BrandFacet[];
  price_range?: { min: number | null; max: number | null };
}

export interface CatRef {
  id: number;
  slug: string;
  code: string;
  name: string;
  is_demo: boolean;
}

export interface CategoryInfo {
  id: number;
  parent_id: number | null;
  code: string;
  slug: string;
  name: string;
  is_leaf: boolean;
  data_class: string;
  source: string;
  children_count: number;
  path: { id: number; slug: string; name: string; code: string }[];
}

export interface SpecItem {
  code: string;
  name: string;
  value: string;
}

export interface PublicProduct {
  id: number;
  slug: string;
  sku: string | null;
  name: string;
  short_description: string | null;
  description: string | null;
  text_locale: string | null;
  model: string | null;
  manufacturer_part_number: string | null;
  country_of_origin: string | null;
  brand: { id: number; slug: string; name: string } | null;
  manufacturer: string | null;
  category: CatRef;
  path: CatRef[];
  source: string;
  source_name: string;
  is_demo: boolean;
  media: { id: number; url: string | null; alt: string | null; is_primary: boolean; variant_id: number | null }[];
  spec_groups: { code: string | null; name: string; items: SpecItem[] }[];
  variants: {
    id: number;
    sku: string | null;
    is_default: boolean;
    values: SpecItem[];
    barcodes: string[];
    min_price: number | null;
    in_stock: boolean;
  }[];
  offers: {
    seller: string;
    seller_code: string;
    variant_sku: string | null;
    condition: string | null;
    warranty_months: number | null;
    price: number | null;
    currency: string | null;
    price_city: string | null;
    in_stock: boolean;
    stock_available: number;
    is_demo: boolean;
  }[];
  documents: {
    doc_type: string;
    title: string | null;
    document_number: string | null;
    issued_by: string | null;
    issued_at: string | null;
    valid_until: string | null;
    file_url: string | null;
    is_demo: boolean;
  }[];
  barcodes: string[];
  min_price: number | null;
  currency: string | null;
  city: { code: string; name: string } | null;
}

export interface BrandInfo {
  id: number;
  slug: string;
  name: string;
  country_code: string | null;
  website: string | null;
  logo_url: string | null;
  products: number;
  is_demo: boolean;
  source: string;
}

export interface BrandListItem {
  id: number;
  name: string;
  slug: string;
  country_code: string | null;
  is_active: boolean;
  source: string;
  is_demo: boolean;
  products: number;
  categories: number;
}

export interface City {
  id: number;
  code: string;
  name: string;
  region: string;
}

// ---------- formatting ----------

const CURRENCY: Record<string, string> = { KZT: "₸", RUB: "₽", USD: "$", EUR: "€" };

export function fmtPrice(v: number | null | undefined, currency?: string | null): string {
  if (v == null) return "";
  const n = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 2 }).format(v);
  return `${n} ${CURRENCY[currency ?? "KZT"] ?? currency ?? "₸"}`;
}

export function fmtCount(n: number): string {
  return new Intl.NumberFormat("ru-RU").format(n);
}

/** Склонение «товар/товара/товаров» и аналоги для kk/en. */
export function productsWord(n: number, lang: Lang): string {
  if (lang === "en") return n === 1 ? "product" : "products";
  if (lang === "kk") return "тауар";
  const m10 = n % 10, m100 = n % 100;
  if (m10 === 1 && m100 !== 11) return "товар";
  if (m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14)) return "товара";
  return "товаров";
}

// ---------- URL ↔ API params ----------

export const SORTS = ["relevance", "new", "price_asc", "price_desc", "name"] as const;
export type Sort = (typeof SORTS)[number];
export const PAGE_SIZE = 24;

/** Параметры фильтров, которые витрина хранит в URL и передаёт в GET /products без изменений. */
export function isFilterKey(k: string): boolean {
  return /^(f|b|min|max)\.[^.]/.test(k) || k === "brand" || k === "price_min" || k === "price_max" || k === "in_stock";
}

export function productParams(sp: URLSearchParams, extra: Record<string, string | number | undefined>): Record<string, string> {
  const out: Record<string, string> = {};
  sp.forEach((v, k) => {
    if (isFilterKey(k) && v !== "") out[k] = v;
  });
  const page = Math.max(1, Number(sp.get("page") ?? "1") || 1);
  const sort = sp.get("sort");
  if (sort && (SORTS as readonly string[]).includes(sort) && sort !== "relevance") out.sort = sort;
  out.limit = String(PAGE_SIZE);
  out.offset = String((page - 1) * PAGE_SIZE);
  for (const [k, v] of Object.entries(extra)) if (v !== undefined && v !== "") out[k] = String(v);
  return out;
}

export function activeFilterCount(sp: URLSearchParams): number {
  let n = 0;
  sp.forEach((v, k) => {
    if (isFilterKey(k) && v !== "") n++;
  });
  return n;
}

/** Переключает значение в списке через запятую (f.<attr>=a,b; brand=x,y). */
export function toggleListValue(cur: string | null, v: string): string {
  const set = new Set((cur ?? "").split(",").filter(Boolean));
  if (set.has(v)) set.delete(v);
  else set.add(v);
  return [...set].join(",");
}

// ---------- UI dictionary ----------

const dict = {
  allCategories: { ru: "Все категории", kk: "Барлық санаттар", en: "All categories" },
  catalog: { ru: "Каталог", kk: "Каталог", en: "Catalog" },
  searchPlaceholder: { ru: "Поиск товаров", kk: "Тауарларды іздеу", en: "Search products" },
  search: { ru: "Найти", kk: "Іздеу", en: "Search" },
  city: { ru: "Город", kk: "Қала", en: "City" },
  anyCity: { ru: "Все города", kk: "Барлық қалалар", en: "All cities" },
  admin: { ru: "Управление", kk: "Басқару", en: "Admin" },
  home: { ru: "Главная", kk: "Басты бет", en: "Home" },
  brands: { ru: "Бренды", kk: "Брендтер", en: "Brands" },
  popularCategories: { ru: "Категории с товарами", kk: "Тауарлары бар санаттар", en: "Categories with products" },
  newProducts: { ru: "Новые товары", kk: "Жаңа тауарлар", en: "New products" },
  showAll: { ru: "Показать все", kk: "Барлығын көрсету", en: "Show all" },
  price: { ru: "Цена", kk: "Бағасы", en: "Price" },
  from: { ru: "от", kk: "бастап", en: "from" },
  to: { ru: "до", kk: "дейін", en: "to" },
  apply: { ru: "Применить", kk: "Қолдану", en: "Apply" },
  reset: { ru: "Сбросить", kk: "Тазарту", en: "Reset" },
  resetAll: { ru: "Сбросить все фильтры", kk: "Барлық сүзгілерді тазарту", en: "Clear all filters" },
  filters: { ru: "Фильтры", kk: "Сүзгілер", en: "Filters" },
  categories: { ru: "Категории", kk: "Санаттар", en: "Categories" },
  inStock: { ru: "В наличии", kk: "Қолда бар", en: "In stock" },
  yes: { ru: "Да", kk: "Иә", en: "Yes" },
  no: { ru: "Нет", kk: "Жоқ", en: "No" },
  sort: { ru: "Сортировка", kk: "Сұрыптау", en: "Sort" },
  sort_relevance: { ru: "По умолчанию", kk: "Әдепкі", en: "Default" },
  sort_new: { ru: "Новинки", kk: "Жаңалары", en: "Newest" },
  sort_price_asc: { ru: "Сначала дешевле", kk: "Алдымен арзандары", en: "Price: low to high" },
  sort_price_desc: { ru: "Сначала дороже", kk: "Алдымен қымбаттары", en: "Price: high to low" },
  sort_name: { ru: "По названию", kk: "Атауы бойынша", en: "By name" },
  noPrice: { ru: "Нет предложений", kk: "Ұсыныс жоқ", en: "No offers" },
  noProducts: { ru: "Товары не найдены", kk: "Тауарлар табылмады", en: "No products found" },
  noProductsHint: {
    ru: "Измените фильтры или выберите другую категорию.",
    kk: "Сүзгілерді өзгертіңіз немесе басқа санатты таңдаңыз.",
    en: "Change the filters or choose another category.",
  },
  emptyCategory: {
    ru: "В этой категории пока нет опубликованных товаров.",
    kk: "Бұл санатта әзірге жарияланған тауарлар жоқ.",
    en: "There are no published products in this category yet.",
  },
  sellers: { ru: "Продавцы", kk: "Сатушылар", en: "Sellers" },
  specs: { ru: "Характеристики", kk: "Сипаттамалары", en: "Specifications" },
  description: { ru: "Описание", kk: "Сипаттама", en: "Description" },
  variants: { ru: "Варианты товара", kk: "Тауар нұсқалары", en: "Variants" },
  documents: { ru: "Документы", kk: "Құжаттар", en: "Documents" },
  seller: { ru: "Продавец", kk: "Сатушы", en: "Seller" },
  warranty: { ru: "Гарантия", kk: "Кепілдік", en: "Warranty" },
  months: { ru: "мес.", kk: "ай", en: "mo." },
  stock: { ru: "Наличие", kk: "Қолда бар", en: "Availability" },
  outOfStock: { ru: "Нет в наличии", kk: "Қолда жоқ", en: "Out of stock" },
  allCitiesPrice: { ru: "цена для всех городов", kk: "барлық қалалар үшін баға", en: "price for all cities" },
  noOffers: {
    ru: "Предложений продавцов для этого товара пока нет.",
    kk: "Бұл тауарға сатушылардың ұсыныстары әзірге жоқ.",
    en: "There are no seller offers for this product yet.",
  },
  noSpecs: { ru: "Характеристики не заполнены.", kk: "Сипаттамалар толтырылмаған.", en: "No specifications yet." },
  noDescription: { ru: "Описание отсутствует.", kk: "Сипаттама жоқ.", en: "No description." },
  noDocuments: { ru: "Документов нет.", kk: "Құжаттар жоқ.", en: "No documents." },
  noVariants: { ru: "У товара один вариант.", kk: "Тауардың бір нұсқасы бар.", en: "Single variant." },
  brand: { ru: "Бренд", kk: "Бренд", en: "Brand" },
  model: { ru: "Модель", kk: "Үлгі", en: "Model" },
  country: { ru: "Страна производства", kk: "Өндірілген елі", en: "Country of origin" },
  manufacturer: { ru: "Производитель", kk: "Өндіруші", en: "Manufacturer" },
  barcodes: { ru: "Штрихкоды", kk: "Штрихкодтар", en: "Barcodes" },
  source: { ru: "Источник данных", kk: "Деректер көзі", en: "Data source" },
  priceFrom: { ru: "Цена от", kk: "Бағасы", en: "Price from" },
  offersCount: { ru: "предложений", kk: "ұсыныс", en: "offers" },
  demoNotice: {
    ru: "Демонстрационные данные KASPIGOODS: товары, продавцы и цены вымышлены и не являются данными Kaspi.",
    kk: "KASPIGOODS демо-деректері: тауарлар, сатушылар және бағалар ойдан алынған, Kaspi деректері емес.",
    en: "KASPIGOODS demo data: products, sellers and prices are fictional and are not Kaspi data.",
  },
  demoPrice: { ru: "демо-цена", kk: "демо-баға", en: "demo price" },
  noImage: { ru: "Нет фото", kk: "Фото жоқ", en: "No photo" },
  searchResults: { ru: "Результаты поиска", kk: "Іздеу нәтижелері", en: "Search results" },
  searchFor: { ru: "По запросу", kk: "Сұрау бойынша", en: "Results for" },
  enterQuery: { ru: "Введите запрос в строке поиска.", kk: "Іздеу жолына сұрау енгізіңіз.", en: "Type a query in the search bar." },
  foundCategories: { ru: "Подходящие категории", kk: "Сәйкес санаттар", en: "Matching categories" },
  subcategories: { ru: "Подкатегории", kk: "Ішкі санаттар", en: "Subcategories" },
  onlyWithProducts: { ru: "Только с товарами", kk: "Тек тауарлары барлар", en: "With products only" },
  more: { ru: "Ещё", kk: "Тағы", en: "More" },
  less: { ru: "Свернуть", kk: "Жасыру", en: "Less" },
  prev: { ru: "Назад", kk: "Артқа", en: "Previous" },
  next: { ru: "Вперёд", kk: "Алға", en: "Next" },
  brandProducts: { ru: "Товары бренда", kk: "Бренд тауарлары", en: "Brand products" },
  notFound: { ru: "Не найдено", kk: "Табылмады", en: "Not found" },
  productNotFound: {
    ru: "Товар не найден или ещё не опубликован.",
    kk: "Тауар табылмады немесе әлі жарияланбаған.",
    en: "The product was not found or is not published yet.",
  },
  categoryNotFound: { ru: "Категория не найдена.", kk: "Санат табылмады.", en: "Category not found." },
  brandNotFound: { ru: "Бренд не найден.", kk: "Бренд табылмады.", en: "Brand not found." },
  footerNote: {
    ru: "KASPIGOODS — собственный каталог товаров для Казахстана. Данные из PostgreSQL через Backend API. Не является сервисом Kaspi.",
    kk: "KASPIGOODS — Қазақстанға арналған жеке тауар каталогы. Деректер PostgreSQL-ден Backend API арқылы алынады. Kaspi қызметі емес.",
    en: "KASPIGOODS is an independent product catalog for Kazakhstan. Data from PostgreSQL via the Backend API. Not a Kaspi service.",
  },
  heroTitle: {
    ru: "Каталог товаров с подробными характеристиками",
    kk: "Толық сипаттамалары бар тауарлар каталогы",
    en: "Product catalog with detailed specifications",
  },
  heroText: {
    ru: "Категории, фильтры по характеристикам, предложения продавцов и цены — из базы данных KASPIGOODS.",
    kk: "Санаттар, сипаттамалар бойынша сүзгілер, сатушылардың ұсыныстары мен бағалары — KASPIGOODS дерекқорынан.",
    en: "Categories, specification filters, seller offers and prices — from the KASPIGOODS database.",
  },
  categoriesTotal: { ru: "категорий", kk: "санат", en: "categories" },
  productsTotal: { ru: "товаров", kk: "тауар", en: "products" },
  brandsTotal: { ru: "брендов", kk: "бренд", en: "brands" },
  sku: { ru: "Артикул", kk: "Артикул", en: "SKU" },
  docType_declaration_of_conformity: { ru: "Декларация о соответствии", kk: "Сәйкестік декларациясы", en: "Declaration of conformity" },
  issued: { ru: "Выдан", kk: "Берілген", en: "Issued" },
  validUntil: { ru: "Действует до", kk: "Жарамдылық мерзімі", en: "Valid until" },
  fileNotPublished: { ru: "файл не опубликован", kk: "файл жарияланбаған", en: "file not published" },
  textFallback: {
    ru: "Текст показан на другом языке: перевода пока нет.",
    kk: "Мәтін басқа тілде көрсетілген: аудармасы әзірге жоқ.",
    en: "Shown in another language: no translation yet.",
  },
  loading: { ru: "Загрузка…", kk: "Жүктелуде…", en: "Loading…" },
  menu: { ru: "Меню", kk: "Мәзір", en: "Menu" },
  close: { ru: "Закрыть", kk: "Жабу", en: "Close" },
  showFilters: { ru: "Фильтры", kk: "Сүзгілер", en: "Filters" },
  showProducts: { ru: "Показать товары", kk: "Тауарларды көрсету", en: "Show products" },
  emptyCategories: {
    ru: "Остальные категории классификатора (пока без товаров)",
    kk: "Классификатордың қалған санаттары (әзірге тауарсыз)",
    en: "Other classifier categories (no products yet)",
  },
} satisfies Record<string, Record<Lang, string>>;

export type DictKey = keyof typeof dict;

export function tr(lang: Lang, key: DictKey): string {
  return dict[key][lang] ?? dict[key].ru;
}

export function docTypeLabel(lang: Lang, t: string): string {
  const k = `docType_${t}` as DictKey;
  return k in dict ? tr(lang, k) : t;
}
