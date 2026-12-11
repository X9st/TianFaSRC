-- Terminal reasons were a mix of "max_turns" (a mechanism) and "budget_denied"
-- (a moment). New runs tag the actual exhausted limit (time_exhausted /
-- round_limit / tool_limit); normalize old rows so dashboards stay comparable.
UPDATE task_intents SET terminal_reason = 'round_limit' WHERE terminal_reason = 'max_turns';
