-- Token budgets are gone: a Worker run is bounded by wall-clock time and model
-- rounds, the way ARTEX does it. A token allowance was the wrong unit anyway —
-- every round re-sends the system prompt, tool schemas and the compacted trace,
-- so the cost per round varies by an order of magnitude and the Planner had no
-- way to pick a number that would not cut a discovery run in half.
--
-- 0 now means "no token limit". The upper bound stays so a value written by an
-- older build still validates.
ALTER TABLE task_intents DROP CONSTRAINT IF EXISTS task_intents_budget_tokens_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_tokens_check
  CHECK (budget_tokens = 0 OR (budget_tokens BETWEEN 1000 AND 120000));

ALTER TABLE worker_run_budgets DROP CONSTRAINT IF EXISTS worker_run_budgets_max_tokens_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_tokens_check
  CHECK (max_tokens = 0 OR (max_tokens BETWEEN 1000 AND 120000));
