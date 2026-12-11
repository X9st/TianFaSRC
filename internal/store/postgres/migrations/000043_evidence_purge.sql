-- Evidence artifacts stay immutable for every normal code path: an audit trail
-- that can be edited is worthless. Deleting a task that produced them is the one
-- exception, and it has to be explicit. The purge transaction sets
-- tianfa.evidence_purge='on' locally; anything else still gets the exception.
CREATE OR REPLACE FUNCTION forbid_artifact_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' AND current_setting('tianfa.evidence_purge', true) = 'on' THEN
    RETURN OLD;
  END IF;
  RAISE EXCEPTION 'evidence_artifacts are immutable';
END;
$$;
