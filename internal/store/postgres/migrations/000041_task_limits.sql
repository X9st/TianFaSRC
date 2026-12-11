-- 任务级上限：用「方向数」封顶，不用 token。
-- token 消耗随模型/页面体积/重试次数波动一个数量级，事前不可知；方向数是可数的。
-- token 只做告警（token_alerted 记录是否已发过告警，避免每轮刷事件），不再自动冻结探索。
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS max_intents INTEGER NOT NULL DEFAULT 50;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS token_alerted BOOLEAN NOT NULL DEFAULT false;
