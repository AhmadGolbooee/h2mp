// Wizard support service (installer campaign). Every method composes
// existing validated services — DNS provider credentials stay decrypted only
// in-process, certificates are issued through the regular ACME pipeline, and
// private key material is handed out only to authorized callers for the
// fixed panel TLS files. Nothing here bypasses tenant authorization.
package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// wizardACMEAccountName is the reserved ACME account name the wizard
// provisions once per tenant.
const wizardACMEAccountName = "wizard"

const wizardPanelCertNamePrefix = "wizard-panel-"

// WizardProviderPreflightInput requests a live credential/permission check.
type WizardProviderPreflightInput struct {
	DNSProviderID domain.ID
	Hostname      string
	Probe         bool
}

// WizardProviderPreflightResult reports the resolved zone and probe outcome.
type WizardProviderPreflightResult struct {
	ZoneID    string `json:"zone_id"`
	ZoneName  string `json:"zone_name"`
	Probed    bool   `json:"probed"`
	CheckedAt string `json:"checked_at"`
}

// WizardAddressRecordInput describes one narrowly scoped address record.
type WizardAddressRecordInput struct {
	DNSProviderID domain.ID
	Hostname      string
	Type          string
	Content       string
	Proxied       bool
	TTL           int
}

// WizardAddressRecordResult is the idempotent upsert outcome.
type WizardAddressRecordResult struct {
	ZoneID        string `json:"zone_id"`
	ZoneName      string `json:"zone_name"`
	RecordID      string `json:"record_id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Content       string `json:"content"`
	Proxied       bool   `json:"proxied"`
	Created       bool   `json:"created"`
	FoundExisting bool   `json:"found_existing"`
	PrunedDupes   int    `json:"pruned_duplicates"`
}

// WizardDNSVerifyInput requests public DNS resolution verification. Proxied
// marks records answered by CDN edge IPs (resolution must succeed but must
// not equal the origin address).
type WizardDNSVerifyInput struct {
	Hostname string
	Type     string
	Content  string
	Proxied  bool
	Timeout  time.Duration
}

// WizardDNSVerifyResult reports the resolved addresses.
type WizardDNSVerifyResult struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Addresses []string `json:"addresses"`
	Verified  bool     `json:"verified"`
}

// WizardPanelCertInput requests issuance of the panel serving certificate.
// DirectoryURL/ContactEmail are only consulted when no ACMEAccountID is given
// and the tenant has no wizard account yet; no CA directory is hardcoded.
type WizardPanelCertInput struct {
	ACMEAccountID domain.ID
	DNSProviderID domain.ID
	Hostname      string
	DirectoryURL  string
	ContactEmail  string
	AutoRenew     bool
	// Name overrides the certificate inventory name (default wizard-panel-<host>).
	Name string
	// Challenge selects "dns01" (default, requires DNSProviderID) or "http01"
	// (no DNS provider required; used with manual DNS).
	Challenge    string
	HTTP01Listen string
}

// WizardTLSMaterial is the serving material for the fixed panel TLS files.
type WizardTLSMaterial struct {
	CertificateID     domain.ID `json:"certificate_id"`
	Name              string    `json:"name"`
	CertPEM           string    `json:"cert_pem"`
	KeyPEM            string    `json:"key_pem"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	NotAfter          string    `json:"not_after"`
	SANs              []string  `json:"sans"`
}

func wizardCloudflareProvider(ctx context.Context, s *Service, scope domain.TenantScope, id domain.ID) (*acme.CloudflareProvider, error) {
	provider, err := s.dnsProviderFor(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	cf, ok := provider.(*acme.CloudflareProvider)
	if !ok {
		return nil, domain.ConflictError("DNS provider does not support address records")
	}
	return cf, nil
}

// WizardProviderPreflight verifies Zone:Read and (optionally, via a
// self-cleaning probe record under _acme-challenge-wizard.<hostname>)
// DNS:Edit for the stored provider credentials. Credentials never leave the
// process; failures name the missing permission.
func (s *Service) WizardProviderPreflight(ctx context.Context, principal *Principal, input WizardProviderPreflightInput) (WizardProviderPreflightResult, error) {
	var result WizardProviderPreflightResult
	if err := s.Authorize(ctx, principal, "dnsprovider:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	host, err := acme.NormalizeHostname(input.Hostname)
	if err != nil {
		return result, domain.ValidationError("hostname", "%v", err)
	}
	cf, err := wizardCloudflareProvider(ctx, s, scope, input.DNSProviderID)
	if err != nil {
		return result, err
	}
	zone, err := cf.PreflightZone(ctx, host, input.Probe)
	if err != nil {
		return result, domain.ValidationError("dns_provider", "%s", redactACMEError(err))
	}
	result = WizardProviderPreflightResult{
		ZoneID: zone.ID, ZoneName: zone.Name, Probed: input.Probe, CheckedAt: s.now().UTC().Format(time.RFC3339),
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "wizard.dns_provider_preflight", ResourceType: "dns_provider", ResourceID: stringPtr(string(input.DNSProviderID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"zone": zone.Name, "probed": input.Probe}),
	})
	return result, nil
}

// WizardAddressRecordUpsert creates or verifies exactly one A/AAAA record for
// the requested hostname. Scope is strictly one zone (resolved from the
// hostname) and one exact record name; conflicting records abort with the
// existing content reported and nothing is modified.
func (s *Service) WizardAddressRecordUpsert(ctx context.Context, principal *Principal, input WizardAddressRecordInput) (WizardAddressRecordResult, error) {
	var result WizardAddressRecordResult
	if err := s.Authorize(ctx, principal, "dnsprovider:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	recordType := acme.AddressRecordType(strings.ToUpper(strings.TrimSpace(input.Type)))
	if recordType != acme.RecordTypeA && recordType != acme.RecordTypeAAAA {
		return result, domain.ValidationError("type", "must be A or AAAA")
	}
	cf, err := wizardCloudflareProvider(ctx, s, scope, input.DNSProviderID)
	if err != nil {
		return result, err
	}
	upsert, err := cf.UpsertAddressRecord(ctx, input.Hostname, recordType, input.Content, input.Proxied, input.TTL)
	if err != nil {
		var conflict *acme.ConflictError
		if errors.As(err, &conflict) {
			// Surface existing contents without exposing anything sensitive and
			// without modifying the conflicting record.
			_, _ = s.AppendAudit(ctx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "wizard.dns_record_conflict", ResourceType: "dns_provider", ResourceID: stringPtr(string(input.DNSProviderID)),
				Outcome: domain.AuditFailure, Metadata: profileAuditMetadata(map[string]any{"name": conflict.Name, "type": string(conflict.Type)}),
			})
			return result, domain.ConflictError(err.Error())
		}
		return result, domain.ValidationError("dns_provider", "%s", redactACMEError(err))
	}
	result = WizardAddressRecordResult{
		ZoneID: upsert.Zone.ID, ZoneName: upsert.Zone.Name, RecordID: upsert.Record.RecordID,
		Name: upsert.Record.Name, Type: string(recordType), Content: upsert.Record.Content, Proxied: upsert.Record.Proxied,
		Created: upsert.Created, FoundExisting: upsert.FoundExisting, PrunedDupes: upsert.PrunedDupes,
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "wizard.dns_record_upserted", ResourceType: "dns_provider", ResourceID: stringPtr(string(input.DNSProviderID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"name": result.Name, "type": result.Type, "proxied": result.Proxied,
			"created": result.Created, "found_existing": result.FoundExisting,
		}),
	})
	return result, nil
}

// WizardDNSVerify polls public resolution until the hostname answers.
func (s *Service) WizardDNSVerify(ctx context.Context, principal *Principal, input WizardDNSVerifyInput) (WizardDNSVerifyResult, error) {
	var result WizardDNSVerifyResult
	if err := s.Authorize(ctx, principal, "dnsprovider:write"); err != nil {
		return result, err
	}
	recordType := acme.AddressRecordType(strings.ToUpper(strings.TrimSpace(input.Type)))
	if recordType != acme.RecordTypeA && recordType != acme.RecordTypeAAAA {
		return result, domain.ValidationError("type", "must be A or AAAA")
	}
	timeout := input.Timeout
	if timeout <= 0 || timeout > 10*time.Minute {
		timeout = 2 * time.Minute
	}
	// Proxied records resolve to edge addresses, so exact content matching is
	// required only for DNS-only records.
	addrs, err := acme.CheckAddressRecordResolution(ctx, input.Hostname, recordType, input.Content, !input.Proxied, timeout)
	if err != nil {
		return result, domain.ValidationError("dns", "%s", err.Error())
	}
	out := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		out = append(out, addr.String())
	}
	result = WizardDNSVerifyResult{Name: strings.ToLower(strings.TrimSpace(input.Hostname)), Type: string(recordType), Addresses: out, Verified: true}
	return result, nil
}

// ensureWizardACMEAccount returns the wizard ACME account, creating it on
// first use with the operator-chosen directory (production or staging) and
// contact email. No directory URL is invented here.
func (s *Service) ensureWizardACMEAccount(ctx context.Context, principal *Principal, scope domain.TenantScope, directoryURL, contactEmail string) (domain.ACMEAccount, error) {
	var existing domain.ACMEAccount
	accounts, err := s.store.ACMEAccounts().List(ctx, scope, 100)
	if err != nil {
		return existing, err
	}
	for _, account := range accounts {
		if account.Name == wizardACMEAccountName {
			if dir := strings.TrimSpace(directoryURL); dir != "" {
				normalized, err := acme.ValidateDirectoryURL(dir)
				if err != nil {
					return existing, domain.ValidationError("directory_url", "%v", err)
				}
				if account.DirectoryURL != normalized {
					return existing, domain.ConflictError("wizard ACME account already exists for a different directory URL")
				}
			}
			// Heal/update the stored contact email when the operator supplies a
			// valid new one (for example after a previous attempt failed on a
			// non-ASCII/invisible-character email address).
			if rawEmail := strings.TrimSpace(contactEmail); rawEmail != "" {
				normalizedEmail, emailErr := acme.ValidateContactEmail(rawEmail)
				if emailErr != nil {
					return existing, domain.ValidationError("contact_email", "%s", emailErr)
				}
				if account.ContactEmail != normalizedEmail {
					account.ContactEmail = normalizedEmail
					account.UpdatedAt = s.now()
					if updateErr := s.store.ACMEAccounts().Update(ctx, scope, account); updateErr != nil {
						return existing, updateErr
					}
				}
			}
			return account, nil
		}
	}
	directoryURL = strings.TrimSpace(directoryURL)
	contactEmail = strings.TrimSpace(contactEmail)
	if directoryURL == "" {
		return existing, domain.ValidationError("directory_url", "an ACME directory URL is required on first wizard use (pick Let's Encrypt production or staging explicitly)")
	}
	if contactEmail == "" {
		return existing, domain.ValidationError("contact_email", "a contact email is required on first wizard use")
	}
	if _, emailErr := acme.ValidateContactEmail(contactEmail); emailErr != nil {
		return existing, domain.ValidationError("contact_email", "%s", emailErr)
	}
	created, err := s.CreateACMEAccount(ctx, principal, ACMEAccountInput{
		Name: wizardACMEAccountName, DirectoryURL: directoryURL, ContactEmail: contactEmail,
	})
	if err != nil {
		return existing, err
	}
	return s.store.ACMEAccounts().Get(ctx, scope, created.ID)
}

// WizardPanelCertificateIssue issues the panel serving certificate via the
// existing DNS-01 pipeline. The panel hostname must be the issued SAN;
// issuance goes through issueACME so renewal, audit and inventory behave
// exactly like operator-issued certificates.
func (s *Service) WizardPanelCertificateIssue(ctx context.Context, principal *Principal, input WizardPanelCertInput) (CertificateView, error) {
	var view CertificateView
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	host, err := acme.NormalizeHostname(input.Hostname)
	if err != nil {
		return view, domain.ValidationError("hostname", "%v", err)
	}
	challenge := strings.ToLower(strings.TrimSpace(input.Challenge))
	if challenge == "" {
		challenge = "dns01"
	}
	if challenge != "dns01" && challenge != "http01" {
		return view, domain.ValidationError("challenge", "must be dns01 or http01")
	}
	var providerPtr *domain.ID
	if challenge == "dns01" {
		if input.DNSProviderID == "" {
			return view, domain.ValidationError("dns_provider_id", "DNS provider is required for the wizard DNS-01 issue")
		}
		providerID := input.DNSProviderID
		providerPtr = &providerID
	}
	var account domain.ACMEAccount
	if input.ACMEAccountID != "" {
		account, err = s.store.ACMEAccounts().Get(ctx, scope, input.ACMEAccountID)
		if err != nil {
			return view, err
		}
	} else {
		if account, err = s.ensureWizardACMEAccount(ctx, principal, scope, input.DirectoryURL, input.ContactEmail); err != nil {
			return view, err
		}
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = wizardPanelCertNamePrefix + host
	}
	if len(name) > 200 || strings.ContainsAny(name, "\x00\r\n") {
		return view, domain.ValidationError("name", "name must be at most 200 safe characters")
	}
	cert, err := s.issueACME(ctx, scope, account, name, []string{host}, input.HTTP01Listen, challenge, providerPtr, input.AutoRenew, nil)
	if err != nil {
		return view, err
	}
	return s.verifyCertificateRow(ctx, scope, cert)
}

// WizardPanelTLSMaterial returns the serving material for one wizard panel
// certificate. The caller must hold certificate:read and certificate:write;
// the certificate must cover the panel hostname and validate as a usable
// bundle. The private key is decrypted only for writing the fixed h2mp-owned
// panel TLS files and the exposure is audited.
func (s *Service) WizardPanelTLSMaterial(ctx context.Context, principal *Principal, certID domain.ID, panelHostname string) (WizardTLSMaterial, error) {
	var out WizardTLSMaterial
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return out, err
	}
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	host, err := acme.NormalizeHostname(panelHostname)
	if err != nil {
		return out, domain.ValidationError("hostname", "%v", err)
	}
	cert, err := s.store.Certificates().Get(ctx, scope, certID)
	if err != nil {
		return out, err
	}
	if cert.TenantID != scope.TenantID {
		return out, domain.NotFoundError("certificate not found")
	}
	covered := false
	for _, san := range cert.SANs {
		if strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(san), "."), host) {
			covered = true
			break
		}
	}
	if !covered {
		return out, domain.ValidationError("certificate", "certificate does not cover the panel hostname %s", host)
	}
	if cert.Status == "invalid" {
		return out, domain.ConflictError("certificate is not usable")
	}
	keyPEM, err := s.DecryptSecret(cert.KeyCiphertext, certificateKeyAAD(scope.TenantID, cert.ID))
	if err != nil {
		return out, domain.ConflictError("certificate key is unavailable")
	}
	if _, err := core.ValidateCertificateBundle(cert.CertPEM, string(keyPEM), cert.FingerprintSHA256, []string{host}, s.now()); err != nil {
		return out, domain.ConflictError(fmt.Sprintf("certificate failed platform validation: %s", safeCoreError(err)))
	}
	out = WizardTLSMaterial{
		CertificateID: cert.ID, Name: cert.Name, CertPEM: cert.CertPEM, KeyPEM: string(keyPEM),
		FingerprintSHA256: cert.FingerprintSHA256, NotAfter: cert.NotAfter.UTC().Format(time.RFC3339), SANs: cert.SANs,
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "wizard.panel_tls_material", ResourceType: "certificate", ResourceID: stringPtr(string(cert.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"hostname": host, "fingerprint": cert.FingerprintSHA256}),
	})
	return out, nil
}

// WizardPanelCertificateForHostname finds the current panel certificate
// covering hostname (longest-valid expiry first).
func (s *Service) WizardPanelCertificateForHostname(ctx context.Context, principal *Principal, hostname string) (CertificateView, error) {
	var view CertificateView
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	host, err := acme.NormalizeHostname(hostname)
	if err != nil {
		return view, domain.ValidationError("hostname", "%v", err)
	}
	certs, err := s.store.Certificates().List(ctx, scope, store.CertificateFilter{Limit: 200})
	if err != nil {
		return view, err
	}
	var best *domain.Certificate
	for i := range certs {
		cert := certs[i]
		if cert.Status != "valid" && cert.Status != "expiring" {
			continue
		}
		covered := false
		for _, san := range cert.SANs {
			if strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(san), "."), host) {
				covered = true
				break
			}
		}
		if !covered {
			continue
		}
		if best == nil || cert.NotAfter.After(best.NotAfter) {
			best = &cert
		}
	}
	if best == nil {
		return view, domain.NotFoundError(fmt.Sprintf("no certificate covering %s", host))
	}
	return s.verifyCertificateRow(ctx, scope, *best)
}

// WizardCertificateExpiryWatch returns certificates expiring within the
// window; used by the wizard post-install report (alerting itself runs
// through the seeded certificate_expiry alert rule).
func (s *Service) WizardCertificateExpiryWatch(ctx context.Context, principal *Principal, within time.Duration) ([]CertificateView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	horizon := s.now().Add(within)
	certs, err := s.store.Certificates().List(ctx, scope, store.CertificateFilter{Limit: 200})
	if err != nil {
		return nil, err
	}
	out := make([]CertificateView, 0, len(certs))
	for _, cert := range certs {
		if cert.Status != "valid" && cert.Status != "expiring" {
			continue
		}
		if cert.NotAfter.After(horizon) {
			continue
		}
		view, err := s.verifyCertificateRow(ctx, scope, cert)
		if err != nil {
			continue
		}
		out = append(out, view)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].NotAfter.Before(out[j].NotAfter) })
	return out, nil
}
