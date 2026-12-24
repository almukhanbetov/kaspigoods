# data/catalog — редакционные данные KASPIGOODS

Это **не данные Kaspi**, а собственные решения KASPIGOODS. Источник — `kaspigoods_core`. Всё загружается со статусом `proposed` / `unreviewed` и ждёт подтверждения оператором.

| Файл | Что | Загрузка |
|---|---|---|
| `core_attributes.json` | Базовый набор из 8 универсальных необязательных характеристик (модель, цвет, материал, вес, длина, ширина, высота, гарантийный срок). Привязан к верхнему уровню Google Product Taxonomy и наследуется вниз. | `make core-attributes` |
| `core_translations_kk_*.csv` | Казахские названия характеристик, групп и цветов. **Черновики, подготовленные ИИ-ассистентом**, записываются как `machine`, провайдер `kaspigoods-editorial-draft`, `unreviewed`. Перед утверждением их проверяет носитель языка. | `make core-attributes` |
| `category_synonyms.csv` | Синонимы категорий Google (ru, en, kk). kk — черновики (`machine`, `unreviewed`). | `make core-synonyms` |
| `demo/supplier_attributes.json`, `demo/attribute_synonyms.csv` | **ДЕМО**: вымышленный поставщик для показа сопоставления характеристик (названия, синонимы, единицы, значения). | `make demo-supplier` |
