-- Operator-supplied evidence has neither recorded traffic nor a browser
-- observation behind it. Allow exactly those snapshots (metadata kind=manual)
-- to carry no source, while keeping the "exactly one source" rule for captured
-- evidence so a snapshot can never point at two different recordings.

ALTER TABLE evidence_snapshots DROP CONSTRAINT IF EXISTS evidence_one_source;
ALTER TABLE evidence_snapshots ADD CONSTRAINT evidence_one_source CHECK (
  (CASE WHEN source_traffic_id IS NOT NULL THEN 1 ELSE 0 END) +
  (CASE WHEN source_browser_observation_id IS NOT NULL THEN 1 ELSE 0 END) = 1
  OR (
    source_traffic_id IS NULL
    AND source_browser_observation_id IS NULL
    AND metadata->>'kind' = 'manual'
  )
);
