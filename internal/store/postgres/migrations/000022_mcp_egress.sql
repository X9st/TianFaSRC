-- MCP networking: an egress mode with an explicit host allowlist and an
-- org/server-scoped proxy token that works without a Worker Run (discovery).
ALTER TABLE mcp_servers
  ADD COLUMN network_mode TEXT NOT NULL DEFAULT 'none' CHECK (network_mode IN ('none','egress')),
  ADD COLUMN env_secrets JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN allowed_hosts TEXT[] NOT NULL DEFAULT '{}';

ALTER TABLE secret_values DROP CONSTRAINT secret_values_kind_check;
ALTER TABLE secret_values ADD CONSTRAINT secret_values_kind_check
  CHECK (kind IN ('llm_api_key','http_identity','mcp_env'));

CREATE TABLE mcp_proxy_tokens (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  server_id UUID NOT NULL REFERENCES mcp_servers(id) ON DELETE CASCADE,
  token_hash BYTEA NOT NULL UNIQUE,
  allowed_hosts TEXT[] NOT NULL DEFAULT '{}',
  expires_at TIMESTAMPTZ NOT NULL,
  revoked_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX mcp_proxy_tokens_server_idx ON mcp_proxy_tokens(server_id, expires_at) WHERE revoked_at IS NULL;
