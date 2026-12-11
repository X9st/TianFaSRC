-- Full-text-lite search over response bodies. pg_trgm keeps substring queries
-- (including Chinese) indexable without a tokenizer.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
ALTER TABLE traffic ADD COLUMN search_text TEXT NOT NULL DEFAULT '';
CREATE INDEX traffic_search_text_trgm ON traffic USING gin (search_text gin_trgm_ops);
