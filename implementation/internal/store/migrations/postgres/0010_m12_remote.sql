-- M12 migration 0010: remote node lifecycle metadata and Agent certificate
-- rotation lineage. PostgreSQL dialect. Existing rows remain valid; all
-- additions are nullable/defaulted and no historical migration is modified.
-- h2mp:statement
ALTER TABLE servers ADD COLUMN revoked_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE servers ADD COLUMN revoked_reason TEXT;
-- h2mp:statement
ALTER TABLE servers ADD COLUMN decommissioned_at TIMESTAMPTZ;
-- h2mp:statement
ALTER TABLE server_credentials ADD COLUMN rotated_from TEXT;
-- h2mp:statement
CREATE INDEX idx_server_credentials_agent_kind ON server_credentials(agent_id, kind);
-- h2mp:statement
CREATE INDEX idx_servers_kind_status ON servers(kind, status);