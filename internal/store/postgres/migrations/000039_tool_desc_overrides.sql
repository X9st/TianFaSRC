-- 工具描述覆盖：运维可改写模型看到的工具说明（不改变工具行为）。
-- ARTEX toolcatalog 的做法，用于把"什么时候别用这个工具"写进描述里。
CREATE TABLE IF NOT EXISTS tool_description_overrides (
  organization_id UUID NOT NULL REFERENCES organizations(id),
  tool_name TEXT NOT NULL CHECK (length(tool_name) BETWEEN 1 AND 120),
  description TEXT NOT NULL CHECK (length(description) BETWEEN 1 AND 2000),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (organization_id, tool_name)
);
