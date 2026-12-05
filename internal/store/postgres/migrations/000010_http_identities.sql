ALTER TABLE secret_values DROP CONSTRAINT secret_values_kind_check;
ALTER TABLE secret_values ADD CONSTRAINT secret_values_kind_check CHECK (kind IN ('llm_api_key','http_identity'));

CREATE TABLE task_http_identities (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
  origin TEXT NOT NULL CHECK (length(origin) BETWEEN 8 AND 2048),
  secret_ref UUID NOT NULL,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, name),
  UNIQUE (id, organization_id, task_id),
  FOREIGN KEY (secret_ref, organization_id) REFERENCES secret_values(id, organization_id)
);
CREATE INDEX task_http_identities_task_idx ON task_http_identities(task_id, created_at, id);

CREATE FUNCTION delete_http_identity_secret() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM secret_values WHERE id = OLD.secret_ref AND organization_id = OLD.organization_id;
  RETURN OLD;
END;
$$;
CREATE TRIGGER task_http_identity_delete_secret
AFTER DELETE ON task_http_identities
FOR EACH ROW EXECUTE FUNCTION delete_http_identity_secret();
