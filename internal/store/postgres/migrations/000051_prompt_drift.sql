-- Prompt drift: the code's default prompt bodies used to be copied once into an
-- organization and never touched again, so a shipped contract change silently
-- left every existing org on the old wording (the planner kept sending the
-- retired 8-round/300-second budget). Track the shipped lineage so untouched
-- prompts can be upgraded automatically and customized ones only flagged.

CREATE TABLE IF NOT EXISTS prompt_defaults (
  role         text NOT NULL,
  version      integer NOT NULL,
  body         text NOT NULL,
  content_hash text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (role, version),
  UNIQUE (role, content_hash)
);

-- One row per (org, role, shipped version). A customized prompt is reported once
-- per shipped version, not on every boot.
CREATE TABLE IF NOT EXISTS prompt_drifts (
  organization_id uuid NOT NULL,
  role            text NOT NULL,
  default_version integer NOT NULL,
  active_version  integer NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (organization_id, role, default_version)
);

ALTER TABLE prompt_templates
  ADD COLUMN IF NOT EXISTS default_version integer NOT NULL DEFAULT 0;

-- Every prompt that still equals the current shipped body is known to be
-- untouched; anything else stays 0 (custom or a legacy default we cannot prove).
UPDATE prompt_templates t
   SET default_version = d.version
  FROM prompt_defaults d
 WHERE d.role = t.role AND d.content_hash = t.content_hash AND t.default_version = 0;
