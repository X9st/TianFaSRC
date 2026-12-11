-- 意图验证契约：surface（打哪个面）/ action（做什么动作）/ invariant（什么不变量）
-- / identity_context（什么身份）。Gatyusha admission.ts 的做法，这里降级为
-- 前两项必填、后两项可选，避免模型在格式化上花光预算。
ALTER TABLE task_intents ADD COLUMN IF NOT EXISTS contract JSONB NOT NULL DEFAULT '{}'::jsonb;
