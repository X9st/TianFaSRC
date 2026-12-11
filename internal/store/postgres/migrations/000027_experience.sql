-- 跨任务经验：只保存可迁移的方法，不保存目标、凭据与会话正文。
CREATE TABLE IF NOT EXISTS experience_entries (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  revision INTEGER NOT NULL DEFAULT 1,
  title TEXT NOT NULL,
  tags TEXT[] NOT NULL DEFAULT '{}',
  prerequisites TEXT NOT NULL DEFAULT '',
  steps TEXT[] NOT NULL,
  success_condition TEXT NOT NULL DEFAULT '',
  failure_condition TEXT NOT NULL DEFAULT '',
  auth_context TEXT NOT NULL DEFAULT 'any' CHECK (auth_context IN ('any','anonymous','authenticated')),
  scope TEXT NOT NULL DEFAULT 'general' CHECK (scope IN ('general','application')),
  source_task_id UUID NOT NULL REFERENCES tasks(id),
  source_intent_id UUID,
  source_finding_id UUID REFERENCES findings(id),
  source_version BIGINT,
  source_kind TEXT NOT NULL DEFAULT 'worker' CHECK (source_kind IN ('worker','verification')),
  method_key TEXT NOT NULL,
  evidence_ids UUID[] NOT NULL DEFAULT '{}',
  state TEXT NOT NULL DEFAULT 'candidate' CHECK (state IN ('candidate','ready','needs_review','disabled')),
  validation_note TEXT NOT NULL DEFAULT '',
  expires_at TIMESTAMPTZ NOT NULL DEFAULT now() + interval '180 days',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (organization_id, source_task_id, method_key)
);
CREATE INDEX IF NOT EXISTS experience_entries_state_idx ON experience_entries(organization_id, state, updated_at DESC);

CREATE TABLE IF NOT EXISTS experience_uses (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  intent_id UUID NOT NULL,
  entry_id UUID NOT NULL REFERENCES experience_entries(id),
  entry_revision INTEGER NOT NULL,
  applicability_fact_id UUID NOT NULL REFERENCES exploration_nodes(id),
  plan TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL DEFAULT 'unassessed'
    CHECK (outcome IN ('unassessed','helpful','not_applicable','inconclusive','contradicted')),
  result_evidence_ids UUID[] NOT NULL DEFAULT '{}',
  result_roles JSONB NOT NULL DEFAULT '{}'::jsonb,
  feedback TEXT NOT NULL DEFAULT '',
  adopted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  UNIQUE (task_id, intent_id, entry_id, entry_revision)
);

CREATE TABLE IF NOT EXISTS experience_deliveries (
  id UUID PRIMARY KEY,
  task_id UUID NOT NULL REFERENCES tasks(id),
  intent_id UUID,
  stage TEXT NOT NULL DEFAULT 'planning',
  entry_id UUID NOT NULL REFERENCES experience_entries(id),
  entry_revision INTEGER NOT NULL,
  match_reasons JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, intent_id, entry_id, entry_revision)
);

CREATE TABLE IF NOT EXISTS experience_jobs (
  task_id UUID PRIMARY KEY REFERENCES tasks(id),
  state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','done','failed')),
  attempts INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
