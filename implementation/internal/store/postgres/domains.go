package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type domainMappingRepo struct{ s *Store }

func (s *Store) DomainMappings() store.DomainMappingRepository { return domainMappingRepo{s: s} }

const domainMappingColumns = `tenant_id, apex_domain, panel_label, panel_hostname, dns_provider_id,
	panel_certificate_id, apex_certificate_id, dns_addresses, verified_at, created_at, updated_at, version`

func scanDomainMapping(row interface{ Scan(...any) error }) (domain.TenantDomainMapping, error) {
	var m domain.TenantDomainMapping
	var dnsProvider, panelCert, apexCert sql.NullString
	var verified sql.NullTime
	var addresses []byte
	var version int64
	if err := row.Scan(&m.TenantID, &m.ApexDomain, &m.PanelLabel, &m.PanelHostname, &dnsProvider, &panelCert, &apexCert,
		&addresses, &verified, &m.CreatedAt, &m.UpdatedAt, &version); err != nil {
		return m, store.MapError(err)
	}
	m.DNSProviderID = pgNullIDPtr(dnsProvider)
	m.PanelCertificateID = pgNullIDPtr(panelCert)
	m.ApexCertificateID = pgNullIDPtr(apexCert)
	if err := json.Unmarshal(addresses, &m.DNSAddresses); err != nil {
		return m, err
	}
	if m.DNSAddresses == nil {
		m.DNSAddresses = []string{}
	}
	m.VerifiedAt = pgNullTimePtr(verified)
	m.CreatedAt = m.CreatedAt.UTC()
	m.UpdatedAt = m.UpdatedAt.UTC()
	m.Version = domain.Version(version)
	return m, nil
}

func (r domainMappingRepo) Get(ctx context.Context, scope domain.TenantScope) (domain.TenantDomainMapping, error) {
	if err := scope.Validate(); err != nil {
		return domain.TenantDomainMapping{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+domainMappingColumns+` FROM tenant_domain_mappings WHERE tenant_id=$1`, string(scope.TenantID))
	m, err := scanDomainMapping(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TenantDomainMapping{}, domain.NotFoundError("domain mapping not found")
	}
	return m, err
}

func (r domainMappingRepo) Upsert(ctx context.Context, scope domain.TenantScope, m domain.TenantDomainMapping) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if m.TenantID == "" {
		m.TenantID = scope.TenantID
	}
	if m.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "domain mapping tenant does not match scope")
	}
	if err := m.Validate(); err != nil {
		return err
	}
	addresses, err := json.Marshal(m.DNSAddresses)
	if err != nil {
		return err
	}
	_, err = r.s.q().ExecContext(ctx, `INSERT INTO tenant_domain_mappings
		(tenant_id, apex_domain, panel_label, panel_hostname, dns_provider_id, panel_certificate_id, apex_certificate_id,
		 dns_addresses, verified_at, created_at, updated_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11,$12)
		ON CONFLICT (tenant_id) DO UPDATE SET
			apex_domain=EXCLUDED.apex_domain, panel_label=EXCLUDED.panel_label, panel_hostname=EXCLUDED.panel_hostname,
			dns_provider_id=EXCLUDED.dns_provider_id, panel_certificate_id=EXCLUDED.panel_certificate_id,
			apex_certificate_id=EXCLUDED.apex_certificate_id, dns_addresses=EXCLUDED.dns_addresses,
			verified_at=EXCLUDED.verified_at, updated_at=EXCLUDED.updated_at,
			version=tenant_domain_mappings.version+1`,
		string(m.TenantID), m.ApexDomain, m.PanelLabel, m.PanelHostname, pgIDPtr(m.DNSProviderID),
		pgIDPtr(m.PanelCertificateID), pgIDPtr(m.ApexCertificateID), string(addresses),
		pgTimePtr(m.VerifiedAt), m.CreatedAt.UTC(), m.UpdatedAt.UTC(), int64(m.Version))
	if err != nil {
		return store.MapError(err)
	}
	return nil
}

func (r domainMappingRepo) FindByHostname(ctx context.Context, hostname string) (domain.TenantDomainMapping, error) {
	if hostname == "" {
		return domain.TenantDomainMapping{}, domain.ValidationError("hostname", "is required")
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+domainMappingColumns+` FROM tenant_domain_mappings
		WHERE panel_hostname=$1 OR apex_domain=$1 LIMIT 1`, hostname)
	m, err := scanDomainMapping(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TenantDomainMapping{}, domain.NotFoundError("domain mapping not found")
	}
	return m, err
}
