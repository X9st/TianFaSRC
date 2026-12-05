-- P9-D1: facts carry their own detail, confidence and polarity. Old rows keep
-- the observed/positive defaults so the graph stays readable without a backfill.
ALTER TABLE exploration_nodes
  ADD COLUMN detail TEXT NOT NULL DEFAULT '',
  ADD COLUMN confidence REAL NOT NULL DEFAULT 0.5 CHECK (confidence >= 0 AND confidence <= 1),
  ADD COLUMN polarity TEXT NOT NULL DEFAULT 'observed' CHECK (polarity IN ('observed','negative'));

CREATE INDEX exploration_nodes_negative_idx
  ON exploration_nodes(task_id, polarity)
  WHERE kind='fact' AND polarity='negative';
