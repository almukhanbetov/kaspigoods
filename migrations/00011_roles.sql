-- KASPIGOODS: групповые роли БД (NOLOGIN). Пользователи для входа создаются при развёртывании:
--   CREATE ROLE kg_api_user LOGIN PASSWORD '...' IN ROLE kaspigoods_api;
-- Роли кластерные: Down отзывает привилегии в этой БД, но не удаляет роли (они могут использоваться другими БД).

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kaspigoods_api') THEN
    CREATE ROLE kaspigoods_api NOLOGIN;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'kaspigoods_importer') THEN
    CREATE ROLE kaspigoods_importer NOLOGIN;
  END IF;
END $$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO kaspigoods_api, kaspigoods_importer;

-- API: чтение каталога; запись только административных сущностей
GRANT SELECT ON ALL TABLES IN SCHEMA public TO kaspigoods_api;
GRANT INSERT, UPDATE ON import_jobs TO kaspigoods_api;
GRANT INSERT, UPDATE, DELETE ON api_clients TO kaspigoods_api;   -- clients:manage, last_used_at
GRANT UPDATE ON category_external_mappings TO kaspigoods_api;
GRANT UPDATE (parent_id, placement_status, sort_order, is_active) ON categories TO kaspigoods_api;
GRANT INSERT, DELETE ON category_closure TO kaspigoods_api;
GRANT UPDATE (level, is_leaf, updated_at) ON categories TO kaspigoods_api;
GRANT UPDATE (review_status, reviewed_by, reviewed_at, name, description) ON category_translations,
  attribute_translations, product_translations TO kaspigoods_api;
GRANT UPDATE (review_status, reviewed_by, reviewed_at, name) ON attribute_option_translations TO kaspigoods_api;
GRANT INSERT ON catalog_audit_logs TO kaspigoods_api;

-- Импортёр: полный DML (без DDL)
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO kaspigoods_importer;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO kaspigoods_importer, kaspigoods_api;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO kaspigoods_api, kaspigoods_importer;

-- +goose Down
REVOKE ALL ON ALL FUNCTIONS IN SCHEMA public FROM kaspigoods_api, kaspigoods_importer;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM kaspigoods_api, kaspigoods_importer;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM kaspigoods_api, kaspigoods_importer;
REVOKE ALL ON SCHEMA public FROM kaspigoods_api, kaspigoods_importer;
