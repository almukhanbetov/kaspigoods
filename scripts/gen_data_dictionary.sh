#!/usr/bin/env bash
# Генерирует словарь данных (Markdown) из COMMENT ON в живой БД.
# Использование: ./scripts/gen_data_dictionary.sh > docs/DATA_DICTIONARY.md
# Источник подключения: DATABASE_URL (из окружения или .env).
set -euo pipefail

cd "$(dirname "$0")/.."
if [[ -z "${DATABASE_URL:-}" && -f .env ]]; then
  DATABASE_URL="$(grep -E '^DATABASE_URL=' .env | head -1 | cut -d= -f2-)"
fi
: "${DATABASE_URL:?DATABASE_URL не задан}"

# psql запускается внутри контейнера postgres, если локального psql нет.
run_psql() {
  if command -v psql >/dev/null 2>&1; then
    psql "$DATABASE_URL" -X -q -A -t -v ON_ERROR_STOP=1 "$@"
  else
    local url="${DATABASE_URL/localhost:${POSTGRES_HOST_PORT:-55432}/localhost:5432}"
    url="${url/127.0.0.1:${POSTGRES_HOST_PORT:-55432}/localhost:5432}"
    docker compose exec -T postgres psql "$url" -X -q -A -t -v ON_ERROR_STOP=1 "$@"
  fi
}

run_psql <<'SQL'
WITH t AS (
  SELECT c.oid, c.relname,
         coalesce(obj_description(c.oid, 'pg_class'), '') AS descr,
         c.relkind
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = 'public' AND c.relkind IN ('r','p')
    AND NOT c.relispartition
    AND c.relname <> 'goose_db_version'
),
cols AS (
  SELECT t.relname, a.attnum,
         format('| `%s` | `%s` | %s | %s | %s |',
           a.attname,
           format_type(a.atttypid, a.atttypmod),
           CASE WHEN a.attnotnull THEN 'NOT NULL' ELSE '' END,
           coalesce(replace(pg_get_expr(d.adbin, d.adrelid), '|', '\|'),
                    CASE WHEN a.attgenerated = 's' THEN 'generated' WHEN a.attidentity <> '' THEN 'identity' ELSE '' END),
           coalesce(replace(col_description(t.oid, a.attnum), '|', '\|'), '')) AS line
  FROM t JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum > 0 AND NOT a.attisdropped
  LEFT JOIN pg_attrdef d ON d.adrelid = t.oid AND d.adnum = a.attnum
)
SELECT '# KASPIGOODS — словарь данных' || E'\n\n'
    || '> Сгенерировано `scripts/gen_data_dictionary.sh` из комментариев БД '
    || '(версия схемы ' || (SELECT max(version_id) FROM goose_db_version) || ', '
    || to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') || ' UTC). Не редактировать вручную.'
    || E'\n\n' || 'Таблиц: ' || (SELECT count(*) FROM t) || E'\n\n'
    || string_agg(
         '## `' || t.relname || '`' || CASE WHEN t.relkind = 'p' THEN ' (партиционирована)' ELSE '' END
         || E'\n\n' || t.descr || E'\n\n'
         || '| Колонка | Тип | Null | Default | Описание |' || E'\n'
         || '|---|---|---|---|---|' || E'\n'
         || (SELECT string_agg(line, E'\n' ORDER BY attnum) FROM cols WHERE cols.relname = t.relname),
         E'\n\n' ORDER BY t.relname)
FROM t;
SQL
