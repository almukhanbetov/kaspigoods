-- KASPIGOODS: индексы для FK на import_jobs, найденные тестом TestMigrations_ForeignKeysAndIndexes.
-- Без них удаление задания импорта (ON DELETE SET NULL) сканирует price_history целиком.

-- +goose Up
CREATE INDEX price_history_import_job_idx ON price_history (import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX source_volume_snapshots_job_idx ON source_volume_snapshots (import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX sync_checkpoints_job_idx ON sync_checkpoints (import_job_id) WHERE import_job_id IS NOT NULL;

-- +goose Down
DROP INDEX sync_checkpoints_job_idx;
DROP INDEX source_volume_snapshots_job_idx;
DROP INDEX price_history_import_job_idx;
