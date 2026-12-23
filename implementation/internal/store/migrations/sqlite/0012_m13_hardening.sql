-- M13 migration 0012: step-up session grants, durable notification delivery
-- and controlled retention checkpoints. SQLite dialect. Forward-only;
-- migrations 0001-0011 unchanged.
-- h2mp:statement
ALTER TABLE admin_sessions ADD COLUMN step_up_expires_at TEXT;
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN dns_provider_id TEXT REFERENCES dns_providers(id);
-- h2mp:statement
CREATE TABLE notification_deliveries (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    channel_id TEXT NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    alert_id TEXT REFERENCES alerts(id) ON DELETE SET NULL,
    dedupe_key TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'delivered', 'failed', 'dead_letter')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at TEXT NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    payload TEXT NOT NULL DEFAULT '{}',
    response_status INTEGER,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    delivered_at TEXT,
    UNIQUE (tenant_id, channel_id, dedupe_key)
);
-- h2mp:statement
CREATE INDEX idx_notification_deliveries_due ON notification_deliveries(status, next_attempt_at);
-- h2mp:statement
CREATE INDEX idx_notification_deliveries_tenant_channel ON notification_deliveries(tenant_id, channel_id, created_at);
-- h2mp:statement
CREATE TABLE usage_retention_baselines (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    pruned_before TEXT NOT NULL,
    tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
    rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
    updated_at TEXT NOT NULL,
    PRIMARY KEY (tenant_id, user_id)
);
-- h2mp:statement
CREATE TABLE audit_pruned_events (
    chain_key TEXT NOT NULL,
    chain_seq INTEGER NOT NULL CHECK (chain_seq >= 1),
    event_hash TEXT NOT NULL,
    pruned_at TEXT NOT NULL,
    PRIMARY KEY (chain_key, chain_seq)
);
-- h2mp:statement
CREATE INDEX idx_audit_pruned_events_pruned_at ON audit_pruned_events(pruned_at);
-- h2mp:statement
DROP TRIGGER audit_events_no_delete;
-- h2mp:statement
CREATE TRIGGER audit_events_no_delete BEFORE DELETE ON audit_events
BEGIN
    SELECT CASE
        WHEN EXISTS (
            SELECT 1 FROM audit_pruned_events
            WHERE chain_key = COALESCE(OLD.tenant_id, 'installation')
              AND chain_seq = OLD.chain_seq
              AND event_hash = OLD.event_hash
        ) THEN NULL
        ELSE RAISE(ABORT, 'audit_events is append-only')
    END;
END;
