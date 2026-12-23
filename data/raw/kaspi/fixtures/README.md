# Kaspi API — локальные фикстуры (ДЕМО)

Используются, когда `KASPI_API_TOKEN` не задан (`KASPI_MODE=auto|fixtures`). Данные загружаются
в источник `kaspi_fixtures` (`data_sources.is_demo = true`) и **не являются данными Kaspi**.

| Файл | Ответ endpoint |
|---|---|
| `categories.json` | `GET /shop/api/products/classification/categories` |
| `attributes/<urlescape(category)>.json` | `GET /shop/api/products/classification/attributes?c=` |
| `values/<urlescape(category)>__<urlescape(attribute)>.json` | `GET /shop/api/products/classification/attribute/values?c=&a=` |

Происхождение записей:
- `Master - Exercise notebooks` / «Тетради», `Master - Blenders` / «Блендеры», характеристика обложки тетради
  и её значения — примеры из документации Kaspi (guide.kaspi.kz, q3216–q3218);
- записи с префиксом `DEMO - ` вымышлены и нужны для проверки автоматического сопоставления.

Формат совпадает с документированным, поэтому при появлении токена тот же код читает реальный API.
