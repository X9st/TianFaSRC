-- A task can pin the skill packages it is allowed to load. An empty binding set
-- means "no restriction"; once any skill is bound, every other skill is denied
-- for that task's runs.
CREATE TABLE task_skills (
  task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  skill_id UUID NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY(task_id, skill_id)
);
