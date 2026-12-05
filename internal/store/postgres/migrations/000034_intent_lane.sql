-- 意图来源车道：planning / business_logic / counter_planner。
-- Gatyusha scheduling.ts 用车道权重限制专项角色占用时间，避免三类方向挤在
-- 一个分数里互相压住。
ALTER TABLE task_intents ADD COLUMN IF NOT EXISTS authored_by TEXT NOT NULL DEFAULT 'planner'
  CHECK (authored_by IN ('planner','business_logic','counter_planner','worker','system'));
CREATE INDEX IF NOT EXISTS task_intents_lane_idx ON task_intents(task_id, authored_by, status);
