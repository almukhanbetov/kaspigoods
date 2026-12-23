-- Способы доставки и крупные города Казахстана (без кодов КАТО: заполняются из официального классификатора).
-- Источник: reference.
INSERT INTO delivery_methods AS d (code, names) VALUES
  ('pickup',  '{"ru":"Самовывоз","kk":"Өзі алып кету","en":"Pickup"}'),
  ('courier', '{"ru":"Курьерская доставка","kk":"Курьерлік жеткізу","en":"Courier delivery"}'),
  ('postal',  '{"ru":"Почтовая доставка","kk":"Пошта арқылы жеткізу","en":"Postal delivery"}')
ON CONFLICT (code) DO UPDATE SET names = EXCLUDED.names WHERE d.names IS DISTINCT FROM EXCLUDED.names;

SELECT pg_temp.region('almaty-city',   'KZ', 'г. Алматы',              'Алматы қ.',              'Almaty city');
SELECT pg_temp.region('astana-city',   'KZ', 'г. Астана',              'Астана қ.',              'Astana city');
SELECT pg_temp.region('shymkent-city', 'KZ', 'г. Шымкент',             'Шымкент қ.',             'Shymkent city');
SELECT pg_temp.region('karaganda',     'KZ', 'Карагандинская область', 'Қарағанды облысы',       'Karaganda Region');
SELECT pg_temp.region('aktobe',        'KZ', 'Актюбинская область',    'Ақтөбе облысы',          'Aktobe Region');

SELECT pg_temp.city('almaty',    'almaty-city',   'Алматы',    'Алматы',    'Almaty',    43.238949, 76.889709);
SELECT pg_temp.city('astana',    'astana-city',   'Астана',    'Астана',    'Astana',    51.169392, 71.449074);
SELECT pg_temp.city('shymkent',  'shymkent-city', 'Шымкент',   'Шымкент',   'Shymkent',  42.341700, 69.590100);
SELECT pg_temp.city('karaganda', 'karaganda',     'Караганда', 'Қарағанды', 'Karaganda', 49.804700, 73.109400);
SELECT pg_temp.city('aktobe',    'aktobe',        'Актобе',    'Ақтөбе',    'Aktobe',    50.283900, 57.167000);
