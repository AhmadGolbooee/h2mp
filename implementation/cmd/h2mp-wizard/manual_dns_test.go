package main

import (
	"bufio"
	"bytes"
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
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/acme"
)

func TestParseWizardDNSMethodFlag(t *testing.T) {
	for _, method := range []string{"cloudflare", "manual", "Manual"} {
		opts, code := parseWizardInstallArgs([]string{"--dns-method", method})
		if code != 0 {
			t.Fatalf("--dns-method %s rejected: code=%d", method, code)
		}
		if opts.DNSMethod != strings.ToLower(method) {
			t.Fatalf("DNSMethod=%q want %q", opts.DNSMethod, strings.ToLower(method))
		}
	}
	if _, code := parseWizardInstallArgs([]string{"--dns-method", "bogus"}); code != 2 {
		t.Fatalf("invalid --dns-method code=%d want 2", code)
	}
	if _, code := parseWizardInstallArgs([]string{"--dns-method"}); code != 2 {
		t.Fatalf("missing --dns-method value code=%d want 2", code)
	}
}

func TestResolveDNSMethodPromptAndInference(t *testing.T) {
	// Explicit flag wins.
	opts := &wizardOptions{DNSMethod: "manual"}
	if got, err := resolveDNSMethod(opts, io.Discard); err != nil || got != "manual" {
		t.Fatalf("explicit method: %q %v", got, err)
	}
	// Backward compatibility: token env/fd implies cloudflare.
	opts = &wizardOptions{CFTokenFD: 3}
	if got, err := resolveDNSMethod(opts, io.Discard); err != nil || got != "cloudflare" {
		t.Fatalf("token inference: %q %v", got, err)
	}
	// Non-interactive without a method/token fails closed.
	opts = &wizardOptions{Yes: true, Stdin: bufio.NewReader(strings.NewReader(""))}
	if _, err := resolveDNSMethod(opts, io.Discard); err == nil || !strings.Contains(err.Error(), "--dns-method") {
		t.Fatalf("non-interactive missing method error=%v", err)
	}
	// Interactive choice 2 selects manual; choice 1 selects cloudflare.
	var out bytes.Buffer
	opts = &wizardOptions{Stdin: bufio.NewReader(strings.NewReader("2\n"))}
	if got, err := resolveDNSMethod(opts, &out); err != nil || got != "manual" {
		t.Fatalf("interactive manual: %q %v out=%s", got, err, out.String())
	}
	if !strings.Contains(out.String(), "Cloudflare API") || !strings.Contains(out.String(), "Manual DNS") {
		t.Fatalf("prompt missing options: %s", out.String())
	}
	opts = &wizardOptions{Stdin: bufio.NewReader(strings.NewReader("1\n"))}
	if got, err := resolveDNSMethod(opts, io.Discard); err != nil || got != "cloudflare" {
		t.Fatalf("interactive cloudflare: %q %v", got, err)
	}
	opts = &wizardOptions{Stdin: bufio.NewReader(strings.NewReader("9\nmanual\n"))}
	if got, err := resolveDNSMethod(opts, io.Discard); err != nil || got != "manual" {
		t.Fatalf("interactive retry: %q %v", got, err)
	}
}

func TestManualAddressRecordsAndPrinting(t *testing.T) {
	standalone := manualAddressRecords("example.com", "panel.example.com", false, "203.0.113.10", "2001:db8::10")
	if len(standalone) != 4 {
		t.Fatalf("standalone records=%+v", standalone)
	}
	var out bytes.Buffer
	printManualDNSRecords(&out, standalone)
	for _, want := range []string{
		"Type: A | Name: example.com | Value: 203.0.113.10",
		"Type: A | Name: panel.example.com | Value: 203.0.113.10",
		"Type: AAAA | Name: example.com | Value: 2001:db8::10",
		"Type: AAAA | Name: panel.example.com | Value: 2001:db8::10",
		"TTL: 300", "Proxy: DNS only", "Purpose:",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("printed records missing %q:\n%s", want, out.String())
		}
	}
	cpOnly := manualAddressRecords("example.com", "panel.example.com", true, "203.0.113.10", "")
	if len(cpOnly) != 1 || cpOnly[0].Name != "panel.example.com" || cpOnly[0].Type != "A" {
		t.Fatalf("panel-only records=%+v", cpOnly)
	}
	legacy := manualAddressRecords("", "panel.example.com", false, "203.0.113.10", "")
	if len(legacy) != 1 || legacy[0].Name != "panel.example.com" {
		t.Fatalf("legacy records=%+v", legacy)
	}
}

func TestVerifyManualDNSRecordsCallsWizardDNSVerify(t *testing.T) {
	var sawBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/wizard/dns-verify" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&sawBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"panel.example.com","type":"A","addresses":["203.0.113.10"],"verified":true}`))
	}))
	defer srv.Close()
	c := newAPIClient(srv.URL, "test-api-key")
	records := manualAddressRecords("", "panel.example.com", false, "203.0.113.10", "")
	var out bytes.Buffer
	if err := verifyManualDNSRecords(c, records, &out); err != nil {
		t.Fatalf("verify manual DNS: %v out=%s", err, out.String())
	}
	if sawBody["hostname"] != "panel.example.com" || sawBody["type"] != "A" || sawBody["content"] != "203.0.113.10" || sawBody["proxied"] != false {
		t.Fatalf("dns-verify request=%+v", sawBody)
	}
	if !strings.Contains(out.String(), "DNS verified: A panel.example.com -> 203.0.113.10") {
		t.Fatalf("verification output=%s", out.String())
	}

	// Propagating failure returns a clear error naming the record.
	oldPerAttempt, oldTotal, oldDelay := manualDNSPerAttemptTimeout, manualDNSTotalTimeout, manualDNSRetryDelay
	manualDNSPerAttemptTimeout = 50 * time.Millisecond
	manualDNSTotalTimeout = 100 * time.Millisecond
	manualDNSRetryDelay = 5 * time.Millisecond
	defer func() {
		manualDNSPerAttemptTimeout, manualDNSTotalTimeout, manualDNSRetryDelay = oldPerAttempt, oldTotal, oldDelay
	}()
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"title":"Validation failed","status":422,"code":"validation_failed","detail":"did not resolve"}`))
	}))
	defer failSrv.Close()
	c = newAPIClient(failSrv.URL, "test-api-key")
	if err := verifyManualDNSRecords(c, records, io.Discard); err == nil || !strings.Contains(err.Error(), "panel.example.com") {
		t.Fatalf("failed propagation error=%v", err)
	}
}

func TestEnsureManualWizardCertificateFlow(t *testing.T) {
	var http01Body map[string]any
	var sawComplete bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/wizard/panel-certificate":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not found","status":404,"code":"not_found","detail":"none"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wizard/panel-certificate":
			_ = json.NewDecoder(r.Body).Decode(&http01Body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"cert-http","name":"wizard-panel-panel.example.com","sans":["panel.example.com"],"not_after":"2027-01-01T00:00:00Z","auto_renew":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wizard/manual-dns-challenge":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"chal-1","hostname":"example.com","name":"wizard-apex-example.com","txt_name":"_acme-challenge.example.com","txt_value":"txt-value-123","expires_at":"2026-12-28T01:00:00Z"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wizard/manual-dns-challenge/chal-1/complete":
			sawComplete = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"cert-dns","name":"wizard-apex-example.com","sans":["example.com"],"not_after":"2027-01-01T00:00:00Z","auto_renew":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := newAPIClient(srv.URL, "test-api-key")

	var out bytes.Buffer
	cert, err := ensureManualWizardCertificate(c, "panel.example.com", "wizard-panel-panel.example.com", "http01", "https://ca.example/directory", "ops@example.com", &out, io.Discard)
	if err != nil || cert.ID != "cert-http" {
		t.Fatalf("http01 ensure: %+v %v", cert, err)
	}
	if http01Body["challenge"] != "http01" || http01Body["name"] != "wizard-panel-panel.example.com" || http01Body["dns_provider_id"] != nil {
		t.Fatalf("http01 request=%+v", http01Body)
	}

	out.Reset()
	cert, err = ensureManualWizardCertificate(c, "example.com", "wizard-apex-example.com", "dns01-manual", "https://ca.example/directory", "ops@example.com", &out, io.Discard)
	if err != nil || cert.ID != "cert-dns" || !sawComplete {
		t.Fatalf("manual dns01 ensure: %+v %v complete=%v", cert, err, sawComplete)
	}
	if !strings.Contains(out.String(), "Type: TXT | Name: _acme-challenge.example.com | Value: txt-value-123") ||
		!strings.Contains(out.String(), "Purpose: ACME DNS-01 challenge for example.com") {
		t.Fatalf("manual DNS-01 output missing TXT instructions: %s", out.String())
	}
}

func TestProvisionNodeApexDNSManualNoCloudflareToken(t *testing.T) {
	oldCheck := nodeAddressRecordCheck
	defer func() { nodeAddressRecordCheck = oldCheck }()
	var checked []acme.AddressRecordType
	nodeAddressRecordCheck = func(ctx context.Context, hostname string, rtype acme.AddressRecordType, content string, requireMatch bool, timeout time.Duration) ([]net.IP, error) {
		checked = append(checked, rtype)
		wantContent := "203.0.113.10"
		if rtype == acme.RecordTypeAAAA {
			wantContent = "2001:db8::10"
		}
		if hostname != "example.com" || content != wantContent || !requireMatch {
			t.Errorf("unexpected verification call host=%s type=%s content=%s match=%v", hostname, rtype, content, requireMatch)
		}
		return []net.IP{net.ParseIP(content)}, nil
	}
	outFile, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.CreateTemp(t.TempDir(), "err")
	if err != nil {
		t.Fatal(err)
	}
	code := provisionNodeApexDNS(nodeDNSOptions{
		apexDomain: "example.com", ipv4: "203.0.113.10", ipv6: "2001:db8::10", dnsMethod: "manual",
	}, outFile, errFile)
	_ = outFile.Close()
	_ = errFile.Close()
	if code != 0 {
		errRaw, _ := os.ReadFile(errFile.Name())
		t.Fatalf("manual node apex DNS code=%d stderr=%s", code, errRaw)
	}
	outRaw, _ := os.ReadFile(outFile.Name())
	outText := string(outRaw)
	for _, want := range []string{
		"DNS method: manual (no Cloudflare account or token required)",
		"Type: A | Name: example.com | Value: 203.0.113.10",
		"Type: AAAA | Name: example.com | Value: 2001:db8::10",
		"DNS A example.com -> 203.0.113.10 [manual, verified, proxied=false]",
	} {
		if !strings.Contains(outText, want) {
			t.Fatalf("manual node output missing %q:\n%s", want, outText)
		}
	}
	if len(checked) != 2 || checked[0] != acme.RecordTypeA || checked[1] != acme.RecordTypeAAAA {
		t.Fatalf("verification calls=%v", checked)
	}

	// Propagation failure must fail closed.
	nodeAddressRecordCheck = func(ctx context.Context, hostname string, rtype acme.AddressRecordType, content string, requireMatch bool, timeout time.Duration) ([]net.IP, error) {
		return nil, os.ErrDeadlineExceeded
	}
	errFile2, _ := os.CreateTemp(t.TempDir(), "err")
	outFile2, _ := os.CreateTemp(t.TempDir(), "out")
	code = provisionNodeApexDNS(nodeDNSOptions{
		apexDomain: "example.com", ipv4: "203.0.113.10", ipv6: "2001:db8::10", dnsMethod: "manual",
	}, outFile2, errFile2)
	_ = outFile2.Close()
	_ = errFile2.Close()
	if code == 0 {
		t.Fatal("manual node DNS should fail when propagation verification fails")
	}
	errRaw, _ := os.ReadFile(errFile2.Name())
	if !strings.Contains(string(errRaw), "was not verified") {
		t.Fatalf("propagation failure message missing: %s", errRaw)
	}
}

func TestEnrollNodeSideAcceptsManualDNSMethodFlag(t *testing.T) {
	code := runWizardEnroll([]string{
		"--node-side", "--bundle", "/nonexistent-bundle", "--public-key", "/nonexistent-key",
		"--apex-domain", "example.com", "--ipv4", "203.0.113.10", "--dns-method", "manual",
	})
	if code == 2 {
		t.Fatal("node-side --dns-method manual was rejected as a usage error")
	}
	if code := runWizardEnroll([]string{
		"--node-side", "--bundle", "/nonexistent-bundle", "--public-key", "/nonexistent-key",
		"--apex-domain", "example.com", "--dns-method", "bogus",
	}); code != 2 {
		t.Fatalf("invalid --dns-method code=%d want 2", code)
	}
}

// ---- wizard-level manual DNS acceptance with a loopback HTTP-01 CA ----

type wizardManualCA struct {
	t      *testing.T
	port   int
	mu     sync.Mutex
	nonce  int
	seq    int
	authzs map[string]*wizardManualAuthz
	certs  map[string][]byte
}

type wizardManualAuthz struct {
	host   string
	token  string
	status string
}

func newWizardManualCA(t *testing.T) (*wizardManualCA, *httptest.Server) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	m := &wizardManualCA{t: t, port: port, authzs: map[string]*wizardManualAuthz{}, certs: map[string][]byte{}}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return m, srv
}

func (m *wizardManualCA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.mu.Lock()
	m.nonce++
	nonce := m.nonce
	m.mu.Unlock()
	w.Header().Set("Replay-Nonce", fmt.Sprintf("wiz-nonce-%d", nonce))
	base := "http://" + r.Host
	path := r.URL.Path
	switch {
	case path == "/directory":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"newNonce": base + "/nonce", "newAccount": base + "/account",
			"newOrder": base + "/order", "revokeCert": base + "/revoke",
		})
	case path == "/nonce":
		w.WriteHeader(http.StatusNoContent)
	case path == "/account":
		w.Header().Set("Location", base+"/account/1")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "contact": []string{"mailto:ops@example.com"}})
	case path == "/order":
		var envelope struct {
			Payload string `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&envelope)
		payload, _ := base64.RawURLEncoding.DecodeString(envelope.Payload)
		var req struct {
			Identifiers []struct {
				Value string `json:"value"`
			} `json:"identifiers"`
		}
		_ = json.Unmarshal(payload, &req)
		m.mu.Lock()
		m.seq++
		orderID := fmt.Sprintf("wo%d", m.seq)
		var authURLs []string
		for i, ident := range req.Identifiers {
			authID := fmt.Sprintf("%s-a%d", orderID, i)
			m.authzs[authID] = &wizardManualAuthz{host: ident.Value, token: fmt.Sprintf("wtok-%s-%d", authID, i+1), status: "pending"}
			authURLs = append(authURLs, base+"/authz/"+authID)
		}
		m.mu.Unlock()
		w.Header().Set("Location", base+"/order/"+orderID)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "pending", "authorizations": authURLs, "finalize": base + "/finalize/" + orderID})
	case strings.HasPrefix(path, "/authz/"):
		id := strings.TrimPrefix(path, "/authz/")
		m.mu.Lock()
		auth := m.authzs[id]
		m.mu.Unlock()
		if auth == nil {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": auth.status, "identifier": map[string]any{"type": "dns", "value": auth.host},
			"challenges": []map[string]any{
				{"type": "http-01", "url": base + "/challenge/" + id + "/http-01", "token": auth.token, "status": auth.status},
				{"type": "dns-01", "url": base + "/challenge/" + id + "/dns-01", "token": auth.token, "status": auth.status},
			},
		})
	case strings.HasPrefix(path, "/challenge/"):
		parts := strings.SplitN(strings.TrimPrefix(path, "/challenge/"), "/", 2)
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		m.mu.Lock()
		auth := m.authzs[parts[0]]
		m.mu.Unlock()
		if auth == nil {
			http.NotFound(w, r)
			return
		}
		if parts[1] == "http-01" {
			resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/.well-known/acme-challenge/%s", m.port, auth.token))
			if err != nil || resp.StatusCode != http.StatusOK {
				m.t.Errorf("wizard mock CA could not fetch HTTP-01 challenge for %s: %v", auth.host, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = resp.Body.Close()
		}
		m.mu.Lock()
		auth.status = "valid"
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"type": parts[1], "url": base + path, "token": auth.token, "status": "valid"})
	case strings.HasPrefix(path, "/finalize/"):
		orderID := strings.TrimPrefix(path, "/finalize/")
		var envelope struct {
			Payload string `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&envelope)
		payload, _ := base64.RawURLEncoding.DecodeString(envelope.Payload)
		var body struct {
			CSR string `json:"csr"`
		}
		_ = json.Unmarshal(payload, &body)
		csrDER, _ := base64.RawURLEncoding.DecodeString(body.CSR)
		csr, err := x509.ParseCertificateRequest(csrDER)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		now := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
		caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		caTmpl := &x509.Certificate{
			SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Wizard Manual CA"},
			NotBefore: now.Add(-time.Hour), NotAfter: now.Add(365 * 24 * time.Hour),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		}
		caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
		caCert, _ := x509.ParseCertificate(caDER)
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
		leafTmpl := &x509.Certificate{
			SerialNumber: serial, Subject: pkix.Name{CommonName: csr.DNSNames[0]}, DNSNames: csr.DNSNames,
			NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(90 * 24 * time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
		m.mu.Lock()
		m.certs[orderID] = append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "certificate": base + "/cert/" + orderID})
	case strings.HasPrefix(path, "/cert/"):
		id := strings.TrimPrefix(path, "/cert/")
		m.mu.Lock()
		cert := append([]byte(nil), m.certs[id]...)
		m.mu.Unlock()
		if len(cert) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write(cert)
	default:
		http.NotFound(w, r)
	}
}

func TestWizardApexManualDNSEndToEnd(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	apex := "manual.localhost.test"
	panelHost := "panel." + apex
	t.Setenv("H2MP_ACME_DNS_FIXTURE", apex+"=203.0.113.10,"+panelHost+"=203.0.113.10")
	ca, caServer := newWizardManualCA(t)
	oldHTTP01Listen := wizardHTTP01Listen
	wizardHTTP01Listen = fmt.Sprintf("127.0.0.1:%d", ca.port)
	defer func() { wizardHTTP01Listen = oldHTTP01Listen }()
	oldProd, oldStaging := leProductionDirectory, leStagingDirectory
	leProductionDirectory = caServer.URL + "/directory"
	leStagingDirectory = caServer.URL + "/directory"
	defer func() { leProductionDirectory, leStagingDirectory = oldProd, oldStaging }()

	panel := newWizardPanel(t)
	c := newAPIClient(panel.ts.URL, "")
	panel.loginOwner(c, "default")
	statePath := filepath.Join(t.TempDir(), "wizard-state.json")
	st, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	opts := &wizardOptions{
		Profile: "standalone", ApexDomain: apex, PanelLabel: "panel", IPv4: "203.0.113.10",
		Email: "ops@example.com", Yes: true, DNSMethod: "manual", StatePath: statePath,
		Stdin: bufio.NewReader(strings.NewReader("")),
	}
	var out, errOut bytes.Buffer
	var host string
	var cert certificateOut
	code := wizardApexDomainProvision(opts, st, c, "manual", &out, &errOut, &host, &cert)
	if code != 0 {
		t.Fatalf("manual apex provisioning code=%d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
	}
	if host != panelHost || cert.ID == "" {
		t.Fatalf("manual provisioning result host=%q cert=%+v", host, cert)
	}
	text := out.String()
	for _, want := range []string{
		"DNS method: manual (no Cloudflare account or token required)",
		"Manual DNS: create these records at your DNS provider:",
		"Type: A | Name: " + apex + " | Value: 203.0.113.10",
		"Type: A | Name: " + panelHost + " | Value: 203.0.113.10",
		"DNS verified: A " + panelHost + " -> 203.0.113.10",
		"issuing certificate for " + panelHost + " via ACME HTTP-01",
		"issuing certificate for " + apex + " via ACME HTTP-01",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("manual provisioning output missing %q:\n%s", want, text)
		}
	}
	if st.ProviderID != "" {
		t.Fatalf("manual DNS must not store a provider id: %q", st.ProviderID)
	}
	providers, listErr := c.listDNSProviders()
	if listErr != nil {
		t.Fatalf("list providers: %v", listErr)
	}
	if len(providers) != 0 {
		t.Fatalf("manual DNS created provider rows: %+v", providers)
	}
	var mapping struct {
		Mapping struct {
			ApexDomain    string  `json:"apex_domain"`
			PanelHostname string  `json:"panel_hostname"`
			DNSProviderID *string `json:"dns_provider_id"`
		} `json:"mapping"`
	}
	if err := c.do(http.MethodGet, "/api/v1/domains/configuration", nil, &mapping); err != nil {
		t.Fatalf("get domain configuration: %v", err)
	}
	if mapping.Mapping.ApexDomain != apex || mapping.Mapping.PanelHostname != panelHost || mapping.Mapping.DNSProviderID != nil {
		t.Fatalf("manual mapping=%+v", mapping.Mapping)
	}
}

func TestWizardApexManualDNSPanelOnlyEndToEnd(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	apex := "cpmanual.localhost.test"
	panelHost := "panel." + apex
	t.Setenv("H2MP_ACME_DNS_FIXTURE", panelHost+"=203.0.113.20")
	ca, caServer := newWizardManualCA(t)
	oldHTTP01Listen := wizardHTTP01Listen
	wizardHTTP01Listen = fmt.Sprintf("127.0.0.1:%d", ca.port)
	defer func() { wizardHTTP01Listen = oldHTTP01Listen }()
	oldProd, oldStaging := leProductionDirectory, leStagingDirectory
	leProductionDirectory = caServer.URL + "/directory"
	leStagingDirectory = caServer.URL + "/directory"
	defer func() { leProductionDirectory, leStagingDirectory = oldProd, oldStaging }()

	panel := newWizardPanel(t)
	c := newAPIClient(panel.ts.URL, "")
	panel.loginOwner(c, "default")
	statePath := filepath.Join(t.TempDir(), "wizard-state.json")
	st, err := loadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	opts := &wizardOptions{
		Profile: "control-plane", ApexDomain: apex, PanelLabel: "panel", IPv4: "203.0.113.20",
		Email: "ops@example.com", Yes: true, DNSMethod: "manual", StatePath: statePath,
		Stdin: bufio.NewReader(strings.NewReader("")),
	}
	var out, errOut bytes.Buffer
	var host string
	var cert certificateOut
	code := wizardApexDomainProvision(opts, st, c, "manual", &out, &errOut, &host, &cert)
	if code != 0 {
		t.Fatalf("panel-only manual apex provisioning code=%d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
	}
	if host != panelHost || cert.ID == "" {
		t.Fatalf("panel-only provisioning result host=%q cert=%+v", host, cert)
	}
	text := out.String()
	for _, want := range []string{
		"Manual DNS: create these records at your DNS provider:",
		"Type: A | Name: " + panelHost + " | Value: 203.0.113.20",
		"issuing certificate for " + panelHost + " via ACME HTTP-01",
		"Manual DNS: create this TXT record for ACME DNS-01 certificate issuance:",
		"Type: TXT | Name: _acme-challenge." + apex,
		"certificate wizard-apex-" + apex + " issued via manual DNS-01",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("panel-only manual output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Type: A | Name: "+apex+" ") {
		t.Fatalf("panel-only mode must not ask for an apex A record:\n%s", text)
	}
	if st.ProviderID != "" {
		t.Fatalf("panel-only manual DNS stored provider id: %q", st.ProviderID)
	}
}
