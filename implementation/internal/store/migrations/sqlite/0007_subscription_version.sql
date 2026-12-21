-- M8 migration 0007: subscription optimistic concurrency metadata.
-- SQLite dialect. Forward-only; earlier migrations unchanged.
-- h2mp:statement
ALTER TABLE subscriptions ADD COLUMN updated_at TEXT NOT NULL DEFAULT '1970-01-01T00:00:00.000000000Z';
-- h2mp:statement
UPDATE subscriptions SET updated_at = created_at WHERE updated_at = '1970-01-01T00:00:00.000000000Z';
-- h2mp:statement
ALTER TABLE subscriptions ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1);
