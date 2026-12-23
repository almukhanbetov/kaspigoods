-- KASPIGOODS: импорт, синхронизация, аудит, доступ к API.

-- +goose Up
CREATE TABLE import_jobs (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id  bigint NOT NULL REFERENCES data_sources(id),
  job_type        text NOT NULL CHECK (job_type IN ('kaspi_classifier','category_tree','file_json','file_xml',
                  'file_csv','file_xlsx','supplier_feed','machine_translation','reindex_search','coverage_report','seed')),
  status          text NOT NULL DEFAULT 'queued' CHECK (status IN
                  ('queued','running','paused','succeeded','partially_succeeded','failed','cancelled')),
  is_dry_run      boolean NOT NULL DEFAULT false,
  params          jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(params) = 'object'),
  stats           jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(stats) = 'object'),
  triggered_by    text NOT NULL,
  started_at      timestamptz,
  finished_at     timestamptz,
  heartbeat_at    timestamptz,
  error_message   text,
  created_at      timestamptz NOT NULL DEFAULT now(),
  CHECK (finished_at IS NULL OR started_at IS NULL OR finished_at >= started_at)
);
CREATE UNIQUE INDEX import_jobs_one_active ON import_jobs (data_source_id, job_type)
  WHERE status IN ('queued','running') AND NOT is_dry_run;
CREATE INDEX import_jobs_status_idx ON import_jobs (status, created_at);

CREATE TABLE import_batches (
  id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  import_job_id      bigint NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
  stage              text NOT NULL CHECK (stage IN ('categories','category_tree','attribute_groups',
                     'attributes','attribute_options','units','brands','products',
                     'product_attribute_values','variants','offers','translations')),
  seq                integer NOT NULL CHECK (seq >= 0),
  status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','succeeded','failed','skipped')),
  attempt            smallint NOT NULL DEFAULT 0 CHECK (attempt >= 0),
  input_ref          text,
  records_total      integer NOT NULL DEFAULT 0 CHECK (records_total >= 0),
  records_inserted   integer NOT NULL DEFAULT 0 CHECK (records_inserted >= 0),
  records_updated    integer NOT NULL DEFAULT 0 CHECK (records_updated >= 0),
  records_unchanged  integer NOT NULL DEFAULT 0 CHECK (records_unchanged >= 0),
  records_failed     integer NOT NULL DEFAULT 0 CHECK (records_failed >= 0),
  started_at         timestamptz,
  finished_at        timestamptz,
  last_error         text,
  UNIQUE (import_job_id, stage, seq)
);

CREATE TABLE raw_import_records (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  fetched_at       timestamptz NOT NULL DEFAULT now(),
  data_source_id   bigint NOT NULL REFERENCES data_sources(id),
  import_job_id    bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  import_batch_id  bigint REFERENCES import_batches(id) ON DELETE SET NULL,
  entity_type      text NOT NULL,
  external_key     text NOT NULL,
  payload          jsonb NOT NULL,
  payload_sha256   bytea NOT NULL CHECK (octet_length(payload_sha256) = 32),
  request_meta     jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(request_meta) = 'object'),
  process_status   text NOT NULL DEFAULT 'pending' CHECK (process_status IN ('pending','processed','unchanged','failed')),
  processed_at     timestamptz
);
CREATE UNIQUE INDEX raw_import_records_dedup ON raw_import_records (data_source_id, entity_type, external_key, payload_sha256);
CREATE INDEX raw_import_records_job_idx ON raw_import_records (import_job_id, process_status);

CREATE TABLE import_errors (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  import_job_id         bigint NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
  import_batch_id       bigint REFERENCES import_batches(id) ON DELETE CASCADE,
  raw_import_record_id  bigint REFERENCES raw_import_records(id) ON DELETE SET NULL,
  stage                 text,
  severity              text NOT NULL CHECK (severity IN ('warning','error','fatal')),
  error_code            text NOT NULL CHECK (error_code ~ '^[A-Z0-9_]+$'),
  message               text NOT NULL,
  entity_type           text,
  external_key          text,
  details               jsonb NOT NULL DEFAULT '{}',
  is_retryable          boolean NOT NULL DEFAULT false,
  created_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX import_errors_job_idx ON import_errors (import_job_id, severity, error_code);
CREATE INDEX import_errors_batch_idx ON import_errors (import_batch_id);
CREATE INDEX import_errors_raw_idx ON import_errors (raw_import_record_id);

CREATE TABLE sync_checkpoints (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id   bigint NOT NULL REFERENCES data_sources(id),
  stream           text NOT NULL CHECK (stream ~ '^[a-z0-9_.-]+$'),
  cursor           jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(cursor) = 'object'),
  import_job_id    bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  last_success_at  timestamptz,
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (data_source_id, stream)
);

CREATE TABLE external_identifiers (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id        bigint NOT NULL REFERENCES data_sources(id),
  entity_type           text NOT NULL CHECK (entity_type IN ('category','attribute_group','attribute',
                        'attribute_option','unit','brand','manufacturer','product','variant',
                        'seller','offer','warehouse','city')),
  external_id           text NOT NULL CHECK (length(external_id) > 0),
  entity_id             bigint NOT NULL,
  last_payload_sha256   bytea CHECK (octet_length(last_payload_sha256) = 32),
  is_present_in_source  boolean NOT NULL DEFAULT true,
  first_seen_at         timestamptz NOT NULL DEFAULT now(),
  last_seen_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (data_source_id, entity_type, external_id)
);
CREATE INDEX external_identifiers_entity_idx ON external_identifiers (entity_type, entity_id);

CREATE TABLE source_volume_snapshots (
  id                   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  data_source_id       bigint NOT NULL REFERENCES data_sources(id),
  entity_type          text NOT NULL,
  scope                text NOT NULL DEFAULT '',
  expected_count       bigint NOT NULL CHECK (expected_count >= 0),
  confirmation_method  text NOT NULL CHECK (confirmation_method IN
                       ('api_full_list','api_total_field','provider_statement','file_manifest')),
  evidence             jsonb NOT NULL DEFAULT '{}',
  import_job_id        bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  observed_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX source_volume_snapshots_lookup ON source_volume_snapshots (data_source_id, entity_type, scope, observed_at DESC);

CREATE TABLE catalog_audit_logs (
  id             bigint GENERATED ALWAYS AS IDENTITY,
  occurred_at    timestamptz NOT NULL DEFAULT now(),
  actor_type     text NOT NULL CHECK (actor_type IN ('user','api_client','import','system')),
  actor_id       text,
  action         text NOT NULL CHECK (action IN ('insert','update','delete','status_change',
                 'mapping_confirm','mapping_reject','tree_move')),
  entity_type    text NOT NULL,
  entity_id      bigint NOT NULL,
  import_job_id  bigint REFERENCES import_jobs(id) ON DELETE SET NULL,
  changes        jsonb NOT NULL DEFAULT '{}',
  PRIMARY KEY (occurred_at, id)
) PARTITION BY RANGE (occurred_at);
CREATE TABLE catalog_audit_logs_default PARTITION OF catalog_audit_logs DEFAULT;
CREATE INDEX catalog_audit_logs_entity_idx ON catalog_audit_logs (entity_type, entity_id, occurred_at DESC);
CREATE INDEX catalog_audit_logs_job_idx ON catalog_audit_logs (import_job_id) WHERE import_job_id IS NOT NULL;
SELECT ensure_monthly_partitions('catalog_audit_logs', (current_date - interval '1 month')::date, 14);

-- Доступ к API. Роль задаёт базовый набор полномочий, permissions — дополнительные.
-- auth_type = 'oidc' зарезервирован для подключения JWT/OIDC (токен не хранится, клиент идентифицируется по issuer+subject).
CREATE TABLE api_clients (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name          text NOT NULL UNIQUE,
  role          text NOT NULL CHECK (role IN ('admin','importer','reviewer','reader')),
  permissions   text[] NOT NULL DEFAULT '{}' CHECK (permissions <@ ARRAY[
                  'catalog:read','catalog:write','import:read','import:run','import:cancel',
                  'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read']::text[]),
  auth_type     text NOT NULL DEFAULT 'api_token' CHECK (auth_type IN ('api_token','oidc')),
  token_sha256  bytea UNIQUE CHECK (octet_length(token_sha256) = 32),
  token_prefix  text CHECK (token_prefix ~ '^[A-Za-z0-9_]{4,16}$'),
  oidc_issuer   text,
  oidc_subject  text,
  is_active     boolean NOT NULL DEFAULT true,
  expires_at    timestamptz,
  last_used_at  timestamptz,
  created_by    text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  CHECK ((auth_type = 'api_token') = (token_sha256 IS NOT NULL)),
  CHECK ((auth_type = 'oidc') = (oidc_issuer IS NOT NULL AND oidc_subject IS NOT NULL)),
  UNIQUE (oidc_issuer, oidc_subject)
);

-- Полномочия ролей (единый источник для SQL и Go: internal/domain/auth.go проверяется тестом)
-- +goose StatementBegin
CREATE FUNCTION role_permissions(p_role text) RETURNS text[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE p_role
    WHEN 'admin'    THEN ARRAY['catalog:read','catalog:write','import:read','import:run','import:cancel',
                               'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read']
    WHEN 'importer' THEN ARRAY['catalog:read','import:read','import:run','import:cancel','mapping:read']
    WHEN 'reviewer' THEN ARRAY['catalog:read','import:read','mapping:read','mapping:confirm','translation:review','audit:read']
    WHEN 'reader'   THEN ARRAY['catalog:read']
    ELSE ARRAY[]::text[] END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION api_client_effective_permissions(p_client_id bigint) RETURNS text[] LANGUAGE sql STABLE AS $$
  SELECT ARRAY(SELECT DISTINCT unnest(role_permissions(role) || permissions) ORDER BY 1)
  FROM api_clients WHERE id = p_client_id AND is_active AND (expires_at IS NULL OR expires_at > now())
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION api_client_effective_permissions(bigint);
DROP FUNCTION role_permissions(text);
DROP TABLE api_clients;
DROP TABLE catalog_audit_logs;
DROP TABLE source_volume_snapshots;
DROP TABLE external_identifiers;
DROP TABLE sync_checkpoints;
DROP TABLE import_errors;
DROP TABLE raw_import_records;
DROP TABLE import_batches;
DROP TABLE import_jobs;
