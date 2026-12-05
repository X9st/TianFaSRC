-- Worker leads are first-class: the Planner must consume or decline each open
-- lead before it can schedule the next round.
CREATE TABLE intent_leads (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  from_intent_id UUID NOT NULL,
  title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  why TEXT NOT NULL DEFAULT '' CHECK (length(why) <= 1000),
  suggested_intent TEXT NOT NULL DEFAULT '' CHECK (length(suggested_intent) <= 300),
  priority INTEGER NOT NULL DEFAULT 5 CHECK (priority BETWEEN 1 AND 10),
  status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','consumed','declined')),
  declined_reason TEXT NOT NULL DEFAULT '' CHECK (length(declined_reason) <= 1000),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, from_intent_id, title)
);
CREATE INDEX intent_leads_open_idx ON intent_leads(task_id,status,priority DESC,created_at);
