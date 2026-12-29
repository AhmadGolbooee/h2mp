package app

import (
	"context"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

const acmeAccountKeyAADPrefix = "h2mp:acme:account:key:v1:"

// ACMEAccountInput creates a tenant-scoped ACME account.
type ACMEAccountInput struct {
	Name         string
	DirectoryURL string
	ContactEmail string
}

// ACMEAccountView is metadata-only account output (no key/ciphertext).
type ACMEAccountView struct {
	ID           domain.ID  `json:"id"`
	Name         string     `json:"name"`
	DirectoryURL string     `json:"directory_url"`
	ContactEmail string     `json:"contact_email"`
	Status       string     `json:"status"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// ACMEIssueInput requests an HTTP-01 ACME certificate.
type ACMEIssueInput struct {
	Name          string
	AccountID     domain.ID
	Domains       []string
	HTTP01Listen  string
	Challenge     string
	DNSProviderID *domain.ID
	AutoRenew     bool
}

// ACMERenewInput renews an existing ACME certificate.
type ACMERenewInput struct {
	HTTP01Listen   string
	Challenge      string
	DNSProviderID  *domain.ID
	Apply          bool
	IdempotencyKey *string
}

// ACMEIssueResult contains public certificate view and optional apply task.
type ACMEIssueResult struct {
	Certificate CertificateView       `json:"certificate"`
	Operation   *domain.OperationTask `json:"operation,omitempty"`
}

func acmeAccountKeyAAD(tenantID, accountID domain.ID) []byte {
	return []byte(acmeAccountKeyAADPrefix + string(tenantID) + ":" + string(accountID))
}

func acmeAccountView(a domain.ACMEAccount) ACMEAccountView {
	return ACMEAccountView{
		ID: a.ID, Name: a.Name, DirectoryURL: a.DirectoryURL, ContactEmail: a.ContactEmail,
		Status: a.Status, LastUsedAt: a.LastUsedAt, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

// CreateACMEAccount stores a new encrypted ACME account key.
func (s *Service) CreateACMEAccount(ctx context.Context, principal *Principal, input ACMEAccountInput) (ACMEAccountView, error) {
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return ACMEAccountView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return ACMEAccountView{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ACMEAccountView{}, domain.ValidationError("name", "name must be 1-100 safe characters")
	}
	directory, err := acme.ValidateDirectoryURL(input.DirectoryURL)
	if err != nil {
		return ACMEAccountView{}, domain.ValidationError("directory_url", "%s", err.Error())
	}
	email, emailErr := acme.ValidateContactEmail(input.ContactEmail)
	if emailErr != nil {
		return ACMEAccountView{}, domain.ValidationError("contact_email", "%s", emailErr)
	}
	key, err := acme.NewAccountKey()
	if err != nil {
		return ACMEAccountView{}, domain.NewError(domain.ProblemInternalError, "ACME account key generation failed")
	}
	keyPEM, err := acme.AccountKeyPEM(key)
	if err != nil {
		return ACMEAccountView{}, domain.NewError(domain.ProblemInternalError, "ACME account key encoding failed")
	}
	id, err := s.nextID()
	if err != nil {
		return ACMEAccountView{}, err
	}
	ciphertext, err := s.EncryptSecret([]byte(keyPEM), acmeAccountKeyAAD(scope.TenantID, id))
	if err != nil {
		return ACMEAccountView{}, domain.NewError(domain.ProblemInternalError, "ACME account key encryption failed")
	}
	now := s.now()
	account := domain.ACMEAccount{
		ID: id, TenantID: scope.TenantID, Name: name, DirectoryURL: directory, ContactEmail: email,
		AccountKeyCiphertext: ciphertext, Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.ACMEAccounts().Create(ctx, scope, account); err != nil {
		if domain.IsCode(err, domain.ProblemConstraintViolation) || domain.IsCode(err, domain.ProblemConflict) {
			return ACMEAccountView{}, domain.ConflictError("ACME account already exists for this directory and email")
		}
		return ACMEAccountView{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "acme.account.created", ResourceType: "acme_account", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": name, "directory_url": directory, "contact_email": email}),
	})
	return acmeAccountView(account), nil
}

// ListACMEAccounts returns metadata-only accounts.
func (s *Service) ListACMEAccounts(ctx context.Context, principal *Principal, limit int) ([]ACMEAccountView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return nil, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return nil, err
	}
	accounts, err := s.store.ACMEAccounts().List(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	out := make([]ACMEAccountView, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, acmeAccountView(a))
	}
	return out, nil
}

func (s *Service) issueACME(ctx context.Context, scope domain.TenantScope, account domain.ACMEAccount, name string, domains []string, listen, challenge string, dnsProviderID *domain.ID, autoRenew bool, existingID *domain.ID) (domain.Certificate, error) {
	challenge = strings.ToLower(strings.TrimSpace(challenge))
	if challenge == "" {
		challenge = "http01"
	}
	if challenge != "http01" && challenge != "dns01" {
		return domain.Certificate{}, domain.ValidationError("challenge", "must be http01 or dns01")
	}
	if challenge == "dns01" && dnsProviderID == nil {
		return domain.Certificate{}, domain.ValidationError("dns_provider_id", "DNS provider is required for dns01")
	}
	normalized := make([]string, 0, len(domains))
	seen := map[string]bool{}
	for _, raw := range domains {
		d := strings.ToLower(strings.TrimSpace(raw))
		if err := domain.ValidateDomainName("domains", d); err != nil {
			return domain.Certificate{}, err
		}
		if !seen[d] {
			seen[d] = true
			normalized = append(normalized, d)
		}
	}
	if len(normalized) == 0 || len(normalized) > 32 {
		return domain.Certificate{}, domain.ValidationError("domains", "1-32 domains are required")
	}
	if _, contactErr := acme.ValidateContactEmail(account.ContactEmail); contactErr != nil {
		return domain.Certificate{}, domain.ValidationError("contact_email", "%s", contactErr)
	}
	keyPEM, err := s.DecryptSecret(account.AccountKeyCiphertext, acmeAccountKeyAAD(scope.TenantID, account.ID))
	if err != nil {
		return domain.Certificate{}, domain.ConflictError("ACME account key is unavailable")
	}
	accountKey, err := acme.ParseAccountKeyPEM(string(keyPEM))
	if err != nil {
		return domain.Certificate{}, domain.ConflictError("ACME account key is invalid")
	}
	issueCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var issued acme.IssueResult
	if challenge == "dns01" {
		provider, providerErr := s.dnsProviderFor(ctx, scope, *dnsProviderID)
		if providerErr != nil {
			return domain.Certificate{}, providerErr
		}
		issued, err = acme.IssueDNS01(issueCtx, accountKey, acme.DNS01Request{
			DirectoryURL: account.DirectoryURL, Email: account.ContactEmail, Domains: normalized, Provider: provider,
		})
	} else {
		req := acme.IssueRequest{
			DirectoryURL: account.DirectoryURL, Email: account.ContactEmail, Domains: normalized, HTTP01Listen: listen,
		}
		if s.http01ExternalEnabled() {
			req.SetToken = s.registerHTTP01Token
			req.ClearTokens = s.clearHTTP01Tokens
		}
		issued, err = acme.IssueHTTP01(issueCtx, accountKey, req)
	}
	if err != nil {
		return domain.Certificate{}, domain.ValidationError("acme", "%s", redactACMEError(err))
	}
	info, err := core.ValidateCertificateBundle(issued.CertPEM, issued.KeyPEM, "", normalized, s.now())
	if err != nil {
		return domain.Certificate{}, domain.ValidationError("acme", "issued certificate failed platform validation: %s", safeCoreError(err))
	}
	now := s.now()
	if existingID != nil {
		c, err := s.store.Certificates().Get(ctx, scope, *existingID)
		if err != nil {
			return domain.Certificate{}, err
		}
		keyCiphertext, err := s.EncryptSecret([]byte(issued.KeyPEM), certificateKeyAAD(scope.TenantID, c.ID))
		if err != nil {
			return domain.Certificate{}, domain.NewError(domain.ProblemInternalError, "certificate key encryption failed")
		}
		c.Name = strings.TrimSpace(name)
		c.CertPEM = info.CertPEM
		c.KeyCiphertext = keyCiphertext
		c.FingerprintSHA256 = info.FingerprintSHA256
		c.Serial = info.Serial
		c.Subject = info.Subject
		c.Issuer = info.Issuer
		c.SANs = info.SANs
		c.NotBefore = info.NotBefore
		c.NotAfter = info.NotAfter
		c.Status = "valid"
		if info.NotAfter.Sub(now) <= 30*24*time.Hour {
			c.Status = "expiring"
		}
		c.Challenge = challenge
		c.DNSProviderRef = dnsProviderID
		c.KeyAlgorithm = info.KeyAlgorithm
		c.LastRenewError = ""
		c.RenewalStatus = "succeeded"
		c.LastVerifiedAt = &now
		next := info.NotAfter.Add(-30 * 24 * time.Hour)
		if next.Before(now) {
			next = now.Add(24 * time.Hour)
		}
		c.RenewalNextAt = &next
		c.UpdatedAt = now
		if err := s.store.Certificates().Update(ctx, scope, c); err != nil {
			if domain.IsCode(err, domain.ProblemConstraintViolation) || domain.IsCode(err, domain.ProblemConflict) {
				return domain.Certificate{}, domain.ConflictError("renewed certificate fingerprint conflicts with existing inventory")
			}
			return domain.Certificate{}, err
		}
		return c, nil
	}
	// Create new ACME certificate row through the shared validated path.
	existing, createErr := s.newCertificate(ctx, scope, name, "acme", string(domain.CertificateOriginACME), challenge, issued.CertPEM, issued.KeyPEM, nil)
	if createErr != nil {
		return domain.Certificate{}, createErr
	}
	existing.AutoRenew = autoRenew
	existing.ACMEAccountRef = &account.ID
	existing.DNSProviderRef = dnsProviderID
	existing.RenewalStatus = "none"
	next := info.NotAfter.Add(-30 * 24 * time.Hour)
	if next.Before(now) {
		next = now.Add(24 * time.Hour)
	}
	existing.RenewalNextAt = &next
	existing.LastVerifiedAt = &now
	existing.UpdatedAt = now
	if err := s.store.Certificates().Update(ctx, scope, existing); err != nil {
		return domain.Certificate{}, err
	}
	return existing, nil
}

func redactACMEError(err error) string {
	if err == nil {
		return "ACME request failed"
	}
	text := err.Error()
	for _, secretWord := range []string{"token", "secret", "password"} {
		if strings.Contains(strings.ToLower(text), secretWord) {
			return "ACME request failed"
		}
	}
	if len(text) > 240 {
		text = text[:240]
	}
	return text
}

// IssueACMECertificate performs bounded HTTP-01 issuance synchronously and
// persists only encrypted private material.
func (s *Service) IssueACMECertificate(ctx context.Context, principal *Principal, input ACMEIssueInput) (ACMEIssueResult, error) {
	var result ACMEIssueResult
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return result, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return result, err
	}
	account, err := s.store.ACMEAccounts().Get(ctx, scope, input.AccountID)
	if err != nil {
		return result, err
	}
	if account.Status != "active" {
		return result, domain.ConflictError("ACME account is not active")
	}
	name := strings.TrimSpace(input.Name)
	c, err := s.issueACME(ctx, scope, account, name, input.Domains, input.HTTP01Listen, input.Challenge, input.DNSProviderID, input.AutoRenew, nil)
	if err != nil {
		return result, err
	}
	now := s.now()
	account.LastUsedAt = &now
	account.UpdatedAt = now
	_ = s.store.ACMEAccounts().Update(ctx, scope, account)
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.acme.issued", ResourceType: "certificate", ResourceID: stringPtr(string(c.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": c.Name, "sans": c.SANs, "fingerprint": c.FingerprintSHA256, "account_id": string(account.ID)}),
	})
	view, err := s.verifyCertificateRow(ctx, scope, c)
	if err != nil {
		return result, err
	}
	result.Certificate = view
	return result, nil
}

// RenewCertificate renews an ACME certificate in place and optionally applies
// it to its assigned instance via the certificate-only hot-reload path.
func (s *Service) RenewCertificate(ctx context.Context, principal *Principal, id domain.ID, input ACMERenewInput) (ACMEIssueResult, error) {
	var result ACMEIssueResult
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return result, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return result, err
	}
	c, err := s.store.Certificates().Get(ctx, scope, id)
	if err != nil {
		return result, err
	}
	if c.Origin != domain.CertificateOriginACME || c.ACMEAccountRef == nil {
		return result, domain.ConflictError("certificate is not an ACME certificate")
	}
	account, err := s.store.ACMEAccounts().Get(ctx, scope, *c.ACMEAccountRef)
	if err != nil {
		return result, err
	}
	c.RenewalStatus = "pending"
	c.RenewalAttempts++
	c.UpdatedAt = s.now()
	_ = s.store.Certificates().Update(ctx, scope, c)
	challenge := strings.TrimSpace(input.Challenge)
	if challenge == "" {
		challenge = c.Challenge
	}
	providerID := input.DNSProviderID
	if providerID == nil {
		providerID = c.DNSProviderRef
	}
	updated, err := s.issueACME(ctx, scope, account, c.Name, c.SANs, input.HTTP01Listen, challenge, providerID, c.AutoRenew, &id)
	if err != nil {
		c.RenewalStatus = "failed"
		c.LastRenewError = redactACMEError(err)
		c.UpdatedAt = s.now()
		_ = s.store.Certificates().Update(ctx, scope, c)
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "certificate.acme.renewed", ResourceType: "certificate", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditFailure, Metadata: profileAuditMetadata(map[string]any{"error": c.LastRenewError}),
		})
		return result, err
	}
	if syncErr := s.syncPanelTLSFiles(ctx, updated); syncErr != nil {
		updated.RenewalStatus = "failed"
		updated.LastRenewError = safeCoreError(syncErr)
		updated.UpdatedAt = s.now()
		_ = s.store.Certificates().Update(ctx, scope, updated)
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "certificate.panel_tls_sync", ResourceType: "certificate", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditFailure, Metadata: profileAuditMetadata(map[string]any{"error": updated.LastRenewError}),
		})
		return result, domain.NewError(domain.ProblemInternalError, "certificate renewed but panel TLS files could not be refreshed")
	}
	now := s.now()
	account.LastUsedAt = &now
	account.UpdatedAt = now
	_ = s.store.ACMEAccounts().Update(ctx, scope, account)
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.acme.renewed", ResourceType: "certificate", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"fingerprint": updated.FingerprintSHA256, "sans": updated.SANs}),
	})
	view, err := s.verifyCertificateRow(ctx, scope, updated)
	if err != nil {
		return result, err
	}
	result.Certificate = view
	if input.Apply && updated.InstanceID != nil {
		task, applyErr := s.AssignCertificate(ctx, principal, id, *updated.InstanceID, input.IdempotencyKey)
		if applyErr != nil {
			return result, applyErr
		}
		result.Operation = &task
	}
	return result, nil
}

// RenewDueCertificates is called by the scheduled cert_renew job; failures are
// recorded on each certificate without deleting/replacing the working cert.
func (s *Service) RenewDueCertificates(ctx context.Context, tenantID domain.ID, within time.Duration) (int, error) {
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return 0, err
	}
	certs, err := s.store.Certificates().ListRenewalDue(ctx, scope, s.now().Add(within), 20)
	if err != nil {
		return 0, err
	}
	renewed := 0
	for _, c := range certs {
		if c.ACMEAccountRef == nil {
			continue
		}
		account, err := s.store.ACMEAccounts().Get(ctx, scope, *c.ACMEAccountRef)
		if err != nil {
			continue
		}
		c.RenewalStatus = "pending"
		c.RenewalAttempts++
		c.UpdatedAt = s.now()
		_ = s.store.Certificates().Update(ctx, scope, c)
		updated, issueErr := s.issueACME(ctx, scope, account, c.Name, c.SANs, "", c.Challenge, c.DNSProviderRef, c.AutoRenew, &c.ID)
		if issueErr != nil {
			c.RenewalStatus = "failed"
			c.LastRenewError = redactACMEError(issueErr)
			c.UpdatedAt = s.now()
			_ = s.store.Certificates().Update(ctx, scope, c)
			continue
		}
		if syncErr := s.syncPanelTLSFiles(ctx, updated); syncErr != nil {
			updated.RenewalStatus = "failed"
			updated.LastRenewError = safeCoreError(syncErr)
			updated.UpdatedAt = s.now()
			_ = s.store.Certificates().Update(ctx, scope, updated)
			_, _ = s.AppendAudit(ctx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem,
				Action: "certificate.panel_tls_sync", ResourceType: "certificate", ResourceID: stringPtr(string(updated.ID)),
				Outcome: domain.AuditFailure, Metadata: profileAuditMetadata(map[string]any{"error": updated.LastRenewError}),
			})
			continue
		}
		if updated.InstanceID != nil {
			principal := &Principal{
				TenantID: tenantID, ActorType: domain.ActorSystem,
				Permissions: map[string]struct{}{"certificate:write": {}, "instance:config:write": {}, "instance:operate": {}},
			}
			if _, err := s.AssignCertificate(ctx, principal, updated.ID, *updated.InstanceID, nil); err != nil {
				// Renewal succeeded but apply failed; keep new material and record error.
				updated.RenewalStatus = "failed"
				updated.LastRenewError = safeCoreError(err)
				updated.UpdatedAt = s.now()
				_ = s.store.Certificates().Update(ctx, scope, updated)
				continue
			}
		}
		renewed++
	}
	return renewed, nil
}

// ACMEAccountExists helper for list/detail UI; tombstones are not used.
func (s *Service) ACMEAccountsForPrincipal(ctx context.Context, principal *Principal) ([]ACMEAccountView, error) {
	return s.ListACMEAccounts(ctx, principal, 100)
}
