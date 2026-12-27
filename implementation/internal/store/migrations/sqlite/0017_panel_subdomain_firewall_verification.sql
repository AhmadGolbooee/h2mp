-- Migration 0017: allow explicit arbitrary panel subdomains (not only the
-- legacy random 5-character label) and persist live per-rule firewall
-- verification evidence for port-level reconciliation reports.
-- SQLite dialect. Forward-only; migrations 0001-0016 unchanged.
-- h2mp:statement
CREATE TABLE tenant_domain_mappings_new (
    tenant_id TEXT PRIMARY KEY REFERENCES tenants(id),
    apex_domain TEXT NOT NULL,
    panel_label TEXT NOT NULL CHECK (length(panel_label) > 0 AND length(panel_label) <= 253),
    panel_hostname TEXT NOT NULL,
    dns_provider_id TEXT REFERENCES dns_providers(id),
    panel_certificate_id TEXT REFERENCES certificates(id),
    apex_certificate_id TEXT REFERENCES certificates(id),
    dns_addresses TEXT NOT NULL DEFAULT '[]',
    verified_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    UNIQUE (apex_domain),
    UNIQUE (panel_hostname)
);
-- h2mp:statement
INSERT INTO tenant_domain_mappings_new
    (tenant_id, apex_domain, panel_label, panel_hostname, dns_provider_id, panel_certificate_id, apex_certificate_id,
     dns_addresses, verified_at, created_at, updated_at, version)
SELECT tenant_id, apex_domain, panel_label, panel_hostname, dns_provider_id, panel_certificate_id, apex_certificate_id,
       dns_addresses, verified_at, created_at, updated_at, version
FROM tenant_domain_mappings;
-- h2mp:statement
DROP TABLE tenant_domain_mappings;
-- h2mp:statement
ALTER TABLE tenant_domain_mappings_new RENAME TO tenant_domain_mappings;
-- h2mp:statement
CREATE INDEX idx_tenant_domain_mappings_panel ON tenant_domain_mappings(panel_hostname);
-- h2mp:statement
ALTER TABLE firewall_state ADD COLUMN verification_json TEXT NOT NULL DEFAULT '{}';
