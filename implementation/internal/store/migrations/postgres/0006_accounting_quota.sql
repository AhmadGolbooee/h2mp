-- M7 migration 0006: accounting/quota reservations, reset markers, checkpoints,
-- online session evidence, offline overruns, extended gap metadata and zero
-- quota support. PostgreSQL dialect. Forward-only; earlier migrations unchanged.
-- h2mp:statement
ALTER TABLE traffic_quotas DROP CONSTRAINT IF EXISTS traffic_quotas_limit_bytes_check;
-- h2mp:statement
ALTER TABLE traffic_quotas ADD CONSTRAINT traffic_quotas_limit_bytes_check CHECK (limit_bytes >= 0);
-- h2mp:statement
ALTER TABLE traffic_usage_events ADD COLUMN source TEXT NOT NULL DEFAULT 'core.traffic';
-- h2mp:statement
ALTER TABLE traffic_usage_events ADD COLUMN restart_id TEXT NOT NULL DEFAULT '';
-- h2mp:statement
CREATE INDEX idx_usage_events_tenant_user_window ON traffic_usage_events(tenant_id, user_id, window_start);
-- h2mp:statement
CREATE INDEX idx_usage_events_tenant_instance_window ON traffic_usage_events(tenant_id, instance_id, window_start);
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN start_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN end_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'reconciled'));
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN gap_key TEXT NOT NULL DEFAULT '';
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN resolved_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN resolved_by TEXT NOT NULL DEFAULT '';
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN resolution TEXT NOT NULL DEFAULT '';
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN evidence_sha256 TEXT NOT NULL DEFAULT '';
-- h2mp:statement
CREATE UNIQUE INDEX uq_accounting_gaps_key ON accounting_gaps(tenant_id, gap_key) WHERE gap_key <> '';
-- h2mp:statement
CREATE INDEX idx_accounting_gaps_tenant_status ON accounting_gaps(tenant_id, status);
-- h2mp:statement
CREATE INDEX idx_accounting_gaps_tenant_instance_status ON accounting_gaps(tenant_id, instance_id, status);
-- h2mp:statement
CREATE INDEX idx_accounting_gaps_tenant_user_status ON accounting_gaps(tenant_id, user_id, status);
-- h2mp:statement
CREATE TABLE quota_reservations (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    idempotency_key TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('live', 'offline')),
    status TEXT NOT NULL CHECK (status IN ('active', 'committed', 'released', 'held')),
    amount_bytes BIGINT NOT NULL CHECK (amount_bytes > 0),
    committed_bytes BIGINT NOT NULL DEFAULT 0 CHECK (committed_bytes >= 0),
    released_bytes BIGINT NOT NULL DEFAULT 0 CHECK (released_bytes >= 0),
    held_bytes BIGINT NOT NULL DEFAULT 0 CHECK (held_bytes >= 0),
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    renewed_at TIMESTAMPTZ,
    last_activity_at TIMESTAMPTZ,
    hold_reason TEXT NOT NULL DEFAULT '',
    resolved_at TIMESTAMPTZ,
    resolution TEXT NOT NULL DEFAULT '',
    evidence_sha256 TEXT NOT NULL DEFAULT '',
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, idempotency_key)
);
-- h2mp:statement
CREATE INDEX idx_quota_reservations_tenant_user_status ON quota_reservations(tenant_id, user_id, status);
-- h2mp:statement
CREATE INDEX idx_quota_reservations_tenant_status_expires ON quota_reservations(tenant_id, status, expires_at);
-- h2mp:statement
CREATE INDEX idx_quota_reservations_tenant_instance_status ON quota_reservations(tenant_id, instance_id, status);
-- h2mp:statement
CREATE TABLE usage_resets (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    reset_at TIMESTAMPTZ NOT NULL,
    window_start TIMESTAMPTZ,
    window_end TIMESTAMPTZ,
    prior_used_bytes BIGINT NOT NULL DEFAULT 0 CHECK (prior_used_bytes >= 0),
    actor_id TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_usage_resets_tenant_user_reset ON usage_resets(tenant_id, user_id, reset_at);
-- h2mp:statement
CREATE TABLE agent_usage_checkpoints (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    agent_id TEXT NOT NULL,
    highest_sequence BIGINT NOT NULL DEFAULT 0 CHECK (highest_sequence >= 0),
    last_received_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, agent_id)
);
-- h2mp:statement
CREATE TABLE online_sessions (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    online_count INTEGER NOT NULL DEFAULT 0 CHECK (online_count >= 0),
    observed_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, instance_id, user_id)
);
-- h2mp:statement
CREATE INDEX idx_online_sessions_tenant_user ON online_sessions(tenant_id, user_id);
-- h2mp:statement
CREATE TABLE offline_overruns (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    quota_id TEXT REFERENCES traffic_quotas(id),
    bytes BIGINT NOT NULL CHECK (bytes > 0),
    recorded_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_offline_overruns_tenant_user ON offline_overruns(tenant_id, user_id, recorded_at);
-- h2mp:statement
CREATE TABLE offline_conflicts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    quota_id TEXT REFERENCES traffic_quotas(id),
    snapshot_bytes BIGINT NOT NULL DEFAULT 0 CHECK (snapshot_bytes >= 0),
    local_bytes BIGINT NOT NULL DEFAULT 0 CHECK (local_bytes >= 0),
    recorded_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_offline_conflicts_tenant_user ON offline_conflicts(tenant_id, user_id, recorded_at);
