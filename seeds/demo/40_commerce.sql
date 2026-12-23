-- ДЕМО-ДАННЫЕ (источник demo). НЕ являются данными Kaspi: продавцы, цены и остатки вымышленные.
SELECT set_config('kaspigoods.seed_source', 'demo', true);

SELECT pg_temp.seller('demo-seller-electronics', 'Демо-магазин «Электроника»');
SELECT pg_temp.seller('demo-seller-build',       'Демо-магазин «Стройка и дом»');
SELECT pg_temp.seller('demo-seller-fashion',     'Демо-магазин «Мода»');

SELECT pg_temp.warehouse('demo-seller-electronics', 'ALA-1', 'almaty',   'г. Алматы, демо-адрес 1');
SELECT pg_temp.warehouse('demo-seller-electronics', 'AST-1', 'astana',   'г. Астана, демо-адрес 1');
SELECT pg_temp.warehouse('demo-seller-build',       'ALA-1', 'almaty',   'г. Алматы, демо-адрес 2');
SELECT pg_temp.warehouse('demo-seller-build',       'SHY-1', 'shymkent', 'г. Шымкент, демо-адрес 1');
SELECT pg_temp.warehouse('demo-seller-fashion',     'ALA-1', 'almaty',   'г. Алматы, демо-адрес 3');

-- Один товар у нескольких продавцов с разными ценами и остатками
SELECT pg_temp.offer('demo-seller-electronics', 'E-X1-BLK-128', 'DEMO-PHONE-001', 'DEMO-PHONE-001-BLK-128', 289990, 12, 'ALA-1');
SELECT pg_temp.offer('demo-seller-electronics', 'E-X1-BLK-256', 'DEMO-PHONE-001', 'DEMO-PHONE-001-BLK-256', 329990, 5,  'AST-1');
SELECT pg_temp.offer('demo-seller-build',       'B-X1-BLU-128', 'DEMO-PHONE-001', 'DEMO-PHONE-001-BLU-128', 284500, 3,  'ALA-1');
SELECT pg_temp.offer('demo-seller-electronics', 'E-L5-GRY',     'DEMO-PHONE-002', 'DEMO-PHONE-002-GRY-64',  99990, 30, 'ALA-1');
SELECT pg_temp.offer('demo-seller-electronics', 'E-DBP14',      'DEMO-LAPTOP-001', NULL, 649990, 4, 'ALA-1');
SELECT pg_temp.offer('demo-seller-electronics', 'E-DBA13',      'DEMO-LAPTOP-002', NULL, 419990, 7, 'AST-1');
SELECT pg_temp.offer('demo-seller-electronics', 'E-TAUK',       'DEMO-ADAPT-001',  NULL, 2490, 100, 'ALA-1');
SELECT pg_temp.offer('demo-seller-build',       'B-TAUK',       'DEMO-ADAPT-001',  NULL, 2290, 40, 'SHY-1');
SELECT pg_temp.offer('demo-seller-build',       'B-T3U',        'DEMO-ADAPT-002',  NULL, 6990, 25, 'ALA-1');
SELECT pg_temp.offer('demo-seller-build',       'B-CD18',       'DEMO-DRILL-001',  NULL, 54990, 8, 'ALA-1');
SELECT pg_temp.offer('demo-seller-build',       'B-ID750',      'DEMO-DRILL-002',  NULL, 32990, 6, 'SHY-1');
SELECT pg_temp.offer('demo-seller-build',       'B-K1',         'DEMO-FAUC-001',   NULL, 38990, 10, 'ALA-1');
SELECT pg_temp.offer('demo-seller-build',       'B-B2',         'DEMO-FAUC-002',   NULL, 27990, 9, 'ALA-1');
SELECT pg_temp.offer('demo-seller-build',       'B-TK25',       'DEMO-MIX-001',    NULL, 3490, 300, 'SHY-1');
SELECT pg_temp.offer('demo-seller-build',       'B-GS30',       'DEMO-MIX-002',    NULL, 4290, 0, 'SHY-1');
SELECT pg_temp.offer('demo-seller-fashion',     'F-BASIC-BS',   'DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-BLK-S', 5990, 15, 'ALA-1');
SELECT pg_temp.offer('demo-seller-fashion',     'F-BASIC-BM',   'DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-BLK-M', 5990, 20, 'ALA-1');
SELECT pg_temp.offer('demo-seller-fashion',     'F-BASIC-WM',   'DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-WHT-M', 5990, 0,  'ALA-1');
SELECT pg_temp.offer('demo-seller-fashion',     'F-RUN1-42',    'DEMO-SNKR-001',   'DEMO-SNKR-001-42', 24990, 6, 'ALA-1');
SELECT pg_temp.offer('demo-seller-build',       'B-SOFA-C280',  'DEMO-SOFA-001',   NULL, 389990, 2, 'ALA-1', 7);
SELECT pg_temp.offer('demo-seller-electronics', 'E-NF350',      'DEMO-FRIDGE-001', NULL, 279990, 3, 'ALA-1', 5);
SELECT pg_temp.offer('demo-seller-electronics', 'E-SBS560',     'DEMO-FRIDGE-002', NULL, 559990, 1, 'AST-1', 5);
SELECT pg_temp.offer('demo-seller-build',       'B-IG-205',     'DEMO-TIRE-001',   NULL, 42990, 16, 'ALA-1');

-- Поисковые документы учитывают цены и остатки
SELECT refresh_product_search_document(id) FROM products WHERE sku LIKE 'DEMO-%';

-- Пример механизма сопоставления внешнего классификатора (демо-источник, вымышленные внешние коды):
--  * подтверждённое 1:1 (как будет при импорте плоского классификатора Kaspi);
--  * автоматическое предложение (fuzzy_title) — ожидает подтверждения оператором.
INSERT INTO external_categories (data_source_id, external_code, names, level, path_codes)
VALUES (pg_temp.cur_src(), 'DEMO-EXT - Smartphones', '{"ru":"Смартфоны"}', 0, ARRAY['DEMO-EXT - Smartphones']),
       (pg_temp.cur_src(), 'DEMO-EXT - Travel adapters', '{"ru":"Переходники для путешествий"}', 0, ARRAY['DEMO-EXT - Travel adapters'])
ON CONFLICT (data_source_id, external_code) DO UPDATE SET path_codes = EXCLUDED.path_codes
  WHERE external_categories.path_codes IS DISTINCT FROM EXCLUDED.path_codes;

INSERT INTO category_external_mappings (data_source_id, external_code, external_title, category_id, mapping_type, status,
       match_method, confidence, evidence, confirmed_by, confirmed_at)
SELECT pg_temp.cur_src(), x.code, x.title, c.id, 'exact', x.status, x.method, x.conf, x.ev::jsonb,
       CASE WHEN x.status = 'confirmed' THEN 'seed:demo' END, CASE WHEN x.status = 'confirmed' THEN now() END
FROM (VALUES
  ('DEMO-EXT - Smartphones', 'Смартфоны', 'demo.phones.smartphones', 'confirmed', 'one_to_one_import', 1.0,
   '{"rule":"one internal category per external category"}'),
  ('DEMO-EXT - Travel adapters', 'Переходники для путешествий', 'demo.construction.electrical.extensions.adapters', 'proposed', 'fuzzy_title', 0.72,
   '{"similarity":0.72,"compared":"Переходники для путешествий ~ Переходники и адаптеры"}')
) AS x(code, title, cat, status, method, conf, ev)
JOIN categories c ON c.code = x.cat
ON CONFLICT (data_source_id, external_code, category_id) DO NOTHING;

-- подтверждённое точное сопоставление фиксируется внешним идентификатором (как делает оператор/импорт)
INSERT INTO external_identifiers (data_source_id, entity_type, external_id, entity_id)
SELECT m.data_source_id, 'category', m.external_code, m.category_id
FROM category_external_mappings m
WHERE m.data_source_id = pg_temp.cur_src() AND m.status = 'confirmed' AND m.mapping_type = 'exact'
ON CONFLICT (data_source_id, entity_type, external_id) DO NOTHING;
