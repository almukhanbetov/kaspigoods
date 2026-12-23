-- KASPIGOODS: автоматический updated_at и аудит изменений каталога.
-- Контекст аудита задаётся в транзакции:
--   SET LOCAL kaspigoods.actor_type = 'import' | 'api_client' | 'user' | 'system';
--   SET LOCAL kaspigoods.actor_id = '...'; SET LOCAL kaspigoods.import_job_id = '...';

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOR t IN
    SELECT c.table_name FROM information_schema.columns c
    JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name
    WHERE c.table_schema = current_schema() AND c.column_name = 'updated_at'
      AND tb.table_type = 'BASE TABLE'
      AND c.table_name NOT IN ('sync_checkpoints', 'product_search_documents', 'stock_items')
    ORDER BY 1
  LOOP
    EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION set_updated_at()',
                   t || '_set_updated_at', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION catalog_audit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  o jsonb; n jsonb; diff jsonb; act text; eid bigint;
BEGIN
  IF TG_OP = 'INSERT' THEN
    n := to_jsonb(NEW); diff := n; act := 'insert'; eid := (n->>'id')::bigint;
  ELSIF TG_OP = 'DELETE' THEN
    o := to_jsonb(OLD); diff := o; act := 'delete'; eid := (o->>'id')::bigint;
  ELSE
    o := to_jsonb(OLD); n := to_jsonb(NEW); eid := (n->>'id')::bigint;
    SELECT jsonb_object_agg(k, jsonb_build_array(o->k, n->k)) INTO diff
    FROM jsonb_object_keys(n) k
    WHERE k NOT IN ('updated_at', 'version') AND (o->k) IS DISTINCT FROM (n->k);
    IF diff IS NULL THEN RETURN NULL; END IF;
    act := CASE
      WHEN TG_TABLE_NAME = 'categories' AND diff ? 'parent_id' THEN 'tree_move'
      WHEN TG_TABLE_NAME = 'category_external_mappings' AND diff ? 'status' AND n->>'status' = 'confirmed' THEN 'mapping_confirm'
      WHEN TG_TABLE_NAME = 'category_external_mappings' AND diff ? 'status' AND n->>'status' = 'rejected' THEN 'mapping_reject'
      WHEN diff ? 'status' THEN 'status_change'
      ELSE 'update' END;
  END IF;

  INSERT INTO catalog_audit_logs (actor_type, actor_id, action, entity_type, entity_id, import_job_id, changes)
  VALUES (coalesce(nullif(current_setting('kaspigoods.actor_type', true), ''), 'system'),
          nullif(current_setting('kaspigoods.actor_id', true), ''),
          act, TG_TABLE_NAME, eid,
          nullif(current_setting('kaspigoods.import_job_id', true), '')::bigint,
          diff);
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['categories','category_external_mappings','attributes','category_attributes',
                           'attribute_options','attribute_groups','brands','manufacturers','products',
                           'product_variants','sellers','seller_products','offers']
  LOOP
    EXECUTE format('CREATE TRIGGER %I AFTER INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION catalog_audit()',
                   t || '_audit', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE r record;
BEGIN
  FOR r IN
    SELECT tgname, tgrelid::regclass AS tbl FROM pg_trigger
    WHERE NOT tgisinternal AND (tgname LIKE '%\_set\_updated\_at' OR tgname LIKE '%\_audit')
      AND tgfoid IN ('set_updated_at'::regproc, 'catalog_audit'::regproc)
  LOOP
    EXECUTE format('DROP TRIGGER %I ON %s', r.tgname, r.tbl);
  END LOOP;
END $$;
-- +goose StatementEnd
DROP FUNCTION catalog_audit();
