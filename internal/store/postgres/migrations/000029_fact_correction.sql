-- 事实纠错：保留原始记录，沿依赖标记需重新核对的下游，并生成校准意图。
CREATE TABLE IF NOT EXISTS fact_revisions (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  fact_id UUID NOT NULL REFERENCES exploration_nodes(id),
  evidence_id UUID NOT NULL REFERENCES exploration_nodes(id),
  old_state TEXT NOT NULL DEFAULT '',
  old_assessment TEXT NOT NULL DEFAULT '',
  old_content_version BIGINT NOT NULL DEFAULT 1,
  reason TEXT NOT NULL DEFAULT '',
  review_intent_id UUID REFERENCES task_intents(id),
  affected_ids UUID[] NOT NULL DEFAULT '{}',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS fact_revisions_task_idx ON fact_revisions(task_id, created_at DESC);

CREATE TABLE IF NOT EXISTS task_assertions (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  context_key TEXT NOT NULL,
  subject TEXT NOT NULL,
  predicate TEXT NOT NULL,
  value JSONB NOT NULL,
  fact_id UUID REFERENCES exploration_nodes(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS task_assertions_key_idx ON task_assertions(task_id, context_key, subject, predicate);

CREATE TABLE IF NOT EXISTS task_conflicts (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  fact_a UUID NOT NULL REFERENCES exploration_nodes(id),
  fact_b UUID NOT NULL REFERENCES exploration_nodes(id),
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','resolved','needs_evidence')),
  review_intent_id UUID REFERENCES task_intents(id),
  resolution_evidence_id UUID REFERENCES exploration_nodes(id),
  resolution_note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, fact_a, fact_b)
);
