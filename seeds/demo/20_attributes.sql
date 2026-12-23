-- ДЕМО-ДАННЫЕ (источник demo). НЕ являются данными Kaspi.
-- Группы, характеристики, допустимые значения и привязка к категориям, включая наследование и исключение.
SELECT set_config('kaspigoods.seed_source', 'demo', true);

-- ---------- Группы ----------
SELECT pg_temp.grp('demo.general',     'Общие характеристики',     'Жалпы сипаттамалар',       'General', 10);
SELECT pg_temp.grp('demo.display',     'Экран',                    'Экран',                    'Display', 20);
SELECT pg_temp.grp('demo.performance', 'Производительность',       'Өнімділік',                'Performance', 30);
SELECT pg_temp.grp('demo.memory',      'Память',                   'Жад',                      'Memory', 40);
SELECT pg_temp.grp('demo.power',       'Питание',                  'Қуат',                     'Power', 50);
SELECT pg_temp.grp('demo.dimensions',  'Габариты и вес',           'Өлшемдері және салмағы',   'Dimensions and weight', 60);
SELECT pg_temp.grp('demo.materials',   'Материалы',                'Материалдар',              'Materials', 70);
SELECT pg_temp.grp('demo.features',    'Особенности',              'Ерекшеліктері',            'Features', 80);
SELECT pg_temp.grp('demo.warranty',    'Гарантия',                 'Кепілдік',                 'Warranty', 90);

-- ---------- Общие (используются в нескольких категориях) ----------
SELECT pg_temp.attr('demo.warranty_months', 'integer', 'month', 'Гарантия', 'Кепілдік', 'Warranty');
SELECT pg_temp.attr('demo.color', 'enum', NULL, 'Цвет', 'Түсі', 'Color');
SELECT pg_temp.opts('demo.color',
  'black|черный|қара|black', 'white|белый|ақ|white', 'gray|серый|сұр|gray', 'silver|серебристый|күміс түсті|silver',
  'blue|синий|көк|blue', 'red|красный|қызыл|red', 'green|зеленый|жасыл|green', 'beige|бежевый|бежевый|beige',
  'brown|коричневый|қоңыр|brown', 'gold|золотистый|алтын түсті|gold');
SELECT pg_temp.attr('demo.weight', 'decimal', 'kg', 'Вес', 'Салмағы', 'Weight');
SELECT pg_temp.attr('demo.dim_width',  'integer', 'cm', 'Ширина', 'Ені', 'Width');
SELECT pg_temp.attr('demo.dim_height', 'integer', 'cm', 'Высота', 'Биіктігі', 'Height');
SELECT pg_temp.attr('demo.dim_depth',  'integer', 'cm', 'Глубина', 'Тереңдігі', 'Depth');
SELECT pg_temp.attr('demo.screen_diagonal', 'decimal', 'inch', 'Диагональ экрана', 'Экран диагоналі', 'Screen size');
SELECT pg_temp.attr('demo.ram_size', 'integer', 'gb', 'Оперативная память', 'Жедел жад', 'RAM');
SELECT pg_temp.attr('demo.target_gender', 'enum', NULL, 'Пол', 'Жынысы', 'Gender');
SELECT pg_temp.opts('demo.target_gender', 'men|мужской|ерлер|men', 'women|женский|әйелдер|women', 'unisex|унисекс|унисекс|unisex');
SELECT pg_temp.attr('demo.rated_voltage', 'integer', 'v', 'Номинальное напряжение', 'Номиналды кернеу', 'Rated voltage');

-- Наследование: гарантия задана на верхних уровнях и наследуется всеми потомками
SELECT pg_temp.cattr('demo.phones',       'demo.warranty_months', 'demo.warranty', 'filterable,comparable', 900, '{"min":0,"max":120}');
SELECT pg_temp.cattr('demo.computers',    'demo.warranty_months', 'demo.warranty', 'filterable,comparable', 900, '{"min":0,"max":120}');
SELECT pg_temp.cattr('demo.appliances',   'demo.warranty_months', 'demo.warranty', 'filterable,comparable', 900, '{"min":0,"max":120}');
SELECT pg_temp.cattr('demo.construction', 'demo.warranty_months', 'demo.warranty', 'filterable,comparable', 900, '{"min":0,"max":120}');
-- Исключение: для строительных материалов гарантия не применяется
SELECT pg_temp.cattr('demo.construction.materials', 'demo.warranty_months', NULL, 'excluded', 900);
-- Электрика: номинальное напряжение обязательно для всей ветви
SELECT pg_temp.cattr('demo.construction.electrical', 'demo.rated_voltage', 'demo.power', 'required,filterable,comparable', 50, '{"min":12,"max":400}');
-- Одежда и обувь: пол обязателен для всей ветви
SELECT pg_temp.cattr('demo.clothing', 'demo.target_gender', 'demo.general', 'required,filterable', 10);
SELECT pg_temp.cattr('demo.shoes',    'demo.target_gender', 'demo.general', 'required,filterable', 10);

-- ---------- 1. Смартфоны ----------
SELECT pg_temp.attr('demo.smartphone_os', 'enum', NULL, 'Операционная система', 'Операциялық жүйе', 'Operating system');
SELECT pg_temp.opts('demo.smartphone_os', 'android|Android|Android|Android', 'ios|iOS|iOS|iOS', 'harmonyos|HarmonyOS|HarmonyOS|HarmonyOS');
SELECT pg_temp.attr('demo.display_type', 'enum', NULL, 'Тип экрана', 'Экран түрі', 'Display type');
SELECT pg_temp.opts('demo.display_type', 'amoled|AMOLED|AMOLED|AMOLED', 'oled|OLED|OLED|OLED', 'ips|IPS|IPS|IPS');
SELECT pg_temp.attr('demo.refresh_rate', 'integer', 'hz', 'Частота обновления экрана', 'Экранды жаңарту жиілігі', 'Refresh rate');
SELECT pg_temp.attr('demo.storage_size', 'integer', 'gb', 'Встроенная память', 'Ішкі жад', 'Storage');
SELECT pg_temp.attr('demo.battery_capacity', 'integer', 'mah', 'Емкость аккумулятора', 'Аккумулятор сыйымдылығы', 'Battery capacity');
SELECT pg_temp.attr('demo.sim_count', 'integer', NULL, 'Количество SIM-карт', 'SIM-карталар саны', 'Number of SIM cards');
SELECT pg_temp.attr('demo.has_nfc', 'boolean', NULL, 'NFC', 'NFC', 'NFC');
SELECT pg_temp.attr('demo.camera_main_mp', 'decimal', NULL, 'Основная камера, Мп', 'Негізгі камера, Мп', 'Main camera, MP');
SELECT pg_temp.attr('demo.release_date', 'date', NULL, 'Дата выхода на рынок', 'Нарыққа шыққан күні', 'Release date');

SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.smartphone_os',    'demo.general',     'required,filterable,comparable', 10);
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.screen_diagonal',  'demo.display',     'required,filterable,comparable', 20, '{"min":3,"max":10}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.display_type',     'demo.display',     'filterable,comparable', 30);
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.refresh_rate',     'demo.display',     'filterable,comparable', 40, '{"min":30,"max":240}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.ram_size',         'demo.memory',      'required,filterable,comparable', 50, '{"min":1,"max":32}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.storage_size',     'demo.memory',      'required,filterable,comparable,variant', 60, '{"min":8,"max":2048}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.battery_capacity', 'demo.power',       'filterable,comparable', 70, '{"min":500,"max":20000}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.sim_count',        'demo.general',     'filterable', 80, '{"min":0,"max":4}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.has_nfc',          'demo.features',    'filterable,comparable', 90);
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.camera_main_mp',   'demo.features',    'comparable', 100, '{"min":0.3,"max":300}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.release_date',     'demo.general',     'comparable', 110, '{"date_min":"2000-01-01","date_max":"today"}');
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.color',            'demo.general',     'required,filterable,variant', 5);
-- Переопределение унаследованной гарантии: для смартфонов обязательна, не менее 12 месяцев
SELECT pg_temp.cattr('demo.phones.smartphones', 'demo.warranty_months',  'demo.warranty',    'required,filterable,comparable', 900, '{"min":12,"max":120}');

-- ---------- 2. Ноутбуки ----------
SELECT pg_temp.attr('demo.cpu_model', 'string', NULL, 'Модель процессора', 'Процессор моделі', 'CPU model');
SELECT pg_temp.attr('demo.cpu_cores', 'integer', NULL, 'Количество ядер процессора', 'Процессор ядроларының саны', 'CPU cores');
SELECT pg_temp.attr('demo.ssd_size', 'integer', 'gb', 'Объем SSD', 'SSD көлемі', 'SSD capacity');
SELECT pg_temp.attr('demo.screen_resolution', 'enum', NULL, 'Разрешение экрана', 'Экран ажыратымдылығы', 'Screen resolution');
SELECT pg_temp.opts('demo.screen_resolution', '1920x1080|1920×1080|1920×1080|1920×1080', '2560x1600|2560×1600|2560×1600|2560×1600', '2880x1800|2880×1800|2880×1800|2880×1800');
SELECT pg_temp.attr('demo.gpu_model', 'string', NULL, 'Видеокарта', 'Бейнекарта', 'Graphics');
SELECT pg_temp.attr('demo.laptop_os', 'enum', NULL, 'Операционная система', 'Операциялық жүйе', 'Operating system');
SELECT pg_temp.opts('demo.laptop_os', 'windows11|Windows 11|Windows 11|Windows 11', 'macos|macOS|macOS|macOS', 'linux|Linux|Linux|Linux', 'none|без ОС|ОЖ жоқ|no OS');
SELECT pg_temp.attr('demo.ports', 'multi_enum', NULL, 'Разъемы', 'Қосқыштар', 'Ports');
SELECT pg_temp.opts('demo.ports', 'usb_a|USB Type-A|USB Type-A|USB Type-A', 'usb_c|USB Type-C|USB Type-C|USB Type-C', 'hdmi|HDMI|HDMI|HDMI',
  'thunderbolt|Thunderbolt|Thunderbolt|Thunderbolt', 'rj45|Ethernet (RJ-45)|Ethernet (RJ-45)|Ethernet (RJ-45)', 'card_reader|картридер|карта оқу құрылғысы|card reader');
SELECT pg_temp.attr('demo.keyboard_backlight', 'boolean', NULL, 'Подсветка клавиатуры', 'Пернетақта жарығы', 'Keyboard backlight');

SELECT pg_temp.cattr('demo.computers.laptops', 'demo.cpu_model',          'demo.performance', 'required,searchable,comparable', 10, '{"max_length":100}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.cpu_cores',          'demo.performance', 'filterable,comparable', 20, '{"min":1,"max":128}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.ram_size',           'demo.memory',      'required,filterable,comparable', 30, '{"min":2,"max":256}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.ssd_size',           'demo.memory',      'required,filterable,comparable', 40, '{"min":32,"max":16384}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.screen_diagonal',    'demo.display',     'required,filterable,comparable', 50, '{"min":10,"max":19}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.screen_resolution',  'demo.display',     'filterable,comparable', 60);
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.gpu_model',          'demo.performance', 'searchable,comparable', 70, '{"max_length":100}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.laptop_os',          'demo.general',     'filterable', 80);
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.ports',              'demo.features',    'filterable,multiple', 90, '{"max_items":6}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.keyboard_backlight', 'demo.features',    'filterable', 100);
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.weight',             'demo.dimensions',  'comparable', 110, '{"min":0.5,"max":5}');
SELECT pg_temp.cattr('demo.computers.laptops', 'demo.color',              'demo.general',     'filterable', 120);

-- ---------- 3. Переходники и адаптеры ----------
SELECT pg_temp.attr('demo.plug_input_type', 'enum', NULL, 'Тип входной вилки', 'Кіріс ашасының түрі', 'Input plug type');
SELECT pg_temp.opts('demo.plug_input_type', 'type_c|Type C (евровилка)|Type C (еуроаша)|Type C (Europlug)', 'type_f|Type F (Schuko)|Type F (Schuko)|Type F (Schuko)',
  'type_g|Type G (UK)|Type G (UK)|Type G (UK)', 'type_a|Type A (US)|Type A (US)|Type A (US)');
SELECT pg_temp.attr('demo.socket_output_type', 'enum', NULL, 'Тип выходной розетки', 'Шығыс розеткасының түрі', 'Output socket type');
SELECT pg_temp.opts('demo.socket_output_type', 'type_c|Type C (евровилка)|Type C (еуроаша)|Type C (Europlug)', 'type_f|Type F (Schuko)|Type F (Schuko)|Type F (Schuko)',
  'type_g|Type G (UK)|Type G (UK)|Type G (UK)', 'type_a|Type A (US)|Type A (US)|Type A (US)');
SELECT pg_temp.attr('demo.max_current', 'decimal', 'a', 'Максимальный ток', 'Максималды ток', 'Max current');
SELECT pg_temp.attr('demo.sockets_count', 'integer', 'pcs', 'Количество гнезд', 'Ұялар саны', 'Number of sockets');
SELECT pg_temp.attr('demo.has_grounding', 'boolean', NULL, 'Заземление', 'Жерге тұйықтау', 'Grounding');
SELECT pg_temp.attr('demo.has_usb', 'boolean', NULL, 'USB-порты', 'USB порттары', 'USB ports');

SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.plug_input_type',    'demo.general',  'required,filterable', 10);
SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.socket_output_type', 'demo.general',  'required,filterable', 20);
SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.max_current',        'demo.power',    'required,filterable,comparable', 30, '{"min":0.5,"max":32}');
SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.sockets_count',      'demo.general',  'filterable', 40, '{"min":1,"max":10}');
SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.has_grounding',      'demo.features', 'filterable', 50);
SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.has_usb',            'demo.features', 'filterable', 60);
SELECT pg_temp.cattr('demo.construction.electrical.extensions.adapters', 'demo.color',              'demo.general',  'filterable', 70);

-- ---------- 4. Электроинструменты (дрели и шуруповерты) ----------
SELECT pg_temp.attr('demo.power_source', 'enum', NULL, 'Тип питания', 'Қуат көзі', 'Power source');
SELECT pg_temp.opts('demo.power_source', 'mains|от сети|желіден|mains', 'battery|аккумуляторный|аккумуляторлық|battery');
SELECT pg_temp.attr('demo.rated_power', 'integer', 'w', 'Потребляемая мощность', 'Тұтынатын қуаты', 'Power consumption');
SELECT pg_temp.attr('demo.battery_voltage', 'decimal', 'v', 'Напряжение аккумулятора', 'Аккумулятор кернеуі', 'Battery voltage');
SELECT pg_temp.attr('demo.max_torque', 'decimal', 'nm', 'Максимальный крутящий момент', 'Максималды айналу моменті', 'Max torque');
SELECT pg_temp.attr('demo.chuck_range', 'range', 'mm', 'Диаметр зажима патрона', 'Патронның қысу диаметрі', 'Chuck capacity');
SELECT pg_temp.attr('demo.idle_speed', 'range', 'rpm', 'Частота вращения холостого хода', 'Бос жүріс айналу жиілігі', 'No-load speed');
SELECT pg_temp.attr('demo.kit_contents', 'multi_enum', NULL, 'Комплектация', 'Жиынтығы', 'Kit contents');
SELECT pg_temp.opts('demo.kit_contents', 'case|кейс|кейс|case', 'battery|аккумулятор|аккумулятор|battery', 'charger|зарядное устройство|зарядтау құрылғысы|charger',
  'bits|набор бит|биттер жинағы|bit set', 'drill_bits|набор сверл|бұрғылар жинағы|drill bit set');
SELECT pg_temp.attr('demo.has_impact', 'boolean', NULL, 'Ударный режим', 'Соққы режимі', 'Impact mode');

SELECT pg_temp.cattr('demo.construction.tools.power', 'demo.power_source', 'demo.power', 'required,filterable', 10);
SELECT pg_temp.cattr('demo.construction.tools.power', 'demo.rated_power',  'demo.power', 'filterable,comparable', 20, '{"min":10,"max":5000}');
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.battery_voltage', 'demo.power',       'filterable,comparable', 30, '{"min":3.6,"max":60}');
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.max_torque',      'demo.performance', 'required,filterable,comparable', 40, '{"min":1,"max":300}');
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.chuck_range',     'demo.general',     'filterable,comparable', 50, '{"min":0.5,"max":20}');
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.idle_speed',      'demo.performance', 'comparable', 60, '{"min":0,"max":5000}');
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.kit_contents',    'demo.general',     'filterable,multiple', 70, '{"max_items":5}');
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.has_impact',      'demo.features',    'filterable', 80);
SELECT pg_temp.cattr('demo.construction.tools.power.drills', 'demo.weight',          'demo.dimensions',  'comparable', 90, '{"min":0.3,"max":15}');

-- ---------- 5. Сантехника (смесители) ----------
SELECT pg_temp.attr('demo.faucet_purpose', 'enum', NULL, 'Назначение', 'Мақсаты', 'Purpose');
SELECT pg_temp.opts('demo.faucet_purpose', 'kitchen|для кухни|асүйге арналған|kitchen', 'basin|для раковины|қол жуғышқа арналған|basin',
  'bath|для ванны|ваннаға арналған|bath', 'shower|для душа|душқа арналған|shower');
SELECT pg_temp.attr('demo.faucet_mount', 'enum', NULL, 'Способ монтажа', 'Орнату тәсілі', 'Mounting');
SELECT pg_temp.opts('demo.faucet_mount', 'deck|на раковину/мойку|раковинаға|deck-mounted', 'wall|настенный|қабырғаға|wall-mounted');
SELECT pg_temp.attr('demo.body_material', 'enum', NULL, 'Материал корпуса', 'Корпус материалы', 'Body material');
SELECT pg_temp.opts('demo.body_material', 'brass|латунь|жез|brass', 'stainless|нержавеющая сталь|тот баспайтын болат|stainless steel', 'silumin|силумин|силумин|silumin');
SELECT pg_temp.attr('demo.coating', 'enum', NULL, 'Покрытие', 'Жабыны', 'Finish');
SELECT pg_temp.opts('demo.coating', 'chrome|хром|хром|chrome', 'matte_black|черный матовый|күңгірт қара|matte black', 'nickel|никель|никель|nickel');
SELECT pg_temp.attr('demo.faucet_control', 'enum', NULL, 'Управление', 'Басқару', 'Control');
SELECT pg_temp.opts('demo.faucet_control', 'single_lever|однорычажный|бір тұтқалы|single lever', 'two_valve|двухвентильный|екі вентильді|two-handle', 'sensor|сенсорный|сенсорлық|touchless');
SELECT pg_temp.attr('demo.spout_length', 'integer', 'mm', 'Длина излива', 'Шүмек ұзындығы', 'Spout length');
SELECT pg_temp.attr('demo.has_aerator', 'boolean', NULL, 'Аэратор', 'Аэратор', 'Aerator');

SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.faucet_purpose', 'demo.general',    'required,filterable', 10);
SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.faucet_mount',   'demo.general',    'required,filterable', 20);
SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.body_material',  'demo.materials',  'filterable,comparable', 30);
SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.coating',        'demo.materials',  'filterable', 40);
SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.faucet_control', 'demo.general',    'filterable', 50);
SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.spout_length',   'demo.dimensions', 'filterable,comparable', 60, '{"min":50,"max":500}');
SELECT pg_temp.cattr('demo.construction.plumbing.faucets', 'demo.has_aerator',    'demo.features',   'filterable', 70);

-- ---------- 6. Строительные материалы (сухие смеси) ----------
SELECT pg_temp.attr('demo.mix_type', 'enum', NULL, 'Тип смеси', 'Қоспа түрі', 'Mix type');
SELECT pg_temp.opts('demo.mix_type', 'plaster|штукатурка|сылақ|plaster', 'putty|шпатлевка|тегістегіш|putty',
  'tile_adhesive|плиточный клей|плитка желімі|tile adhesive', 'screed|стяжка пола|еден құймасы|floor screed');
SELECT pg_temp.attr('demo.mix_base', 'enum', NULL, 'Основа', 'Негізі', 'Base');
SELECT pg_temp.opts('demo.mix_base', 'cement|цемент|цемент|cement', 'gypsum|гипс|гипс|gypsum', 'polymer|полимер|полимер|polymer');
SELECT pg_temp.attr('demo.package_weight', 'decimal', 'kg', 'Вес упаковки', 'Қаптама салмағы', 'Package weight');
SELECT pg_temp.attr('demo.consumption', 'decimal', 'kg_m2', 'Расход', 'Шығыны', 'Consumption');
SELECT pg_temp.attr('demo.application_area', 'multi_enum', NULL, 'Область применения', 'Қолдану аясы', 'Application');
SELECT pg_temp.opts('demo.application_area', 'indoor|внутренние работы|ішкі жұмыстар|indoor', 'outdoor|наружные работы|сыртқы жұмыстар|outdoor');
SELECT pg_temp.attr('demo.working_temp', 'range', 'c', 'Температура применения', 'Қолдану температурасы', 'Application temperature');
SELECT pg_temp.attr('demo.shelf_life', 'integer', 'month', 'Срок хранения', 'Сақтау мерзімі', 'Shelf life');

SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.mix_type',         'demo.general',    'required,filterable', 10);
SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.mix_base',         'demo.general',    'required,filterable', 20);
SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.package_weight',   'demo.dimensions', 'required,filterable,comparable', 30, '{"min":1,"max":50}');
SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.consumption',      'demo.general',    'comparable', 40, '{"min":0.1,"max":30}');
SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.application_area', 'demo.general',    'required,filterable,multiple', 50, '{"min_items":1,"max_items":2}');
SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.working_temp',     'demo.general',    'comparable', 60, '{"min":-20,"max":50}');
SELECT pg_temp.cattr('demo.construction.materials.dry_mixes', 'demo.shelf_life',       'demo.general',    'comparable', 70, '{"min":1,"max":60}');

-- ---------- 7. Одежда (футболки) ----------
SELECT pg_temp.attr('demo.fabric_composition', 'string', NULL, 'Состав ткани', 'Мата құрамы', 'Fabric composition', NULL, true);
SELECT pg_temp.attr('demo.clothing_size', 'enum', NULL, 'Размер', 'Өлшемі', 'Size');
SELECT pg_temp.opts('demo.clothing_size', 'xs|XS|XS|XS', 's|S|S|S', 'm|M|M|M', 'l|L|L|L', 'xl|XL|XL|XL', 'xxl|XXL|XXL|XXL');
SELECT pg_temp.attr('demo.sleeve_length', 'enum', NULL, 'Длина рукава', 'Жең ұзындығы', 'Sleeve length');
SELECT pg_temp.opts('demo.sleeve_length', 'short|короткий|қысқа|short', 'long|длинный|ұзын|long', 'sleeveless|без рукавов|жеңсіз|sleeveless');
SELECT pg_temp.attr('demo.fit', 'enum', NULL, 'Крой', 'Пішімі', 'Fit');
SELECT pg_temp.opts('demo.fit', 'regular|прямой|тік|regular', 'slim|приталенный|денеге қонымды|slim', 'oversize|оверсайз|оверсайз|oversize');

SELECT pg_temp.cattr('demo.clothing', 'demo.fabric_composition', 'demo.materials', 'searchable', 20, '{"max_length":200}');
SELECT pg_temp.cattr('demo.clothing.men.tshirts', 'demo.clothing_size', 'demo.general', 'required,filterable,variant', 30);
SELECT pg_temp.cattr('demo.clothing.men.tshirts', 'demo.color',         'demo.general', 'required,filterable,variant', 40);
SELECT pg_temp.cattr('demo.clothing.men.tshirts', 'demo.sleeve_length', 'demo.general', 'required,filterable', 50);
SELECT pg_temp.cattr('demo.clothing.men.tshirts', 'demo.fit',           'demo.general', 'filterable', 60);

-- ---------- 8. Обувь (кроссовки) ----------
SELECT pg_temp.attr('demo.shoe_size_eu', 'enum', NULL, 'Размер (EU)', 'Өлшемі (EU)', 'Size (EU)');
SELECT pg_temp.opts('demo.shoe_size_eu', '39|39|39|39', '40|40|40|40', '41|41|41|41', '42|42|42|42', '43|43|43|43', '44|44|44|44', '45|45|45|45');
SELECT pg_temp.attr('demo.upper_material', 'enum', NULL, 'Материал верха', 'Үстінің материалы', 'Upper material');
SELECT pg_temp.opts('demo.upper_material', 'textile|текстиль|тоқыма|textile', 'leather|натуральная кожа|табиғи былғары|leather',
  'synthetic|искусственная кожа|жасанды былғары|synthetic leather', 'suede|замша|күдері|suede');
SELECT pg_temp.attr('demo.sole_material', 'enum', NULL, 'Материал подошвы', 'Табан материалы', 'Sole material');
SELECT pg_temp.opts('demo.sole_material', 'rubber|резина|резеңке|rubber', 'eva|ЭВА|ЭВА|EVA', 'pu|полиуретан|полиуретан|polyurethane');
SELECT pg_temp.attr('demo.shoe_season', 'multi_enum', NULL, 'Сезон', 'Маусым', 'Season');
SELECT pg_temp.opts('demo.shoe_season', 'summer|лето|жаз|summer', 'demi|демисезон|демимаусым|demi-season', 'winter|зима|қыс|winter');

SELECT pg_temp.cattr('demo.shoes.men.sneakers', 'demo.shoe_size_eu',   'demo.general',   'required,filterable,variant', 20);
SELECT pg_temp.cattr('demo.shoes.men.sneakers', 'demo.color',          'demo.general',   'required,filterable', 30);
SELECT pg_temp.cattr('demo.shoes.men.sneakers', 'demo.upper_material', 'demo.materials', 'required,filterable', 40);
SELECT pg_temp.cattr('demo.shoes.men.sneakers', 'demo.sole_material',  'demo.materials', 'filterable', 50);
SELECT pg_temp.cattr('demo.shoes.men.sneakers', 'demo.shoe_season',    'demo.general',   'filterable,multiple', 60, '{"max_items":3}');

-- ---------- 9. Мебель (диваны) ----------
SELECT pg_temp.attr('demo.sofa_type', 'enum', NULL, 'Тип дивана', 'Диван түрі', 'Sofa type');
SELECT pg_temp.opts('demo.sofa_type', 'straight|прямой|тік|straight', 'corner|угловой|бұрыштық|corner', 'modular|модульный|модульдік|modular');
SELECT pg_temp.attr('demo.sofa_mechanism', 'enum', NULL, 'Механизм трансформации', 'Трансформация механизмі', 'Folding mechanism');
SELECT pg_temp.opts('demo.sofa_mechanism', 'none|без механизма|механизмсіз|none', 'eurobook|еврокнижка|еурокітап|eurobook',
  'accordion|аккордеон|аккордеон|accordion', 'dolphin|дельфин|дельфин|dolphin');
SELECT pg_temp.attr('demo.upholstery', 'enum', NULL, 'Материал обивки', 'Қаптама материалы', 'Upholstery');
SELECT pg_temp.opts('demo.upholstery', 'velour|велюр|велюр|velour', 'chenille|шенилл|шенилл|chenille', 'eco_leather|экокожа|экобылғары|eco-leather', 'leather|натуральная кожа|табиғи былғары|leather');
SELECT pg_temp.attr('demo.has_sleeping_place', 'boolean', NULL, 'Спальное место', 'Ұйықтайтын орын', 'Sleeping place');

SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.sofa_type',          'demo.general',    'required,filterable', 10);
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.sofa_mechanism',     'demo.general',    'filterable', 20);
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.upholstery',         'demo.materials',  'required,filterable', 30);
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.has_sleeping_place', 'demo.features',   'filterable', 40);
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.dim_width',          'demo.dimensions', 'required,filterable,comparable', 50, '{"min":50,"max":500}');
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.dim_depth',          'demo.dimensions', 'filterable,comparable', 60, '{"min":40,"max":300}');
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.dim_height',         'demo.dimensions', 'comparable', 70, '{"min":30,"max":200}');
SELECT pg_temp.cattr('demo.furniture.living.sofas', 'demo.color',              'demo.general',    'filterable', 80);

-- ---------- 10. Бытовая техника (холодильники) ----------
SELECT pg_temp.attr('demo.fridge_type', 'enum', NULL, 'Тип холодильника', 'Тоңазытқыш түрі', 'Refrigerator type');
SELECT pg_temp.opts('demo.fridge_type', 'two_chamber|двухкамерный|екі камералы|two-door', 'single|однокамерный|бір камералы|single-door', 'side_by_side|Side-by-Side|Side-by-Side|side-by-side');
SELECT pg_temp.attr('demo.total_volume', 'integer', 'l', 'Общий объем', 'Жалпы көлемі', 'Total capacity');
SELECT pg_temp.attr('demo.energy_class', 'enum', NULL, 'Класс энергопотребления', 'Энергия тұтыну класы', 'Energy class');
SELECT pg_temp.opts('demo.energy_class', 'a_ppp|A+++|A+++|A+++', 'a_pp|A++|A++|A++', 'a_p|A+|A+|A+', 'a|A|A|A');
SELECT pg_temp.attr('demo.no_frost', 'boolean', NULL, 'No Frost', 'No Frost', 'No Frost');
SELECT pg_temp.attr('demo.compressors_count', 'integer', 'pcs', 'Количество компрессоров', 'Компрессорлар саны', 'Compressors');
SELECT pg_temp.attr('demo.noise_level', 'integer', 'db', 'Уровень шума', 'Шу деңгейі', 'Noise level');

SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.fridge_type',       'demo.general',    'required,filterable', 10);
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.total_volume',      'demo.general',    'required,filterable,comparable', 20, '{"min":20,"max":1000}');
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.energy_class',      'demo.power',      'filterable,comparable', 30);
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.no_frost',          'demo.features',   'filterable', 40);
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.compressors_count', 'demo.general',    'comparable', 50, '{"min":1,"max":3}');
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.noise_level',       'demo.features',   'comparable', 60, '{"min":20,"max":60}');
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.dim_height',        'demo.dimensions', 'required,filterable,comparable', 70, '{"min":40,"max":250}');
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.dim_width',         'demo.dimensions', 'filterable,comparable', 80, '{"min":40,"max":150}');
SELECT pg_temp.cattr('demo.appliances.large.fridges', 'demo.color',             'demo.general',    'filterable', 90);

-- ---------- 11. Автотовары (шины) ----------
SELECT pg_temp.attr('demo.tire_season', 'enum', NULL, 'Сезонность', 'Маусымдылығы', 'Season');
SELECT pg_temp.opts('demo.tire_season', 'summer|летние|жазғы|summer', 'winter|зимние|қысқы|winter', 'all_season|всесезонные|барлық маусымдық|all-season');
SELECT pg_temp.attr('demo.tire_width', 'integer', 'mm', 'Ширина профиля', 'Профиль ені', 'Section width');
SELECT pg_temp.attr('demo.tire_profile', 'integer', 'percent', 'Высота профиля', 'Профиль биіктігі', 'Aspect ratio');
SELECT pg_temp.attr('demo.rim_diameter', 'enum', NULL, 'Посадочный диаметр', 'Отырғызу диаметрі', 'Rim diameter');
SELECT pg_temp.opts('demo.rim_diameter', 'r14|R14|R14|R14', 'r15|R15|R15|R15', 'r16|R16|R16|R16', 'r17|R17|R17|R17', 'r18|R18|R18|R18', 'r19|R19|R19|R19', 'r20|R20|R20|R20');
SELECT pg_temp.attr('demo.load_index', 'integer', NULL, 'Индекс нагрузки', 'Жүктеме индексі', 'Load index');
SELECT pg_temp.attr('demo.speed_index', 'enum', NULL, 'Индекс скорости', 'Жылдамдық индексі', 'Speed rating');
SELECT pg_temp.opts('demo.speed_index', 'q|Q (до 160 км/ч)|Q (160 км/сағ дейін)|Q (up to 160 km/h)', 't|T (до 190 км/ч)|T (190 км/сағ дейін)|T (up to 190 km/h)',
  'h|H (до 210 км/ч)|H (210 км/сағ дейін)|H (up to 210 km/h)', 'v|V (до 240 км/ч)|V (240 км/сағ дейін)|V (up to 240 km/h)',
  'w|W (до 270 км/ч)|W (270 км/сағ дейін)|W (up to 270 km/h)');
SELECT pg_temp.attr('demo.is_studded', 'boolean', NULL, 'Шипы', 'Шиптер', 'Studded');
SELECT pg_temp.attr('demo.run_flat', 'boolean', NULL, 'Технология Run Flat', 'Run Flat технологиясы', 'Run Flat');

SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.tire_season',  'demo.general', 'required,filterable', 10);
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.tire_width',   'demo.general', 'required,filterable,comparable', 20, '{"min":125,"max":355,"step":5}');
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.tire_profile', 'demo.general', 'required,filterable,comparable', 30, '{"min":25,"max":85,"step":5}');
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.rim_diameter', 'demo.general', 'required,filterable', 40);
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.load_index',   'demo.general', 'filterable,comparable', 50, '{"min":60,"max":130}');
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.speed_index',  'demo.general', 'filterable', 60);
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.is_studded',   'demo.features', 'filterable', 70);
SELECT pg_temp.cattr('demo.auto.tires_wheels.tires', 'demo.run_flat',     'demo.features', 'filterable', 80);
