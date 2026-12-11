-- 独立复核（P0）：Finding 必须由不同意图独立复核，verified 需三角证据。
ALTER TABLE findings
  ADD COLUMN IF NOT EXISTS review_state TEXT NOT NULL DEFAULT 'not_reviewed'
  CHECK (review_state IN ('not_reviewed','pending','verified','not_reproduced','needs_evidence'));

CREATE TABLE IF NOT EXISTS finding_reviews (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  finding_id UUID NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
  evidence_version BIGINT NOT NULL,
  source_intent_id UUID REFERENCES task_intents(id),
  review_intent_id UUID REFERENCES task_intents(id),
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','done')),
  verdict TEXT CHECK (verdict IN ('verified','not_reproduced','needs_evidence')),
  baseline_id UUID REFERENCES exploration_nodes(id),
  proof_id UUID REFERENCES exploration_nodes(id),
  control_id UUID REFERENCES exploration_nodes(id),
  note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  UNIQUE (finding_id, evidence_version)
);
CREATE INDEX IF NOT EXISTS finding_reviews_task_idx ON finding_reviews(task_id, state, created_at);

-- 证据图扩展（P0）：有效性状态、内容版本、阻塞原因、作者角色、判别信息量。
ALTER TABLE exploration_nodes
  ADD COLUMN IF NOT EXISTS assessment_state TEXT NOT NULL DEFAULT 'active'
    CHECK (assessment_state IN ('active','superseded','requires_review')),
  ADD COLUMN IF NOT EXISTS content_version BIGINT NOT NULL DEFAULT 1,
  ADD COLUMN IF NOT EXISTS blocked_reason TEXT,
  ADD COLUMN IF NOT EXISTS authored_by TEXT NOT NULL DEFAULT 'planner'
    CHECK (authored_by IN ('planner','business_logic','counter_planner','worker','system')),
  ADD COLUMN IF NOT EXISTS information_gain SMALLINT NOT NULL DEFAULT 0
    CHECK (information_gain BETWEEN 0 AND 3);
CREATE INDEX IF NOT EXISTS exploration_nodes_assessment_idx ON exploration_nodes(task_id, assessment_state);

-- 能力（P0）：已验证的身份/角色/租户/解密链成为显式前提。
CREATE TABLE IF NOT EXISTS task_capabilities (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  kind TEXT NOT NULL CHECK (kind IN ('identity','role','tenant','decryption','endpoint')),
  context_key TEXT NOT NULL,
  scope_url TEXT NOT NULL,
  principal TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  evidence_id UUID NOT NULL REFERENCES exploration_nodes(id),
  source_intent_id UUID NOT NULL REFERENCES task_intents(id),
  session_ref TEXT,
  revision INTEGER NOT NULL DEFAULT 1,
  state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active','stale')),
  followup_intent_id UUID REFERENCES task_intents(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, kind, context_key)
);

CREATE TABLE IF NOT EXISTS intent_dependencies (
  task_id UUID NOT NULL REFERENCES tasks(id),
  intent_id UUID NOT NULL REFERENCES task_intents(id),
  capability_id UUID NOT NULL REFERENCES task_capabilities(id),
  capability_revision INTEGER NOT NULL,
  PRIMARY KEY (intent_id, capability_id)
);

-- 业务场景（P0）：角色 × 状态转换 × 不变量。
CREATE TABLE IF NOT EXISTS business_scenarios (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  scenario_key TEXT NOT NULL,
  title TEXT NOT NULL,
  hypothesis TEXT NOT NULL,
  invariant TEXT NOT NULL,
  actors TEXT[] NOT NULL DEFAULT '{}',
  steps TEXT[] NOT NULL DEFAULT '{}',
  preconditions TEXT[] NOT NULL DEFAULT '{}',
  basis_fact_ids UUID[] NOT NULL DEFAULT '{}',
  state TEXT NOT NULL DEFAULT 'hypothesis'
    CHECK (state IN ('hypothesis','needs_evidence','supported','refuted')),
  review TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, scenario_key)
);

-- 探索评分与调度账本（P1 先建表，逻辑后置）。
CREATE TABLE IF NOT EXISTS exploration_scores (
  task_id UUID NOT NULL REFERENCES tasks(id),
  node_id UUID NOT NULL,
  score SMALLINT NOT NULL,
  previous_score SMALLINT,
  delta SMALLINT NOT NULL DEFAULT 0,
  revision TEXT NOT NULL,
  details JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (node_id)
);

CREATE TABLE IF NOT EXISTS strategy_dispatch (
  node_id UUID PRIMARY KEY,
  task_id UUID NOT NULL REFERENCES tasks(id),
  source_role TEXT NOT NULL,
  estimated_seconds INTEGER NOT NULL DEFAULT 60,
  claimed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  charged_seconds INTEGER NOT NULL DEFAULT 0,
  finished_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS task_strategy_state (
  task_id UUID PRIMARY KEY REFERENCES tasks(id),
  enabled BOOLEAN NOT NULL DEFAULT true,
  score_revision TEXT,
  score_updated_at TIMESTAMPTZ
);
