-- 结算是否真的写回：区分"结算轮跑过"和"结算轮拿到了结论"。
-- Gatyusha budget.ts 的 settled 语义：最后一条 assistant 没有待执行工具且正常结束。
ALTER TABLE agent_runs ADD COLUMN IF NOT EXISTS settled BOOLEAN NOT NULL DEFAULT false;
