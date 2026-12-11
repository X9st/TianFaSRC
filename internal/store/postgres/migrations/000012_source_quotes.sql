ALTER TABLE findings ADD CONSTRAINT findings_id_org_task_unique UNIQUE(id,organization_id,task_id);

CREATE TABLE finding_source_quotes (
  id UUID PRIMARY KEY,
  finding_id UUID NOT NULL,
  organization_id UUID NOT NULL,
  task_id UUID NOT NULL,
  snapshot_id UUID NOT NULL,
  path TEXT NOT NULL,
  start_line INTEGER NOT NULL CHECK (start_line >= 1),
  end_line INTEGER NOT NULL CHECK (end_line >= start_line AND end_line < start_line + 200),
  file_sha256 TEXT NOT NULL CHECK (length(file_sha256) = 64),
  excerpt_sha256 TEXT NOT NULL CHECK (length(excerpt_sha256) = 64),
  excerpt TEXT NOT NULL CHECK (length(excerpt) BETWEEN 1 AND 32768),
  note TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 4000),
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY(finding_id,organization_id,task_id) REFERENCES findings(id,organization_id,task_id) ON DELETE CASCADE,
  FOREIGN KEY(snapshot_id,organization_id,task_id) REFERENCES source_snapshots(id,organization_id,task_id) ON DELETE CASCADE,
  FOREIGN KEY(snapshot_id,path) REFERENCES source_files(snapshot_id,path) ON DELETE CASCADE,
  UNIQUE(finding_id,snapshot_id,path,start_line,end_line)
);
CREATE INDEX finding_source_quotes_finding_idx ON finding_source_quotes(finding_id,created_at,id);
