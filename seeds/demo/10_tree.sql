-- ДЕМО-ДАННЫЕ (источник demo, is_demo = true). НЕ являются данными Kaspi.
-- Дерево категорий: верхний уровень по ориентирам ТЗ + ветви для 11 демонстрационных типов товаров.
-- kk/en — машинный перевод (translation_method = machine, provider = kaspigoods-demo-seed, review_status = unreviewed).
SELECT set_config('kaspigoods.seed_source', 'demo', true);

-- Верхний уровень
SELECT pg_temp.cat('demo.phones',        NULL, 'phones-gadgets',      'Телефоны и гаджеты',       'Телефондар мен гаджеттер',      'Phones and gadgets', 10);
SELECT pg_temp.cat('demo.computers',     NULL, 'computers',           'Компьютеры',               'Компьютерлер',                  'Computers', 20);
SELECT pg_temp.cat('demo.appliances',    NULL, 'home-appliances',     'Бытовая техника',          'Тұрмыстық техника',             'Home appliances', 30);
SELECT pg_temp.cat('demo.tv_audio',      NULL, 'tv-audio-video',      'ТВ, аудио и видео',        'ТВ, аудио және бейне',          'TV, audio and video', 40);
SELECT pg_temp.cat('demo.construction',  NULL, 'construction-repair', 'Строительство и ремонт',   'Құрылыс және жөндеу',           'Construction and repair', 50);
SELECT pg_temp.cat('demo.furniture',     NULL, 'furniture',           'Мебель',                   'Жиһаз',                         'Furniture', 60);
SELECT pg_temp.cat('demo.home_garden',   NULL, 'home-garden',         'Товары для дома и дачи',   'Үй және саяжай тауарлары',      'Home and garden', 70);
SELECT pg_temp.cat('demo.clothing',      NULL, 'clothing',            'Одежда',                   'Киім',                          'Clothing', 80);
SELECT pg_temp.cat('demo.shoes',         NULL, 'shoes',               'Обувь',                    'Аяқ киім',                      'Shoes', 90);
SELECT pg_temp.cat('demo.accessories',   NULL, 'accessories',         'Аксессуары',               'Аксессуарлар',                  'Accessories', 100);
SELECT pg_temp.cat('demo.beauty',        NULL, 'beauty-health',       'Красота и здоровье',       'Сұлулық және денсаулық',        'Beauty and health', 110);
SELECT pg_temp.cat('demo.kids',          NULL, 'kids',                'Детские товары',           'Балалар тауарлары',             'Kids products', 120);
SELECT pg_temp.cat('demo.pharmacy',      NULL, 'pharmacy',            'Аптека',                   'Дәріхана',                      'Pharmacy', 130);
SELECT pg_temp.cat('demo.auto',          NULL, 'auto',                'Автотовары',               'Автотауарлар',                  'Car products', 140);
SELECT pg_temp.cat('demo.sport',         NULL, 'sport-tourism',       'Спорт и туризм',           'Спорт және туризм',             'Sports and tourism', 150);
SELECT pg_temp.cat('demo.food',          NULL, 'food',                'Продукты питания',         'Азық-түлік',                    'Food', 160);
SELECT pg_temp.cat('demo.stationery',    NULL, 'stationery',          'Канцелярские товары',      'Кеңсе тауарлары',               'Stationery', 170);
SELECT pg_temp.cat('demo.books',         NULL, 'books',               'Книги',                    'Кітаптар',                      'Books', 180);
SELECT pg_temp.cat('demo.pets',          NULL, 'pet-supplies',        'Зоотовары',                'Зоотауарлар',                   'Pet supplies', 190);
SELECT pg_temp.cat('demo.jewelry',       NULL, 'jewelry',             'Украшения',                'Әшекейлер',                     'Jewelry', 200);
SELECT pg_temp.cat('demo.gifts',         NULL, 'gifts',               'Подарки',                  'Сыйлықтар',                     'Gifts', 210);
SELECT pg_temp.cat('demo.industrial',    NULL, 'industrial',          'Промышленное оборудование','Өнеркәсіптік жабдық',           'Industrial equipment', 220);

-- Смартфоны
SELECT pg_temp.cat('demo.phones.smartphones', 'demo.phones', 'smartphones', 'Смартфоны', 'Смартфондар', 'Smartphones', 10);

-- Ноутбуки
SELECT pg_temp.cat('demo.computers.laptops_acc', 'demo.computers', 'laptops-and-accessories', 'Ноутбуки и аксессуары', 'Ноутбуктар мен аксессуарлар', 'Laptops and accessories', 10);
SELECT pg_temp.cat('demo.computers.laptops', 'demo.computers.laptops_acc', 'laptops', 'Ноутбуки', 'Ноутбуктар', 'Laptops', 10);

-- Строительство и ремонт → Электрика → Удлинители и переходники → Переходники и адаптеры (пример из ТЗ)
SELECT pg_temp.cat('demo.construction.electrical', 'demo.construction', 'electrical', 'Электрика', 'Электр жабдықтары', 'Electrical', 10);
SELECT pg_temp.cat('demo.construction.electrical.extensions', 'demo.construction.electrical', 'extension-cords-adapters', 'Удлинители и переходники', 'Ұзартқыштар мен ауыстырғыштар', 'Extension cords and adapters', 10);
SELECT pg_temp.cat('demo.construction.electrical.extensions.adapters', 'demo.construction.electrical.extensions', 'plug-adapters', 'Переходники и адаптеры', 'Ауыстырғыштар мен адаптерлер', 'Plug adapters', 10);

-- Электроинструменты
SELECT pg_temp.cat('demo.construction.tools', 'demo.construction', 'tools', 'Инструменты', 'Құралдар', 'Tools', 20);
SELECT pg_temp.cat('demo.construction.tools.power', 'demo.construction.tools', 'power-tools', 'Электроинструменты', 'Электр құралдары', 'Power tools', 10);
SELECT pg_temp.cat('demo.construction.tools.power.drills', 'demo.construction.tools.power', 'drills-screwdrivers', 'Дрели и шуруповерты', 'Бұрғылар мен бұрағыштар', 'Drills and screwdrivers', 10);

-- Сантехника
SELECT pg_temp.cat('demo.construction.plumbing', 'demo.construction', 'plumbing', 'Сантехника', 'Сантехника', 'Plumbing', 30);
SELECT pg_temp.cat('demo.construction.plumbing.faucets', 'demo.construction.plumbing', 'faucets', 'Смесители', 'Араластырғыштар', 'Faucets', 10);

-- Строительные материалы
SELECT pg_temp.cat('demo.construction.materials', 'demo.construction', 'building-materials', 'Строительные материалы', 'Құрылыс материалдары', 'Building materials', 40);
SELECT pg_temp.cat('demo.construction.materials.dry_mixes', 'demo.construction.materials', 'dry-mixes', 'Сухие строительные смеси', 'Құрғақ құрылыс қоспалары', 'Dry building mixes', 10);

-- Одежда
SELECT pg_temp.cat('demo.clothing.men', 'demo.clothing', 'mens-clothing', 'Мужская одежда', 'Ерлер киімі', 'Men''s clothing', 10);
SELECT pg_temp.cat('demo.clothing.men.tshirts', 'demo.clothing.men', 'mens-t-shirts', 'Футболки', 'Футболкалар', 'T-shirts', 10);

-- Обувь
SELECT pg_temp.cat('demo.shoes.men', 'demo.shoes', 'mens-shoes', 'Мужская обувь', 'Ерлер аяқ киімі', 'Men''s shoes', 10);
SELECT pg_temp.cat('demo.shoes.men.sneakers', 'demo.shoes.men', 'mens-sneakers', 'Кроссовки', 'Кроссовкалар', 'Sneakers', 10);

-- Мебель
SELECT pg_temp.cat('demo.furniture.living', 'demo.furniture', 'living-room-furniture', 'Мебель для гостиной', 'Қонақ бөлмесіне арналған жиһаз', 'Living room furniture', 10);
SELECT pg_temp.cat('demo.furniture.living.sofas', 'demo.furniture.living', 'sofas', 'Диваны', 'Дивандар', 'Sofas', 10);

-- Бытовая техника
SELECT pg_temp.cat('demo.appliances.large', 'demo.appliances', 'large-appliances', 'Крупная бытовая техника', 'Ірі тұрмыстық техника', 'Large appliances', 10);
SELECT pg_temp.cat('demo.appliances.large.fridges', 'demo.appliances.large', 'refrigerators', 'Холодильники', 'Тоңазытқыштар', 'Refrigerators', 10);

-- Автотовары
SELECT pg_temp.cat('demo.auto.tires_wheels', 'demo.auto', 'tires-and-wheels', 'Шины и диски', 'Шиналар мен дөңгелектер', 'Tires and wheels', 10);
SELECT pg_temp.cat('demo.auto.tires_wheels.tires', 'demo.auto.tires_wheels', 'tires', 'Шины', 'Шиналар', 'Tires', 10);
