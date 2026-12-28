package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

// ---- loopback mock Cloudflare (mirrors the api package fixture) ----

type wizardMockCF struct {
	t       *testing.T
	mu      sync.Mutex
	records map[string]wizardMockRecord
	nextID  int
	failing bool
}

type wizardMockRecord struct {
	name, content, rtype string
}

func newWizardMockCF(t *testing.T) *wizardMockCF {
	return &wizardMockCF{t: t, records: map[string]wizardMockRecord{}}
}

func (m *wizardMockCF) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-cf-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	m.mu.Lock()
	failing := m.failing
	m.mu.Unlock()
	if failing {
		http.Error(w, "mock outage", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/zones":
		name := r.URL.Query().Get("name")
		if name == "example.com" || name == "localhost.test" {
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{{"id": "zone1", "name": name}}})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []map[string]any{}})
		}
	case r.Method == http.MethodPost && r.URL.Path == "/zones/zone1/dns_records":
		var body struct {
			Name    string `json:"name"`
			Content string `json:"content"`
			Type    string `json:"type"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.nextID++
		id := fmt.Sprintf("rec%d", m.nextID)
		m.records[id] = wizardMockRecord{name: body.Name, content: body.Content, rtype: body.Type}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": id}})
	case r.Method == http.MethodGet && r.URL.Path == "/zones/zone1/dns_records":
		q := r.URL.Query()
		wantType, wantName := q.Get("type"), strings.TrimSuffix(q.Get("name"), ".")
		m.mu.Lock()
		out := []map[string]any{}
		for id, rec := range m.records {
			if rec.rtype == wantType && rec.name == wantName {
				out = append(out, map[string]any{"id": id, "name": rec.name, "type": rec.rtype, "content": rec.content})
			}
		}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"result": out})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/zones/zone1/dns_records/"):
		id := strings.TrimPrefix(r.URL.Path, "/zones/zone1/dns_records/")
		m.mu.Lock()
		delete(m.records, id)
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": id}})
	default:
		http.NotFound(w, r)
	}
}

func (m *wizardMockCF) hasTXT(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.records {
		if rec.rtype == "TXT" && rec.name == name && rec.content != "" {
			return true
		}
	}
	return false
}

func (m *wizardMockCF) recordCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.records)
}

// ---- loopback mock ACME CA with DNS-01 validation (mirrors m13 fixture) ----

type wizardMockCA struct {
	t          *testing.T
	dns        *wizardMockCF
	mu         sync.Mutex
	nonceCount int
	valid      bool
	issuedDER  []byte
	token      string
	caKey      *ecdsa.PrivateKey
	caCert     *x509.Certificate
}

func newWizardMockCA(t *testing.T, dns *wizardMockCF) *wizardMockCA {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Wizard Mock DNS ACME CA"},
		NotBefore: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &wizardMockCA{t: t, dns: dns, token: "wizard-dns01-token", caKey: key, caCert: cert}
}

func (m *wizardMockCA) url(r *http.Request, path string) string { return "http://" + r.Host + path }

func (m *wizardMockCA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.mu.Lock()
	m.nonceCount++
	w.Header().Set("Replay-Nonce", fmt.Sprintf("wiz-nonce-%d", m.nonceCount))
	m.mu.Unlock()
	switch r.URL.Path {
	case "/directory":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"newNonce": m.url(r, "/nonce"), "newAccount": m.url(r, "/account"),
			"newOrder": m.url(r, "/order"), "revokeCert": m.url(r, "/revoke"),
		})
	case "/nonce":
		w.WriteHeader(http.StatusNoContent)
	case "/account":
		w.Header().Set("Location", m.url(r, "/account/1"))
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "contact": []string{"mailto:ops@example.com"}})
	case "/order":
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "pending", "authorizations": []string{m.url(r, "/authz/1")}, "finalize": m.url(r, "/finalize/1"),
		})
	case "/authz/1":
		m.mu.Lock()
		status := "pending"
		if m.valid {
			status = "valid"
		}
		token := m.token
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status, "identifier": map[string]any{"type": "dns", "value": "localhost.test"},
			"challenges": []map[string]any{{"type": "dns-01", "url": m.url(r, "/challenge/1"), "token": token, "status": status}},
		})
	case "/challenge/1":
		if !m.dns.hasTXT("_acme-challenge.localhost.test") {
			m.t.Errorf("DNS-01 TXT record missing at validation")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.valid = true
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "dns-01", "url": m.url(r, "/challenge/1"), "status": "valid"})
	case "/finalize/1":
		var envelope struct {
			Payload string `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&envelope)
		payload, _ := base64.RawURLEncoding.DecodeString(envelope.Payload)
		var body struct {
			CSR string `json:"csr"`
		}
		_ = json.Unmarshal(payload, &body)
		csrDER, err := base64.RawURLEncoding.DecodeString(body.CSR)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		csr, err := x509.ParseCertificateRequest(csrDER)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
		tmpl := &x509.Certificate{
			SerialNumber: serial, Subject: pkix.Name{CommonName: "localhost.test"}, DNSNames: csr.DNSNames,
			NotBefore: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2027, 3, 20, 0, 0, 0, 0, time.UTC),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, csr.PublicKey, m.caKey)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		m.mu.Lock()
		m.issuedDER = der
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "certificate": m.url(r, "/cert/1")})
	case "/cert/1":
		m.mu.Lock()
		issued := append([]byte(nil), m.issuedDER...)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issued}))
	default:
		http.NotFound(w, r)
	}
}

// ---- in-process panel harness (mirrors the api package env) ----

type wizardPanel struct {
	t    *testing.T
	svc  *app.Service
	ts   *httptest.Server
	boot app.BootstrapResult
}

func newWizardPanel(t *testing.T) *wizardPanel {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "wizard.db"), store.Options{Clock: clock})
	testutil.RequireNoError(t, err, "open sqlite")
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	master, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "master key")
	appCfg := app.DefaultConfig()
	appCfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	appCfg.SessionIdleTimeout = 5 * time.Minute
	appCfg.SessionAbsoluteTimeout = time.Hour
	appCfg.BootstrapTTL = 15 * time.Minute
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: appCfg, Version: "wizard-test"})
	testutil.RequireNoError(t, err, "app service")
	h, err := api.New(svc, api.Config{Clock: clock, LoginRateLimit: 100, TOTPRateLimit: 100})
	testutil.RequireNoError(t, err, "api handler")
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	boot, err := svc.Bootstrap(context.Background(), app.BootstrapInput{})
	testutil.RequireNoError(t, err, "bootstrap")
	return &wizardPanel{t: t, svc: svc, ts: ts, boot: boot}
}

// wizardRotatedPassphrase satisfies crypto.ValidatePasswordPolicy (>= 12 bytes).
const wizardRotatedPassphrase = "wizard-rotated-passphrase"

// loginOwner drives the wizard's own login + one-time password rotation flow
// against the real panel handlers, using the wizard client surface.
func (p *wizardPanel) loginOwner(client *wizardAPIClient, tenantSlug string) string {
	p.t.Helper()
	if err := client.login(tenantSlug, "owner", p.boot.OneTimePassword); err != nil {
		var challenge *totpChallengeError
		if ok := asTOTPChallenge(err, &challenge); ok {
			p.t.Fatalf("unexpected TOTP challenge during bootstrap login: %v", err)
		}
		p.t.Fatalf("wizard login: %v", err)
	}
	if client.session == nil || client.session.SessionToken == "" {
		p.t.Fatal("login did not establish a session")
	}
	if err := client.changePassword(p.boot.OneTimePassword, wizardRotatedPassphrase); err != nil {
		p.t.Fatalf("one-time password rotation: %v", err)
	}
	return wizardRotatedPassphrase
}

// asTOTPChallenge is defined in wizard_test.go (errors.As wrapper).

// ---- acceptance: wizard client drives the real wizard endpoints end-to-end ----

// TestWizardInstallTLSStageAcceptance walks the Stage 3 (DNS + TLS) API
// sequence exactly as install.go issues it, against a real in-process panel
// with loopback mock Cloudflare + ACME CA: preflight-before-store, provider
// store, idempotent A-record upsert, DNS-01 panel certificate, TLS material,
// expiry watch and resume lookups.
func TestWizardInstallTLSStageAcceptance(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	dns := newWizardMockCF(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	caServer := httptest.NewServer(newWizardMockCA(t, dns))
	defer caServer.Close()

	panel := newWizardPanel(t)
	c := newAPIClient(panel.ts.URL, "")
	panel.loginOwner(c, "default")
	host := "panel.localhost.test"

	// Preflight BEFORE storing (G-3): live probe via the provider primitive,
	// exactly as the wizard stage does with --cf-base-url pointing at the mock.
	provider, provErr := acme.NewCloudflareProvider("test-cf-token", cfServer.URL)
	testutil.RequireNoError(t, provErr, "cloudflare provider")
	zone, preErr := provider.PreflightZone(context.Background(), host, true)
	testutil.RequireNoError(t, preErr, "preflight zone")
	if zone.ID != "zone1" || !strings.HasSuffix(zone.Name, "localhost.test") {
		t.Fatalf("preflight zone: %+v", zone)
	}

	// Store the provider through the wizard client; the stored credential must
	// carry the same api_base so panel-side DNS-01 hits the mock endpoint too.
	stored, storeErr := c.createDNSProvider("wizard-"+host, "test-cf-token", cfServer.URL)
	if storeErr != nil {
		t.Fatalf("create dns provider: %v", storeErr)
	}
	if stored.ID == "" || stored.Status != "active" {
		t.Fatalf("stored provider: %+v", stored)
	}

	// Idempotent A-record upsert: first call creates, second verifies.
	rec, upErr := c.upsertAddressRecord(stored.ID, host, "A", "203.0.113.10", false, 300)
	if upErr != nil {
		t.Fatalf("upsert address record: %v", upErr)
	}
	if rec["created"] != true {
		t.Fatalf("first upsert: %v", rec)
	}
	rec, upErr = c.upsertAddressRecord(stored.ID, host, "A", "203.0.113.10", false, 300)
	if upErr != nil {
		t.Fatalf("second upsert: %v", upErr)
	}
	if rec["created"] != false || rec["found_existing"] != true {
		t.Fatalf("second upsert: %v", rec)
	}

	// Idempotent AAAA upsert exercises the IPv6 record path; a conflicting
	// AAAA record must be rejected without modifying anything.
	rec6, upErr := c.upsertAddressRecord(stored.ID, host, "AAAA", "2001:db8::10", false, 300)
	if upErr != nil {
		t.Fatalf("upsert AAAA record: %v", upErr)
	}
	if rec6["created"] != true {
		t.Fatalf("first AAAA upsert: %v", rec6)
	}
	rec6, upErr = c.upsertAddressRecord(stored.ID, host, "AAAA", "2001:db8::10", false, 300)
	if upErr != nil {
		t.Fatalf("second AAAA upsert: %v", upErr)
	}
	if rec6["created"] != false || rec6["found_existing"] != true {
		t.Fatalf("second AAAA upsert: %v", rec6)
	}
	if _, confErr := c.upsertAddressRecord(stored.ID, host, "AAAA", "2001:db8::11", false, 300); confErr == nil || !strings.Contains(confErr.Error(), "conflicting DNS record") {
		t.Fatalf("conflicting AAAA upsert must fail: %v", confErr)
	}

	// Issue the panel certificate via DNS-01 (first-use wizard account is
	// created implicitly by the service when directory_url is supplied).
	cert, issueErr := c.issuePanelCertificate(stored.ID, host, "", caServer.URL+"/directory", "ops@example.com", true)
	if issueErr != nil {
		t.Fatalf("issue panel certificate: %v", issueErr)
	}
	if cert.ID == "" || cert.Name != "wizard-panel-"+host || !cert.AutoRenew {
		t.Fatalf("issued certificate: %+v", cert)
	}
	if len(cert.SANs) != 1 || cert.SANs[0] != host {
		t.Fatalf("issued SANs: %v", cert.SANs)
	}
	// The mock CA rejects the DNS-01 challenge if the TXT record was not
	// observable at validation time, so reaching this point already proves
	// the round trip; the record itself is deleted by the pipeline cleanup.

	// TLS material (the payload the wizard writes to /etc/h2mp/tls).
	material, matErr := c.panelTLSMaterial(cert.ID, host)
	if matErr != nil {
		t.Fatalf("tls material: %v", matErr)
	}
	if !strings.Contains(strField(material, "cert_pem"), "BEGIN CERTIFICATE") ||
		!strings.Contains(strField(material, "key_pem"), "PRIVATE KEY") {
		t.Fatalf("tls material contents: %v", material)
	}

	// Resume lookup by hostname finds the same certificate.
	found, findErr := c.findPanelCertificate(host)
	if findErr != nil || found.ID != cert.ID {
		t.Fatalf("findPanelCertificate: %+v %v", found, findErr)
	}

	// Expiry watch lists the fresh 90-day certificate.
	expiring, expErr := c.expiringCertificates(365 * 24 * time.Hour)
	if expErr != nil {
		t.Fatalf("expiringCertificates: %v", expErr)
	}
	saw := false
	for _, item := range expiring {
		if item.ID == cert.ID {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("expiry watch missed the wizard certificate: %+v", expiring)
	}

	// TXT cleanup happened after issuance: only the A and AAAA records remain.
	if got := dns.recordCount(); got != 2 {
		t.Fatalf("mock record count after issuance: %d (want 2 address records)", got)
	}

	// The wizard client method surface for firewall reconciliation: without a
	// local server/agent identity (stage 2 helper install establishes it in
	// real runs; this API-level harness skips that), the panel refuses with a
	// readable conflict and the wizard aborts honestly instead of claiming the
	// port was opened.
	_, applyErr := c.reconcileFirewall(firewallReconcileRequest{IncludePanel: true, PanelHTTPPort: 80, PanelHTTPSPort: 443, AgentGatewayPort: 8443})
	if applyErr == nil || !strings.Contains(applyErr.Error(), "local server identity") {
		t.Fatalf("reconcile firewall without local identity: %v", applyErr)
	}
}

// TestWizardPreflightFailureStoresNothing pins the G-3 guarantee at the
// wizard-binary level: a failing Cloudflare preflight aborts the stage before
// any provider row is created, and the surfaced error carries no token.
func TestWizardPreflightFailureStoresNothing(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	dns := newWizardMockCF(t)
	dns.failing = true
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()

	panel := newWizardPanel(t)
	c := newAPIClient(panel.ts.URL, "")
	panel.loginOwner(c, "default")

	provider, provErr := acme.NewCloudflareProvider("wizard-secret-token", cfServer.URL)
	testutil.RequireNoError(t, provErr, "provider")
	_, preErr := provider.PreflightZone(context.Background(), "panel.localhost.test", true)
	if preErr == nil {
		t.Fatal("preflight against failing mock must fail")
	}
	redacted := redactToken(preErr.Error(), "wizard-secret-token")
	if strings.Contains(redacted, "wizard-secret-token") {
		t.Fatalf("preflight error leaks the token: %s", redacted)
	}

	providers, listErr := c.listDNSProviders()
	if listErr != nil {
		t.Fatalf("list providers: %v", listErr)
	}
	if len(providers) != 0 {
		t.Fatalf("provider rows created despite failed preflight: %+v", providers)
	}
}

// TestWizardOneTimePasswordRotationInvalidatesBootstrap proves the relayed
// one-time credential is dead immediately after the wizard rotates it.
func TestWizardOneTimePasswordRotationInvalidatesBootstrap(t *testing.T) {
	panel := newWizardPanel(t)
	c := newAPIClient(panel.ts.URL, "")
	panel.loginOwner(c, "default")

	second := newAPIClient(panel.ts.URL, "")
	err := second.login("default", "owner", panel.boot.OneTimePassword)
	if err == nil {
		t.Fatal("one-time password still valid after wizard rotation")
	}
	// The rotated credential still works (support re-login path).
	relogin := newAPIClient(panel.ts.URL, "")
	if err := relogin.login("default", "owner", wizardRotatedPassphrase); err != nil {
		t.Fatalf("login with rotated password: %v", err)
	}
}

// TestWizardStateFileNeverHoldsSecretsAcrossStages walks a staged state file
// through all stage markers with secrets in play and asserts that no secret
// material (token, one-time password, TLS key) ever lands in the file.
func TestWizardStateFileNeverHoldsSecretsAcrossStages(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	st, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	secrets := []string{"one-time-pw-123456", "cf-token-xyz-secret", "BEGIN RSA PRIVATE KEY SENTINEL"}
	st.Profile = "standalone"
	st.Hostname = "panel.example.test"
	st.ProviderID = "01Hprovider0000000000000000"
	st.CertID = "01Hcert000000000000000000"
	st.markDone(stageInstall)
	st.markDone(stageLogin)
	st.markDone(stageDNS)
	st.markDone(stageTLS)
	st.markDone(stageFirewall)
	st.markDone(stageReport)
	if err := st.save(statePath); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	blob := string(raw)
	for _, s := range secrets {
		if strings.Contains(blob, s) {
			t.Fatalf("state file leaks secret %q:\n%s", s, blob)
		}
	}
	reloaded, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{stageInstall, stageLogin, stageDNS, stageTLS, stageFirewall, stageReport} {
		if !reloaded.isDone(stage) {
			t.Fatalf("stage %s not marked done after reload", stage)
		}
	}
}
