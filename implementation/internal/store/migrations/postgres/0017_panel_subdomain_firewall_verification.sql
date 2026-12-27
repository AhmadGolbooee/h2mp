-- Migration 0017: allow explicit arbitrary panel subdomains (not only the
-- legacy random 5-character label) and persist live per-rule firewall
-- verification evidence for port-level reconciliation reports.
-- PostgreSQL dialect. Forward-only; migrations 0001-0016 unchanged.
-- h2mp:statement
ALTER TABLE tenant_domain_mappings DROP CONSTRAINT IF EXISTS tenant_domain_mappings_panel_label_check;
-- h2mp:statement
ALTER TABLE tenant_domain_mappings ADD CONSTRAINT tenant_domain_mappings_panel_label_check
    CHECK (panel_label ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$');
-- h2mp:statement
ALTER TABLE firewall_state ADD COLUMN verification_json TEXT NOT NULL DEFAULT '{}';
