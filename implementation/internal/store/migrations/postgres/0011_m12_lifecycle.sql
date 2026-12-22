-- M12 closure migration 0011: durable remote lifecycle records for wrapped
-- node backup keys, signed update artifacts and coordinated update plans.
-- PostgreSQL dialect. Forward-only; migrations 0001-0010 unchanged.
-- h2mp:statement
CREATE TABLE remote_lifecycle_records (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    kind TEXT NOT NULL CHECK (kind IN ('backup_key', 'update_artifact', 'update_plan')),
    id TEXT NOT NULL,
    status TEXT NOT NULL,
    payload TEXT NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    PRIMARY KEY (tenant_id, kind, id)
);
-- h2mp:statement
CREATE INDEX idx_remote_lifecycle_kind_status ON remote_lifecycle_records(tenant_id, kind, status);
