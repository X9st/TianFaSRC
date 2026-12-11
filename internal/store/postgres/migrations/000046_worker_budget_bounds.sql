-- Budget bounds were still the old "8 rounds / 12 tools / 1800s" envelope from
-- when rounds were the primary bound. Time is now the primary bound and the
-- wrap-up phase needs extra rounds, so settlement (used+10) violated the 8-round
-- check and every settle after a short run failed with a constraint error.
--
-- Keep 0 = unlimited, widen the upper bounds, and let a single run use up to a
-- day so TIANFA_WORKER_RUN_SECONDS can be raised without a migration.

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_model_rounds_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_model_rounds_check
  CHECK (max_model_rounds = 0 OR (max_model_rounds >= 1 AND max_model_rounds <= 500));

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_tool_calls_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_tool_calls_check
  CHECK (max_tool_calls = 0 OR (max_tool_calls >= 1 AND max_tool_calls <= 5000));

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_seconds_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_seconds_check
  CHECK (max_seconds >= 15 AND max_seconds <= 86400);

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_tokens_check;

ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_model_rounds_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_model_rounds_check
  CHECK (budget_model_rounds = 0 OR (budget_model_rounds >= 1 AND budget_model_rounds <= 500));

ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_tool_calls_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_tool_calls_check
  CHECK (budget_tool_calls = 0 OR (budget_tool_calls >= 1 AND budget_tool_calls <= 5000));

ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_seconds_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_seconds_check
  CHECK (budget_seconds >= 15 AND budget_seconds <= 86400);
