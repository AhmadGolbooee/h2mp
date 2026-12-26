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
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type mockCloudflare struct {
	t       *testing.T
	mu      sync.Mutex
	records map[string]mockCFRecord
	nextID  int
}

type mockCFRecord struct {
	name, content, rtype string
}

func newMockCloudflare(t *testing.T) *mockCloudflare {
	return &mockCloudflare{t: t, records: map[string]mockCFRecord{}}
}

func (m *mockCloudflare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer test-cf-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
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
		m.records[id] = mockCFRecord{name: body.Name, content: body.Content, rtype: body.Type}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"id": id}})
	case r.Method == http.MethodGet && r.URL.Path == "/zones/zone1/dns_records":
		// Filtered list used by the wizard address-record upsert.
		q := r.URL.Query()
		wantType, wantName := q.Get("type"), strings.TrimSuffix(q.Get("name"), ".")
		m.mu.Lock()
		out := []map[string]any{}
		for id, rec := range m.records {
			if (wantType == "" || rec.rtype == wantType) && rec.name == wantName {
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

func (m *mockCloudflare) hasTXT(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.records {
		if rec.rtype == "TXT" && rec.name == name && rec.content != "" {
			return true
		}
	}
	return false
}

type mockDNS01CA struct {
	t             *testing.T
	dns           *mockCloudflare
	mu            sync.Mutex
	nonceCount    int
	valid         bool
	issuedDER     []byte
	token         string
	caKey         *ecdsa.PrivateKey
	caCert        *x509.Certificate
	now           time.Time
	currentDomain string
}

func newMockDNS01CA(t *testing.T, dns *mockCloudflare, now time.Time) *mockDNS01CA {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "M13 Mock DNS ACME CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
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
	return &mockDNS01CA{t: t, dns: dns, token: "m13-dns01-token", caKey: key, caCert: cert, now: now}
}

func (m *mockDNS01CA) url(r *http.Request, path string) string { return "http://" + r.Host + path }

func (m *mockDNS01CA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.mu.Lock()
	m.nonceCount++
	w.Header().Set("Replay-Nonce", fmt.Sprintf("m13-nonce-%d", m.nonceCount))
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
		var envelope struct {
			Payload string `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&envelope)
		payload, _ := base64.RawURLEncoding.DecodeString(envelope.Payload)
		var orderBody struct {
			Identifiers []struct {
				Type  string `json:"type"`
				Value string `json:"value"`
			} `json:"identifiers"`
		}
		_ = json.Unmarshal(payload, &orderBody)
		domain := "localhost.test"
		if len(orderBody.Identifiers) > 0 && orderBody.Identifiers[0].Value != "" {
			domain = orderBody.Identifiers[0].Value
		}
		m.mu.Lock()
		m.currentDomain = domain
		m.valid = false
		m.mu.Unlock()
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
		domain := m.currentDomain
		if domain == "" {
			domain = "localhost.test"
		}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status, "identifier": map[string]any{"type": "dns", "value": domain},
			"challenges": []map[string]any{{"type": "dns-01", "url": m.url(r, "/challenge/1"), "token": token, "status": status}},
		})
	case "/challenge/1":
		m.mu.Lock()
		domain := m.currentDomain
		if domain == "" {
			domain = "localhost.test"
		}
		m.mu.Unlock()
		if !m.dns.hasTXT("_acme-challenge." + domain) {
			m.t.Errorf("DNS-01 TXT record missing at validation for %s", domain)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.valid = true
		token := m.token
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "dns-01", "url": m.url(r, "/challenge/1"), "token": token, "status": "valid"})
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
			NotBefore: m.now.Add(-96 * time.Hour), NotAfter: m.now.Add(90 * 24 * time.Hour),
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

func TestM13ACMEDNS01IssueRenewWithMockProviderAndCleanup(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	dns := newMockCloudflare(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	e := newAPIEnv(t, nil)
	caServer := httptest.NewServer(newMockDNS01CA(t, dns, e.clock.Now()))
	defer caServer.Close()

	owner, _ := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "mock cf", "type": "cloudflare",
		"config":      map[string]any{},
		"credentials": map[string]any{"api_token": "test-cf-token", "api_base": cfServer.URL},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), "test-cf-token") || strings.Contains(string(body), "credentials_ciphertext") {
		t.Fatalf("create DNS provider: %d %s", resp.StatusCode, body)
	}
	provider := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/acme-accounts", map[string]any{
		"name": "mock CA", "directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create ACME account: %d %s", resp.StatusCode, body)
	}
	account := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/acme/issue", map[string]any{
		"name": "dns01 cert", "account_id": account.ID, "domains": []string{"localhost.test"},
		"challenge": "dns01", "dns_provider_id": provider.ID, "auto_renew": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue DNS-01 cert: %d %s", resp.StatusCode, body)
	}
	issued := decodeBody[struct {
		Certificate struct {
			ID        string `json:"id"`
			Challenge string `json:"challenge"`
			Origin    string `json:"origin"`
		} `json:"certificate"`
	}](t, body)
	if issued.Certificate.ID == "" || issued.Certificate.Challenge != "dns01" || issued.Certificate.Origin != "acme" {
		t.Fatalf("issued DNS-01 certificate: %+v", issued)
	}
	dns.mu.Lock()
	remaining := len(dns.records)
	dns.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("TXT record was not cleaned up: %d remaining", remaining)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+issued.Certificate.ID+"/renew", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("renew DNS-01 cert: %d %s", resp.StatusCode, body)
	}
}
