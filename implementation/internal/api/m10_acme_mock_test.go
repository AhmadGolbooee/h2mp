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

type m10MockCA struct {
	t          *testing.T
	port       int
	mu         sync.Mutex
	nonceCount int
	valid      bool
	issuedDER  []byte
	token      string
	caKey      *ecdsa.PrivateKey
	caCert     *x509.Certificate
	now        time.Time
}

func newM10MockCA(t *testing.T, port int, now time.Time) *m10MockCA {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "M10 Mock ACME CA"},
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
	return &m10MockCA{t: t, port: port, caKey: key, caCert: cert, token: "m10-mock-token-0123456789", now: now}
}

func (m *m10MockCA) nonceHeader(w http.ResponseWriter) {
	m.mu.Lock()
	m.nonceCount++
	n := fmt.Sprintf("m10-nonce-%d", m.nonceCount)
	m.mu.Unlock()
	w.Header().Set("Replay-Nonce", n)
}

func (m *m10MockCA) url(r *http.Request, path string) string {
	return "http://" + r.Host + path
}

func (m *m10MockCA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.nonceHeader(w)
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
			"challenges": []map[string]any{{"type": "http-01", "url": m.url(r, "/challenge/1"), "token": token, "status": status}},
		})
	case "/challenge/1":
		m.mu.Lock()
		m.valid = true
		token := m.token
		m.mu.Unlock()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/.well-known/acme-challenge/%s", m.port, token))
		if err != nil || resp.StatusCode != http.StatusOK {
			m.t.Errorf("mock CA could not fetch HTTP-01 challenge: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = resp.Body.Close()
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "http-01", "url": m.url(r, "/challenge/1"), "token": token, "status": "valid"})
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
			m.t.Errorf("mock CA bad CSR: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		csr, err := x509.ParseCertificateRequest(csrDER)
		if err != nil {
			m.t.Errorf("mock CA parse CSR: %v", err)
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
			m.t.Errorf("mock CA sign: %v", err)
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

func TestM10ACMEHTTP01IssueRenewAndRedactionWithMockCA(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	e := newAPIEnv(t, nil)
	server := httptest.NewServer(newM10MockCA(t, port, e.clock.Now()))
	defer server.Close()

	owner, _ := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/acme-accounts", map[string]any{
		"name": "mock CA", "directory_url": server.URL + "/directory", "contact_email": "ops@example.com",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), "PRIVATE KEY") || strings.Contains(string(body), "account_key") {
		t.Fatalf("create ACME account: %d %s", resp.StatusCode, body)
	}
	account := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	listen := fmt.Sprintf("127.0.0.1:%d", port)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/acme/issue", map[string]any{
		"name": "mock issued", "account_id": account.ID, "domains": []string{"localhost.test"},
		"http01_listen": listen, "auto_renew": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue ACME cert: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "PRIVATE KEY") || strings.Contains(string(body), "key_pem") || strings.Contains(string(body), "key_ciphertext") {
		t.Fatalf("ACME issue leaked private material: %s", body)
	}
	issued := decodeBody[struct {
		Certificate struct {
			ID                string `json:"id"`
			Origin            string `json:"origin"`
			FingerprintSHA256 string `json:"fingerprint_sha256"`
			Verification      string `json:"verification_status"`
		} `json:"certificate"`
	}](t, body)
	if issued.Certificate.ID == "" || issued.Certificate.Origin != "acme" || issued.Certificate.FingerprintSHA256 == "" || issued.Certificate.Verification != "valid" {
		t.Fatalf("issued certificate view: %+v", issued)
	}
	// The private key must never appear in list/get responses.
	for _, path := range []string{"/api/v1/certificates", "/api/v1/certificates/" + issued.Certificate.ID} {
		resp, body = e.request(owner, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "PRIVATE KEY") || strings.Contains(string(body), "key_ciphertext") || strings.Contains(string(body), "key_pem") {
			t.Fatalf("certificate response leaked key material at %s: %d %s", path, resp.StatusCode, body)
		}
	}
	// Renewal against the mock CA updates material in place and never leaks keys.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+issued.Certificate.ID+"/renew", map[string]any{
		"http01_listen": listen,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("renew ACME cert: %d %s", resp.StatusCode, body)
	}
	renewed := decodeBody[struct {
		Certificate struct {
			FingerprintSHA256 string `json:"fingerprint_sha256"`
			RenewalStatus     string `json:"renewal_status"`
			RenewalAttempts   int    `json:"renewal_attempts"`
		} `json:"certificate"`
	}](t, body)
	if renewed.Certificate.FingerprintSHA256 == "" || renewed.Certificate.RenewalStatus != "succeeded" || renewed.Certificate.RenewalAttempts < 1 {
		t.Fatalf("renewed certificate view: %+v", renewed)
	}
	// Non-ACME certificate renewal is a conflict, not a silent no-op.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/generate", map[string]any{
		"name": "self signed", "sans": []string{"vpn.example.com"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("generate cert: %d %s", resp.StatusCode, body)
	}
	self := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+self.ID+"/renew", map[string]any{}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
}
