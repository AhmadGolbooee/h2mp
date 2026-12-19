-- M1 migration 0001: installation, tenants, administrators, sessions, RBAC, API keys,
-- idempotency and append-only audit. PostgreSQL dialect.
-- h2mp:statement
CREATE TABLE installation (
    id TEXT PRIMARY KEY,
    singleton_key INTEGER NOT NULL DEFAULT 1 CHECK (singleton_key = 1),
    profile TEXT NOT NULL CHECK (profile IN ('standalone', 'centralized')),
    instance_name TEXT NOT NULL,
    product_version TEXT NOT NULL,
    schema_version INTEGER NOT NULL CHECK (schema_version > 0),
    timezone TEXT NOT NULL DEFAULT 'UTC',
    settings JSONB NOT NULL DEFAULT '{}'::jsonb,
    bootstrap_completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_installation_singleton ON installation(singleton_key);
-- h2mp:statement
CREATE TABLE control_planes (
    id TEXT PRIMARY KEY,
    installation_id TEXT NOT NULL REFERENCES installation(id),
    node_name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('active', 'standby')),
    endpoint_url TEXT NOT NULL,
    version TEXT NOT NULL,
    status TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    last_heartbeat_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_control_plane_active ON control_planes(installation_id) WHERE role = 'active';
-- h2mp:statement
CREATE TABLE tenants (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'suspended', 'deleted')),
    settings JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE TABLE administrators (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    username TEXT NOT NULL,
    email TEXT,
    display_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    password_changed_at TIMESTAMPTZ,
    status TEXT NOT NULL CHECK (status IN ('active', 'disabled', 'locked')),
    totp_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    totp_secret_ciphertext BYTEA,
    totp_last_counter BIGINT,
    failed_login_count INTEGER NOT NULL DEFAULT 0 CHECK (failed_login_count >= 0),
    locked_until TIMESTAMPTZ,
    last_login_at TIMESTAMPTZ,
    locale TEXT NOT NULL DEFAULT 'en',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, username)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_administrators_tenant_email ON administrators(tenant_id, email) WHERE email IS NOT NULL;
-- h2mp:statement
CREATE INDEX idx_administrators_tenant_status ON administrators(tenant_id, status);
-- h2mp:statement
CREATE TABLE roles (
    id TEXT PRIMARY KEY,
    tenant_id TEXT REFERENCES tenants(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_builtin BOOLEAN NOT NULL DEFAULT FALSE
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_roles_tenant_name ON roles(tenant_id, name) WHERE tenant_id IS NOT NULL;
-- h2mp:statement
CREATE UNIQUE INDEX uq_roles_builtin_name ON roles(name) WHERE tenant_id IS NULL;
-- h2mp:statement
CREATE TABLE permissions (
    id TEXT PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL
);
-- h2mp:statement
CREATE TABLE role_permissions (
    role_id TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id TEXT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (role_id, permission_id)
);
-- h2mp:statement
CREATE TABLE role_bindings (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    role_id TEXT NOT NULL REFERENCES roles(id),
    created_at TIMESTAMPTZ NOT NULL,
    created_by TEXT,
    UNIQUE (administrator_id, role_id)
);
-- h2mp:statement
CREATE INDEX idx_role_bindings_tenant_role ON role_bindings(tenant_id, role_id);
-- h2mp:statement
CREATE TABLE admin_sessions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    csrf_secret_hash TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    idle_expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    ip_hash TEXT,
    user_agent TEXT NOT NULL DEFAULT '',
    auth_method TEXT NOT NULL CHECK (auth_method IN ('password', 'password+totp')),
    ip TEXT
);
-- h2mp:statement
CREATE INDEX idx_admin_sessions_admin_revoked ON admin_sessions(administrator_id, revoked_at);
-- h2mp:statement
CREATE INDEX idx_admin_sessions_expires ON admin_sessions(expires_at);
-- h2mp:statement
CREATE INDEX idx_admin_sessions_idle_expires ON admin_sessions(idle_expires_at);
-- h2mp:statement
CREATE TABLE api_keys (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    prefix TEXT NOT NULL UNIQUE,
    key_hash TEXT NOT NULL UNIQUE,
    scopes JSONB NOT NULL DEFAULT '[]'::jsonb,
    expires_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    last_used_ip_hash TEXT,
    revoked_at TIMESTAMPTZ,
    revoked_reason TEXT,
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_api_keys_admin_revoked ON api_keys(administrator_id, revoked_at);
-- h2mp:statement
CREATE TABLE idempotency_keys (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    principal_id TEXT NOT NULL,
    endpoint_scope TEXT NOT NULL,
    key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_status INTEGER,
    response_body BYTEA,
    resource_id TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, principal_id, endpoint_scope, key)
);
-- h2mp:statement
CREATE INDEX idx_idempotency_keys_expires ON idempotency_keys(expires_at);
-- h2mp:statement
CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    tenant_id TEXT,
    ts TIMESTAMPTZ NOT NULL,
    actor_type TEXT NOT NULL CHECK (actor_type IN ('admin', 'api_key', 'agent', 'system', 'cli', 'public_subscription')),
    actor_id TEXT,
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT,
    outcome TEXT NOT NULL CHECK (outcome IN ('success', 'failure', 'denied')),
    ip TEXT,
    user_agent TEXT NOT NULL DEFAULT '',
    request_id TEXT,
    task_id TEXT,
    before_hash TEXT,
    after_hash TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    prev_hash TEXT NOT NULL DEFAULT '',
    event_hash TEXT NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_audit_events_tenant_ts ON audit_events(tenant_id, ts);
-- h2mp:statement
CREATE INDEX idx_audit_events_resource ON audit_events(resource_type, resource_id, ts);
-- h2mp:statement
CREATE INDEX idx_audit_events_actor ON audit_events(actor_type, actor_id, ts);
-- h2mp:statement
CREATE INDEX idx_audit_events_action ON audit_events(action, ts);
-- h2mp:statement
CREATE OR REPLACE FUNCTION h2mp_audit_events_block_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_events is append-only';
END;
$$ LANGUAGE plpgsql;
-- h2mp:statement
CREATE TRIGGER audit_events_no_update_delete BEFORE UPDATE OR DELETE ON audit_events
FOR EACH ROW EXECUTE FUNCTION h2mp_audit_events_block_mutation();
