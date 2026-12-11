ALTER TABLE proxy_tokens
  ADD COLUMN run_id UUID REFERENCES agent_runs(id),
  ADD COLUMN intent_id UUID REFERENCES task_intents(id),
  ADD COLUMN tool_call_id UUID REFERENCES tool_calls(id),
  ADD COLUMN auth_profile_id UUID REFERENCES task_http_identities(id) ON DELETE CASCADE,
  ADD COLUMN allows_mutation BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX proxy_tokens_tool_call_idx ON proxy_tokens(tool_call_id)
  WHERE tool_call_id IS NOT NULL;

ALTER TABLE blobs ADD COLUMN browser_refs BIGINT NOT NULL DEFAULT 0 CHECK (browser_refs >= 0);

CREATE TABLE browser_observations (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  run_id UUID NOT NULL REFERENCES agent_runs(id),
  intent_id UUID NOT NULL REFERENCES task_intents(id),
  tool_call_id UUID NOT NULL UNIQUE REFERENCES tool_calls(id),
  url TEXT NOT NULL,
  title TEXT NOT NULL,
  screenshot_sha256 TEXT REFERENCES blobs(sha256),
  captured_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX browser_observations_task_idx ON browser_observations(task_id,captured_at DESC);

ALTER TABLE evidence_snapshots
  ADD COLUMN source_browser_observation_id UUID UNIQUE REFERENCES browser_observations(id),
  ADD COLUMN screenshot_sha256 TEXT REFERENCES blobs(sha256),
  ADD CONSTRAINT evidence_one_source CHECK (
    (source_traffic_id IS NOT NULL)::int + (source_browser_observation_id IS NOT NULL)::int = 1
  );
