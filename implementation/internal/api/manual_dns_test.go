package api_test

import (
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
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// manualMockCA is a small RFC 8555 mock CA supporting multi-host HTTP-01 and
// DNS-01 orders for the manual-DNS installer tests. HTTP-01 challenges are
// fetched from the configured loopback listener; DNS-01 challenges are marked
// valid (propagation checking is controlled by H2MP_ACME_SKIP_DNS_PROPAGATION
// or the DNS fixture hook in the acme package).
type manualMockCA struct {
	t    *testing.T
	port int
	now  time.Time

	mu       sync.Mutex
	nonce    int
	orderSeq int
	authzs   map[string]*manualMockAuthz
	orders   map[string]*manualMockOrder
}

type manualMockAuthz struct {
	host   string
	token  string
	status string
}

type manualMockOrder struct {
	hosts []string
	auths []string
	cert  []byte
}

func newManualMockCA(t *testing.T, now time.Time) (*manualMockCA, *httptest.Server) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	m := &manualMockCA{
		t: t, port: port, now: now,
		authzs: map[string]*manualMockAuthz{},
		orders: map[string]*manualMockOrder{},
	}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return m, srv
}

func (m *manualMockCA) nonceHeader(w http.ResponseWriter) {
	m.mu.Lock()
	m.nonce++
	n := fmt.Sprintf("manual-nonce-%d", m.nonce)
	m.mu.Unlock()
	w.Header().Set("Replay-Nonce", n)
}

func (m *manualMockCA) url(r *http.Request, path string) string {
	return "http://" + r.Host + path
}

func (m *manualMockCA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.nonceHeader(w)
	path := r.URL.Path
	switch {
	case path == "/directory":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"newNonce": m.url(r, "/nonce"), "newAccount": m.url(r, "/account"),
			"newOrder": m.url(r, "/order"), "revokeCert": m.url(r, "/revoke"),
		})
	case path == "/nonce":
		w.WriteHeader(http.StatusNoContent)
	case path == "/account":
		w.Header().Set("Location", m.url(r, "/account/1"))
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "contact": []string{"mailto:ops@example.com"}})
	case path == "/order":
		payload := jwsPayload(m.t, r)
		var req struct {
			Identifiers []struct {
				Value string `json:"value"`
			} `json:"identifiers"`
		}
		_ = json.Unmarshal(payload, &req)
		m.mu.Lock()
		m.orderSeq++
		orderID := fmt.Sprintf("o%d", m.orderSeq)
		order := &manualMockOrder{}
		var authzURLs []string
		for i, ident := range req.Identifiers {
			authzID := fmt.Sprintf("%s-a%d", orderID, i)
			authz := &manualMockAuthz{host: ident.Value, token: fmt.Sprintf("tok-%s-%d", authzID, i+1), status: "pending"}
			m.authzs[authzID] = authz
			order.hosts = append(order.hosts, ident.Value)
			order.auths = append(order.auths, authzID)
			authzURLs = append(authzURLs, m.url(r, "/authz/"+authzID))
		}
		m.orders[orderID] = order
		m.mu.Unlock()
		w.Header().Set("Location", m.url(r, "/order/"+orderID))
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "pending", "authorizations": authzURLs, "finalize": m.url(r, "/finalize/"+orderID),
		})
	case strings.HasPrefix(path, "/authz/"):
		authzID := strings.TrimPrefix(path, "/authz/")
		m.mu.Lock()
		authz := m.authzs[authzID]
		m.mu.Unlock()
		if authz == nil {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": authz.status, "identifier": map[string]any{"type": "dns", "value": authz.host},
			"challenges": []map[string]any{
				{"type": "http-01", "url": m.url(r, "/challenge/"+authzID+"/http-01"), "token": authz.token, "status": authz.status},
				{"type": "dns-01", "url": m.url(r, "/challenge/"+authzID+"/dns-01"), "token": authz.token, "status": authz.status},
			},
		})
	case strings.HasPrefix(path, "/challenge/"):
		rest := strings.TrimPrefix(path, "/challenge/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		authzID, ctype := parts[0], parts[1]
		m.mu.Lock()
		authz := m.authzs[authzID]
		m.mu.Unlock()
		if authz == nil {
			http.NotFound(w, r)
			return
		}
		if ctype == "http-01" {
			resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/.well-known/acme-challenge/%s", m.port, authz.token))
			if err != nil || resp.StatusCode != http.StatusOK {
				m.t.Errorf("mock CA could not fetch HTTP-01 challenge for %s: %v", authz.host, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = resp.Body.Close()
		}
		m.mu.Lock()
		authz.status = "valid"
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"type": ctype, "url": m.url(r, path), "token": authz.token, "status": "valid"})
	case strings.HasPrefix(path, "/finalize/"):
		orderID := strings.TrimPrefix(path, "/finalize/")
		payload := jwsPayload(m.t, r)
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
		caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		caTmpl := &x509.Certificate{
			SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Manual DNS Mock CA"},
			NotBefore: m.now.Add(-time.Hour), NotAfter: m.now.Add(365 * 24 * time.Hour),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		}
		caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		caCert, _ := x509.ParseCertificate(caDER)
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
		leafTmpl := &x509.Certificate{
			SerialNumber: serial, Subject: pkix.Name{CommonName: csr.DNSNames[0]}, DNSNames: csr.DNSNames,
			NotBefore: m.now.Add(-24 * time.Hour), NotAfter: m.now.Add(90 * 24 * time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		m.mu.Lock()
		if order := m.orders[orderID]; order != nil {
			order.cert = append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
		}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "certificate": m.url(r, "/cert/"+orderID)})
	case strings.HasPrefix(path, "/cert/"):
		orderID := strings.TrimPrefix(path, "/cert/")
		m.mu.Lock()
		order := m.orders[orderID]
		var cert []byte
		if order != nil {
			cert = append([]byte(nil), order.cert...)
		}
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

func jwsPayload(t *testing.T, r *http.Request) []byte {
	t.Helper()
	var envelope struct {
		Payload string `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode JWS envelope: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(envelope.Payload)
	if err != nil {
		t.Fatalf("decode JWS payload: %v", err)
	}
	return raw
}

func TestManualDNSDomainSetupWithHTTP01AndPropagationCheck(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ca, caServer := newManualMockCA(t, e.clock.Now())
	_ = ca
	apex := "manual.example.test"
	panelHost := "panelmanual." + apex
	listen := fmt.Sprintf("127.0.0.1:%d", ca.port)

	// DNS validation failure: record resolves to the wrong address. No mapping
	// or certificate may be committed.
	t.Setenv("H2MP_ACME_DNS_FIXTURE", apex+"=203.0.113.99,"+panelHost+"=203.0.113.10")
	resp, body := e.request(owner, http.MethodPut, "/api/v1/domains/configuration", map[string]any{
		"apex_domain": apex, "panel_label": "panelmanual", "dns_method": "manual",
		"ipv4": "203.0.113.10", "http01_listen": listen,
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com",
		"auto_renew": true, "verify_dns": true, "dns_timeout": "50ms",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(string(body), "did not resolve as expected") {
		t.Fatalf("expected DNS propagation error, got: %s", body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/domains/configuration", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"configured":false`) {
		t.Fatalf("mapping must not be committed after DNS validation failure: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/certificates", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), `"id"`) {
		t.Fatalf("no certificate should be issued before DNS propagation succeeds: %d %s", resp.StatusCode, body)
	}

	// Correct propagation: manual DNS (no Cloudflare provider) + HTTP-01 certs.
	t.Setenv("H2MP_ACME_DNS_FIXTURE", apex+"=203.0.113.10,"+panelHost+"=203.0.113.10")
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", map[string]any{
		"apex_domain": apex, "panel_label": "panelmanual", "dns_method": "manual",
		"ipv4": "203.0.113.10", "http01_listen": listen,
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com",
		"auto_renew": true, "verify_dns": true, "dns_timeout": "1s",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manual domain setup: %d %s", resp.StatusCode, body)
	}
	var setup struct {
		Mapping struct {
			ApexDomain     string `json:"apex_domain"`
			PanelHostname  string `json:"panel_hostname"`
			DNSProviderID  *string `json:"dns_provider_id"`
			DNSAddresses   []string `json:"dns_addresses"`
		} `json:"mapping"`
		PanelCertificate struct {
			ID    string   `json:"id"`
			SANs  []string `json:"sans"`
			Challenge string `json:"challenge"`
		} `json:"panel_certificate"`
		ApexCertificate struct {
			ID    string   `json:"id"`
			SANs  []string `json:"sans"`
			Challenge string `json:"challenge"`
		} `json:"apex_certificate"`
		DNSRecords []struct {
			Hostname string `json:"hostname"`
			Type     string `json:"type"`
			Content  string `json:"content"`
			Created  bool   `json:"created"`
			Verified bool   `json:"verified"`
		} `json:"dns_records"`
	}
	if err := json.Unmarshal(body, &setup); err != nil {
		t.Fatalf("decode setup: %v body=%s", err, body)
	}
	if setup.Mapping.ApexDomain != apex || setup.Mapping.PanelHostname != panelHost || setup.Mapping.DNSProviderID != nil {
		t.Fatalf("mapping=%+v", setup.Mapping)
	}
	if len(setup.DNSRecords) != 2 {
		t.Fatalf("dns records=%+v", setup.DNSRecords)
	}
	for _, rec := range setup.DNSRecords {
		if rec.Created || !rec.Verified || rec.Content != "203.0.113.10" || (rec.Hostname != apex && rec.Hostname != panelHost) {
			t.Fatalf("manual dns record=%+v", rec)
		}
	}
	if len(setup.PanelCertificate.SANs) != 1 || setup.PanelCertificate.SANs[0] != panelHost ||
		len(setup.ApexCertificate.SANs) != 1 || setup.ApexCertificate.SANs[0] != apex {
		t.Fatalf("cert SANs panel=%v apex=%v", setup.PanelCertificate.SANs, setup.ApexCertificate.SANs)
	}
	// No DNS provider row was created for manual DNS.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/dns-providers", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("manual DNS must not create a provider row: %d %s", resp.StatusCode, body)
	}
	// Manual DNS rejects a provider id and proxied panel.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", map[string]any{
		"apex_domain": apex, "panel_label": "panelmanual", "dns_method": "manual",
		"dns_provider_id": "01H00000000000000000000000", "ipv4": "203.0.113.10",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

func TestManualDNSPanelOnlyReusesManualDNS01ApexCertificate(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ca, caServer := newManualMockCA(t, e.clock.Now())
	apex := "cp.example.test"
	panelHost := "cppanel." + apex
	listen := fmt.Sprintf("127.0.0.1:%d", ca.port)

	// Pre-issue the apex certificate via the manual DNS-01 challenge endpoints
	// (the Control Plane-only path where apex DNS points at a Remote Node).
	resp, body := e.request(owner, http.MethodPost, "/api/v1/wizard/manual-dns-challenge", map[string]any{
		"hostname": apex, "name": "wizard-apex-" + apex, "directory_url": caServer.URL + "/directory",
		"contact_email": "ops@example.com", "propagation_timeout": "30s",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("prepare manual DNS-01: %d %s", resp.StatusCode, body)
	}
	challenge := decodeBody[struct {
		ID       string `json:"id"`
		TXTName  string `json:"txt_name"`
		TXTValue string `json:"txt_value"`
	}](t, body)
	if challenge.ID == "" || challenge.TXTName != "_acme-challenge."+apex || challenge.TXTValue == "" {
		t.Fatalf("manual DNS-01 challenge=%+v", challenge)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/manual-dns-challenge/"+challenge.ID+"/complete", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("complete manual DNS-01: %d %s", resp.StatusCode, body)
	}
	apexCert := decodeBody[struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		SANs      []string `json:"sans"`
		AutoRenew bool     `json:"auto_renew"`
	}](t, body)
	if apexCert.ID == "" || apexCert.Name != "wizard-apex-"+apex || len(apexCert.SANs) != 1 || apexCert.SANs[0] != apex {
		t.Fatalf("manual DNS-01 apex cert=%+v", apexCert)
	}
	// Completing the same challenge twice fails closed.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/manual-dns-challenge/"+challenge.ID+"/complete", map[string]any{}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")

	// Panel-only manual setup reuses the pre-issued apex certificate and issues
	// the panel certificate via HTTP-01 without any Cloudflare provider.
	t.Setenv("H2MP_ACME_DNS_FIXTURE", panelHost+"=203.0.113.20")
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", map[string]any{
		"apex_domain": apex, "panel_label": "cppanel", "dns_method": "manual", "panel_only": true,
		"ipv4": "203.0.113.20", "http01_listen": listen,
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com",
		"auto_renew": true, "verify_dns": true, "dns_timeout": "1s",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("panel-only manual setup: %d %s", resp.StatusCode, body)
	}
	setup := decodeBody[struct {
		PanelCertificate struct {
			ID       string   `json:"id"`
			Challenge string  `json:"challenge"`
			SANs     []string `json:"sans"`
		} `json:"panel_certificate"`
		ApexCertificate struct {
			ID string `json:"id"`
		} `json:"apex_certificate"`
		DNSRecords []struct {
			Hostname string `json:"hostname"`
			Type     string `json:"type"`
		} `json:"dns_records"`
	}](t, body)
	if setup.ApexCertificate.ID != apexCert.ID {
		t.Fatalf("apex certificate was not reused: got %s want %s", setup.ApexCertificate.ID, apexCert.ID)
	}
	if setup.PanelCertificate.ID == "" || len(setup.PanelCertificate.SANs) != 1 || setup.PanelCertificate.SANs[0] != panelHost {
		t.Fatalf("panel certificate=%+v", setup.PanelCertificate)
	}
	if len(setup.DNSRecords) != 1 || setup.DNSRecords[0].Hostname != panelHost {
		t.Fatalf("panel-only DNS records=%+v", setup.DNSRecords)
	}
}

func TestWizardPanelCertificateHTTP01RequiresNoDNSProvider(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ca, caServer := newManualMockCA(t, e.clock.Now())
	listen := fmt.Sprintf("127.0.0.1:%d", ca.port)
	host := "panel.example.test"

	// DNS-01 still requires a DNS provider.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{
		"hostname": host, "challenge": "dns01", "directory_url": caServer.URL + "/directory",
		"contact_email": "ops@example.com", "auto_renew": true,
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(string(body), "dns_provider_id") {
		t.Fatalf("expected dns_provider_id validation error: %s", body)
	}

	// HTTP-01 needs no DNS provider.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{
		"hostname": host, "challenge": "http01", "http01_listen": listen,
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com", "auto_renew": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("http01 panel cert: %d %s", resp.StatusCode, body)
	}
	cert := decodeBody[struct {
		ID   string   `json:"id"`
		Name string   `json:"name"`
		SANs []string `json:"sans"`
	}](t, body)
	if cert.ID == "" || cert.Name != "wizard-panel-"+host || len(cert.SANs) != 1 || cert.SANs[0] != host {
		t.Fatalf("http01 cert=%+v", cert)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/dns-providers", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("http01 must not create a provider row: %d %s", resp.StatusCode, body)
	}
}

func TestWizardACMEAccountContactEmailUpdatedOnResume(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ca, caServer := newManualMockCA(t, e.clock.Now())

	// Non-ASCII contact email (e.g. hidden bidi mark) is rejected at the API.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/acme-accounts", map[string]any{
		"name": "wizard", "directory_url": caServer.URL + "/directory", "contact_email": "bad\u200f@example.com",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(string(body), "ASCII") {
		t.Fatalf("expected ASCII contact validation detail, got: %s", body)
	}

	// Create a valid wizard account, then run manual domain setup with a new
	// contact email: the stored wizard account email must be updated and used.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/acme-accounts", map[string]any{
		"name": "wizard", "directory_url": caServer.URL + "/directory", "contact_email": "old@example.com",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create wizard account: %d %s", resp.StatusCode, body)
	}
	apex := "heal.example.test"
	panelHost := "panelheal." + apex
	t.Setenv("H2MP_ACME_DNS_FIXTURE", apex+"=203.0.113.30,"+panelHost+"=203.0.113.30")
	listen := fmt.Sprintf("127.0.0.1:%d", ca.port)
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", map[string]any{
		"apex_domain": apex, "panel_label": "panelheal", "dns_method": "manual",
		"ipv4": "203.0.113.30", "http01_listen": listen,
		"directory_url": caServer.URL + "/directory", "contact_email": "new@example.com",
		"auto_renew": true, "verify_dns": true, "dns_timeout": "1s",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manual setup with updated contact email: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/acme-accounts", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list acme accounts: %d %s", resp.StatusCode, body)
	}
	var accounts struct {
		Items []struct {
			Name         string `json:"name"`
			ContactEmail string `json:"contact_email"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &accounts); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range accounts.Items {
		if a.Name == "wizard" {
			found = true
			if a.ContactEmail != "new@example.com" {
				t.Fatalf("wizard contact email=%q want new@example.com", a.ContactEmail)
			}
		}
	}
	if !found {
		t.Fatalf("wizard account missing: %s", body)
	}
}
