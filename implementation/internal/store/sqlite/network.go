package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type certificateRepo struct{ s *Store }
type acmeRepo struct{ s *Store }
type firewallRepo struct{ s *Store }
type firewallStateRepo struct{ s *Store }
type hoppingRepo struct{ s *Store }
type portRepo struct{ s *Store }

func (s *Store) Certificates() store.CertificateRepository     { return certificateRepo{s} }
func (s *Store) ACMEAccounts() store.ACMEAccountRepository     { return acmeRepo{s} }
func (s *Store) Firewall() store.FirewallRepository            { return firewallRepo{s} }
func (s *Store) FirewallStates() store.FirewallStateRepository { return firewallStateRepo{s} }
func (s *Store) Hopping() store.HoppingRepository              { return hoppingRepo{s} }
func (s *Store) PortInventory() store.PortInventoryRepository  { return portRepo{s} }

var (
	_ store.CertificateRepository   = certificateRepo{}
	_ store.ACMEAccountRepository   = acmeRepo{}
	_ store.FirewallRepository      = firewallRepo{}
	_ store.FirewallStateRepository = firewallStateRepo{}
	_ store.HoppingRepository       = hoppingRepo{}
	_ store.PortInventoryRepository = portRepo{}
)

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullableTime(v *time.Time) any { return formatNullableTS(v) }

func parseNullableTime(v sql.NullString) *time.Time {
	if !v.Valid {
		return nil
	}
	t, err := parseTS(v.String)
	if err != nil {
		return nil
	}
	return &t
}

// --- certificates ---

const certificateColumns = `id, tenant_id, name, kind, origin, domain_id, server_id, instance_id, subject, san,
	fingerprint_sha256, serial, issuer, not_before, not_after, cert_pem, key_ciphertext, status, challenge,
	acme_account_ref, dns_provider_id, auto_renew, deployed_generation, last_renew_error, last_verified_at, renewal_status,
	renewal_attempts, renewal_next_at, key_algorithm, created_at, updated_at`

func scanCertificate(row interface{ Scan(...any) error }) (domain.Certificate, error) {
	var c domain.Certificate
	var origin, sanJSON, notBefore, notAfter, created, updated string
	var domainID, serverID, instanceID, accountRef, dnsProviderRef sql.NullString
	var autoRenew int
	var deployed sql.NullInt64
	var lastVerified, renewalNext sql.NullString
	var lastRenewError, keyAlgorithm sql.NullString
	if err := row.Scan(&c.ID, &c.TenantID, &c.Name, &c.Kind, &origin, &domainID, &serverID, &instanceID,
		&c.Subject, &sanJSON, &c.FingerprintSHA256, &c.Serial, &c.Issuer, &notBefore, &notAfter, &c.CertPEM,
		&c.KeyCiphertext, &c.Status, &c.Challenge, &accountRef, &dnsProviderRef, &autoRenew, &deployed, &lastRenewError,
		&lastVerified, &c.RenewalStatus, &c.RenewalAttempts, &renewalNext, &keyAlgorithm, &created, &updated); err != nil {
		return c, store.MapError(err)
	}
	c.Origin = domain.CertificateOrigin(origin)
	if err := json.Unmarshal([]byte(sanJSON), &c.SANs); err != nil {
		return c, err
	}
	if c.SANs == nil {
		c.SANs = []string{}
	}
	if domainID.Valid {
		id := domain.ID(domainID.String)
		c.DomainID = &id
	}
	if serverID.Valid {
		id := domain.ID(serverID.String)
		c.ServerID = &id
	}
	if instanceID.Valid {
		id := domain.ID(instanceID.String)
		c.InstanceID = &id
	}
	if accountRef.Valid {
		id := domain.ID(accountRef.String)
		c.ACMEAccountRef = &id
	}
	if dnsProviderRef.Valid {
		id := domain.ID(dnsProviderRef.String)
		c.DNSProviderRef = &id
	}
	c.AutoRenew = autoRenew != 0
	if deployed.Valid {
		v := deployed.Int64
		c.DeployedGeneration = &v
	}
	c.LastRenewError = lastRenewError.String
	c.KeyAlgorithm = keyAlgorithm.String
	var err error
	if c.NotBefore, err = parseTS(notBefore); err != nil {
		return c, err
	}
	if c.NotAfter, err = parseTS(notAfter); err != nil {
		return c, err
	}
	if c.CreatedAt, err = parseTS(created); err != nil {
		return c, err
	}
	if c.UpdatedAt, err = parseTS(updated); err != nil {
		return c, err
	}
	c.LastVerifiedAt = parseNullableTime(lastVerified)
	c.RenewalNextAt = parseNullableTime(renewalNext)
	return c, nil
}

func (r certificateRepo) Create(ctx context.Context, scope domain.TenantScope, c domain.Certificate) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if c.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "certificate tenant mismatch")
	}
	sanJSON, err := json.Marshal(c.SANs)
	if err != nil {
		return err
	}
	_, err = r.s.q().ExecContext(ctx, `INSERT INTO certificates
		(id, tenant_id, name, kind, origin, domain_id, server_id, instance_id, subject, san,
		 fingerprint_sha256, serial, issuer, not_before, not_after, cert_pem, key_ciphertext, status, challenge,
		 acme_account_ref, dns_provider_id, auto_renew, deployed_generation, last_renew_error, last_verified_at, renewal_status,
		 renewal_attempts, renewal_next_at, key_algorithm, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(c.ID), string(scope.TenantID), c.Name, c.Kind, string(c.Origin), nullableIDPtr(c.DomainID), nullableIDPtr(c.ServerID),
		nullableIDPtr(c.InstanceID), c.Subject, string(sanJSON), c.FingerprintSHA256, c.Serial, c.Issuer,
		formatTS(c.NotBefore), formatTS(c.NotAfter), c.CertPEM, c.KeyCiphertext, c.Status, c.Challenge,
		nullableIDPtr(c.ACMEAccountRef), nullableIDPtr(c.DNSProviderRef), boolInt(c.AutoRenew), nullableInt64(c.DeployedGeneration),
		nullString(c.LastRenewError), nullableTime(c.LastVerifiedAt), c.RenewalStatus, c.RenewalAttempts,
		nullableTime(c.RenewalNextAt), c.KeyAlgorithm, formatTS(c.CreatedAt), formatTS(c.UpdatedAt))
	return store.MapError(err)
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func (r certificateRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Certificate, error) {
	if err := scope.Validate(); err != nil {
		return domain.Certificate{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+certificateColumns+` FROM certificates WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanCertificate(row)
}

func (r certificateRepo) List(ctx context.Context, scope domain.TenantScope, filter store.CertificateFilter) ([]domain.Certificate, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit := platformLimit(filter.Limit, 100, 500)
	q := `SELECT ` + certificateColumns + ` FROM certificates WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.Status != "" {
		q += ` AND status=?`
		args = append(args, filter.Status)
	}
	if filter.Origin != "" {
		q += ` AND origin=?`
		args = append(args, filter.Origin)
	}
	if filter.InstanceID != nil {
		q += ` AND instance_id=?`
		args = append(args, string(*filter.InstanceID))
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := []domain.Certificate{}
	for rows.Next() {
		c, err := scanCertificate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r certificateRepo) Update(ctx context.Context, scope domain.TenantScope, c domain.Certificate) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if c.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "certificate tenant mismatch")
	}
	sanJSON, _ := json.Marshal(c.SANs)
	res, err := r.s.q().ExecContext(ctx, `UPDATE certificates SET
		name=?, kind=?, origin=?, domain_id=?, server_id=?, instance_id=?, subject=?, san=?, fingerprint_sha256=?,
		serial=?, issuer=?, not_before=?, not_after=?, cert_pem=?, key_ciphertext=?, status=?, challenge=?,
		acme_account_ref=?, dns_provider_id=?, auto_renew=?, deployed_generation=?, last_renew_error=?, last_verified_at=?,
		renewal_status=?, renewal_attempts=?, renewal_next_at=?, key_algorithm=?, updated_at=?
		WHERE tenant_id=? AND id=?`,
		c.Name, c.Kind, string(c.Origin), nullableIDPtr(c.DomainID), nullableIDPtr(c.ServerID), nullableIDPtr(c.InstanceID),
		c.Subject, string(sanJSON), c.FingerprintSHA256, c.Serial, c.Issuer, formatTS(c.NotBefore), formatTS(c.NotAfter),
		c.CertPEM, c.KeyCiphertext, c.Status, c.Challenge, nullableIDPtr(c.ACMEAccountRef), nullableIDPtr(c.DNSProviderRef), boolInt(c.AutoRenew),
		nullableInt64(c.DeployedGeneration), nullString(c.LastRenewError), nullableTime(c.LastVerifiedAt),
		c.RenewalStatus, c.RenewalAttempts, nullableTime(c.RenewalNextAt), c.KeyAlgorithm, formatTS(c.UpdatedAt),
		string(scope.TenantID), string(c.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r certificateRepo) Delete(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM certificates WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r certificateRepo) GetByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprint string) (domain.Certificate, error) {
	if err := scope.Validate(); err != nil {
		return domain.Certificate{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+certificateColumns+` FROM certificates WHERE tenant_id=? AND fingerprint_sha256=?`, string(scope.TenantID), fingerprint)
	return scanCertificate(row)
}

func (r certificateRepo) ListRenewalDue(ctx context.Context, scope domain.TenantScope, before time.Time, limit int) ([]domain.Certificate, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit = platformLimit(limit, 50, 200)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+certificateColumns+` FROM certificates
		WHERE tenant_id=? AND origin='acme' AND auto_renew=1 AND status IN ('valid','expiring')
		AND not_after <= ? ORDER BY not_after ASC LIMIT ?`, string(scope.TenantID), formatTS(before), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := []domain.Certificate{}
	for rows.Next() {
		c, err := scanCertificate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// --- ACME accounts ---

const acmeAccountColumns = `id, tenant_id, name, directory_url, contact_email, account_key_ciphertext, status, last_used_at, created_at, updated_at`

func scanACMEAccount(row interface{ Scan(...any) error }) (domain.ACMEAccount, error) {
	var a domain.ACMEAccount
	var lastUsed sql.NullString
	var created, updated string
	if err := row.Scan(&a.ID, &a.TenantID, &a.Name, &a.DirectoryURL, &a.ContactEmail, &a.AccountKeyCiphertext, &a.Status, &lastUsed, &created, &updated); err != nil {
		return a, store.MapError(err)
	}
	var err error
	if a.CreatedAt, err = parseTS(created); err != nil {
		return a, err
	}
	if a.UpdatedAt, err = parseTS(updated); err != nil {
		return a, err
	}
	a.LastUsedAt = parseNullableTime(lastUsed)
	return a, nil
}

func (r acmeRepo) Create(ctx context.Context, scope domain.TenantScope, a domain.ACMEAccount) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if a.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "ACME account tenant mismatch")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO acme_accounts (id, tenant_id, name, directory_url, contact_email, account_key_ciphertext, status, last_used_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, string(a.ID), string(scope.TenantID), a.Name, a.DirectoryURL, a.ContactEmail,
		a.AccountKeyCiphertext, a.Status, nullableTime(a.LastUsedAt), formatTS(a.CreatedAt), formatTS(a.UpdatedAt))
	return store.MapError(err)
}

func (r acmeRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ACMEAccount, error) {
	if err := scope.Validate(); err != nil {
		return domain.ACMEAccount{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+acmeAccountColumns+` FROM acme_accounts WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanACMEAccount(row)
}

func (r acmeRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.ACMEAccount, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit = platformLimit(limit, 100, 500)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+acmeAccountColumns+` FROM acme_accounts WHERE tenant_id=? ORDER BY name ASC LIMIT ?`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := []domain.ACMEAccount{}
	for rows.Next() {
		a, err := scanACMEAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r acmeRepo) Update(ctx context.Context, scope domain.TenantScope, a domain.ACMEAccount) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE acme_accounts SET name=?, directory_url=?, contact_email=?, account_key_ciphertext=?, status=?, last_used_at=?, updated_at=? WHERE tenant_id=? AND id=?`,
		a.Name, a.DirectoryURL, a.ContactEmail, a.AccountKeyCiphertext, a.Status, nullableTime(a.LastUsedAt), formatTS(a.UpdatedAt), string(scope.TenantID), string(a.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- firewall rules ---

const firewallRuleColumns = `id, tenant_id, server_id, instance_id, rule_set_generation, rule_group, description, priority, family, protocol, port_start, port_end, action, source_cidrs, redirect_to_port, owner_tag, enabled, applied_hash, created_at, updated_at`

func scanFirewallRule(row interface{ Scan(...any) error }) (domain.FirewallRule, error) {
	var f domain.FirewallRule
	var instanceID sql.NullString
	var sourceJSON string
	var redirect sql.NullInt64
	var enabled int
	var applied sql.NullString
	var created, updated string
	if err := row.Scan(&f.ID, &f.TenantID, &f.ServerID, &instanceID, &f.RuleSetGeneration, &f.RuleGroup, &f.Description, &f.Priority,
		&f.Family, &f.Protocol, &f.PortStart, &f.PortEnd, &f.Action, &sourceJSON, &redirect, &f.OwnerTag, &enabled, &applied, &created, &updated); err != nil {
		return f, store.MapError(err)
	}
	if instanceID.Valid {
		id := domain.ID(instanceID.String)
		f.InstanceID = &id
	}
	if err := json.Unmarshal([]byte(sourceJSON), &f.SourceCIDRs); err != nil {
		return f, err
	}
	if f.SourceCIDRs == nil {
		f.SourceCIDRs = []string{}
	}
	if redirect.Valid {
		v := int(redirect.Int64)
		f.RedirectToPort = &v
	}
	f.Enabled = enabled != 0
	f.AppliedHash = applied.String
	var err error
	if f.CreatedAt, err = parseTS(created); err != nil {
		return f, err
	}
	if f.UpdatedAt, err = parseTS(updated); err != nil {
		return f, err
	}
	return f, nil
}

func (r firewallRepo) ListRules(ctx context.Context, scope domain.TenantScope, serverID *domain.ID, limit int) ([]domain.FirewallRule, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit = platformLimit(limit, 200, 500)
	q := `SELECT ` + firewallRuleColumns + ` FROM firewall_rules WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if serverID != nil {
		q += ` AND server_id=?`
		args = append(args, string(*serverID))
	}
	q += ` ORDER BY priority ASC, created_at ASC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := []domain.FirewallRule{}
	for rows.Next() {
		f, err := scanFirewallRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r firewallRepo) GetRule(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.FirewallRule, error) {
	if err := scope.Validate(); err != nil {
		return domain.FirewallRule{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+firewallRuleColumns+` FROM firewall_rules WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanFirewallRule(row)
}

func (r firewallRepo) CreateRule(ctx context.Context, scope domain.TenantScope, f domain.FirewallRule) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if f.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "rule tenant mismatch")
	}
	sourceJSON, _ := json.Marshal(f.SourceCIDRs)
	if f.RuleGroup == "" {
		f.RuleGroup = "default"
	}
	if f.Priority == 0 {
		f.Priority = 100
	}
	if f.OwnerTag == "" {
		f.OwnerTag = "h2mp"
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO firewall_rules
		(id, tenant_id, server_id, instance_id, rule_set_generation, rule_group, description, priority, family, protocol, port_start, port_end, action, source_cidrs, redirect_to_port, owner_tag, enabled, applied_hash, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(f.ID), string(scope.TenantID), string(f.ServerID), nullableIDPtr(f.InstanceID), f.RuleSetGeneration, f.RuleGroup, f.Description, f.Priority,
		f.Family, f.Protocol, f.PortStart, f.PortEnd, f.Action, string(sourceJSON), nullableInt(f.RedirectToPort), f.OwnerTag, boolInt(f.Enabled), nullString(f.AppliedHash), formatTS(f.CreatedAt), formatTS(f.UpdatedAt))
	return store.MapError(err)
}

func (r firewallRepo) UpdateRule(ctx context.Context, scope domain.TenantScope, f domain.FirewallRule) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	sourceJSON, _ := json.Marshal(f.SourceCIDRs)
	res, err := r.s.q().ExecContext(ctx, `UPDATE firewall_rules SET instance_id=?, rule_set_generation=?, rule_group=?, description=?, priority=?, family=?, protocol=?, port_start=?, port_end=?, action=?, source_cidrs=?, redirect_to_port=?, owner_tag=?, enabled=?, applied_hash=?, updated_at=? WHERE tenant_id=? AND id=?`,
		nullableIDPtr(f.InstanceID), f.RuleSetGeneration, f.RuleGroup, f.Description, f.Priority, f.Family, f.Protocol, f.PortStart, f.PortEnd, f.Action, string(sourceJSON), nullableInt(f.RedirectToPort), f.OwnerTag, boolInt(f.Enabled), nullString(f.AppliedHash), formatTS(f.UpdatedAt), string(scope.TenantID), string(f.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r firewallRepo) DeleteRule(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM firewall_rules WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r firewallRepo) NextRuleGeneration(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var max sql.NullInt64
	if err := r.s.q().QueryRowContext(ctx, `SELECT MAX(rule_set_generation) FROM firewall_rules WHERE tenant_id=? AND server_id=?`, string(scope.TenantID), string(serverID)).Scan(&max); err != nil {
		return 0, store.MapError(err)
	}
	if !max.Valid {
		return 1, nil
	}
	return max.Int64 + 1, nil
}

func (r firewallRepo) MarkRulesApplied(ctx context.Context, scope domain.TenantScope, serverID domain.ID, generation int64, hash string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE firewall_rules SET rule_set_generation=?, applied_hash=? WHERE tenant_id=? AND server_id=? AND enabled=1`,
		generation, hash, string(scope.TenantID), string(serverID))
	return store.MapError(err)
}

// --- firewall observed state ---

func (r firewallStateRepo) Get(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (domain.FirewallState, error) {
	if err := scope.Validate(); err != nil {
		return domain.FirewallState{}, err
	}
	var st domain.FirewallState
	var present int
	var sha, desired, src, errText, observed, verification sql.NullString
	err := r.s.q().QueryRowContext(ctx, `SELECT server_id, tenant_id, table_present, actual_sha256, desired_sha256, observed_at, source, last_error, verification_json FROM firewall_state WHERE tenant_id=? AND server_id=?`, string(scope.TenantID), string(serverID)).
		Scan(&st.ServerID, &st.TenantID, &present, &sha, &desired, &observed, &src, &errText, &verification)
	if err != nil {
		return st, store.MapError(err)
	}
	st.TablePresent = present != 0
	st.ActualSHA256 = sha.String
	st.DesiredSHA256 = desired.String
	st.Source = src.String
	st.LastError = errText.String
	st.ObservedAt = parseNullableTime(observed)
	if verification.Valid && verification.String != "" && verification.String != "{}" {
		_ = json.Unmarshal([]byte(verification.String), &st.Verification)
	}
	return st, nil
}

func (r firewallStateRepo) Upsert(ctx context.Context, scope domain.TenantScope, st domain.FirewallState) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if st.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "firewall state tenant mismatch")
	}
	verification := "{}"
	if len(st.Verification) > 0 {
		if raw, marshalErr := json.Marshal(st.Verification); marshalErr == nil {
			verification = string(raw)
		}
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO firewall_state (server_id, tenant_id, table_present, actual_sha256, desired_sha256, observed_at, source, last_error, verification_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(server_id) DO UPDATE SET table_present=excluded.table_present, actual_sha256=excluded.actual_sha256, desired_sha256=excluded.desired_sha256, observed_at=excluded.observed_at, source=excluded.source, last_error=excluded.last_error, verification_json=excluded.verification_json`,
		string(st.ServerID), string(scope.TenantID), boolInt(st.TablePresent), nullString(st.ActualSHA256), nullString(st.DesiredSHA256), nullableTime(st.ObservedAt), st.Source, nullString(st.LastError), verification)
	return store.MapError(err)
}

// --- hopping profiles ---

const hoppingColumns = `id, tenant_id, server_id, instance_id, name, protocol, port_set, port_start, port_end, interval_mode, interval_seconds, min_interval_seconds, max_interval_seconds, enabled, status, version, last_error, applied_at, last_snapshot_id, created_at, updated_at, deleted_at`

func scanHopping(row interface{ Scan(...any) error }) (domain.HoppingProfile, error) {
	var p domain.HoppingProfile
	var interval, minInt, maxInt sql.NullInt64
	var applied, deleted, lastSnapshot sql.NullString
	var enabled int
	var lastErr sql.NullString
	var created, updated string
	if err := row.Scan(&p.ID, &p.TenantID, &p.ServerID, &p.InstanceID, &p.Name, &p.Protocol, &p.PortSet, &p.PortStart, &p.PortEnd, &p.IntervalMode, &interval, &minInt, &maxInt, &enabled, &p.Status, &p.Version, &lastErr, &applied, &lastSnapshot, &created, &updated, &deleted); err != nil {
		return p, store.MapError(err)
	}
	p.LastSnapshotID = lastSnapshot.String
	if interval.Valid {
		v := int(interval.Int64)
		p.IntervalSeconds = &v
	}
	if minInt.Valid {
		v := int(minInt.Int64)
		p.MinIntervalSeconds = &v
	}
	if maxInt.Valid {
		v := int(maxInt.Int64)
		p.MaxIntervalSeconds = &v
	}
	p.Enabled = enabled != 0
	p.LastError = lastErr.String
	var err error
	if p.CreatedAt, err = parseTS(created); err != nil {
		return p, err
	}
	if p.UpdatedAt, err = parseTS(updated); err != nil {
		return p, err
	}
	p.AppliedAt = parseNullableTime(applied)
	p.DeletedAt = parseNullableTime(deleted)
	return p, nil
}

func (r hoppingRepo) Create(ctx context.Context, scope domain.TenantScope, p domain.HoppingProfile) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if p.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "hopping tenant mismatch")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO hopping_profiles
		(id, tenant_id, server_id, instance_id, name, protocol, port_set, port_start, port_end, interval_mode, interval_seconds, min_interval_seconds, max_interval_seconds, enabled, status, version, last_error, applied_at, last_snapshot_id, created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(p.ID), string(scope.TenantID), string(p.ServerID), string(p.InstanceID), p.Name, p.Protocol, p.PortSet, p.PortStart, p.PortEnd, p.IntervalMode,
		nullableInt(p.IntervalSeconds), nullableInt(p.MinIntervalSeconds), nullableInt(p.MaxIntervalSeconds), boolInt(p.Enabled), p.Status, p.Version, nullString(p.LastError), nullableTime(p.AppliedAt), nullString(p.LastSnapshotID), formatTS(p.CreatedAt), formatTS(p.UpdatedAt), nullableTime(p.DeletedAt))
	return store.MapError(err)
}

func (r hoppingRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.HoppingProfile, error) {
	if err := scope.Validate(); err != nil {
		return domain.HoppingProfile{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+hoppingColumns+` FROM hopping_profiles WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanHopping(row)
}

func (r hoppingRepo) List(ctx context.Context, scope domain.TenantScope, instanceID *domain.ID, includeDeleted bool, limit int) ([]domain.HoppingProfile, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit = platformLimit(limit, 100, 500)
	q := `SELECT ` + hoppingColumns + ` FROM hopping_profiles WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if !includeDeleted {
		q += ` AND deleted_at IS NULL`
	}
	if instanceID != nil {
		q += ` AND instance_id=?`
		args = append(args, string(*instanceID))
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := []domain.HoppingProfile{}
	for rows.Next() {
		p, err := scanHopping(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r hoppingRepo) Update(ctx context.Context, scope domain.TenantScope, p domain.HoppingProfile) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE hopping_profiles SET name=?, protocol=?, port_set=?, port_start=?, port_end=?, interval_mode=?, interval_seconds=?, min_interval_seconds=?, max_interval_seconds=?, enabled=?, status=?, version=?, last_error=?, applied_at=?, last_snapshot_id=?, updated_at=?, deleted_at=? WHERE tenant_id=? AND id=?`,
		p.Name, p.Protocol, p.PortSet, p.PortStart, p.PortEnd, p.IntervalMode, nullableInt(p.IntervalSeconds), nullableInt(p.MinIntervalSeconds), nullableInt(p.MaxIntervalSeconds), boolInt(p.Enabled), p.Status, p.Version, nullString(p.LastError), nullableTime(p.AppliedAt), nullString(p.LastSnapshotID), formatTS(p.UpdatedAt), nullableTime(p.DeletedAt), string(scope.TenantID), string(p.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r hoppingRepo) GetActiveForInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) (domain.HoppingProfile, error) {
	if err := scope.Validate(); err != nil {
		return domain.HoppingProfile{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+hoppingColumns+` FROM hopping_profiles WHERE tenant_id=? AND instance_id=? AND enabled=1 AND deleted_at IS NULL ORDER BY updated_at DESC LIMIT 1`, string(scope.TenantID), string(instanceID))
	return scanHopping(row)
}

// --- port inventory ---

const portAllocationColumns = `id, tenant_id, server_id, instance_id, protocol, port_start, port_end, purpose, status, created_at, released_at, last_checked_at, check_status`

func scanPortAllocation(row interface{ Scan(...any) error }) (domain.PortAllocation, error) {
	var p domain.PortAllocation
	var instanceID, released, lastChecked sql.NullString
	var created string
	if err := row.Scan(&p.ID, &p.TenantID, &p.ServerID, &instanceID, &p.Protocol, &p.PortStart, &p.PortEnd, &p.Purpose, &p.Status, &created, &released, &lastChecked, &p.CheckStatus); err != nil {
		return p, store.MapError(err)
	}
	if instanceID.Valid {
		id := domain.ID(instanceID.String)
		p.InstanceID = &id
	}
	var err error
	if p.CreatedAt, err = parseTS(created); err != nil {
		return p, err
	}
	p.ReleasedAt = parseNullableTime(released)
	p.LastCheckedAt = parseNullableTime(lastChecked)
	return p, nil
}

func (r portRepo) ListAllocations(ctx context.Context, scope domain.TenantScope, filter store.PortAllocationFilter) ([]domain.PortAllocation, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit := platformLimit(filter.Limit, 200, 500)
	q := `SELECT ` + portAllocationColumns + ` FROM port_allocations WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.ServerID != nil {
		q += ` AND server_id=?`
		args = append(args, string(*filter.ServerID))
	}
	if filter.InstanceID != nil {
		q += ` AND instance_id=?`
		args = append(args, string(*filter.InstanceID))
	}
	if filter.Protocol != "" {
		q += ` AND protocol=?`
		args = append(args, filter.Protocol)
	}
	if filter.Purpose != "" {
		q += ` AND purpose=?`
		args = append(args, filter.Purpose)
	}
	if filter.Status != "" {
		q += ` AND status=?`
		args = append(args, filter.Status)
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := []domain.PortAllocation{}
	for rows.Next() {
		p, err := scanPortAllocation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r portRepo) GetAllocation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.PortAllocation, error) {
	if err := scope.Validate(); err != nil {
		return domain.PortAllocation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+portAllocationColumns+` FROM port_allocations WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanPortAllocation(row)
}

func (r portRepo) HasOverlap(ctx context.Context, scope domain.TenantScope, serverID domain.ID, protocol string, start, end int, excludeID *domain.ID) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	q := `SELECT COUNT(*) FROM port_allocations WHERE tenant_id=? AND server_id=? AND protocol=? AND status IN ('reserved','active') AND port_start <= ? AND port_end >= ?`
	args := []any{string(scope.TenantID), string(serverID), protocol, end, start}
	if excludeID != nil {
		q += ` AND id <> ?`
		args = append(args, string(*excludeID))
	}
	var n int
	if err := r.s.q().QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return false, store.MapError(err)
	}
	return n > 0, nil
}

func validatePortAllocationInput(scope domain.TenantScope, serverID domain.ID, protocol, purpose string, start, end int) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if err := serverID.Validate("server_id"); err != nil {
		return err
	}
	if protocol != "udp" && protocol != "tcp" {
		return domain.ValidationError("protocol", "must be udp or tcp")
	}
	switch purpose {
	case "core", "hopping", "masquerade", "panel", "adapter":
	default:
		return domain.ValidationError("purpose", "unsupported port purpose")
	}
	return domain.ValidatePortRange("port_range", start, end)
}

func (r portRepo) insertAllocationTx(ctx context.Context, tx *Store, scope domain.TenantScope, serverID domain.ID, instanceID *domain.ID, protocol, purpose string, start, end int, now time.Time) (domain.PortAllocation, error) {
	id, err := tx.nextID()
	if err != nil {
		return domain.PortAllocation{}, err
	}
	_, err = tx.q().ExecContext(ctx, `INSERT INTO port_allocations (id, tenant_id, server_id, instance_id, protocol, port_start, port_end, purpose, status, created_at, released_at, last_checked_at, check_status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, NULL, NULL, 'unknown')`,
		string(id), string(scope.TenantID), string(serverID), nullableIDPtr(instanceID), protocol, start, end, purpose, formatTS(now))
	if err != nil {
		return domain.PortAllocation{}, store.MapError(err)
	}
	return domain.PortAllocation{ID: id, TenantID: scope.TenantID, ServerID: serverID, InstanceID: instanceID, Protocol: protocol, PortStart: start, PortEnd: end, Purpose: purpose, Status: "active", CreatedAt: now, CheckStatus: "unknown"}, nil
}

func (r portRepo) AllocateRange(ctx context.Context, scope domain.TenantScope, serverID domain.ID, instanceID *domain.ID, protocol, purpose string, poolStart, poolEnd, count int, now time.Time) (domain.PortAllocation, error) {
	if err := validatePortAllocationInput(scope, serverID, protocol, purpose, poolStart, poolEnd); err != nil {
		return domain.PortAllocation{}, err
	}
	if count < 1 || count > poolEnd-poolStart+1 || count > 4096 {
		return domain.PortAllocation{}, domain.ValidationError("count", "requested port count is invalid")
	}
	var out domain.PortAllocation
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		rows, err := tx.q().QueryContext(ctx, `SELECT port_start, port_end FROM port_allocations WHERE tenant_id=? AND server_id=? AND protocol=? AND status IN ('reserved','active') ORDER BY port_start ASC`, string(scope.TenantID), string(serverID), protocol)
		if err != nil {
			return store.MapError(err)
		}
		var used [][2]int
		for rows.Next() {
			var a, b int
			if err := rows.Scan(&a, &b); err != nil {
				rows.Close()
				return err
			}
			used = append(used, [2]int{a, b})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		candidate := 0
		for port := poolStart; port+count-1 <= poolEnd; port++ {
			free := true
			for _, rng := range used {
				if port <= rng[1] && port+count-1 >= rng[0] {
					free = false
					port = rng[1]
					break
				}
			}
			if free {
				candidate = port
				break
			}
		}
		if candidate == 0 {
			return domain.ConflictError("no free port range available")
		}
		out, err = r.insertAllocationTx(ctx, tx, scope, serverID, instanceID, protocol, purpose, candidate, candidate+count-1, now)
		return err
	})
	return out, err
}

func (r portRepo) ReserveRange(ctx context.Context, scope domain.TenantScope, serverID domain.ID, instanceID *domain.ID, protocol, purpose string, start, end int, now time.Time) (domain.PortAllocation, error) {
	if err := validatePortAllocationInput(scope, serverID, protocol, purpose, start, end); err != nil {
		return domain.PortAllocation{}, err
	}
	var out domain.PortAllocation
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		var n int
		if err := tx.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM port_allocations WHERE tenant_id=? AND server_id=? AND protocol=? AND status IN ('reserved','active') AND port_start <= ? AND port_end >= ?`, string(scope.TenantID), string(serverID), protocol, end, start).Scan(&n); err != nil {
			return store.MapError(err)
		}
		if n > 0 {
			return domain.ConflictError("port range overlaps an existing allocation")
		}
		var err error
		out, err = r.insertAllocationTx(ctx, tx, scope, serverID, instanceID, protocol, purpose, start, end, now)
		return err
	})
	return out, err
}

func (r portRepo) ReleaseAllocation(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE port_allocations SET status='released', released_at=? WHERE tenant_id=? AND id=? AND status IN ('reserved','active')`, formatTS(now), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r portRepo) ReleaseByInstanceAndPurpose(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, purpose string, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE port_allocations SET status='released', released_at=? WHERE tenant_id=? AND instance_id=? AND purpose=? AND status IN ('reserved','active')`, formatTS(now), string(scope.TenantID), string(instanceID), purpose)
	return store.MapError(err)
}

func (r portRepo) UpdateCheckStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status string, at time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	switch status {
	case "unknown", "available", "unavailable", "unsupported":
	default:
		return domain.ValidationError("check_status", "invalid check status")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE port_allocations SET check_status=?, last_checked_at=? WHERE tenant_id=? AND id=?`, status, formatTS(at), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// M6 adapter-compatible methods delegate to the existing repository.
func (r portRepo) Allocate(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID, purpose string, start, end int, now time.Time) (int, error) {
	return portAllocationRepo{r.s}.Allocate(ctx, scope, serverID, instanceID, purpose, start, end, now)
}

func (r portRepo) Reserve(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID, purpose string, port int, now time.Time) error {
	return portAllocationRepo{r.s}.Reserve(ctx, scope, serverID, instanceID, purpose, port, now)
}

func (r portRepo) ReleaseByInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, now time.Time) error {
	return portAllocationRepo{r.s}.ReleaseByInstance(ctx, scope, instanceID, now)
}
