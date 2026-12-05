-- 终止原因：区分"预算用完（可续）"和"执行失败（需换法）"。
-- ARTEX terminalreason.go 的语义：exhausted 可换方向，blocked 需换法，
-- 传输故障不等于目标不存在。planner 需要这个字段才能正确决定重派还是放弃。
ALTER TABLE task_intents ADD COLUMN IF NOT EXISTS terminal_reason TEXT NOT NULL DEFAULT '';
