-- Reasoning models need room for a full evidence chain. The Planner still
-- decides each Worker budget; these are only the hard safety ceilings.
ALTER TABLE task_intents DROP CONSTRAINT task_intents_budget_tokens_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_tokens_check CHECK (budget_tokens BETWEEN 1000 AND 120000);
ALTER TABLE task_intents DROP CONSTRAINT task_intents_budget_seconds_check;
ALTER TABLE task_intents ADD CONSTRAINT task_intents_budget_seconds_check CHECK (budget_seconds BETWEEN 15 AND 300);

ALTER TABLE worker_run_budgets DROP CONSTRAINT worker_run_budgets_max_tokens_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_tokens_check CHECK (max_tokens BETWEEN 1000 AND 120000);
ALTER TABLE worker_run_budgets DROP CONSTRAINT worker_run_budgets_max_seconds_check;
ALTER TABLE worker_run_budgets ADD CONSTRAINT worker_run_budgets_max_seconds_check CHECK (max_seconds BETWEEN 15 AND 300);
