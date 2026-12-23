-- Единицы измерения (СИ и распространённые торговые единицы). Источник: reference.
SELECT set_config('kaspigoods.seed_source', 'reference', true);

INSERT INTO units AS u (code, quantity, is_base, symbols, names) VALUES
  -- длина (базовая: метр)
  ('m',      'length',      true,  '{"ru":"м","kk":"м","en":"m"}',     '{"ru":"метр","kk":"метр","en":"metre"}'),
  ('mm',     'length',      false, '{"ru":"мм","kk":"мм","en":"mm"}',  '{"ru":"миллиметр","kk":"миллиметр","en":"millimetre"}'),
  ('cm',     'length',      false, '{"ru":"см","kk":"см","en":"cm"}',  '{"ru":"сантиметр","kk":"сантиметр","en":"centimetre"}'),
  ('inch',   'length',      false, '{"ru":"\"","kk":"\"","en":"in"}',  '{"ru":"дюйм","kk":"дюйм","en":"inch"}'),
  -- масса (базовая: килограмм)
  ('kg',     'mass',        true,  '{"ru":"кг","kk":"кг","en":"kg"}',  '{"ru":"килограмм","kk":"килограмм","en":"kilogram"}'),
  ('g',      'mass',        false, '{"ru":"г","kk":"г","en":"g"}',     '{"ru":"грамм","kk":"грамм","en":"gram"}'),
  ('t',      'mass',        false, '{"ru":"т","kk":"т","en":"t"}',     '{"ru":"тонна","kk":"тонна","en":"tonne"}'),
  -- объём (базовая: литр)
  ('l',      'volume',      true,  '{"ru":"л","kk":"л","en":"L"}',     '{"ru":"литр","kk":"литр","en":"litre"}'),
  ('ml',     'volume',      false, '{"ru":"мл","kk":"мл","en":"mL"}',  '{"ru":"миллилитр","kk":"миллилитр","en":"millilitre"}'),
  ('m3',     'volume',      false, '{"ru":"м³","kk":"м³","en":"m³"}',  '{"ru":"кубический метр","kk":"текше метр","en":"cubic metre"}'),
  -- площадь
  ('m2',     'area',        true,  '{"ru":"м²","kk":"м²","en":"m²"}',  '{"ru":"квадратный метр","kk":"шаршы метр","en":"square metre"}'),
  -- электричество
  ('w',      'power',       true,  '{"ru":"Вт","kk":"Вт","en":"W"}',   '{"ru":"ватт","kk":"ватт","en":"watt"}'),
  ('kw',     'power',       false, '{"ru":"кВт","kk":"кВт","en":"kW"}', '{"ru":"киловатт","kk":"киловатт","en":"kilowatt"}'),
  ('v',      'voltage',     true,  '{"ru":"В","kk":"В","en":"V"}',     '{"ru":"вольт","kk":"вольт","en":"volt"}'),
  ('a',      'current',     true,  '{"ru":"А","kk":"А","en":"A"}',     '{"ru":"ампер","kk":"ампер","en":"ampere"}'),
  ('mah',    'charge',      true,  '{"ru":"мА·ч","kk":"мА·сағ","en":"mAh"}', '{"ru":"миллиампер-час","kk":"миллиампер-сағат","en":"milliampere-hour"}'),
  ('ah',     'charge',      false, '{"ru":"А·ч","kk":"А·сағ","en":"Ah"}',    '{"ru":"ампер-час","kk":"ампер-сағат","en":"ampere-hour"}'),
  -- данные (базовая: гигабайт; 1 ТБ = 1024 ГБ)
  ('gb',     'data_size',   true,  '{"ru":"ГБ","kk":"ГБ","en":"GB"}',  '{"ru":"гигабайт","kk":"гигабайт","en":"gigabyte"}'),
  ('mb',     'data_size',   false, '{"ru":"МБ","kk":"МБ","en":"MB"}',  '{"ru":"мегабайт","kk":"мегабайт","en":"megabyte"}'),
  ('tb',     'data_size',   false, '{"ru":"ТБ","kk":"ТБ","en":"TB"}',  '{"ru":"терабайт","kk":"терабайт","en":"terabyte"}'),
  -- частота и скорость вращения
  ('ghz',    'frequency',   true,  '{"ru":"ГГц","kk":"ГГц","en":"GHz"}', '{"ru":"гигагерц","kk":"гигагерц","en":"gigahertz"}'),
  ('mhz',    'frequency',   false, '{"ru":"МГц","kk":"МГц","en":"MHz"}', '{"ru":"мегагерц","kk":"мегагерц","en":"megahertz"}'),
  ('hz',     'refresh_rate', true, '{"ru":"Гц","kk":"Гц","en":"Hz"}',  '{"ru":"герц","kk":"герц","en":"hertz"}'),
  ('rpm',    'rotation',    true,  '{"ru":"об/мин","kk":"айн/мин","en":"rpm"}', '{"ru":"обороты в минуту","kk":"минутына айналым","en":"revolutions per minute"}'),
  -- момент, температура, время, доли
  ('nm',     'torque',      true,  '{"ru":"Н·м","kk":"Н·м","en":"N·m"}', '{"ru":"ньютон-метр","kk":"ньютон-метр","en":"newton metre"}'),
  ('c',      'temperature', true,  '{"ru":"°C","kk":"°C","en":"°C"}',  '{"ru":"градус Цельсия","kk":"Цельсий градусы","en":"degree Celsius"}'),
  ('f',      'temperature', false, '{"ru":"°F","kk":"°F","en":"°F"}',  '{"ru":"градус Фаренгейта","kk":"Фаренгейт градусы","en":"degree Fahrenheit"}'),
  ('month',  'time',        true,  '{"ru":"мес.","kk":"ай","en":"mo"}', '{"ru":"месяц","kk":"ай","en":"month"}'),
  ('year',   'time',        false, '{"ru":"г.","kk":"жыл","en":"yr"}', '{"ru":"год","kk":"жыл","en":"year"}'),
  ('percent','ratio',       true,  '{"ru":"%","kk":"%","en":"%"}',     '{"ru":"процент","kk":"пайыз","en":"percent"}'),
  ('kg_m2',  'surface_density', true, '{"ru":"кг/м²","kk":"кг/м²","en":"kg/m²"}', '{"ru":"килограмм на квадратный метр","kk":"шаршы метрге килограмм","en":"kilogram per square metre"}'),
  ('db',     'sound_level', true,  '{"ru":"дБ","kk":"дБ","en":"dB"}',  '{"ru":"децибел","kk":"децибел","en":"decibel"}'),
  ('pcs',    'count',       true,  '{"ru":"шт.","kk":"дана","en":"pcs"}', '{"ru":"штука","kk":"дана","en":"piece"}')
ON CONFLICT (code) DO UPDATE SET quantity = EXCLUDED.quantity, is_base = EXCLUDED.is_base,
  symbols = EXCLUDED.symbols, names = EXCLUDED.names
WHERE (u.quantity, u.is_base, u.symbols, u.names) IS DISTINCT FROM (EXCLUDED.quantity, EXCLUDED.is_base, EXCLUDED.symbols, EXCLUDED.names);

-- Пересчёт в базовую единицу: base = value * factor + offset
INSERT INTO unit_conversions AS uc (from_unit_id, to_unit_id, factor, "offset")
SELECT f.id, t.id, x.factor, x.off
FROM (VALUES
  ('mm', 'm', 0.001, 0), ('cm', 'm', 0.01, 0), ('inch', 'm', 0.0254, 0),
  ('g', 'kg', 0.001, 0), ('t', 'kg', 1000, 0),
  ('ml', 'l', 0.001, 0), ('m3', 'l', 1000, 0),
  ('kw', 'w', 1000, 0),
  ('ah', 'mah', 1000, 0),
  ('mb', 'gb', 0.0009765625, 0), ('tb', 'gb', 1024, 0),
  ('mhz', 'ghz', 0.001, 0),
  ('f', 'c', 0.555555555555555556, -17.777777777777777778),
  ('year', 'month', 12, 0)
) AS x(f, t, factor, off)
JOIN units f ON f.code = x.f
JOIN units t ON t.code = x.t
ON CONFLICT (from_unit_id, to_unit_id) DO UPDATE SET factor = EXCLUDED.factor, "offset" = EXCLUDED."offset"
WHERE (uc.factor, uc."offset") IS DISTINCT FROM (EXCLUDED.factor, EXCLUDED."offset");
