-- M1 migration 0003: client users/credentials/devices, profiles/policies/quotas,
-- traffic usage events/rollups/gaps and subscriptions. SQLite dialect.
-- h2mp:statement
CREATE TABLE access_profiles (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    client_template TEXT NOT NULL DEFAULT '{}',
    subscription_formats TEXT NOT NULL DEFAULT '[]',
    is_default INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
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
    fail_closed INTEGER NOT NULL DEFAULT 1 CHECK (fail_closed IN (0, 1)),
    device_limit_default INTEGER CHECK (device_limit_default IS NULL OR device_limit_default >= 0),
    online_limit_default INTEGER CHECK (online_limit_default IS NULL OR online_limit_default >= 0),
    ip_limit_default INTEGER CHECK (ip_limit_default IS NULL OR ip_limit_default >= 0),
    allow_hwid INTEGER NOT NULL DEFAULT 0 CHECK (allow_hwid IN (0, 1)),
    priority INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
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
    expires_at TEXT,
    access_profile_id TEXT NOT NULL REFERENCES access_profiles(id),
    auth_policy_id TEXT REFERENCES authentication_policies(id),
    notes TEXT NOT NULL DEFAULT '',
    tags TEXT NOT NULL DEFAULT '[]',
    last_auth_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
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
    secret_ciphertext BLOB NOT NULL,
    lookup_hash TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    status TEXT NOT NULL CHECK (status IN ('active', 'revoked')),
    rotated_at TEXT,
    expires_at TEXT,
    created_at TEXT NOT NULL,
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
    first_seen_at TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    last_server_id TEXT REFERENCES servers(id),
    last_instance_id TEXT REFERENCES hysteria_instances(id),
    created_at TEXT NOT NULL,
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
    limit_bytes INTEGER NOT NULL CHECK (limit_bytes > 0),
    reset_anchor TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('disable', 'block_auth', 'notify_only')),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_traffic_quotas_active ON traffic_quotas(tenant_id, subject_type, subject_id, period) WHERE enabled = 1;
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
    agent_sequence INTEGER NOT NULL CHECK (agent_sequence >= 1),
    event_id TEXT NOT NULL,
    tx_bytes INTEGER NOT NULL CHECK (tx_bytes >= 0),
    rx_bytes INTEGER NOT NULL CHECK (rx_bytes >= 0),
    counter_reset INTEGER NOT NULL DEFAULT 0 CHECK (counter_reset IN (0, 1)),
    payload_hash TEXT NOT NULL,
    window_start TEXT NOT NULL,
    window_end TEXT NOT NULL,
    received_at TEXT NOT NULL,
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
    bucket_start TEXT NOT NULL,
    granularity TEXT NOT NULL CHECK (granularity IN ('hour', 'day', 'month')),
    tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
    rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
    updated_at TEXT NOT NULL,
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
    created_at TEXT NOT NULL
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
    formats TEXT NOT NULL DEFAULT '[]',
    expires_at TEXT,
    last_fetched_at TEXT,
    fetch_count INTEGER NOT NULL DEFAULT 0 CHECK (fetch_count >= 0),
    rotated_at TEXT,
    created_at TEXT NOT NULL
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
