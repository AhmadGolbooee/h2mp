-- M13 migration 0012: step-up session grants, durable notification delivery
-- and controlled retention checkpoints. PostgreSQL dialect. Forward-only;
-- migrations 0001-0011 unchanged.
-- h2mp:statement
ALTER TABLE admin_sessions ADD COLUMN step_up_expires_at TIMESTAMPTZ;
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
    next_attempt_at TIMESTAMPTZ NOT NULL,
    last_error TEXT NOT NULL DEFAULT '',
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    response_status INTEGER,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    delivered_at TIMESTAMPTZ,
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
    pruned_before TIMESTAMPTZ NOT NULL,
    tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
    rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, user_id)
);
-- h2mp:statement
CREATE TABLE audit_pruned_events (
    chain_key TEXT NOT NULL,
    chain_seq BIGINT NOT NULL CHECK (chain_seq >= 1),
    event_hash TEXT NOT NULL,
    pruned_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (chain_key, chain_seq)
);
-- h2mp:statement
CREATE INDEX idx_audit_pruned_events_pruned_at ON audit_pruned_events(pruned_at);
-- h2mp:statement
CREATE OR REPLACE FUNCTION h2mp_audit_events_block_mutation() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF EXISTS (
            SELECT 1 FROM audit_pruned_events
            WHERE chain_key = COALESCE(OLD.tenant_id, 'installation')
              AND chain_seq = OLD.chain_seq
              AND event_hash = OLD.event_hash
        ) THEN
            RETURN OLD;
        END IF;
    END IF;
    RAISE EXCEPTION 'audit_events is append-only';
END;
$$ LANGUAGE plpgsql;
