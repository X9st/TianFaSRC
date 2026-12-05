-- 复核重试上限：复核方向预算耗尽后 review 仍是 pending，而完成判定要求没有
-- pending review，任务会永远停在 running。给复核一个可终结的状态。
ALTER TABLE finding_reviews ADD COLUMN IF NOT EXISTS attempts INT NOT NULL DEFAULT 0;
