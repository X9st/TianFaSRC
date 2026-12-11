-- 探索冻结：任务累计 token 达到上限时，只停止"生成新探索方向"，不暂停任务。
-- ARTEX 的做法是任务级用时间、run 级用轮/工具/token 两层分离；这里先做到
-- 不再因为 token cap 把正在跑的复核一起杀掉。
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS exploration_frozen BOOLEAN NOT NULL DEFAULT false;
