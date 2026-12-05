-- 可配置的工具拦截规则（ARTEX intercept / Gatyusha gate 的同构设计）。
-- 规则按 priority 从高到低求值，首个命中生效；allow 表示"到此为止，放行"。
-- task_id 为空表示组织级规则，任务级规则优先。
CREATE TABLE IF NOT EXISTS tool_intercept_rules (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID REFERENCES tasks(id),
  tool_pattern TEXT NOT NULL CHECK (length(tool_pattern) BETWEEN 1 AND 200),
  param_pattern TEXT NOT NULL DEFAULT '' CHECK (length(param_pattern) <= 500),
  action TEXT NOT NULL CHECK (action IN ('allow','deny','ask')),
  priority INT NOT NULL DEFAULT 100,
  enabled BOOLEAN NOT NULL DEFAULT true,
  timeout_seconds INT NOT NULL DEFAULT 120 CHECK (timeout_seconds BETWEEN 5 AND 3600),
  timeout_action TEXT NOT NULL DEFAULT 'deny' CHECK (timeout_action IN ('allow','deny')),
  note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS tool_intercept_rules_scope_idx ON tool_intercept_rules(organization_id, task_id, priority DESC);
