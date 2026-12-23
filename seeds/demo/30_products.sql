-- ДЕМО-ДАННЫЕ (источник demo). НЕ являются данными Kaspi. Бренды и модели вымышленные.
-- Штрихкоды — из диапазона GS1 200–299 (внутренняя нумерация), не совпадают с реальными GTIN.
-- Значения с суффиксом @unit заданы в другой единице и приводятся к единице характеристики триггером.
SELECT set_config('kaspigoods.seed_source', 'demo', true);

-- ---------- Бренды (вымышленные) ----------
SELECT pg_temp.brand('DemoMobile', 'demomobile', 'CN', 'Демонстрационный бренд смартфонов');
SELECT pg_temp.brand('DemoBook',   'demobook',   'CN', 'Демонстрационный бренд ноутбуков');
SELECT pg_temp.brand('VoltDemo',   'voltdemo',   'KZ', 'Демонстрационный бренд электротоваров');
SELECT pg_temp.brand('DemoTools',  'demotools',  'DE', 'Демонстрационный бренд инструментов');
SELECT pg_temp.brand('AquaDemo',   'aquademo',   'IT', 'Демонстрационный бренд сантехники');
SELECT pg_temp.brand('StroyDemo',  'stroydemo',  'KZ', 'Демонстрационный бренд строительных смесей');
SELECT pg_temp.brand('DemoWear',   'demowear',   'TR', 'Демонстрационный бренд одежды');
SELECT pg_temp.brand('DemoStep',   'demostep',   'VN', 'Демонстрационный бренд обуви');
SELECT pg_temp.brand('DemoMebel',  'demomebel',  'KZ', 'Демонстрационный бренд мебели');
SELECT pg_temp.brand('DemoHome',   'demohome',   'KR', 'Демонстрационный бренд бытовой техники');
SELECT pg_temp.brand('DemoAuto',   'demoauto',   'JP', 'Демонстрационный бренд шин');

INSERT INTO brand_categories (brand_id, category_id, is_confirmed, data_source_id)
SELECT b.id, c.id, true, pg_temp.cur_src()
FROM (VALUES ('demomobile','demo.phones.smartphones'), ('demobook','demo.computers.laptops'),
             ('voltdemo','demo.construction.electrical.extensions.adapters'), ('demotools','demo.construction.tools.power.drills'),
             ('aquademo','demo.construction.plumbing.faucets'), ('stroydemo','demo.construction.materials.dry_mixes'),
             ('demowear','demo.clothing.men.tshirts'), ('demostep','demo.shoes.men.sneakers'),
             ('demomebel','demo.furniture.living.sofas'), ('demohome','demo.appliances.large.fridges'),
             ('demoauto','demo.auto.tires_wheels.tires')) AS x(b, c)
JOIN brands b ON b.slug = x.b JOIN categories c ON c.code = x.c
ON CONFLICT (brand_id, category_id) DO NOTHING;

-- ---------- 1. Смартфоны (варианты: цвет × память) ----------
SELECT pg_temp.product('DEMO-PHONE-001', 'demo.phones.smartphones', 'demomobile', 'X1', 'DM-X1', 'CN',
  'Смартфон DemoMobile X1 (демо)', 'DemoMobile X1 смартфоны (демо)', 'DemoMobile X1 smartphone (demo)',
  'Демонстрационная карточка. Не является реальным товаром.', false);
SELECT pg_temp.vals('DEMO-PHONE-001', 'demo.smartphone_os', 'android', 'demo.screen_diagonal', '6.7', 'demo.display_type', 'amoled',
  'demo.refresh_rate', '120', 'demo.ram_size', '8', 'demo.battery_capacity', '5000', 'demo.sim_count', '2', 'demo.has_nfc', 'true',
  'demo.camera_main_mp', '50', 'demo.release_date', '2026-03-15', 'demo.warranty_months', '12');
SELECT pg_temp.variant('DEMO-PHONE-001', 'DEMO-PHONE-001-BLK-128', true,  '{"demo.color":"black","demo.storage_size":"128"}', 10);
SELECT pg_temp.variant('DEMO-PHONE-001', 'DEMO-PHONE-001-BLK-256', false, '{"demo.color":"black","demo.storage_size":"256"}', 20);
SELECT pg_temp.variant('DEMO-PHONE-001', 'DEMO-PHONE-001-BLU-128', false, '{"demo.color":"blue","demo.storage_size":"128"}', 30);

SELECT pg_temp.product('DEMO-PHONE-002', 'demo.phones.smartphones', 'demomobile', 'Lite 5', 'DM-L5', 'CN',
  'Смартфон DemoMobile Lite 5 (демо)', 'DemoMobile Lite 5 смартфоны (демо)', 'DemoMobile Lite 5 smartphone (demo)', NULL, false);
SELECT pg_temp.vals('DEMO-PHONE-002', 'demo.smartphone_os', 'android', 'demo.screen_diagonal', '6.1', 'demo.display_type', 'ips',
  'demo.refresh_rate', '90', 'demo.ram_size', '4', 'demo.battery_capacity', '5@ah', 'demo.sim_count', '2', 'demo.has_nfc', 'false',
  'demo.camera_main_mp', '13', 'demo.release_date', '2025-09-01', 'demo.warranty_months', '12');
SELECT pg_temp.variant('DEMO-PHONE-002', 'DEMO-PHONE-002-GRY-64', true,  '{"demo.color":"gray","demo.storage_size":"64"}', 10);
SELECT pg_temp.variant('DEMO-PHONE-002', 'DEMO-PHONE-002-GRN-64', false, '{"demo.color":"green","demo.storage_size":"64"}', 20);

-- Черновик без обязательных характеристик: остаётся draft (публикацию отклоняет validate_product)
SELECT pg_temp.product('DEMO-PHONE-003', 'demo.phones.smartphones', 'demomobile', 'Concept', NULL, 'CN',
  'Смартфон DemoMobile Concept — черновик (демо)', NULL, NULL);

-- ---------- 2. Ноутбуки ----------
SELECT pg_temp.product('DEMO-LAPTOP-001', 'demo.computers.laptops', 'demobook', 'Pro 14', 'DB-P14', 'CN',
  'Ноутбук DemoBook Pro 14 (демо)', 'DemoBook Pro 14 ноутбугі (демо)', 'DemoBook Pro 14 laptop (demo)');
SELECT pg_temp.vals('DEMO-LAPTOP-001', 'demo.cpu_model', 'DemoCore D7-1400H', 'demo.cpu_cores', '14', 'demo.ram_size', '16',
  'demo.ssd_size', '1@tb', 'demo.screen_diagonal', '14', 'demo.screen_resolution', '2880x1800', 'demo.gpu_model', 'DemoGraphics integrated',
  'demo.laptop_os', 'windows11', 'demo.ports', 'usb_a,usb_c,hdmi,card_reader', 'demo.keyboard_backlight', 'true',
  'demo.weight', '1350@g', 'demo.color', 'silver', 'demo.warranty_months', '24');

SELECT pg_temp.product('DEMO-LAPTOP-002', 'demo.computers.laptops', 'demobook', 'Air 13', 'DB-A13', 'CN',
  'Ноутбук DemoBook Air 13 (демо)', 'DemoBook Air 13 ноутбугі (демо)', 'DemoBook Air 13 laptop (demo)');
SELECT pg_temp.vals('DEMO-LAPTOP-002', 'demo.cpu_model', 'DemoCore D5-1200U', 'demo.cpu_cores', '10', 'demo.ram_size', '8',
  'demo.ssd_size', '512', 'demo.screen_diagonal', '13.3', 'demo.screen_resolution', '2560x1600', 'demo.gpu_model', 'DemoGraphics integrated',
  'demo.laptop_os', 'linux', 'demo.ports', 'usb_c', 'demo.keyboard_backlight', 'false',
  'demo.weight', '1.1', 'demo.color', 'gray', 'demo.warranty_months', '12');

-- ---------- 3. Переходники и адаптеры (напряжение унаследовано от «Электрика») ----------
SELECT pg_temp.product('DEMO-ADAPT-001', 'demo.construction.electrical.extensions.adapters', 'voltdemo', 'TA-UK', 'VD-TAUK', 'KZ',
  'Переходник с евровилки на британскую розетку VoltDemo TA-UK (демо)', 'VoltDemo TA-UK ауыстырғышы (демо)', 'VoltDemo TA-UK travel plug adapter (demo)');
SELECT pg_temp.vals('DEMO-ADAPT-001', 'demo.rated_voltage', '250', 'demo.plug_input_type', 'type_g', 'demo.socket_output_type', 'type_c',
  'demo.max_current', '10', 'demo.sockets_count', '1', 'demo.has_grounding', 'false', 'demo.has_usb', 'false',
  'demo.color', 'white', 'demo.warranty_months', '6');
INSERT INTO product_categories (product_id, category_id, data_source_id)
SELECT p.id, c.id, pg_temp.cur_src() FROM products p, categories c
WHERE p.sku = 'DEMO-ADAPT-001' AND c.code = 'demo.accessories'
ON CONFLICT DO NOTHING;

SELECT pg_temp.product('DEMO-ADAPT-002', 'demo.construction.electrical.extensions.adapters', 'voltdemo', 'TRIO-USB', 'VD-T3U', 'KZ',
  'Сетевой разветвитель VoltDemo на 3 гнезда с USB (демо)', 'VoltDemo 3 ұялы USB тармақтағышы (демо)', 'VoltDemo 3-way splitter with USB (demo)');
SELECT pg_temp.vals('DEMO-ADAPT-002', 'demo.rated_voltage', '230', 'demo.plug_input_type', 'type_f', 'demo.socket_output_type', 'type_f',
  'demo.max_current', '16', 'demo.sockets_count', '3', 'demo.has_grounding', 'true', 'demo.has_usb', 'true',
  'demo.color', 'white', 'demo.warranty_months', '12');

-- ---------- 4. Электроинструменты (диапазоны: патрон, обороты) ----------
SELECT pg_temp.product('DEMO-DRILL-001', 'demo.construction.tools.power.drills', 'demotools', 'CD-18', 'DT-CD18', 'DE',
  'Аккумуляторная дрель-шуруповерт DemoTools CD-18 (демо)', 'DemoTools CD-18 аккумуляторлық бұрағышы (демо)', 'DemoTools CD-18 cordless drill driver (demo)');
SELECT pg_temp.vals('DEMO-DRILL-001', 'demo.power_source', 'battery', 'demo.battery_voltage', '18', 'demo.max_torque', '45',
  'demo.chuck_range', '0.8..10', 'demo.idle_speed', '0..1500', 'demo.kit_contents', 'case,battery,charger,bits',
  'demo.has_impact', 'false', 'demo.weight', '1.4', 'demo.warranty_months', '24');

SELECT pg_temp.product('DEMO-DRILL-002', 'demo.construction.tools.power.drills', 'demotools', 'ID-750', 'DT-ID750', 'DE',
  'Ударная дрель DemoTools ID-750 (демо)', 'DemoTools ID-750 соққылы бұрғысы (демо)', 'DemoTools ID-750 impact drill (demo)');
SELECT pg_temp.vals('DEMO-DRILL-002', 'demo.power_source', 'mains', 'demo.rated_power', '750', 'demo.max_torque', '12',
  'demo.chuck_range', '1.5..13', 'demo.idle_speed', '0..3000', 'demo.kit_contents', 'case,drill_bits',
  'demo.has_impact', 'true', 'demo.weight', '2.1', 'demo.warranty_months', '12');

-- ---------- 5. Сантехника (смесители) ----------
SELECT pg_temp.product('DEMO-FAUC-001', 'demo.construction.plumbing.faucets', 'aquademo', 'Cucina K1', 'AD-K1', 'IT',
  'Смеситель для кухни AquaDemo Cucina K1 (демо)', 'AquaDemo Cucina K1 асүй араластырғышы (демо)', 'AquaDemo Cucina K1 kitchen faucet (demo)');
SELECT pg_temp.vals('DEMO-FAUC-001', 'demo.faucet_purpose', 'kitchen', 'demo.faucet_mount', 'deck', 'demo.body_material', 'brass',
  'demo.coating', 'chrome', 'demo.faucet_control', 'single_lever', 'demo.spout_length', '22@cm', 'demo.has_aerator', 'true',
  'demo.warranty_months', '60');

SELECT pg_temp.product('DEMO-FAUC-002', 'demo.construction.plumbing.faucets', 'aquademo', 'Lavabo B2', 'AD-B2', 'IT',
  'Смеситель для раковины AquaDemo Lavabo B2 (демо)', 'AquaDemo Lavabo B2 қол жуғыш араластырғышы (демо)', 'AquaDemo Lavabo B2 basin faucet (demo)');
SELECT pg_temp.vals('DEMO-FAUC-002', 'demo.faucet_purpose', 'basin', 'demo.faucet_mount', 'deck', 'demo.body_material', 'stainless',
  'demo.coating', 'matte_black', 'demo.faucet_control', 'single_lever', 'demo.spout_length', '120', 'demo.has_aerator', 'true',
  'demo.warranty_months', '36');

-- ---------- 6. Строительные материалы (гарантия исключена для ветви) ----------
SELECT pg_temp.product('DEMO-MIX-001', 'demo.construction.materials.dry_mixes', 'stroydemo', 'TK-25', 'SD-TK25', 'KZ',
  'Плиточный клей StroyDemo TK-25, 25 кг (демо)', 'StroyDemo TK-25 плитка желімі, 25 кг (демо)', 'StroyDemo TK-25 tile adhesive, 25 kg (demo)');
SELECT pg_temp.vals('DEMO-MIX-001', 'demo.mix_type', 'tile_adhesive', 'demo.mix_base', 'cement', 'demo.package_weight', '25',
  'demo.consumption', '4.5', 'demo.application_area', 'indoor,outdoor', 'demo.working_temp', '5..30', 'demo.shelf_life', '12');

SELECT pg_temp.product('DEMO-MIX-002', 'demo.construction.materials.dry_mixes', 'stroydemo', 'GS-30', 'SD-GS30', 'KZ',
  'Гипсовая штукатурка StroyDemo GS-30, 30 кг (демо)', 'StroyDemo GS-30 гипс сылағы, 30 кг (демо)', 'StroyDemo GS-30 gypsum plaster, 30 kg (demo)');
SELECT pg_temp.vals('DEMO-MIX-002', 'demo.mix_type', 'plaster', 'demo.mix_base', 'gypsum', 'demo.package_weight', '30000@g',
  'demo.consumption', '8.5', 'demo.application_area', 'indoor', 'demo.working_temp', '5..30', 'demo.shelf_life', '6');

-- ---------- 7. Одежда (варианты: размер × цвет; состав — локализуемая строка) ----------
SELECT pg_temp.product('DEMO-TSHIRT-001', 'demo.clothing.men.tshirts', 'demowear', 'Basic', 'DW-BASIC', 'TR',
  'Футболка мужская DemoWear Basic (демо)', 'DemoWear Basic ерлер футболкасы (демо)', 'DemoWear Basic men''s T-shirt (demo)', NULL, false);
SELECT pg_temp.vals('DEMO-TSHIRT-001', 'demo.target_gender', 'men', 'demo.fabric_composition', '100% хлопок',
  'demo.sleeve_length', 'short', 'demo.fit', 'regular');
SELECT pg_temp.variant('DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-BLK-S', true,  '{"demo.color":"black","demo.clothing_size":"s"}', 10);
SELECT pg_temp.variant('DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-BLK-M', false, '{"demo.color":"black","demo.clothing_size":"m"}', 20);
SELECT pg_temp.variant('DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-WHT-M', false, '{"demo.color":"white","demo.clothing_size":"m"}', 30);
SELECT pg_temp.variant('DEMO-TSHIRT-001', 'DEMO-TSHIRT-001-WHT-L', false, '{"demo.color":"white","demo.clothing_size":"l"}', 40);

SELECT pg_temp.product('DEMO-TSHIRT-002', 'demo.clothing.men.tshirts', 'demowear', 'Oversize', 'DW-OVR', 'TR',
  'Футболка DemoWear Oversize (демо)', 'DemoWear Oversize футболкасы (демо)', 'DemoWear Oversize T-shirt (demo)', NULL, false);
SELECT pg_temp.vals('DEMO-TSHIRT-002', 'demo.target_gender', 'unisex', 'demo.fabric_composition', '95% хлопок, 5% эластан',
  'demo.sleeve_length', 'short', 'demo.fit', 'oversize');
SELECT pg_temp.variant('DEMO-TSHIRT-002', 'DEMO-TSHIRT-002-GRY-M', true,  '{"demo.color":"gray","demo.clothing_size":"m"}', 10);
SELECT pg_temp.variant('DEMO-TSHIRT-002', 'DEMO-TSHIRT-002-GRY-L', false, '{"demo.color":"gray","demo.clothing_size":"l"}', 20);

-- ---------- 8. Обувь (варианты: размер) ----------
SELECT pg_temp.product('DEMO-SNKR-001', 'demo.shoes.men.sneakers', 'demostep', 'Run 1', 'DS-RUN1', 'VN',
  'Кроссовки мужские DemoStep Run 1 (демо)', 'DemoStep Run 1 ерлер кроссовкасы (демо)', 'DemoStep Run 1 men''s sneakers (demo)', NULL, false);
SELECT pg_temp.vals('DEMO-SNKR-001', 'demo.target_gender', 'men', 'demo.color', 'white', 'demo.upper_material', 'textile',
  'demo.sole_material', 'eva', 'demo.shoe_season', 'summer,demi');
SELECT pg_temp.variant('DEMO-SNKR-001', 'DEMO-SNKR-001-41', true,  '{"demo.shoe_size_eu":"41"}', 10);
SELECT pg_temp.variant('DEMO-SNKR-001', 'DEMO-SNKR-001-42', false, '{"demo.shoe_size_eu":"42"}', 20);
SELECT pg_temp.variant('DEMO-SNKR-001', 'DEMO-SNKR-001-43', false, '{"demo.shoe_size_eu":"43"}', 30);

SELECT pg_temp.product('DEMO-SNKR-002', 'demo.shoes.men.sneakers', 'demostep', 'Urban W', 'DS-URBW', 'VN',
  'Кроссовки утепленные DemoStep Urban W (демо)', 'DemoStep Urban W жылы кроссовкасы (демо)', 'DemoStep Urban W insulated sneakers (demo)', NULL, false);
SELECT pg_temp.vals('DEMO-SNKR-002', 'demo.target_gender', 'men', 'demo.color', 'black', 'demo.upper_material', 'leather',
  'demo.sole_material', 'rubber', 'demo.shoe_season', 'winter');
SELECT pg_temp.variant('DEMO-SNKR-002', 'DEMO-SNKR-002-42', true,  '{"demo.shoe_size_eu":"42"}', 10);
SELECT pg_temp.variant('DEMO-SNKR-002', 'DEMO-SNKR-002-44', false, '{"demo.shoe_size_eu":"44"}', 20);

-- ---------- 9. Мебель (диваны) ----------
SELECT pg_temp.product('DEMO-SOFA-001', 'demo.furniture.living.sofas', 'demomebel', 'Corner 280', 'DMB-C280', 'KZ',
  'Угловой диван DemoMebel Corner 280 (демо)', 'DemoMebel Corner 280 бұрыштық диваны (демо)', 'DemoMebel Corner 280 corner sofa (demo)');
SELECT pg_temp.vals('DEMO-SOFA-001', 'demo.sofa_type', 'corner', 'demo.sofa_mechanism', 'eurobook', 'demo.upholstery', 'velour',
  'demo.has_sleeping_place', 'true', 'demo.dim_width', '280', 'demo.dim_depth', '180', 'demo.dim_height', '90', 'demo.color', 'gray');

SELECT pg_temp.product('DEMO-SOFA-002', 'demo.furniture.living.sofas', 'demomebel', 'Line 210', 'DMB-L210', 'KZ',
  'Прямой диван DemoMebel Line 210 (демо)', 'DemoMebel Line 210 тік диваны (демо)', 'DemoMebel Line 210 sofa (demo)');
SELECT pg_temp.vals('DEMO-SOFA-002', 'demo.sofa_type', 'straight', 'demo.sofa_mechanism', 'accordion', 'demo.upholstery', 'eco_leather',
  'demo.has_sleeping_place', 'true', 'demo.dim_width', '2100@mm', 'demo.dim_depth', '105', 'demo.dim_height', '85', 'demo.color', 'brown');

-- ---------- 10. Бытовая техника (холодильники) ----------
SELECT pg_temp.product('DEMO-FRIDGE-001', 'demo.appliances.large.fridges', 'demohome', 'NF-350', 'DH-NF350', 'KR',
  'Холодильник DemoHome NF-350 (демо)', 'DemoHome NF-350 тоңазытқышы (демо)', 'DemoHome NF-350 refrigerator (demo)');
SELECT pg_temp.vals('DEMO-FRIDGE-001', 'demo.fridge_type', 'two_chamber', 'demo.total_volume', '350', 'demo.energy_class', 'a_pp',
  'demo.no_frost', 'true', 'demo.compressors_count', '1', 'demo.noise_level', '38', 'demo.dim_height', '2010@mm',
  'demo.dim_width', '60', 'demo.color', 'silver', 'demo.warranty_months', '24');

SELECT pg_temp.product('DEMO-FRIDGE-002', 'demo.appliances.large.fridges', 'demohome', 'SBS-560', 'DH-SBS560', 'KR',
  'Холодильник Side-by-Side DemoHome SBS-560 (демо)', 'DemoHome SBS-560 Side-by-Side тоңазытқышы (демо)', 'DemoHome SBS-560 side-by-side refrigerator (demo)');
SELECT pg_temp.vals('DEMO-FRIDGE-002', 'demo.fridge_type', 'side_by_side', 'demo.total_volume', '560', 'demo.energy_class', 'a_p',
  'demo.no_frost', 'true', 'demo.compressors_count', '2', 'demo.noise_level', '42', 'demo.dim_height', '178',
  'demo.dim_width', '91', 'demo.color', 'black', 'demo.warranty_months', '36');

-- ---------- 11. Автотовары (шины) ----------
SELECT pg_temp.product('DEMO-TIRE-001', 'demo.auto.tires_wheels.tires', 'demoauto', 'Ice Grip', 'DA-IG-2055516', 'JP',
  'Шина зимняя DemoAuto Ice Grip 205/55 R16 94T (демо)', 'DemoAuto Ice Grip 205/55 R16 қысқы шинасы (демо)', 'DemoAuto Ice Grip 205/55 R16 winter tire (demo)');
SELECT pg_temp.vals('DEMO-TIRE-001', 'demo.tire_season', 'winter', 'demo.tire_width', '205', 'demo.tire_profile', '55',
  'demo.rim_diameter', 'r16', 'demo.load_index', '94', 'demo.speed_index', 't', 'demo.is_studded', 'true', 'demo.run_flat', 'false');

SELECT pg_temp.product('DEMO-TIRE-002', 'demo.auto.tires_wheels.tires', 'demoauto', 'Sport S', 'DA-SS-2254517', 'JP',
  'Шина летняя DemoAuto Sport S 225/45 R17 94W (демо)', 'DemoAuto Sport S 225/45 R17 жазғы шинасы (демо)', 'DemoAuto Sport S 225/45 R17 summer tire (demo)');
SELECT pg_temp.vals('DEMO-TIRE-002', 'demo.tire_season', 'summer', 'demo.tire_width', '225', 'demo.tire_profile', '45',
  'demo.rim_diameter', 'r17', 'demo.load_index', '94', 'demo.speed_index', 'w', 'demo.is_studded', 'false', 'demo.run_flat', 'true');

-- ---------- Штрихкоды (по одному на вариант) ----------
SELECT pg_temp.barcode(p.sku, v.sku, (row_number() OVER (ORDER BY p.sku, v.sort_order, v.sku))::int)
FROM product_variants v JOIN products p ON p.id = v.product_id
WHERE p.sku LIKE 'DEMO-%' AND p.sku <> 'DEMO-PHONE-003';

-- ---------- Связи, медиа, документы ----------
INSERT INTO product_relations (product_id, related_product_id, relation_type, data_source_id)
SELECT a.id, b.id, x.t, pg_temp.cur_src()
FROM (VALUES ('DEMO-LAPTOP-001', 'DEMO-ADAPT-001', 'accessory'), ('DEMO-DRILL-001', 'DEMO-DRILL-002', 'analog'),
             ('DEMO-PHONE-001', 'DEMO-PHONE-002', 'analog')) AS x(a, b, t)
JOIN products a ON a.sku = x.a JOIN products b ON b.sku = x.b
ON CONFLICT DO NOTHING;

INSERT INTO product_media (product_id, media_type, storage_key, mime_type, width, height, is_primary, sort_order,
                           license_type, rights_holder, rights_confirmed, rights_evidence, alt, data_source_id)
SELECT p.id, 'image', 'demo/' || lower(p.sku) || '/main.webp', 'image/webp', 1200, 1200, true, 0,
       'own', 'KASPIGOODS demo', true, 'Демонстрационный плейсхолдер, создан для проекта',
       jsonb_build_object('ru', t.name), pg_temp.cur_src()
FROM products p JOIN product_translations t ON t.product_id = p.id AND t.locale = 'ru'
WHERE p.sku LIKE 'DEMO-%' AND NOT EXISTS (SELECT 1 FROM product_media m WHERE m.product_id = p.id AND m.is_primary);

INSERT INTO product_documents (product_id, doc_type, title, document_number, issued_by, issued_at, valid_until, country_code, locale, data_source_id)
SELECT p.id, 'declaration_of_conformity', 'Декларация о соответствии (демо)', 'DEMO-DECL-' || p.sku, 'Демо-орган сертификации',
       DATE '2026-01-15', DATE '2031-01-14', 'KZ', 'ru', pg_temp.cur_src()
FROM products p
WHERE p.sku IN ('DEMO-FRIDGE-001', 'DEMO-FRIDGE-002', 'DEMO-ADAPT-002')
  AND NOT EXISTS (SELECT 1 FROM product_documents d WHERE d.product_id = p.id);

-- ---------- Публикация (проверка validate_product) ----------
SELECT pg_temp.publish(sku) FROM products WHERE sku LIKE 'DEMO-%' AND sku <> 'DEMO-PHONE-003' ORDER BY sku;
SELECT refresh_product_search_document(id) FROM products WHERE sku = 'DEMO-PHONE-003';
