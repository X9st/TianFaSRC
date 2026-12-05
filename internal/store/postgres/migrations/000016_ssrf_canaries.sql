-- Out-of-band canaries for SSRF verification. The public callback address is
-- not a target credential; poll_secret only stores the provider session needed
-- to read callbacks (currently dnslog.cn cookies).
CREATE TABLE ssrf_canaries (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  run_id UUID NOT NULL REFERENCES agent_runs(id),
  tool_call_id UUID NOT NULL REFERENCES tool_calls(id),
  provider TEXT NOT NULL CHECK (provider IN ('webhook','dnslog')),
  label TEXT NOT NULL,
  public_url TEXT NOT NULL,
  poll_ref TEXT NOT NULL,
  poll_secret TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','hit','expired')),
  hit_count INTEGER NOT NULL DEFAULT 0 CHECK (hit_count >= 0),
  first_hit_at TIMESTAMPTZ,
  last_polled_at TIMESTAMPTZ,
  expires_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ssrf_canaries_task_idx ON ssrf_canaries(task_id,created_at DESC);
CREATE INDEX ssrf_canaries_run_idx ON ssrf_canaries(run_id);

CREATE TABLE ssrf_canary_hits (
  id UUID PRIMARY KEY,
  canary_id UUID NOT NULL REFERENCES ssrf_canaries(id),
  provider_hit_id TEXT NOT NULL,
  method TEXT NOT NULL,
  url TEXT NOT NULL,
  remote_ip TEXT NOT NULL,
  received_at TIMESTAMPTZ NOT NULL,
  summary JSONB NOT NULL,
  raw_sha256 TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(canary_id,provider_hit_id)
);
CREATE INDEX ssrf_canary_hits_canary_idx ON ssrf_canary_hits(canary_id,received_at DESC);
