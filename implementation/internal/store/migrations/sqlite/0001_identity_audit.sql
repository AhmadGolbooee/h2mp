-- M1 migration 0001: installation, tenants, administrators, sessions, RBAC, API keys,
-- idempotency and append-only audit. SQLite dialect.
-- h2mp:statement
CREATE TABLE installation (
    id TEXT PRIMARY KEY,
    singleton_key INTEGER NOT NULL DEFAULT 1 CHECK (singleton_key = 1),
    profile TEXT NOT NULL CHECK (profile IN ('standalone', 'centralized')),
    instance_name TEXT NOT NULL,
    product_version TEXT NOT NULL,
    schema_version INTEGER NOT NULL CHECK (schema_version > 0),
    timezone TEXT NOT NULL DEFAULT 'UTC',
    settings TEXT NOT NULL DEFAULT '{}',
    bootstrap_completed_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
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
    started_at TEXT NOT NULL,
    last_heartbeat_at TEXT,
    created_at TEXT NOT NULL
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_control_plane_active ON control_planes(installation_id) WHERE role = 'active';
-- h2mp:statement
CREATE TABLE tenants (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'suspended', 'deleted')),
    settings TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT
);
-- h2mp:statement
CREATE TABLE administrators (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    username TEXT NOT NULL,
    email TEXT,
    display_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    password_changed_at TEXT,
    status TEXT NOT NULL CHECK (status IN ('active', 'disabled', 'locked')),
    totp_enabled INTEGER NOT NULL DEFAULT 0 CHECK (totp_enabled IN (0, 1)),
    totp_secret_ciphertext BLOB,
    totp_last_counter INTEGER,
    failed_login_count INTEGER NOT NULL DEFAULT 0 CHECK (failed_login_count >= 0),
    locked_until TEXT,
    last_login_at TEXT,
    locale TEXT NOT NULL DEFAULT 'en',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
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
    is_builtin INTEGER NOT NULL DEFAULT 0 CHECK (is_builtin IN (0, 1))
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
    created_at TEXT NOT NULL,
    PRIMARY KEY (role_id, permission_id)
);
-- h2mp:statement
CREATE TABLE role_bindings (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    role_id TEXT NOT NULL REFERENCES roles(id),
    created_at TEXT NOT NULL,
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
    created_at TEXT NOT NULL,
    last_used_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    idle_expires_at TEXT NOT NULL,
    revoked_at TEXT,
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
    scopes TEXT NOT NULL DEFAULT '[]',
    expires_at TEXT,
    last_used_at TEXT,
    last_used_ip_hash TEXT,
    revoked_at TEXT,
    revoked_reason TEXT,
    created_at TEXT NOT NULL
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
    response_body BLOB,
    resource_id TEXT,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    UNIQUE (tenant_id, principal_id, endpoint_scope, key)
);
-- h2mp:statement
CREATE INDEX idx_idempotency_keys_expires ON idempotency_keys(expires_at);
-- h2mp:statement
CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    tenant_id TEXT,
    ts TEXT NOT NULL,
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
    metadata TEXT NOT NULL DEFAULT '{}',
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
CREATE TRIGGER audit_events_no_update BEFORE UPDATE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events is append-only');
END;
-- h2mp:statement
CREATE TRIGGER audit_events_no_delete BEFORE DELETE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events is append-only');
END;
