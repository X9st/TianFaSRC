-- 反向规划角色：先冻结独立假设，再对照主方向。
ALTER TABLE prompt_templates DROP CONSTRAINT IF EXISTS prompt_templates_role_check;
ALTER TABLE prompt_templates ADD CONSTRAINT prompt_templates_role_check
  CHECK (role IN ('decomposer','planner','worker','counter_planner','business_logic'));

ALTER TABLE active_prompt_templates DROP CONSTRAINT IF EXISTS active_prompt_templates_role_check;
ALTER TABLE active_prompt_templates ADD CONSTRAINT active_prompt_templates_role_check
  CHECK (role IN ('decomposer','planner','worker','counter_planner','business_logic'));

CREATE TABLE IF NOT EXISTS strategy_reviews (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  round_token TEXT NOT NULL,
  phase TEXT NOT NULL CHECK (phase IN ('independent','final')),
  body JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS strategy_reviews_task_idx ON strategy_reviews(task_id, created_at DESC);
