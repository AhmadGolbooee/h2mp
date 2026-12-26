package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type domainMappingRepo struct{ s *Store }

func (s *Store) DomainMappings() store.DomainMappingRepository { return domainMappingRepo{s: s} }

const domainMappingColumns = `tenant_id, apex_domain, panel_label, panel_hostname, dns_provider_id,
	panel_certificate_id, apex_certificate_id, dns_addresses, verified_at, created_at, updated_at, version`

func scanDomainMapping(row interface{ Scan(...any) error }) (domain.TenantDomainMapping, error) {
	var m domain.TenantDomainMapping
	var dnsProvider, panelCert, apexCert, verified sql.NullString
	var addresses, created, updated string
	var version int64
	if err := row.Scan(&m.TenantID, &m.ApexDomain, &m.PanelLabel, &m.PanelHostname, &dnsProvider, &panelCert, &apexCert,
		&addresses, &verified, &created, &updated, &version); err != nil {
		return m, store.MapError(err)
	}
	m.DNSProviderID = nullIDPtr(dnsProvider)
	m.PanelCertificateID = nullIDPtr(panelCert)
	m.ApexCertificateID = nullIDPtr(apexCert)
	if err := json.Unmarshal([]byte(addresses), &m.DNSAddresses); err != nil {
		return m, err
	}
	if m.DNSAddresses == nil {
		m.DNSAddresses = []string{}
	}
	var err error
	if m.VerifiedAt, err = nullTimePtr(verified); err != nil {
		return m, err
	}
	if m.CreatedAt, err = parseTS(created); err != nil {
		return m, err
	}
	if m.UpdatedAt, err = parseTS(updated); err != nil {
		return m, err
	}
	m.Version = domain.Version(version)
	return m, nil
}

func (r domainMappingRepo) Get(ctx context.Context, scope domain.TenantScope) (domain.TenantDomainMapping, error) {
	if err := scope.Validate(); err != nil {
		return domain.TenantDomainMapping{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+domainMappingColumns+` FROM tenant_domain_mappings WHERE tenant_id=?`, string(scope.TenantID))
	return scanDomainMapping(row)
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
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(tenant_id) DO UPDATE SET
			apex_domain=excluded.apex_domain, panel_label=excluded.panel_label, panel_hostname=excluded.panel_hostname,
			dns_provider_id=excluded.dns_provider_id, panel_certificate_id=excluded.panel_certificate_id,
			apex_certificate_id=excluded.apex_certificate_id, dns_addresses=excluded.dns_addresses,
			verified_at=excluded.verified_at, updated_at=excluded.updated_at,
			version=tenant_domain_mappings.version+1`,
		string(m.TenantID), m.ApexDomain, m.PanelLabel, m.PanelHostname, nullIDValue(m.DNSProviderID),
		nullIDValue(m.PanelCertificateID), nullIDValue(m.ApexCertificateID), string(addresses),
		formatNullableTS(m.VerifiedAt), formatTS(m.CreatedAt), formatTS(m.UpdatedAt), int(m.Version))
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
		WHERE panel_hostname=? OR apex_domain=? LIMIT 1`, hostname, hostname)
	m, err := scanDomainMapping(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TenantDomainMapping{}, domain.NotFoundError("domain mapping not found")
	}
	return m, err
}

var _ = time.Time{}
