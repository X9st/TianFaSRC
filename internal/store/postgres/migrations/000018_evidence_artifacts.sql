-- Non-HTTP evidence: command output, files and logs. They live in their own
-- tables so the traffic snapshot CHECK constraints stay untouched, and they are
-- immutable like evidence_snapshots.
CREATE TABLE evidence_artifacts (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  tool_call_id UUID REFERENCES tool_calls(id),
  kind TEXT NOT NULL CHECK (kind IN ('command_output','file','log')),
  media_type TEXT NOT NULL,
  size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
  sha256 TEXT NOT NULL REFERENCES blobs(sha256),
  metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
  captured_at TIMESTAMPTZ NOT NULL,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX evidence_artifacts_task_idx ON evidence_artifacts(task_id, captured_at DESC);

CREATE TABLE artifact_bindings (
  id UUID PRIMARY KEY,
  finding_id UUID NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
  artifact_id UUID NOT NULL REFERENCES evidence_artifacts(id),
  role TEXT NOT NULL CHECK (role IN ('baseline','proof','verification','supporting')),
  note TEXT NOT NULL DEFAULT '',
  position INTEGER NOT NULL CHECK (position >= 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(finding_id,artifact_id),
  UNIQUE(finding_id,position)
);

CREATE OR REPLACE FUNCTION forbid_artifact_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'evidence_artifacts are immutable';
END;
$$;
CREATE TRIGGER evidence_artifact_immutable BEFORE UPDATE OR DELETE ON evidence_artifacts
FOR EACH ROW EXECUTE FUNCTION forbid_artifact_mutation();
