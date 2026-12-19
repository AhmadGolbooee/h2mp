-- M1 migration 0003: client users/credentials/devices, profiles/policies/quotas,
-- traffic usage events/rollups/gaps and subscriptions. PostgreSQL dialect.
-- h2mp:statement
CREATE TABLE access_profiles (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    client_template JSONB NOT NULL DEFAULT '{}'::jsonb,
    subscription_formats JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_access_profiles_is_default ON access_profiles(tenant_id, is_default);
-- h2mp:statement
CREATE TABLE authentication_policies (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    instance_id TEXT REFERENCES hysteria_instances(id),
    mode TEXT NOT NULL CHECK (mode IN ('http', 'static_userpass', 'static_password')),
    offline_snapshot_ttl_seconds INTEGER NOT NULL DEFAULT 900 CHECK (offline_snapshot_ttl_seconds >= 0),
    fail_closed BOOLEAN NOT NULL DEFAULT TRUE,
    device_limit_default INTEGER CHECK (device_limit_default IS NULL OR device_limit_default >= 0),
    online_limit_default INTEGER CHECK (online_limit_default IS NULL OR online_limit_default >= 0),
    ip_limit_default INTEGER CHECK (ip_limit_default IS NULL OR ip_limit_default >= 0),
    allow_hwid BOOLEAN NOT NULL DEFAULT FALSE,
    priority INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
CREATE INDEX idx_auth_policies_tenant_instance_priority ON authentication_policies(tenant_id, instance_id, priority);
-- h2mp:statement
CREATE TABLE users (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    username TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('active', 'disabled', 'expired', 'quota_exceeded', 'deleted')),
    expires_at TIMESTAMPTZ,
    access_profile_id TEXT NOT NULL REFERENCES access_profiles(id),
    auth_policy_id TEXT REFERENCES authentication_policies(id),
    notes TEXT NOT NULL DEFAULT '',
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_auth_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, username)
);
-- h2mp:statement
CREATE INDEX idx_users_tenant_status ON users(tenant_id, status);
-- h2mp:statement
CREATE INDEX idx_users_expires_at ON users(expires_at);
-- h2mp:statement
CREATE INDEX idx_users_access_profile ON users(access_profile_id);
-- h2mp:statement
CREATE TABLE user_credentials (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    kind TEXT NOT NULL CHECK (kind IN ('proxy_password', 'userpass')),
    secret_ciphertext BYTEA NOT NULL,
    lookup_hash TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    status TEXT NOT NULL CHECK (status IN ('active', 'revoked')),
    rotated_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, lookup_hash)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_user_credentials_active ON user_credentials(user_id, kind) WHERE status = 'active';
-- h2mp:statement
CREATE TABLE client_devices (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    kind TEXT NOT NULL CHECK (kind IN ('ip', 'online', 'hwid')),
    identifier_hash TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'blocked', 'stale')),
    first_seen_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    last_server_id TEXT REFERENCES servers(id),
    last_instance_id TEXT REFERENCES hysteria_instances(id),
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (user_id, kind, identifier_hash)
);
-- h2mp:statement
CREATE INDEX idx_client_devices_user_status_last_seen ON client_devices(user_id, status, last_seen_at);
-- h2mp:statement
CREATE TABLE traffic_quotas (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    subject_type TEXT NOT NULL CHECK (subject_type IN ('user', 'access_profile')),
    subject_id TEXT NOT NULL,
    period TEXT NOT NULL CHECK (period IN ('daily', 'weekly', 'monthly', 'total')),
    limit_bytes BIGINT NOT NULL CHECK (limit_bytes > 0),
    reset_anchor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('disable', 'block_auth', 'notify_only')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_traffic_quotas_active ON traffic_quotas(tenant_id, subject_type, subject_id, period) WHERE enabled = TRUE;
-- h2mp:statement
CREATE INDEX idx_traffic_quotas_subject ON traffic_quotas(tenant_id, subject_type, subject_id);
-- h2mp:statement
CREATE TABLE traffic_usage_events (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    agent_id TEXT NOT NULL,
    agent_sequence BIGINT NOT NULL CHECK (agent_sequence >= 1),
    event_id TEXT NOT NULL,
    tx_bytes BIGINT NOT NULL CHECK (tx_bytes >= 0),
    rx_bytes BIGINT NOT NULL CHECK (rx_bytes >= 0),
    counter_reset BOOLEAN NOT NULL DEFAULT FALSE,
    payload_hash TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    window_end TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL,
    UNIQUE (agent_id, agent_sequence),
    UNIQUE (agent_id, event_id)
);
-- h2mp:statement
CREATE INDEX idx_usage_events_tenant_user_received ON traffic_usage_events(tenant_id, user_id, received_at);
-- h2mp:statement
CREATE TABLE traffic_usage_buckets (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
    bucket_start TIMESTAMPTZ NOT NULL,
    granularity TEXT NOT NULL CHECK (granularity IN ('hour', 'day', 'month')),
    tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
    rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, user_id, instance_id, bucket_start, granularity)
);
-- h2mp:statement
CREATE INDEX idx_usage_buckets_tenant_bucket ON traffic_usage_buckets(tenant_id, bucket_start);
-- h2mp:statement
CREATE TABLE accounting_gaps (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    agent_id TEXT NOT NULL,
    user_id TEXT REFERENCES users(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    kind TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_accounting_gaps_tenant_created ON accounting_gaps(tenant_id, created_at);
-- h2mp:statement
CREATE TABLE subscriptions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    access_profile_id TEXT NOT NULL REFERENCES access_profiles(id),
    token_prefix TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL CHECK (status IN ('active', 'revoked')),
    formats JSONB NOT NULL DEFAULT '[]'::jsonb,
    expires_at TIMESTAMPTZ,
    last_fetched_at TIMESTAMPTZ,
    fetch_count INTEGER NOT NULL DEFAULT 0 CHECK (fetch_count >= 0),
    rotated_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_subscriptions_active_user ON subscriptions(user_id) WHERE status = 'active';
-- h2mp:statement
CREATE INDEX idx_subscriptions_user_status ON subscriptions(user_id, status);
-- h2mp:statement
CREATE INDEX idx_subscriptions_tenant_status ON subscriptions(tenant_id, status);
-- h2mp:statement
CREATE TABLE profile_instances (
    profile_id TEXT NOT NULL REFERENCES access_profiles(id) ON DELETE CASCADE,
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id) ON DELETE CASCADE,
    priority INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (profile_id, instance_id)
);
