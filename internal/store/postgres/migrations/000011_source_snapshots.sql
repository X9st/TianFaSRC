CREATE TABLE source_snapshots (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  label TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 120),
  archive_sha256 TEXT NOT NULL CHECK (length(archive_sha256) = 64),
  file_count INTEGER NOT NULL CHECK (file_count BETWEEN 1 AND 2000),
  total_bytes BIGINT NOT NULL CHECK (total_bytes BETWEEN 1 AND 31457280),
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, archive_sha256),
  UNIQUE (id, organization_id, task_id)
);
CREATE INDEX source_snapshots_task_idx ON source_snapshots(task_id, created_at DESC, id DESC);

CREATE TABLE source_files (
  snapshot_id UUID NOT NULL REFERENCES source_snapshots(id) ON DELETE CASCADE,
  path TEXT NOT NULL CHECK (length(path) BETWEEN 1 AND 512),
  language TEXT NOT NULL CHECK (language IN ('go','typescript','java','python')),
  content BYTEA NOT NULL CHECK (octet_length(content) <= 1048576),
  sha256 TEXT NOT NULL CHECK (length(sha256) = 64),
  line_count INTEGER NOT NULL CHECK (line_count BETWEEN 1 AND 50000),
  PRIMARY KEY (snapshot_id, path)
);
