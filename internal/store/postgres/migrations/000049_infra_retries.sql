-- The column started as provider_retries, but the same budget is being spent on
-- process deaths (restarts, lease expiry) that also say nothing about the
-- target. Name it for what it is: infrastructure retries.
ALTER TABLE task_intents RENAME COLUMN provider_retries TO infra_retries;
