-- Planner safety counters. A task that keeps failing or keeps planning without
-- new directions must stop instead of retrying forever.
ALTER TABLE planner_wakes
  ADD COLUMN consecutive_failures INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
  ADD COLUMN idle_rounds INTEGER NOT NULL DEFAULT 0 CHECK (idle_rounds >= 0),
  ADD COLUMN last_error TEXT NOT NULL DEFAULT '';
