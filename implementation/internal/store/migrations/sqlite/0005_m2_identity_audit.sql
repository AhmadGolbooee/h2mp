-- M2 migration 0005: bootstrap/first-login fields, TOTP recovery codes and
-- challenges, and monotonic audit chain sequencing. SQLite dialect.
-- h2mp:statement
ALTER TABLE administrators ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1));
-- h2mp:statement
ALTER TABLE administrators ADD COLUMN bootstrap_expires_at TEXT;
-- h2mp:statement
ALTER TABLE audit_events ADD COLUMN chain_seq INTEGER NOT NULL DEFAULT 0;
-- h2mp:statement
DROP TRIGGER audit_events_no_update;
-- h2mp:statement
DROP TRIGGER audit_events_no_delete;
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
CREATE TRIGGER audit_events_no_update BEFORE UPDATE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events is append-only');
END;
-- h2mp:statement
CREATE TRIGGER audit_events_no_delete BEFORE DELETE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events is append-only');
END;
-- h2mp:statement
CREATE TABLE admin_recovery_codes (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    administrator_id TEXT NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    used_at TEXT,
    created_at TEXT NOT NULL,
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
    expires_at TEXT NOT NULL,
    attempts_remaining INTEGER NOT NULL DEFAULT 5 CHECK (attempts_remaining >= 0),
    consumed_at TEXT,
    created_at TEXT NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_admin_totp_challenges_admin_expires ON admin_totp_challenges(administrator_id, expires_at);
-- h2mp:statement
CREATE INDEX idx_admin_totp_challenges_expires ON admin_totp_challenges(expires_at);
