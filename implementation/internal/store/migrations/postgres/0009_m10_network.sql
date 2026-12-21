-- M10 migration 0009: ACME accounts, certificate lifecycle metadata,
-- H2MP-managed firewall metadata/observed state and hopping profiles.
-- PostgreSQL dialect. Forward-only; migrations 0001-0008 unchanged.
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN origin TEXT NOT NULL DEFAULT 'self_signed';
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN last_verified_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN renewal_status TEXT NOT NULL DEFAULT 'none' CHECK (renewal_status IN ('none', 'pending', 'succeeded', 'failed'));
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN renewal_attempts INTEGER NOT NULL DEFAULT 0 CHECK (renewal_attempts >= 0);
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN renewal_next_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE certificates ADD COLUMN key_algorithm TEXT NOT NULL DEFAULT '';
-- h2mp:statement
CREATE INDEX idx_certificates_tenant_origin_status ON certificates(tenant_id, origin, status);
-- h2mp:statement
ALTER TABLE firewall_rules ADD COLUMN rule_group TEXT NOT NULL DEFAULT 'default';
-- h2mp:statement
ALTER TABLE firewall_rules ADD COLUMN description TEXT NOT NULL DEFAULT '';
-- h2mp:statement
ALTER TABLE firewall_rules ADD COLUMN priority INTEGER NOT NULL DEFAULT 100 CHECK (priority >= 1 AND priority <= 1000);
-- h2mp:statement
CREATE INDEX idx_firewall_rules_tenant_group ON firewall_rules(tenant_id, rule_group);
-- h2mp:statement
ALTER TABLE port_allocations ADD COLUMN last_checked_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE port_allocations ADD COLUMN check_status TEXT NOT NULL DEFAULT 'unknown' CHECK (check_status IN ('unknown', 'available', 'unavailable', 'unsupported'));
-- h2mp:statement
CREATE TABLE acme_accounts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    directory_url TEXT NOT NULL,
    contact_email TEXT NOT NULL,
    account_key_ciphertext BYTEA NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active', 'invalid')),
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, directory_url, contact_email)
);
-- h2mp:statement
CREATE INDEX idx_acme_accounts_tenant_status ON acme_accounts(tenant_id, status);
-- h2mp:statement
CREATE TABLE hopping_profiles (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    server_id TEXT NOT NULL REFERENCES servers(id),
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
    name TEXT NOT NULL,
    protocol TEXT NOT NULL DEFAULT 'udp' CHECK (protocol = 'udp'),
    port_start INTEGER NOT NULL CHECK (port_start >= 1 AND port_start <= 65535),
    port_end INTEGER NOT NULL CHECK (port_end >= 1 AND port_end <= 65535),
    interval_mode TEXT NOT NULL CHECK (interval_mode IN ('fixed', 'random')),
    interval_seconds INTEGER CHECK (interval_seconds IS NULL OR interval_seconds >= 5),
    min_interval_seconds INTEGER CHECK (min_interval_seconds IS NULL OR min_interval_seconds >= 5),
    max_interval_seconds INTEGER CHECK (max_interval_seconds IS NULL OR max_interval_seconds >= 5),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    status TEXT NOT NULL CHECK (status IN ('pending', 'active', 'disabled', 'failed')),
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    last_error TEXT,
    applied_at TIMESTAMPTZ,
    last_snapshot_id TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    CHECK (port_start <= port_end),
    CHECK (
        (interval_mode = 'fixed' AND interval_seconds IS NOT NULL AND min_interval_seconds IS NULL AND max_interval_seconds IS NULL)
        OR
        (interval_mode = 'random' AND interval_seconds IS NULL AND min_interval_seconds IS NOT NULL AND max_interval_seconds IS NOT NULL AND min_interval_seconds <= max_interval_seconds)
    ),
    UNIQUE (tenant_id, instance_id, name)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_hopping_profiles_active_instance ON hopping_profiles(tenant_id, instance_id)
    WHERE enabled = TRUE AND deleted_at IS NULL;
-- h2mp:statement
CREATE INDEX idx_hopping_profiles_tenant_status ON hopping_profiles(tenant_id, status);
-- h2mp:statement
CREATE INDEX idx_hopping_profiles_server_enabled ON hopping_profiles(server_id, enabled);
-- h2mp:statement
CREATE TABLE firewall_state (
    server_id TEXT PRIMARY KEY REFERENCES servers(id),
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    table_present BOOLEAN NOT NULL DEFAULT FALSE,
    actual_sha256 TEXT,
    desired_sha256 TEXT,
    observed_at TIMESTAMPTZ,
    source TEXT NOT NULL DEFAULT 'none',
    last_error TEXT
);
-- h2mp:statement
CREATE INDEX idx_firewall_state_tenant_observed ON firewall_state(tenant_id, observed_at);