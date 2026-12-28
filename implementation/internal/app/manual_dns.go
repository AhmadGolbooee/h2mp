package app

import (
	"context"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

// EnableExternalHTTP01Challenge switches ACME HTTP-01 issuance to register
// challenge tokens with the in-process token store instead of binding a
// temporary :80 listener. The server's port-80 redirect listener serves the
// tokens; this is used after installation so renewals work while the redirect
// listener owns port 80.
func (s *Service) EnableExternalHTTP01Challenge() {
	s.http01Mu.Lock()
	s.http01External = true
	if s.http01Tokens == nil {
		s.http01Tokens = map[string]string{}
	}
	s.http01Mu.Unlock()
}

func (s *Service) http01ExternalEnabled() bool {
	s.http01Mu.RLock()
	defer s.http01Mu.RUnlock()
	return s.http01External
}

func (s *Service) registerHTTP01Token(token, response string) {
	s.http01Mu.Lock()
	if s.http01Tokens == nil {
		s.http01Tokens = map[string]string{}
	}
	s.http01Tokens[token] = response
	s.http01Mu.Unlock()
}

func (s *Service) clearHTTP01Tokens() {
	s.http01Mu.Lock()
	s.http01Tokens = map[string]string{}
	s.http01Mu.Unlock()
}

// ACMEHTTP01Token returns the key-authorization response for an active
// HTTP-01 challenge token. The server's port-80 listener serves it.
func (s *Service) ACMEHTTP01Token(token string) (string, bool) {
	s.http01Mu.RLock()
	defer s.http01Mu.RUnlock()
	value, ok := s.http01Tokens[token]
	return value, ok
}

type manualDNSState struct {
	tenantID           domain.ID
	accountID          domain.ID
	hostname           string
	name               string
	autoRenew          bool
	propagationTimeout time.Duration
	session            *acme.ManualDNS01Session
	expiresAt          time.Time
}

// WizardManualDNSChallengeInput prepares a manual DNS-01 challenge.
type WizardManualDNSChallengeInput struct {
	Hostname           string
	Name               string
	ACMEAccountID      domain.ID
	DirectoryURL       string
	ContactEmail       string
	AutoRenew          bool
	PropagationTimeout time.Duration
}

// WizardManualDNSChallengeView is the TXT record the operator must create.
type WizardManualDNSChallengeView struct {
	ID        string    `json:"id"`
	Hostname  string    `json:"hostname"`
	Name      string    `json:"name"`
	TXTName   string    `json:"txt_name"`
	TXTValue  string    `json:"txt_value"`
	ExpiresAt time.Time `json:"expires_at"`
}

// WizardManualDNSChallengePrepare creates a pending ACME DNS-01 order and
// returns the TXT record for the operator to create. It stores no plaintext
// credentials; the session lives only in process memory until completed or
// expired.
func (s *Service) WizardManualDNSChallengePrepare(ctx context.Context, principal *Principal, input WizardManualDNSChallengeInput) (WizardManualDNSChallengeView, error) {
	var view WizardManualDNSChallengeView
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
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = "wizard-manual-" + host
	}
	if len(name) > 200 || strings.ContainsAny(name, "\x00\r\n") {
		return view, domain.ValidationError("name", "name must be at most 200 safe characters")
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
	if account.Status != "active" {
		return view, domain.ConflictError("ACME account is not active")
	}
	keyPEM, err := s.DecryptSecret(account.AccountKeyCiphertext, acmeAccountKeyAAD(scope.TenantID, account.ID))
	if err != nil {
		return view, domain.ConflictError("ACME account key is unavailable")
	}
	accountKey, err := acme.ParseAccountKeyPEM(string(keyPEM))
	if err != nil {
		return view, domain.ConflictError("ACME account key is invalid")
	}
	prepCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	session, records, err := acme.PrepareManualDNS01(prepCtx, accountKey, account.DirectoryURL, account.ContactEmail, []string{host})
	if err != nil {
		return view, domain.ValidationError("acme", "%s", redactACMEError(err))
	}
	if len(records) != 1 {
		return view, domain.NewError(domain.ProblemInternalError, "manual DNS challenge did not return exactly one TXT record")
	}
	id, err := s.nextID()
	if err != nil {
		return view, err
	}
	propagation := input.PropagationTimeout
	if propagation <= 0 || propagation > 10*time.Minute {
		propagation = 5 * time.Minute
	}
	now := s.now().UTC()
	expires := now.Add(15 * time.Minute)
	s.manualDNSMu.Lock()
	if s.manualDNS == nil {
		s.manualDNS = map[string]*manualDNSState{}
	}
	for key, st := range s.manualDNS {
		if !st.expiresAt.After(now) {
			delete(s.manualDNS, key)
		}
	}
	s.manualDNS[string(id)] = &manualDNSState{
		tenantID: scope.TenantID, accountID: account.ID, hostname: host, name: name,
		autoRenew: input.AutoRenew, propagationTimeout: propagation,
		session: session, expiresAt: expires,
	}
	s.manualDNSMu.Unlock()
	return WizardManualDNSChallengeView{
		ID: string(id), Hostname: host, Name: name,
		TXTName: records[0].FQDN, TXTValue: records[0].Value, ExpiresAt: expires,
	}, nil
}

// WizardManualDNSChallengeComplete validates that the manually-created TXT
// record has propagated, answers the ACME challenge, stores the issued
// certificate in inventory and returns it.
func (s *Service) WizardManualDNSChallengeComplete(ctx context.Context, principal *Principal, challengeID string) (CertificateView, error) {
	var view CertificateView
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	now := s.now().UTC()
	s.manualDNSMu.Lock()
	st := s.manualDNS[challengeID]
	if st != nil && (!st.expiresAt.After(now) || st.tenantID != scope.TenantID) {
		delete(s.manualDNS, challengeID)
		st = nil
	}
	if st != nil {
		delete(s.manualDNS, challengeID)
	}
	s.manualDNSMu.Unlock()
	if st == nil {
		return view, domain.NotFoundError("manual DNS challenge not found or expired")
	}
	completeCtx, cancel := context.WithTimeout(ctx, st.propagationTimeout+2*time.Minute)
	defer cancel()
	issued, err := st.session.Complete(completeCtx, st.propagationTimeout)
	if err != nil {
		return view, domain.ValidationError("acme", "%s", redactACMEError(err))
	}
	account, err := s.store.ACMEAccounts().Get(ctx, scope, st.accountID)
	if err != nil {
		return view, err
	}
	if _, validateErr := core.ValidateCertificateBundle(issued.CertPEM, issued.KeyPEM, "", []string{st.hostname}, s.now()); validateErr != nil {
		return view, domain.ValidationError("acme", "issued certificate failed platform validation: %s", safeCoreError(validateErr))
	}
	created, err := s.newCertificate(ctx, scope, st.name, "acme", string(domain.CertificateOriginACME), "dns01", issued.CertPEM, issued.KeyPEM, nil)
	if err != nil {
		return view, err
	}
	created.AutoRenew = false
	created.ACMEAccountRef = &account.ID
	// Manual DNS-01 has no automated TXT provider; HTTP-01 is used wherever
	// automated renewal is possible.
	created.DNSProviderRef = nil
	created.RenewalStatus = "none"
	created.LastVerifiedAt = &now
	created.UpdatedAt = now
	if err := s.store.Certificates().Update(ctx, scope, created); err != nil {
		return view, err
	}
	account.LastUsedAt = &now
	account.UpdatedAt = now
	_ = s.store.ACMEAccounts().Update(ctx, scope, account)
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.acme.issued", ResourceType: "certificate", ResourceID: stringPtr(string(created.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"name": created.Name, "sans": created.SANs, "fingerprint": created.FingerprintSHA256,
			"challenge": "dns01-manual", "account_id": string(account.ID),
		}),
	})
	return s.verifyCertificateRow(ctx, scope, created)
}
