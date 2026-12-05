-- 任务归档：完成或取消的任务可以从列表移走，数据与证据保留可查。
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS archived BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS tasks_archived_idx ON tasks(organization_id, archived, created_at DESC);
