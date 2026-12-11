-- A model call that the provider rejects (400/413/422) is an infrastructure
-- failure, not a verdict on the direction. Retrying it must not spend the
-- direction's own retry budget, or the direction dies for a reason that has
-- nothing to do with the target.
ALTER TABLE task_intents ADD COLUMN provider_retries integer NOT NULL DEFAULT 0;
