-- A Worker run is now bounded by wall-clock time only. Rounds and tool calls were
-- a second and third ceiling on the same loop, and both were hit long before the
-- run ran out of useful work: with 8 rounds / 12 calls a single JS-bundle sweep
-- ends in a wrap-up round while it was still making progress.
--
-- 0 = unlimited, mirroring ARTEX maxTurns (0 = unlimited). The wall clock
-- (max_seconds, now up to 30 minutes) is the only per-run limit; the task
-- deadline still clamps it.
ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_model_rounds_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_model_rounds_check
  CHECK (budget_model_rounds = 0 OR (budget_model_rounds BETWEEN 1 AND 8));

ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_tool_calls_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_tool_calls_check
  CHECK (budget_tool_calls = 0 OR (budget_tool_calls BETWEEN 1 AND 12));

ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_seconds_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_seconds_check
  CHECK (budget_seconds BETWEEN 15 AND 1800);

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_model_rounds_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_model_rounds_check
  CHECK (max_model_rounds = 0 OR (max_model_rounds BETWEEN 1 AND 8));

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_tool_calls_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_tool_calls_check
  CHECK (max_tool_calls = 0 OR (max_tool_calls BETWEEN 1 AND 12));

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_seconds_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_seconds_check
  CHECK (max_seconds BETWEEN 15 AND 1800);
