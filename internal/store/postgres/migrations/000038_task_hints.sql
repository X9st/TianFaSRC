-- 任务级战略提示：操作员对 planner 的长期指示（不针对单个 intent）。
-- 与 hint.steer（对执行中的 intent）区分；折入 planner context，随轮次衰减。
CREATE TABLE IF NOT EXISTS task_hints (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  text TEXT NOT NULL CHECK (length(text) BETWEEN 1 AND 2000),
  author_id UUID REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS task_hints_task_idx ON task_hints(task_id, created_at DESC);
