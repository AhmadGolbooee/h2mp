-- Migration 0015: per-subscription concurrent connection limits, atomic
-- connection reservation state, and separated tenant apex/panel domain mapping.
-- PostgreSQL dialect. Forward-only; migrations 0001-0014 unchanged.
-- h2mp:statement
ALTER TABLE subscriptions ADD COLUMN max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0);
-- h2mp:statement
CREATE TABLE connection_reservations (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    subscription_id TEXT NOT NULL REFERENCES subscriptions(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
    decision_id TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('auth', 'observed')),
    status TEXT NOT NULL CHECK (status IN ('active', 'released', 'expired', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    released_at TIMESTAMPTZ,
    release_reason TEXT NOT NULL DEFAULT '',
    UNIQUE (tenant_id, decision_id)
);
-- h2mp:statement
CREATE INDEX idx_connection_reservations_sub_status_expires ON connection_reservations(tenant_id, subscription_id, status, expires_at);
-- h2mp:statement
CREATE INDEX idx_connection_reservations_instance_status ON connection_reservations(tenant_id, instance_id, status);
-- h2mp:statement
CREATE INDEX idx_connection_reservations_user_status ON connection_reservations(tenant_id, user_id, status);
-- h2mp:statement
CREATE TABLE tenant_domain_mappings (
    tenant_id TEXT PRIMARY KEY REFERENCES tenants(id),
    apex_domain TEXT NOT NULL,
    panel_label TEXT NOT NULL CHECK (length(panel_label) = 5 AND panel_label ~ '^[a-z0-9]{5}$'),
    panel_hostname TEXT NOT NULL,
    dns_provider_id TEXT REFERENCES dns_providers(id),
    panel_certificate_id TEXT REFERENCES certificates(id),
    apex_certificate_id TEXT REFERENCES certificates(id),
    dns_addresses JSONB NOT NULL DEFAULT '[]'::jsonb,
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (apex_domain),
    UNIQUE (panel_hostname)
);
-- h2mp:statement
CREATE INDEX idx_tenant_domain_mappings_panel ON tenant_domain_mappings(panel_hostname);
