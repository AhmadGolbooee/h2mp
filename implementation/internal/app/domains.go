package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

const (
	panelCertNamePrefix = "wizard-panel-"
	apexCertNamePrefix  = "wizard-apex-"
)

// DomainSetupInput requests automated DNS + TLS provisioning of the separated
// apex (Hysteria2) domain and random 5-character panel hostname.
type DomainSetupInput struct {
	ApexDomain    string
	PanelLabel    string
	PanelHostname string
	Regenerate    bool
	// DNSMethod is "cloudflare" (provider-managed records + DNS-01) or
	// "manual" (operator-created records + HTTP-01 certificates). Empty
	// defaults to cloudflare when DNSProviderID is set (backward compatible).
	DNSMethod     string
	DNSProviderID domain.ID
	HTTP01Listen  string
	IPv4          string
	IPv6          string
	PanelProxied  bool
	// PanelOnly indicates a Control Plane-only installation: only panel
	// A/AAAA records are managed here; apex/Hysteria2 records are created by
	// the Remote Node installer pointing at the responsible node.
	PanelOnly     bool
	ACMEAccountID domain.ID
	DirectoryURL  string
	ContactEmail  string
	AutoRenew     bool
	VerifyDNS     bool
	DNSTimeout    time.Duration
}

// DomainDNSRecordResult summarizes one idempotent DNS record operation.
type DomainDNSRecordResult struct {
	Hostname string `json:"hostname"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	Proxied  bool   `json:"proxied"`
	Created  bool   `json:"created"`
	Existing bool   `json:"existing"`
	Purpose  string `json:"purpose"`
	Verified bool   `json:"verified"`
}

// DomainInstanceMigration describes an existing Hysteria instance whose
// validated config revision was migrated to the apex domain SAN/certificate.
type DomainInstanceMigration struct {
	InstanceID         string `json:"instance_id"`
	InstanceName       string `json:"instance_name"`
	Generation         int64  `json:"generation"`
	PreviousGeneration int64  `json:"previous_generation,omitempty"`
	Applied            bool   `json:"applied"`
	OperationID        string `json:"operation_id,omitempty"`
	ApplyError         string `json:"apply_error,omitempty"`
}

// DomainSetupResult is the non-secret outcome of domain provisioning.
type DomainSetupResult struct {
	Mapping            domain.TenantDomainMapping `json:"mapping"`
	PanelCertificate   CertificateView            `json:"panel_certificate"`
	ApexCertificate    CertificateView            `json:"apex_certificate"`
	DNSRecords         []DomainDNSRecordResult    `json:"dns_records"`
	InstanceMigrations []DomainInstanceMigration  `json:"instance_migrations"`
}

// DomainConfigurationView is the API-safe domain view with status checks.
type DomainConfigurationView struct {
	Configured    bool                        `json:"configured"`
	Mapping       *domain.TenantDomainMapping `json:"mapping,omitempty"`
	PanelURL      string                      `json:"panel_url,omitempty"`
	ApexDomain    string                      `json:"apex_domain,omitempty"`
	PanelHostname string                      `json:"panel_hostname,omitempty"`
	PanelOnly     bool                        `json:"panel_only,omitempty"`
}

func generatePanelLabel() (string, error) {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	const alnum = "abcdefghijklmnopqrstuvwxyz0123456789"
	var buf [5]byte
	// First character is always a lowercase letter; remaining four are
	// lowercase alphanumeric chosen with rejection sampling.
	for i := range buf {
		alphabet := alnum
		if i == 0 {
			alphabet = letters
		}
		for {
			b := make([]byte, 1)
			if _, err := rand.Read(b); err != nil {
				return "", domain.NewError(domain.ProblemInternalError, "panel label generation failed")
			}
			// Reject the tail to avoid modulo bias (256 % len(alphabet)).
			limit := byte(256 - (256 % len(alphabet)))
			if b[0] >= limit {
				continue
			}
			buf[i] = alphabet[int(b[0])%len(alphabet)]
			break
		}
	}
	return string(buf[:]), nil
}

func normalizeApexDomain(raw string) (string, error) {
	host, err := acme.NormalizeHostname(raw)
	if err != nil {
		return "", domain.ValidationError("apex_domain", "%v", err)
	}
	if err := domain.ValidateDomainName("apex_domain", host); err != nil {
		return "", err
	}
	return host, nil
}

func parseMappingAddresses(m domain.TenantDomainMapping) (ipv4, ipv6 string) {
	for _, raw := range m.DNSAddresses {
		value := strings.TrimPrefix(raw, "panel:")
		switch {
		case strings.HasPrefix(value, "A:"):
			if ipv4 == "" {
				ipv4 = strings.TrimPrefix(value, "A:")
			}
		case strings.HasPrefix(value, "AAAA:"):
			if ipv6 == "" {
				ipv6 = strings.TrimPrefix(value, "AAAA:")
			}
		}
	}
	return ipv4, ipv6
}

// mappingPanelOnly reports whether the mapping was provisioned for a
// Control Plane-only host (panel address records only; apex records belong to
// the Remote Node). Panel-only entries are stored with a "panel:" prefix so no
// extra schema column is required and legacy mappings stay full-stack.
func mappingPanelOnly(m domain.TenantDomainMapping) bool {
	for _, raw := range m.DNSAddresses {
		if strings.HasPrefix(raw, "panel:") {
			return true
		}
	}
	return false
}

// GetDomainConfiguration returns the current mapping (or configured=false).
func (s *Service) GetDomainConfiguration(ctx context.Context, principal *Principal) (DomainConfigurationView, error) {
	var view DomainConfigurationView
	if err := s.Authorize(ctx, principal, "settings:write"); err != nil {
		if err2 := s.Authorize(ctx, principal, "certificate:read"); err2 != nil {
			if err3 := s.Authorize(ctx, principal, "dnsprovider:write"); err3 != nil {
				return view, err
			}
		}
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	m, err := s.store.DomainMappings().Get(ctx, scope)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return view, nil
		}
		return view, err
	}
	view.Configured = true
	view.Mapping = &m
	view.ApexDomain = m.ApexDomain
	view.PanelHostname = m.PanelHostname
	view.PanelURL = "https://" + m.PanelHostname
	view.PanelOnly = mappingPanelOnly(m)
	return view, nil
}

func (s *Service) reusableDomainCertificate(ctx context.Context, scope domain.TenantScope, host, namePrefix string, now time.Time) (*domain.Certificate, error) {
	certs, err := s.store.Certificates().List(ctx, scope, store.CertificateFilter{Limit: 500})
	if err != nil {
		return nil, err
	}
	var best *domain.Certificate
	for i := range certs {
		c := certs[i]
		if c.Origin != domain.CertificateOriginACME || !strings.HasPrefix(c.Name, namePrefix) {
			continue
		}
		if c.Status != "valid" && c.Status != "expiring" {
			continue
		}
		if !c.NotAfter.After(now.Add(24*time.Hour)) || !certificateCoversHostname(c.SANs, host) {
			continue
		}
		keyPEM, decErr := s.DecryptSecret(c.KeyCiphertext, certificateKeyAAD(scope.TenantID, c.ID))
		if decErr != nil || len(keyPEM) == 0 {
			continue
		}
		if _, valErr := core.ValidateCertificateBundle(c.CertPEM, string(keyPEM), c.FingerprintSHA256, []string{host}, now); valErr != nil {
			continue
		}
		if best == nil || c.NotAfter.After(best.NotAfter) {
			cp := c
			best = &cp
		}
	}
	return best, nil
}

// SetupDomainConfiguration performs idempotent DNS record upserts for both the
// Hysteria2 apex domain and the panel hostname, verifies DNS when requested,
// issues/reuses separate ACME certificates for both hostnames, and atomically
// commits the tenant mapping plus apex SAN/certificate migrations for existing
// Hysteria instances. Any hostname/certificate validation failure leaves the
// previous mapping untouched (fail closed).
func (s *Service) SetupDomainConfiguration(ctx context.Context, principal *Principal, input DomainSetupInput) (DomainSetupResult, error) {
	var result DomainSetupResult
	if err := s.Authorize(ctx, principal, "dnsprovider:write"); err != nil {
		return result, err
	}
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	existing, oldErr := s.store.DomainMappings().Get(ctx, scope)
	hasExisting := oldErr == nil
	if oldErr != nil && !domain.IsCode(oldErr, domain.ProblemNotFound) {
		return result, oldErr
	}
	now := s.now().UTC()

	apexRaw := strings.TrimSpace(input.ApexDomain)
	if apexRaw == "" && hasExisting {
		apexRaw = existing.ApexDomain
	}
	if apexRaw == "" {
		return result, domain.ValidationError("apex_domain", "apex domain is required")
	}
	apex, err := normalizeApexDomain(apexRaw)
	if err != nil {
		return result, err
	}
	providerID := input.DNSProviderID
	dnsMethod := strings.ToLower(strings.TrimSpace(input.DNSMethod))
	if dnsMethod == "" {
		if providerID == "" && hasExisting && existing.DNSProviderID != nil {
			providerID = *existing.DNSProviderID
		}
		if providerID != "" {
			dnsMethod = "cloudflare"
		} else {
			return result, domain.ValidationError("dns_provider_id", "DNS provider is required for domain automation unless dns_method=manual")
		}
	}
	if dnsMethod != "cloudflare" && dnsMethod != "manual" {
		return result, domain.ValidationError("dns_method", "must be cloudflare or manual")
	}
	if dnsMethod == "cloudflare" {
		if providerID == "" && hasExisting && existing.DNSProviderID != nil {
			providerID = *existing.DNSProviderID
		}
		if providerID == "" {
			return result, domain.ValidationError("dns_provider_id", "DNS provider is required for dns_method=cloudflare")
		}
	} else {
		if input.DNSProviderID != "" {
			return result, domain.ValidationError("dns_provider_id", "must not be set when dns_method=manual")
		}
		if input.PanelProxied {
			return result, domain.ValidationError("panel_proxied", "panel_proxied is only supported with Cloudflare DNS automation")
		}
		providerID = ""
	}
	ipv4 := strings.TrimSpace(input.IPv4)
	ipv6 := strings.TrimSpace(input.IPv6)
	if hasExisting {
		oldV4, oldV6 := parseMappingAddresses(existing)
		if ipv4 == "" {
			ipv4 = oldV4
		}
		if ipv6 == "" {
			ipv6 = oldV6
		}
	}
	if ipv4 == "" && ipv6 == "" {
		return result, domain.ValidationError("ipv4", "at least one of ipv4 or ipv6 is required")
	}
	if ipv4 != "" {
		normalized, err := acme.ValidateAddressContent(acme.RecordTypeA, ipv4)
		if err != nil {
			return result, domain.ValidationError("ipv4", "%v", err)
		}
		ipv4 = normalized
	}
	if ipv6 != "" {
		normalized, err := acme.ValidateAddressContent(acme.RecordTypeAAAA, ipv6)
		if err != nil {
			return result, domain.ValidationError("ipv6", "%v", err)
		}
		ipv6 = normalized
	}

	// Confirm the apex is not owned by another tenant mapping.
	if mapped, findErr := s.store.DomainMappings().FindByHostname(ctx, apex); findErr == nil {
		if mapped.TenantID != scope.TenantID {
			return result, domain.ConflictError("apex domain is already assigned to another tenant")
		}
	} else if !domain.IsCode(findErr, domain.ProblemNotFound) {
		return result, findErr
	}

	var cf *acme.CloudflareProvider
	if dnsMethod == "cloudflare" {
		cf, err = wizardCloudflareProvider(ctx, s, scope, providerID)
		if err != nil {
			return result, err
		}
		zone, zoneErr := cf.PreflightZone(ctx, apex, true)
		if zoneErr != nil {
			return result, domain.ValidationError("dns_provider", "%s", redactACMEError(zoneErr))
		}
		_ = zone
	}

	// Resolve manual/regenerated/reused panel label.
	explicitLabel := strings.ToLower(strings.TrimSpace(input.PanelLabel))
	explicitHost := domain.NormalizePanelHostname(input.PanelHostname)
	if explicitLabel != "" && explicitHost != "" {
		return result, domain.ValidationError("panel_label", "provide panel_label or panel_hostname, not both")
	}
	if explicitHost != "" {
		if !strings.HasSuffix(explicitHost, "."+apex) {
			return result, domain.ValidationError("panel_hostname", "panel hostname must be a subdomain of the apex domain")
		}
		label := strings.TrimSuffix(explicitHost, "."+apex)
		explicitLabel = label
	}
	reuseExistingPanel := !input.Regenerate && explicitLabel == "" && hasExisting && existing.ApexDomain == apex
	var panelLabel, panelHost string
	if explicitLabel != "" {
		explicitLabel = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(explicitLabel)), ".")
		if strings.HasSuffix(explicitLabel, "."+apex) {
			explicitLabel = strings.TrimSuffix(explicitLabel, "."+apex)
		}
		if !domain.ValidPanelSubdomain(explicitLabel) {
			return result, domain.ValidationError("panel_label", "must be a valid lowercase panel subdomain under the apex domain (for example panel or panel.eu)")
		}
		panelLabel = explicitLabel
		panelHost = panelLabel + "." + apex
	} else if reuseExistingPanel {
		panelLabel = existing.PanelLabel
		panelHost = existing.PanelHostname
	} else {
		// Cryptographically random 5-char panel label with DB + DNS collision
		// checks. Never reuse a label that already has DNS records or belongs
		// to another tenant.
		chosen := ""
		for attempt := 0; attempt < 16; attempt++ {
			candidate, genErr := generatePanelLabel()
			if genErr != nil {
				return result, genErr
			}
			host := candidate + "." + apex
			if hasExisting && candidate == existing.PanelLabel && existing.ApexDomain == apex {
				continue
			}
			if mapped, findErr := s.store.DomainMappings().FindByHostname(ctx, host); findErr == nil {
				_ = mapped
				continue
			} else if !domain.IsCode(findErr, domain.ProblemNotFound) {
				return result, findErr
			}
			if cf != nil {
				hasRecords, collErr := cf.NameHasRecords(ctx, host)
				if collErr != nil {
					return result, domain.ValidationError("dns", "panel-label collision check failed: %s", redactACMEError(collErr))
				}
				if hasRecords {
					continue
				}
			}
			chosen = candidate
			break
		}
		if chosen == "" {
			return result, domain.ConflictError("could not allocate a collision-free 5-character panel label; retry regeneration")
		}
		panelLabel = chosen
		panelHost = panelLabel + "." + apex
	}
	// Explicit/manual labels and reused labels are also checked against DB
	// mappings and existing DNS records (unless this is an idempotent re-run of
	// the exact current hostname).
	sameExistingHost := hasExisting && existing.ApexDomain == apex && existing.PanelHostname == panelHost
	if !sameExistingHost {
		if mapped, findErr := s.store.DomainMappings().FindByHostname(ctx, panelHost); findErr == nil {
			if mapped.TenantID != scope.TenantID {
				return result, domain.ConflictError("panel hostname is already assigned to another tenant")
			}
		} else if !domain.IsCode(findErr, domain.ProblemNotFound) {
			return result, findErr
		}
		if cf != nil {
			hasRecords, collErr := cf.NameHasRecords(ctx, panelHost)
			if collErr != nil {
				return result, domain.ValidationError("dns", "panel hostname collision check failed: %s", redactACMEError(collErr))
			}
			if hasRecords {
				return result, domain.ConflictError("panel hostname already has DNS records; choose another label or regenerate")
			}
		}
	}

	// Panel-only (Control Plane only) mode manages only panel A/AAAA records;
	// apex/Hysteria2 records belong to the responsible Remote Node and are
	// created by the Remote Node installer. Full/Standalone mode manages both
	// apex and panel records. Apex is always DNS-only because Hysteria2 uses
	// QUIC/UDP; the panel can optionally be CDN-proxied. Every record carries
	// its exact purpose so wizard/API/report output never presents an opaque
	// record list.
	panelOnly := input.PanelOnly || (hasExisting && mappingPanelOnly(existing))
	var records []DomainDNSRecordResult
	upsert := func(host string, rtype acme.AddressRecordType, content string, proxied bool, purpose string) error {
		if cf == nil {
			// Manual DNS: records are created by the operator and verified below.
			records = append(records, DomainDNSRecordResult{
				Hostname: host, Type: string(rtype), Content: content, Proxied: false,
				Created: false, Existing: false, Purpose: purpose,
			})
			return nil
		}
		res, upErr := cf.UpsertAddressRecord(ctx, host, rtype, content, proxied, 300)
		if upErr != nil {
			return domain.ValidationError("dns", "%s", redactACMEError(upErr))
		}
		records = append(records, DomainDNSRecordResult{
			Hostname: host, Type: string(rtype), Content: content, Proxied: proxied,
			Created: res.Created, Existing: res.FoundExisting, Purpose: purpose,
		})
		return nil
	}
	if ipv4 != "" {
		if !panelOnly {
			if err := upsert(apex, acme.RecordTypeA, ipv4, false, "Hysteria2 configuration/apex endpoint (IPv4); used as subscription server address and TLS identity"); err != nil {
				return result, err
			}
		}
		if err := upsert(panelHost, acme.RecordTypeA, ipv4, input.PanelProxied, "Panel HTTPS, subscription delivery and ACME DNS-01 hostname (IPv4)"); err != nil {
			return result, err
		}
	}
	if ipv6 != "" {
		if !panelOnly {
			if err := upsert(apex, acme.RecordTypeAAAA, ipv6, false, "Hysteria2 configuration/apex endpoint (IPv6); used as subscription server address and TLS identity"); err != nil {
				return result, err
			}
		}
		if err := upsert(panelHost, acme.RecordTypeAAAA, ipv6, input.PanelProxied, "Panel HTTPS, subscription delivery and ACME DNS-01 hostname (IPv6)"); err != nil {
			return result, err
		}
	}
	if input.VerifyDNS {
		timeout := input.DNSTimeout
		if timeout <= 0 || timeout > 10*time.Minute {
			timeout = 2 * time.Minute
		}
		for i := range records {
			rec := &records[i]
			if _, verifyErr := acme.CheckAddressRecordResolution(ctx, rec.Hostname, acme.AddressRecordType(rec.Type), rec.Content, !rec.Proxied, timeout); verifyErr != nil {
				return result, domain.ValidationError("dns", "%s %s did not resolve as expected: %v", rec.Type, rec.Hostname, verifyErr)
			}
			rec.Verified = true
		}
	}

	// ACME account for the DNS-01 issuance.
	var account domain.ACMEAccount
	if input.ACMEAccountID != "" {
		account, err = s.store.ACMEAccounts().Get(ctx, scope, input.ACMEAccountID)
		if err != nil {
			return result, err
		}
	} else {
		account, err = s.ensureWizardACMEAccount(ctx, principal, scope, input.DirectoryURL, input.ContactEmail)
		if err != nil {
			return result, err
		}
	}
	if account.Status != "active" {
		return result, domain.ConflictError("ACME account is not active")
	}
	challenge := "dns01"
	var providerRef *domain.ID
	if dnsMethod == "manual" {
		challenge = "http01"
	} else {
		id := providerID
		providerRef = &id
	}
	issueOrReuse := func(host, prefix string) (domain.Certificate, error) {
		if cert, findErr := s.reusableDomainCertificate(ctx, scope, host, prefix, now); findErr == nil && cert != nil {
			return *cert, nil
		}
		return s.issueACME(ctx, scope, account, prefix+host, []string{host}, input.HTTP01Listen, challenge, providerRef, input.AutoRenew, nil)
	}
	panelCert, err := issueOrReuse(panelHost, panelCertNamePrefix)
	if err != nil {
		return result, err
	}
	apexCert, err := issueOrReuse(apex, apexCertNamePrefix)
	if err != nil {
		return result, err
	}
	// Fail closed if either issued/reused certificate does not cover its target
	// hostname or is outside its validity window.
	for _, check := range []struct {
		host string
		cert domain.Certificate
	}{{panelHost, panelCert}, {apex, apexCert}} {
		keyPEM, decErr := s.DecryptSecret(check.cert.KeyCiphertext, certificateKeyAAD(scope.TenantID, check.cert.ID))
		if decErr != nil {
			return result, domain.ConflictError("domain certificate key is unavailable")
		}
		if _, valErr := core.ValidateCertificateBundle(check.cert.CertPEM, string(keyPEM), check.cert.FingerprintSHA256, []string{check.host}, now); valErr != nil {
			return result, domain.ConflictError(fmt.Sprintf("domain certificate for %s failed validation: %s", check.host, safeCoreError(valErr)))
		}
	}

	addresses := make([]string, 0, 2)
	addressPrefix := ""
	if panelOnly {
		addressPrefix = "panel:"
	}
	if ipv4 != "" {
		addresses = append(addresses, addressPrefix+"A:"+ipv4)
	}
	if ipv6 != "" {
		addresses = append(addresses, addressPrefix+"AAAA:"+ipv6)
	}
	panelCertCopy := panelCert.ID
	apexCertCopy := apexCert.ID
	createdAt := now
	if hasExisting {
		createdAt = existing.CreatedAt
	}
	mapping := domain.TenantDomainMapping{
		TenantID: scope.TenantID, ApexDomain: apex, PanelLabel: panelLabel, PanelHostname: panelHost,
		DNSProviderID: providerRef, PanelCertificateID: &panelCertCopy, ApexCertificateID: &apexCertCopy,
		DNSAddresses: addresses, VerifiedAt: &now, CreatedAt: createdAt, UpdatedAt: now, Version: 1,
	}
	if err := mapping.Validate(); err != nil {
		return result, err
	}

	var migrations []DomainInstanceMigration
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.DomainMappings().Upsert(ctx, scope, mapping); err != nil {
			if store.IsUniqueViolation(err) {
				return domain.ConflictError("domain or panel hostname is already assigned")
			}
			return err
		}
		if _, auditErr := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "domain.mapping.updated", ResourceType: "domain_mapping", ResourceID: stringPtr(string(scope.TenantID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"apex_domain": apex, "panel_label": panelLabel, "panel_hostname": panelHost,
				"panel_certificate_id": string(panelCert.ID), "apex_certificate_id": string(apexCert.ID),
				"dns_method": dnsMethod, "dns_provider_id": string(providerID), "regenerated": input.Regenerate,
			}),
		}); auditErr != nil {
			return auditErr
		}
		instances, listErr := tx.Instances().List(ctx, scope, 1000)
		if listErr != nil {
			return listErr
		}
		for _, inst := range instances {
			if inst.Status == domain.InstanceDecommissioned || !inst.Enabled {
				continue
			}
			mig, migErr := s.migrateInstanceConfigToApexTx(ctx, tx, scope, principal, inst, apex, now)
			if migErr != nil {
				return migErr
			}
			if mig != nil {
				migrations = append(migrations, *mig)
			}
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	s.triggerAuthdSync()
	for i := range migrations {
		mig := &migrations[i]
		instID, parseErr := domain.ParseID(mig.InstanceID)
		if parseErr != nil {
			continue
		}
		task, applyErr := s.ApplyInstanceConfig(ctx, principal, instID, mig.Generation, nil)
		if applyErr != nil {
			mig.ApplyError = safeCoreError(applyErr)
		} else {
			mig.Applied = true
			mig.OperationID = string(task.ID)
		}
	}
	m, getErr := s.store.DomainMappings().Get(ctx, scope)
	if getErr == nil {
		result.Mapping = m
	} else {
		result.Mapping = mapping
	}
	result.PanelCertificate, _ = s.verifyCertificateRow(ctx, scope, panelCert)
	result.ApexCertificate, _ = s.verifyCertificateRow(ctx, scope, apexCert)
	result.DNSRecords = records
	result.InstanceMigrations = migrations
	return result, nil
}

// migrateInstanceConfigToApexTx creates a validated revision whose TLS SANs
// are the apex domain and whose certificate is the trusted apex certificate.
func (s *Service) migrateInstanceConfigToApexTx(ctx context.Context, tx store.Store, scope domain.TenantScope, principal *Principal, inst domain.HysteriaInstance, apex string, now time.Time) (*DomainInstanceMigration, error) {
	revs, err := tx.Configurations().ListByInstance(ctx, scope, inst.ID)
	if err != nil {
		return nil, err
	}
	if len(revs) == 0 {
		return nil, nil
	}
	// If the active revision already uses apex SAN and a certificate covering
	// apex, no new revision is needed.
	var latest domain.ServerConfiguration
	latest = revs[0]
	var active *domain.ServerConfiguration
	if inst.ActiveConfigID != nil {
		for i := range revs {
			if revs[i].ID == *inst.ActiveConfigID {
				cp := revs[i]
				active = &cp
				break
			}
		}
	}
	checkDoc := func(cfg domain.ServerConfiguration) (core.ConfigDocument, bool) {
		doc, decErr := s.decryptConfigDocument(ctx, scope, cfg)
		if decErr != nil {
			return core.ConfigDocument{}, false
		}
		hasApexSAN := false
		for _, san := range doc.Input.TLS.SANs {
			if strings.EqualFold(strings.TrimSuffix(san, "."), apex) {
				hasApexSAN = true
				break
			}
		}
		return doc, hasApexSAN && certificateCoversHostname(doc.Certificate.SANs, apex)
	}
	if active != nil {
		if _, ok := checkDoc(*active); ok {
			return nil, nil
		}
	} else if _, ok := checkDoc(latest); ok {
		return nil, nil
	}
	source := latest
	if active != nil {
		source = *active
	}
	doc, err := s.decryptConfigDocument(ctx, scope, source)
	if err != nil {
		return nil, err
	}
	input := doc.Input
	input.TLS.SANs = []string{apex}
	var previous *core.CallbackEndpoint
	if input.Auth.Type == "http" && input.Auth.HTTP != nil && input.Auth.HTTP.URL != "" {
		if ep, parseErr := core.ParseCallbackEndpoint(input.Auth.HTTP.URL, true); parseErr == nil {
			previous = &ep
		}
	}
	input.Auth.HTTP = nil
	prepared, err := s.prepareInstanceConfigTx(ctx, tx, scope, inst.ServerID, inst.ID, input, previous, now)
	if err != nil {
		return nil, err
	}
	certMaterial, _ := s.trustedCertificateMaterialTx(ctx, tx, scope, inst.ID, core.RequiredCertificateSANs(prepared), now)
	newDoc, err := core.GenerateConfigDocumentWithOptions(prepared, inst.Name, now, "", certMaterial)
	if err != nil {
		return nil, domain.ValidationError("config", "could not generate apex-migrated core configuration")
	}
	if !certificateCoversHostname(newDoc.Certificate.SANs, apex) {
		return nil, domain.ConflictError(fmt.Sprintf("no trusted certificate covering apex domain %s is available for instance %s", apex, inst.Name))
	}
	generation := latest.Generation + 1
	configID, err := s.nextID()
	if err != nil {
		return nil, err
	}
	docJSON, _ := json.Marshal(newDoc)
	encrypted, err := s.EncryptSecret(docJSON, instanceConfigAAD(scope.TenantID, inst.ID, generation))
	if err != nil {
		return nil, domain.NewError(domain.ProblemInternalError, "config encryption failed")
	}
	validationJSON, _ := json.Marshal(map[string]any{
		"valid": true, "certificate_fingerprint": newDoc.Certificate.FingerprintSHA256,
		"certificate_serial": newDoc.Certificate.Serial, "certificate_not_after": newDoc.Certificate.NotAfter,
		"apex_domain": apex,
	})
	cfg := domain.ServerConfiguration{
		ID: configID, TenantID: scope.TenantID, InstanceID: inst.ID, Generation: generation,
		Status: domain.ConfigValidated, ConfigDocument: encrypted, ConfigSHA256: newDoc.ConfigSHA256,
		ValidationResult: string(validationJSON), CreatedBy: principalAdministratorID(principal), CreatedAt: now,
	}
	if err := tx.Configurations().Create(ctx, scope, cfg); err != nil {
		return nil, err
	}
	_, _ = s.auditTx(ctx, tx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "domain.instance_apex_migrated", ResourceType: "hysteria_instance", ResourceID: stringPtr(string(inst.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"apex_domain": apex, "generation": generation, "previous_generation": source.Generation,
			"certificate_fingerprint": newDoc.Certificate.FingerprintSHA256,
		}),
	})
	return &DomainInstanceMigration{
		InstanceID: string(inst.ID), InstanceName: inst.Name, Generation: generation,
		PreviousGeneration: source.Generation,
	}, nil
}

// DomainInstanceCheck reports whether an instance's active revision and
// certificate satisfy the configured apex domain.
type DomainInstanceCheck struct {
	InstanceID    string `json:"instance_id"`
	InstanceName  string `json:"instance_name"`
	Generation    int64  `json:"generation,omitempty"`
	HasApexSAN    bool   `json:"has_apex_san"`
	CertificateOK bool   `json:"certificate_ok"`
	Status        string `json:"status"`
	Detail        string `json:"detail,omitempty"`
}

// DomainVerificationView summarizes DNS/TLS/certificate/apex checks. Network
// checks use the host resolver; TLS/redirect live checks are performed by the
// wizard after deployment.
type DomainVerificationView struct {
	Configured          bool                  `json:"configured"`
	ApexDomain          string                `json:"apex_domain,omitempty"`
	PanelHostname       string                `json:"panel_hostname,omitempty"`
	PanelURL            string                `json:"panel_url,omitempty"`
	SubscriptionURLBase string                `json:"subscription_url_base,omitempty"`
	PanelOnly           bool                  `json:"panel_only,omitempty"`
	ApexDNSOK           bool                  `json:"apex_dns_ok"`
	PanelDNSOK          bool                  `json:"panel_dns_ok"`
	ApexAddresses       []string              `json:"apex_addresses"`
	PanelAddresses      []string              `json:"panel_addresses"`
	DNSErrors           []string              `json:"dns_errors"`
	PanelCertificate    CertificateView       `json:"panel_certificate"`
	ApexCertificate     CertificateView       `json:"apex_certificate"`
	CertificateErrors   []string              `json:"certificate_errors"`
	Instances           []DomainInstanceCheck `json:"instances"`
	Valid               bool                  `json:"valid"`
}

// VerifyDomainConfiguration performs structural DNS resolution, certificate
// coverage/validity and instance apex consistency checks.
func (s *Service) VerifyDomainConfiguration(ctx context.Context, principal *Principal) (DomainVerificationView, error) {
	var out DomainVerificationView
	if err := s.Authorize(ctx, principal, "settings:write"); err != nil {
		if err2 := s.Authorize(ctx, principal, "certificate:read"); err2 != nil {
			if err3 := s.Authorize(ctx, principal, "dnsprovider:write"); err3 != nil {
				return out, err
			}
		}
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	m, err := s.store.DomainMappings().Get(ctx, scope)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			out.ApexAddresses = []string{}
			out.PanelAddresses = []string{}
			out.DNSErrors = []string{}
			out.CertificateErrors = []string{}
			out.Instances = []DomainInstanceCheck{}
			return out, nil
		}
		return out, err
	}
	out.Configured = true
	out.ApexDomain = m.ApexDomain
	out.PanelHostname = m.PanelHostname
	out.PanelURL = "https://" + m.PanelHostname
	out.SubscriptionURLBase = "https://" + m.PanelHostname + "/sub/v1/"
	out.PanelOnly = mappingPanelOnly(m)
	out.ApexAddresses = []string{}
	out.PanelAddresses = []string{}
	out.DNSErrors = []string{}
	out.CertificateErrors = []string{}
	out.Instances = []DomainInstanceCheck{}
	lookup := func(host string) ([]string, bool) {
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		addrs, lookupErr := net.DefaultResolver.LookupHost(lookupCtx, host)
		if lookupErr != nil || len(addrs) == 0 {
			out.DNSErrors = append(out.DNSErrors, fmt.Sprintf("%s did not resolve", host))
			return []string{}, false
		}
		return addrs, true
	}
	if !out.PanelOnly {
		out.ApexAddresses, out.ApexDNSOK = lookup(m.ApexDomain)
	}
	out.PanelAddresses, out.PanelDNSOK = lookup(m.PanelHostname)

	checkCert := func(id *domain.ID, host string, view *CertificateView) bool {
		if id == nil {
			out.CertificateErrors = append(out.CertificateErrors, fmt.Sprintf("no certificate is recorded for %s", host))
			return false
		}
		cert, getErr := s.store.Certificates().Get(ctx, scope, *id)
		if getErr != nil {
			out.CertificateErrors = append(out.CertificateErrors, fmt.Sprintf("certificate %s is missing for %s", *id, host))
			return false
		}
		v, verifyErr := s.verifyCertificateRow(ctx, scope, cert)
		if verifyErr != nil {
			out.CertificateErrors = append(out.CertificateErrors, fmt.Sprintf("certificate verification failed for %s", host))
			return false
		}
		*view = v
		if !v.Valid || (v.VerificationStatus != "valid" && v.VerificationStatus != "expiring") {
			out.CertificateErrors = append(out.CertificateErrors, fmt.Sprintf("certificate for %s is %s", host, v.VerificationStatus))
			return false
		}
		if !certificateCoversHostname(v.SANs, host) {
			out.CertificateErrors = append(out.CertificateErrors, fmt.Sprintf("certificate does not cover %s", host))
			return false
		}
		return true
	}
	panelOK := checkCert(m.PanelCertificateID, m.PanelHostname, &out.PanelCertificate)
	apexOK := checkCert(m.ApexCertificateID, m.ApexDomain, &out.ApexCertificate)

	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return out, err
	}
	instancesOK := true
	for _, inst := range instances {
		if inst.Status == domain.InstanceDecommissioned || !inst.Enabled {
			continue
		}
		check := DomainInstanceCheck{InstanceID: string(inst.ID), InstanceName: inst.Name, Status: "fail"}
		var cfg *domain.ServerConfiguration
		if inst.ActiveConfigID != nil {
			if c, getErr := s.store.Configurations().Get(ctx, scope, *inst.ActiveConfigID); getErr == nil {
				cfg = &c
			}
		}
		if cfg == nil {
			revs, listErr := s.store.Configurations().ListByInstance(ctx, scope, inst.ID)
			if listErr == nil && len(revs) > 0 {
				cfg = &revs[0]
			}
		}
		if cfg == nil {
			check.Detail = "instance has no configuration revision"
			out.Instances = append(out.Instances, check)
			instancesOK = false
			continue
		}
		check.Generation = cfg.Generation
		doc, decErr := s.decryptConfigDocument(ctx, scope, *cfg)
		if decErr != nil {
			check.Detail = "active configuration cannot be decrypted"
			out.Instances = append(out.Instances, check)
			instancesOK = false
			continue
		}
		for _, san := range doc.Input.TLS.SANs {
			if strings.EqualFold(strings.TrimSuffix(san, "."), m.ApexDomain) {
				check.HasApexSAN = true
				break
			}
		}
		check.CertificateOK = certificateCoversHostname(doc.Certificate.SANs, m.ApexDomain)
		if check.HasApexSAN && check.CertificateOK {
			check.Status = "pass"
		} else {
			check.Detail = "active revision must use apex SAN and a certificate covering the apex domain; apply the migrated revision"
			instancesOK = false
		}
		out.Instances = append(out.Instances, check)
	}
	out.Valid = out.Configured && (out.PanelOnly || out.ApexDNSOK) && out.PanelDNSOK && panelOK && apexOK && len(out.CertificateErrors) == 0 && instancesOK
	return out, nil
}

// ApexDomainForTenantTx returns the tenant apex domain when configured, or ""
// for legacy installations without a separated mapping.
func apexDomainForTenant(ctx context.Context, st store.Store, scope domain.TenantScope) (string, error) {
	m, err := st.DomainMappings().Get(ctx, scope)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return "", nil
		}
		return "", err
	}
	return m.ApexDomain, nil
}

var _ = errors.Is
