-- M1 migration 0002: servers, agents/credentials, core versions, instances/configs,
-- ports, firewall intents, operations tasks/assignments and scheduled jobs. PostgreSQL dialect.
-- h2mp:statement
CREATE TABLE servers (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    location TEXT NOT NULL DEFAULT '',
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    kind TEXT NOT NULL CHECK (kind IN ('local', 'remote')),
    status TEXT NOT NULL CHECK (status IN ('pending', 'online', 'offline', 'degraded', 'revoked')),
    desired_generation BIGINT NOT NULL DEFAULT 0 CHECK (desired_generation >= 0),
    observed_generation BIGINT NOT NULL DEFAULT 0 CHECK (observed_generation >= 0),
    core_agent_version TEXT,
    last_seen_at TIMESTAMPTZ,
    labels JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_servers_tenant_status ON servers(tenant_id, status);
-- h2mp:statement
CREATE INDEX idx_servers_last_seen ON servers(last_seen_at);
-- h2mp:statement
CREATE TABLE server_agents (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL UNIQUE REFERENCES servers(id),
    status TEXT NOT NULL,
    protocol_version TEXT NOT NULL,
    agent_version TEXT NOT NULL,
    capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_heartbeat_at TIMESTAMPTZ,
    clock_offset_ms INTEGER,
    buffer_depth_bytes BIGINT NOT NULL DEFAULT 0 CHECK (buffer_depth_bytes >= 0),
    os TEXT NOT NULL DEFAULT '',
    arch TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_server_agents_tenant_status ON server_agents(tenant_id, status);
-- h2mp:statement
CREATE TABLE server_credentials (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    agent_id TEXT REFERENCES server_agents(id),
    kind TEXT NOT NULL CHECK (kind IN ('enrollment_token', 'client_cert', 'ca_bundle')),
    token_hash TEXT,
    used_at TIMESTAMPTZ,
    cert_serial TEXT,
    cert_fingerprint_sha256 TEXT,
    not_before TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    revoked_reason TEXT,
    issued_by TEXT,
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_server_credentials_token_hash ON server_credentials(token_hash) WHERE token_hash IS NOT NULL;
-- h2mp:statement
CREATE UNIQUE INDEX uq_server_credentials_cert_serial ON server_credentials(cert_serial) WHERE cert_serial IS NOT NULL;
-- h2mp:statement
CREATE INDEX idx_server_credentials_server_revoked ON server_credentials(server_id, revoked_at);
-- h2mp:statement
CREATE INDEX idx_server_credentials_expires ON server_credentials(expires_at);
-- h2mp:statement
CREATE TABLE hysteria_core_versions (
    id TEXT PRIMARY KEY,
    version TEXT NOT NULL,
    channel TEXT NOT NULL CHECK (channel IN ('stable', 'prerelease')),
    os TEXT NOT NULL,
    arch TEXT NOT NULL,
    artifact_url TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    signature TEXT NOT NULL,
    manifest JSONB NOT NULL DEFAULT '{}'::jsonb,
    released_at TIMESTAMPTZ NOT NULL,
    min_platform_version TEXT,
    status TEXT NOT NULL CHECK (status IN ('available', 'deprecated', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (version, os, arch)
);
-- h2mp:statement
CREATE INDEX idx_core_versions_channel_status ON hysteria_core_versions(channel, status);
-- h2mp:statement
CREATE TABLE hysteria_instances (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    name TEXT NOT NULL,
    core_version_id TEXT NOT NULL REFERENCES hysteria_core_versions(id),
    status TEXT NOT NULL CHECK (status IN ('provisioning', 'running', 'stopped', 'degraded', 'failed', 'decommissioned')),
    auth_mode TEXT NOT NULL CHECK (auth_mode IN ('http', 'static_userpass', 'static_password')),
    unit_name TEXT NOT NULL,
    active_config_id TEXT,
    observed_config_sha256 TEXT,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (server_id, name),
    UNIQUE (server_id, unit_name)
);
-- h2mp:statement
CREATE INDEX idx_instances_tenant_status ON hysteria_instances(tenant_id, status);
-- h2mp:statement
CREATE INDEX idx_instances_server_status ON hysteria_instances(server_id, status);
-- h2mp:statement
CREATE TABLE server_configurations (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
    generation BIGINT NOT NULL CHECK (generation >= 1),
    status TEXT NOT NULL CHECK (status IN ('draft', 'validated', 'applying', 'active', 'failed', 'superseded', 'rolled_back')),
    config_document BYTEA NOT NULL,
    config_sha256 TEXT NOT NULL,
    validation_result JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    applied_at TIMESTAMPTZ,
    superseded_by TEXT,
    UNIQUE (instance_id, generation)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_server_configurations_active ON server_configurations(instance_id) WHERE status = 'active';
-- h2mp:statement
CREATE INDEX idx_server_configurations_tenant_instance_created ON server_configurations(tenant_id, instance_id, created_at);
-- h2mp:statement
CREATE TABLE port_allocations (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    protocol TEXT NOT NULL CHECK (protocol IN ('udp', 'tcp')),
    port_start INTEGER NOT NULL CHECK (port_start >= 1 AND port_start <= 65535),
    port_end INTEGER NOT NULL CHECK (port_end >= 1 AND port_end <= 65535),
    purpose TEXT NOT NULL CHECK (purpose IN ('core', 'hopping', 'masquerade', 'panel', 'adapter')),
    status TEXT NOT NULL CHECK (status IN ('reserved', 'active', 'released')),
    created_at TIMESTAMPTZ NOT NULL,
    released_at TIMESTAMPTZ,
    CHECK (port_start <= port_end)
);
-- h2mp:statement
CREATE INDEX idx_port_allocations_server_protocol_status ON port_allocations(server_id, protocol, status);
-- h2mp:statement
CREATE INDEX idx_port_allocations_range ON port_allocations(server_id, protocol, port_start, port_end);
-- h2mp:statement
CREATE TABLE firewall_rules (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    instance_id TEXT REFERENCES hysteria_instances(id),
    rule_set_generation BIGINT NOT NULL CHECK (rule_set_generation >= 1),
    family TEXT NOT NULL CHECK (family IN ('ipv4', 'ipv6')),
    protocol TEXT NOT NULL CHECK (protocol IN ('udp', 'tcp')),
    port_start INTEGER NOT NULL CHECK (port_start >= 1 AND port_start <= 65535),
    port_end INTEGER NOT NULL CHECK (port_end >= 1 AND port_end <= 65535),
    action TEXT NOT NULL CHECK (action IN ('accept', 'redirect')),
    source_cidrs JSONB NOT NULL DEFAULT '[]'::jsonb,
    redirect_to_port INTEGER CHECK (redirect_to_port IS NULL OR (redirect_to_port >= 1 AND redirect_to_port <= 65535)),
    owner_tag TEXT NOT NULL DEFAULT 'h2mp' CHECK (owner_tag = 'h2mp'),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    applied_hash TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CHECK (port_start <= port_end)
);
-- h2mp:statement
CREATE INDEX idx_firewall_rules_server_enabled ON firewall_rules(server_id, enabled);
-- h2mp:statement
CREATE INDEX idx_firewall_rules_instance ON firewall_rules(instance_id);
-- h2mp:statement
CREATE INDEX idx_firewall_rules_generation ON firewall_rules(rule_set_generation);
-- h2mp:statement
CREATE TABLE operation_tasks (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    type TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT NOT NULL,
    server_id TEXT REFERENCES servers(id),
    parameters JSONB NOT NULL DEFAULT '{}'::jsonb,
    idempotency_key TEXT,
    status TEXT NOT NULL CHECK (status IN ('queued', 'leased', 'dispatched', 'running', 'succeeded', 'failed', 'cancelled', 'rolling_back', 'rolled_back', 'failed_rollback')),
    attempt INTEGER NOT NULL DEFAULT 0 CHECK (attempt >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 3 CHECK (max_attempts >= 1),
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    deadline TIMESTAMPTZ,
    preconditions JSONB NOT NULL DEFAULT '{}'::jsonb,
    result JSONB,
    error_code TEXT,
    error_message TEXT,
    rollback_of TEXT REFERENCES operation_tasks(id),
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_operation_tasks_idempotency ON operation_tasks(tenant_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
-- h2mp:statement
CREATE UNIQUE INDEX uq_operation_tasks_active_target ON operation_tasks(target_type, target_id)
    WHERE status NOT IN ('succeeded', 'failed', 'cancelled', 'rolled_back', 'failed_rollback');
-- h2mp:statement
CREATE INDEX idx_operation_tasks_tenant_status_created ON operation_tasks(tenant_id, status, created_at);
-- h2mp:statement
CREATE INDEX idx_operation_tasks_server_status ON operation_tasks(server_id, status);
-- h2mp:statement
CREATE INDEX idx_operation_tasks_target_status ON operation_tasks(target_type, target_id, status);
-- h2mp:statement
CREATE INDEX idx_operation_tasks_lease_expires ON operation_tasks(lease_expires_at);
-- h2mp:statement
CREATE TABLE agent_assignments (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    agent_id TEXT NOT NULL REFERENCES server_agents(id),
    operation_task_id TEXT NOT NULL REFERENCES operation_tasks(id),
    status TEXT NOT NULL CHECK (status IN ('pending', 'delivered', 'acked', 'result_reported', 'expired')),
    attempt INTEGER NOT NULL CHECK (attempt >= 1),
    delivered_at TIMESTAMPTZ,
    lease_expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (operation_task_id, attempt)
);
-- h2mp:statement
CREATE INDEX idx_agent_assignments_server_status ON agent_assignments(server_id, status);
-- h2mp:statement
CREATE INDEX idx_agent_assignments_agent_status ON agent_assignments(agent_id, status);
-- h2mp:statement
CREATE INDEX idx_agent_assignments_lease_expires ON agent_assignments(lease_expires_at);
-- h2mp:statement
CREATE TABLE scheduled_jobs (
    id TEXT PRIMARY KEY,
    tenant_id TEXT REFERENCES tenants(id),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('expiry_sweep', 'quota_sweep', 'backup', 'cert_renew', 'health_check', 'retention', 'alert_eval', 'update_check')),
    schedule_cron TEXT NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'UTC',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    next_run_at TIMESTAMPTZ,
    last_run_at TIMESTAMPTZ,
    last_status TEXT,
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_scheduled_jobs_tenant_name ON scheduled_jobs(tenant_id, name) WHERE tenant_id IS NOT NULL;
-- h2mp:statement
CREATE UNIQUE INDEX uq_scheduled_jobs_global_name ON scheduled_jobs(name) WHERE tenant_id IS NULL;
-- h2mp:statement
CREATE INDEX idx_scheduled_jobs_enabled_next_run ON scheduled_jobs(enabled, next_run_at);
-- h2mp:statement
CREATE INDEX idx_scheduled_jobs_lease_expires ON scheduled_jobs(lease_expires_at);
