-- M8 migration 0007: subscription optimistic concurrency metadata.
-- PostgreSQL dialect. Forward-only; earlier migrations unchanged.
-- h2mp:statement
ALTER TABLE subscriptions ADD COLUMN updated_at TIMESTAMPTZ;
-- h2mp:statement
UPDATE subscriptions SET updated_at = created_at;
-- h2mp:statement
ALTER TABLE subscriptions ALTER COLUMN updated_at SET NOT NULL;
-- h2mp:statement
ALTER TABLE subscriptions ADD COLUMN version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1);
