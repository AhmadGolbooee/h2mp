-- M2 migration 0005: bootstrap/first-login fields, TOTP recovery codes and
-- challenges, and monotonic audit chain sequencing. PostgreSQL dialect.
-- h2mp:statement
ALTER TABLE administrators ADD COLUMN must_change_password BOOLEAN NOT NULL DEFAULT FALSE;
-- h2mp:statement
ALTER TABLE administrators ADD COLUMN bootstrap_expires_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE audit_events ADD COLUMN chain_seq BIGINT NOT NULL DEFAULT 0;
-- h2mp:statement
DROP TRIGGER audit_events_no_update_delete ON audit_events;
-- h2mp:statement
UPDATE audit_events SET chain_seq = (
    SELECT COUNT(*) FROM audit_events AS older
    WHERE (older.tenant_id = audit_events.tenant_id
           OR (older.tenant_id IS NULL AND audit_events.tenant_id IS NULL))
      AND (older.ts < audit_events.ts OR (older.ts = audit_events.ts AND older.id <= audit_events.id))
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_audit_events_tenant_chain_seq ON audit_events(tenant_id, chain_seq) WHERE tenant_id IS NOT NULL;
-- h2mp:statement
CREATE UNIQUE INDEX uq_audit_events_global_chain_seq ON audit_events(chain_seq) WHERE tenant_id IS NULL;
-- h2mp:statement
CREATE TRIGGER audit_events_no_update_delete BEFORE UPDATE OR DELETE ON audit_events
FOR EACH ROW EXECUTE FUNCTION h2mp_audit_events_block_mutation();
-- h2mp:statement
CREATE TABLE admin_recovery_codes (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (administrator_id, code_hash)
);
-- h2mp:statement
CREATE INDEX idx_admin_recovery_codes_admin_used ON admin_recovery_codes(administrator_id, used_at);
-- h2mp:statement
CREATE TABLE admin_totp_challenges (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    challenge_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    attempts_remaining INTEGER NOT NULL DEFAULT 5 CHECK (attempts_remaining >= 0),
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_admin_totp_challenges_admin_expires ON admin_totp_challenges(administrator_id, expires_at);
-- h2mp:statement
CREATE INDEX idx_admin_totp_challenges_expires ON admin_totp_challenges(expires_at);
