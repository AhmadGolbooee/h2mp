-- M9 migration 0008: platform preferences, analytics, monitoring, alerts,
-- operation templates and backup metadata support.
-- PostgreSQL dialect. Forward-only; migrations 0001-0007 unchanged.
-- h2mp:statement
CREATE TABLE admin_preferences (
    administrator_id TEXT PRIMARY KEY REFERENCES administrators(id),
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    dashboard JSONB NOT NULL DEFAULT '{}'::jsonb,
    refresh_seconds INTEGER NOT NULL DEFAULT 30 CHECK (refresh_seconds >= 5 AND refresh_seconds <= 600),
    updated_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_admin_preferences_tenant ON admin_preferences(tenant_id);
-- h2mp:statement
CREATE TABLE saved_views (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id),
    resource TEXT NOT NULL CHECK (resource IN ('users', 'subscriptions', 'instances', 'operations', 'audit', 'alerts', 'backups', 'metrics', 'traffic')),
    name TEXT NOT NULL,
    filters JSONB NOT NULL DEFAULT '{}'::jsonb,
    sort TEXT NOT NULL DEFAULT '',
    columns JSONB NOT NULL DEFAULT '[]'::jsonb,
    page_size INTEGER NOT NULL DEFAULT 50 CHECK (page_size >= 1 AND page_size <= 200),
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, administrator_id, resource, name)
);
-- h2mp:statement
CREATE INDEX idx_saved_views_admin_resource ON saved_views(tenant_id, administrator_id, resource);
-- h2mp:statement
CREATE TABLE user_groups (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_user_groups_tenant_name ON user_groups(tenant_id, name);
-- h2mp:statement
CREATE TABLE user_group_members (
    group_id TEXT NOT NULL REFERENCES user_groups(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (group_id, user_id)
);
-- h2mp:statement
CREATE INDEX idx_user_group_members_user ON user_group_members(user_id);
-- h2mp:statement
CREATE TABLE user_notes (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    user_id TEXT NOT NULL REFERENCES users(id),
    author_id TEXT NOT NULL REFERENCES administrators(id),
    body TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
CREATE INDEX idx_user_notes_tenant_user_created ON user_notes(tenant_id, user_id, created_at);
-- h2mp:statement
CREATE TABLE subscription_plans (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    access_profile_id TEXT NOT NULL REFERENCES access_profiles(id),
    formats JSONB NOT NULL DEFAULT '[]'::jsonb,
    expires_in_days INTEGER CHECK (expires_in_days IS NULL OR (expires_in_days >= 1 AND expires_in_days <= 36500)),
    quotas JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_subscription_plans_tenant_name ON subscription_plans(tenant_id, name);
-- h2mp:statement
CREATE TABLE subscription_delivery_stats (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    subscription_id TEXT NOT NULL REFERENCES subscriptions(id),
    bucket_start TIMESTAMPTZ NOT NULL,
    format TEXT NOT NULL CHECK (format IN ('uri', 'clash', 'singbox', 'json', 'qr')),
    outcome TEXT NOT NULL CHECK (outcome IN ('success', 'denied')),
    count BIGINT NOT NULL DEFAULT 0 CHECK (count >= 0),
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, subscription_id, bucket_start, format, outcome)
);
-- h2mp:statement
CREATE INDEX idx_subscription_delivery_stats_tenant_bucket ON subscription_delivery_stats(tenant_id, bucket_start);
-- h2mp:statement
CREATE TABLE alert_rules (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    category TEXT NOT NULL,
    metric TEXT NOT NULL DEFAULT '',
    comparator TEXT NOT NULL CHECK (comparator IN ('gt', 'gte', 'lt', 'lte', 'eq', 'neq')),
    threshold DOUBLE PRECISION NOT NULL,
    window_seconds INTEGER NOT NULL DEFAULT 300 CHECK (window_seconds >= 1 AND window_seconds <= 604800),
    evaluation_interval_seconds INTEGER NOT NULL DEFAULT 60 CHECK (evaluation_interval_seconds >= 5 AND evaluation_interval_seconds <= 86400),
    cooldown_seconds INTEGER NOT NULL DEFAULT 300 CHECK (cooldown_seconds >= 0 AND cooldown_seconds <= 604800),
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    params JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_alert_rules_tenant_enabled ON alert_rules(tenant_id, enabled);
-- h2mp:statement
CREATE TABLE alert_user_states (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    alert_id TEXT NOT NULL REFERENCES alerts(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id),
    read_at TIMESTAMPTZ,
    dismissed_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, alert_id, administrator_id)
);
-- h2mp:statement
CREATE INDEX idx_alert_user_states_admin ON alert_user_states(tenant_id, administrator_id);
-- h2mp:statement
CREATE TABLE operation_templates (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    operation_type TEXT NOT NULL,
    parameters JSONB NOT NULL DEFAULT '{}'::jsonb,
    requires_confirmation BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (tenant_id, name)
);
-- h2mp:statement
CREATE INDEX idx_operation_templates_tenant_name ON operation_templates(tenant_id, name);