-- M1 migration 0004: certificates/domains/DNS providers, backups/restores,
-- monitoring metrics, alerts and notification channels. PostgreSQL dialect.
-- h2mp:statement
CREATE TABLE dns_providers (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    credentials_ciphertext BYTEA NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'invalid')),
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_dns_providers_tenant_status ON dns_providers(tenant_id, status);
-- h2mp:statement
CREATE TABLE domains (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    purpose TEXT NOT NULL CHECK (purpose IN ('panel', 'proxy', 'acme')),
    dns_provider_id TEXT REFERENCES dns_providers(id),
    verified_at TIMESTAMPTZ,
    verification_token_hash TEXT,
    status TEXT NOT NULL CHECK (status IN ('pending', 'verified', 'failed')),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, name, purpose)
);
-- h2mp:statement
CREATE INDEX idx_domains_tenant_status ON domains(tenant_id, status);
-- h2mp:statement
CREATE TABLE certificates (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('self_signed', 'acme', 'panel', 'client_ca')),
    domain_id TEXT REFERENCES domains(id),
    server_id TEXT REFERENCES servers(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    subject TEXT NOT NULL,
    san JSONB NOT NULL DEFAULT '[]'::jsonb,
    fingerprint_sha256 TEXT NOT NULL,
    serial TEXT NOT NULL,
    issuer TEXT NOT NULL,
    not_before TIMESTAMPTZ NOT NULL,
    not_after TIMESTAMPTZ NOT NULL,
    cert_pem TEXT NOT NULL,
    key_ciphertext BYTEA,
    status TEXT NOT NULL CHECK (status IN ('pending', 'valid', 'expiring', 'expired', 'revoked', 'failed')),
    challenge TEXT NOT NULL CHECK (challenge IN ('http01', 'dns01', 'tlsalpn01')),
    acme_account_ref TEXT,
    auto_renew BOOLEAN NOT NULL DEFAULT FALSE,
    deployed_generation BIGINT,
    last_renew_error TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, fingerprint_sha256)
);
-- h2mp:statement
CREATE INDEX idx_certificates_tenant_status_not_after ON certificates(tenant_id, status, not_after);
-- h2mp:statement
CREATE INDEX idx_certificates_instance_status ON certificates(instance_id, status);
-- h2mp:statement
CREATE TABLE backups (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    scope TEXT NOT NULL CHECK (scope IN ('control_plane', 'server', 'instance')),
    server_id TEXT REFERENCES servers(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    status TEXT NOT NULL CHECK (status IN ('creating', 'completed', 'verified', 'failed', 'deleting', 'deleted')),
    storage TEXT NOT NULL CHECK (storage IN ('local_agent', 'local_cp', 's3', 'download')),
    location TEXT NOT NULL,
    encryption TEXT NOT NULL CHECK (encryption IN ('aes-256-gcm')),
    key_fingerprint TEXT NOT NULL,
    manifest_sha256 TEXT NOT NULL,
    size_bytes BIGINT NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    schema_version INTEGER NOT NULL CHECK (schema_version > 0),
    platform_version TEXT NOT NULL,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    verified_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    failure_reason TEXT
);
-- h2mp:statement
CREATE INDEX idx_backups_tenant_status_created ON backups(tenant_id, status, created_at);
-- h2mp:statement
CREATE INDEX idx_backups_server_created ON backups(server_id, created_at);
-- h2mp:statement
CREATE INDEX idx_backups_expires ON backups(expires_at);
-- h2mp:statement
CREATE TABLE restore_operations (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    backup_id TEXT NOT NULL REFERENCES backups(id),
    target_server_id TEXT NOT NULL REFERENCES servers(id),
    status TEXT NOT NULL CHECK (status IN ('planned', 'validating', 'staging', 'applying', 'succeeded', 'failed', 'rolled_back')),
    operation_task_id TEXT REFERENCES operation_tasks(id),
    pre_restore_backup_id TEXT REFERENCES backups(id),
    plan JSONB NOT NULL DEFAULT '{}'::jsonb,
    result JSONB NOT NULL DEFAULT '{}'::jsonb,
    performed_by TEXT,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE INDEX idx_restore_operations_tenant_status_started ON restore_operations(tenant_id, status, started_at);
-- h2mp:statement
CREATE INDEX idx_restore_operations_backup ON restore_operations(backup_id);
-- h2mp:statement
CREATE INDEX idx_restore_operations_task ON restore_operations(operation_task_id);
-- h2mp:statement
CREATE TABLE monitoring_metrics (
    id TEXT PRIMARY KEY,
    tenant_id TEXT REFERENCES tenants(id),
    server_id TEXT REFERENCES servers(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    metric_name TEXT NOT NULL,
    labels JSONB NOT NULL DEFAULT '{}'::jsonb,
    ts TIMESTAMPTZ NOT NULL,
    value DOUBLE PRECISION NOT NULL,
    granularity TEXT NOT NULL CHECK (granularity IN ('raw', '1m', '1h')),
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_monitoring_metrics_tenant_name_ts ON monitoring_metrics(tenant_id, metric_name, ts);
-- h2mp:statement
CREATE INDEX idx_monitoring_metrics_server_name_ts ON monitoring_metrics(server_id, metric_name, ts);
-- h2mp:statement
CREATE INDEX idx_monitoring_metrics_instance_name_ts ON monitoring_metrics(instance_id, metric_name, ts);
-- h2mp:statement
CREATE TABLE alerts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    rule_id TEXT NOT NULL,
    server_id TEXT REFERENCES servers(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    fingerprint TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    status TEXT NOT NULL CHECK (status IN ('firing', 'acknowledged', 'resolved', 'silenced')),
    summary TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    starts_at TIMESTAMPTZ NOT NULL,
    last_evaluated_at TIMESTAMPTZ NOT NULL,
    acknowledged_by TEXT,
    acknowledged_at TIMESTAMPTZ,
    silenced_until TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_alerts_open_fingerprint ON alerts(tenant_id, fingerprint)
    WHERE status IN ('firing', 'acknowledged', 'silenced');
-- h2mp:statement
CREATE INDEX idx_alerts_tenant_status_severity ON alerts(tenant_id, status, severity);
-- h2mp:statement
CREATE INDEX idx_alerts_starts_at ON alerts(starts_at);
-- h2mp:statement
CREATE TABLE notification_channels (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('inapp', 'webhook', 'email', 'telegram')),
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    secret_ciphertext BYTEA,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    event_types JSONB NOT NULL DEFAULT '[]'::jsonb,
    min_severity TEXT NOT NULL DEFAULT 'warning' CHECK (min_severity IN ('info', 'warning', 'critical')),
    last_success_at TIMESTAMPTZ,
    last_failure_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_notification_channels_tenant_enabled_type ON notification_channels(tenant_id, enabled, type);
