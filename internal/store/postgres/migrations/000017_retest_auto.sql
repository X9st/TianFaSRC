-- Automatic retests replay a finding's pinned proof request and record both the
-- previous and current observation. The unique key makes repeated scheduling
-- idempotent: one evidence version produces at most one automatic retest.
ALTER TABLE retests ADD COLUMN trigger TEXT NOT NULL DEFAULT 'manual' CHECK (trigger IN ('manual','auto'));
ALTER TABLE retests ADD COLUMN idempotency_key TEXT NOT NULL DEFAULT '';
ALTER TABLE retests ADD COLUMN observations JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE retests ADD COLUMN error TEXT NOT NULL DEFAULT '';
ALTER TABLE retests ADD COLUMN started_at TIMESTAMPTZ;
CREATE UNIQUE INDEX retests_auto_once ON retests(finding_id,idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX retests_running_idx ON retests(started_at) WHERE status='running';
