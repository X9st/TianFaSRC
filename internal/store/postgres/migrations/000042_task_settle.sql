-- 截止时间不再直接把任务按成 paused（那会留下半成品和一堆 paused 意图）。
-- 改为先进入 settling：停止派发新方向、等在跑的 run 自然收尾、跑最后一轮规划判定目标，
-- 然后落终态 completed 或新增的 timeout。
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS settling_at TIMESTAMPTZ;
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS tasks_status_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_status_check
  CHECK (status IN ('draft','queued','running','paused','completed','failed','cancelled','timeout'));
CREATE INDEX IF NOT EXISTS tasks_settling_idx ON tasks(settling_at) WHERE settling_at IS NOT NULL AND deleted_at IS NULL;

-- scheduler.go 早就在写 state='unverifiable'（复核重试耗尽），但 000025 的 CHECK 只允许
-- pending/running/done，那条 UPDATE 会直接报错。收尾时也要用它关闭未完成的复核，一并放开。
ALTER TABLE finding_reviews DROP CONSTRAINT IF EXISTS finding_reviews_state_check;
ALTER TABLE finding_reviews ADD CONSTRAINT finding_reviews_state_check
  CHECK (state IN ('pending','running','done','unverifiable'));
