-- A provider rejection was recorded only as its class ("invalid_request"), which
-- left 42 runs undiagnosable: no status code, no response body, no clue whether
-- the context was too long or the tools array was refused.
ALTER TABLE agent_runs ADD COLUMN error_detail text;
