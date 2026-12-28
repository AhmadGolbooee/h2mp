package acme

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
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestIssueHTTP01AgainstLocalMockCA exercises the real x/crypto/acme client
// state machine against a tiny disposable RFC 8555 HTTP-01 CA. It never
// contacts a public CA and never performs production issuance.
func TestIssueHTTP01AgainstLocalMockCA(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	port := freeTCPPort(t)
	ca := newMockCA(t, port)
	server := httptest.NewServer(ca)
	defer server.Close()
	key, err := NewAccountKey()
	if err != nil {
		t.Fatal(err)
	}
	result, err := IssueHTTP01(context.Background(), key, IssueRequest{
		DirectoryURL: server.URL + "/directory",
		Email:        "ops@example.com",
		Domains:      []string{"localhost.test"},
		HTTP01Listen: fmt.Sprintf("127.0.0.1:%d", port),
	})
	if err != nil {
		t.Fatalf("issue HTTP-01: %v", err)
	}
	if !strings.Contains(result.CertPEM, "BEGIN CERTIFICATE") || !strings.Contains(result.KeyPEM, "PRIVATE KEY") {
		t.Fatalf("unexpected PEM output")
	}
	block, _ := pem.Decode([]byte(result.CertPEM))
	if block == nil {
		t.Fatal("no certificate PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || cert.Subject.CommonName != "localhost.test" {
		t.Fatalf("certificate parse: %v %+v", err, cert)
	}
	if _, err := ParseAccountKeyPEM(result.KeyPEM); err != nil {
		t.Fatalf("issued key is not parseable: %v", err)
	}
}

func TestIssueHTTP01WithExternalTokenHandler(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	port := freeTCPPort(t)
	ca := newMockCA(t, port)
	caServer := httptest.NewServer(ca)
	defer caServer.Close()
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	tokens := map[string]string{}
	httpSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/.well-known/acme-challenge/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		value, ok := tokens[strings.TrimPrefix(r.URL.Path, prefix)]
		mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(value))
	})}
	go func() { _ = httpSrv.Serve(ln) }()
	defer httpSrv.Close()
	key, err := NewAccountKey()
	if err != nil {
		t.Fatal(err)
	}
	result, err := IssueHTTP01(context.Background(), key, IssueRequest{
		DirectoryURL: caServer.URL + "/directory",
		Email:        "ops@example.com",
		Domains:      []string{"localhost.test"},
		HTTP01Listen: "127.0.0.1:1",
		SetToken: func(token, response string) {
			mu.Lock()
			tokens[token] = response
			mu.Unlock()
		},
		ClearTokens: func() {
			mu.Lock()
			tokens = map[string]string{}
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("issue HTTP-01 with external token handler: %v", err)
	}
	if !strings.Contains(result.CertPEM, "BEGIN CERTIFICATE") {
		t.Fatal("missing certificate PEM")
	}
	mu.Lock()
	remaining := len(tokens)
	mu.Unlock()
	if remaining != 0 {
		t.Fatalf("challenge tokens were not cleared after issuance: %d", remaining)
	}
}

func TestDirectoryAndHTTP01Validation(t *testing.T) {
	if _, err := ValidateDirectoryURL("http://example.com/directory"); err == nil {
		t.Fatal("plain HTTP non-loopback accepted")
	}
	if got, err := ValidateDirectoryURL("https://acme.example/directory/"); err != nil || got != "https://acme.example/directory" {
		t.Fatalf("directory normalize: %q %v", got, err)
	}
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	if _, err := ValidateDirectoryURL("http://localhost:1234/directory"); err != nil {
		t.Fatalf("loopback test URL rejected: %v", err)
	}
	if _, err := ValidateHTTP01Listen("203.0.113.1:80"); err == nil {
		t.Fatal("non-local HTTP-01 listen host accepted")
	}
	if _, err := ParseAccountKeyPEM("bad"); err == nil {
		t.Fatal("invalid account key accepted")
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

type mockCA struct {
	t         *testing.T
	port      int
	mu        sync.Mutex
	nonce     int
	account   string
	order     string
	authz     string
	challenge string
	finalize  string
	certURL   string
	issuedDER []byte
	valid     bool
	token     string
	keyAuth   string
	caKey     *ecdsa.PrivateKey
	caCert    *x509.Certificate
}

func newMockCA(t *testing.T, port int) *mockCA {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Mock ACME CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &mockCA{t: t, port: port, caKey: key, caCert: cert, token: "mock-token-0123456789"}
}

func (m *mockCA) nonceHeader(w http.ResponseWriter) {
	m.mu.Lock()
	m.nonce++
	n := fmt.Sprintf("nonce-%d", m.nonce)
	m.mu.Unlock()
	w.Header().Set("Replay-Nonce", n)
}

func (m *mockCA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/directory":
		m.nonceHeader(w)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"newNonce": mURL(r, "/nonce"), "newAccount": mURL(r, "/account"), "newOrder": mURL(r, "/order"), "revokeCert": mURL(r, "/revoke"),
		})
	case "/nonce":
		m.nonceHeader(w)
		w.WriteHeader(http.StatusNoContent)
	case "/account":
		m.nonceHeader(w)
		m.mu.Lock()
		m.account = mURL(r, "/account/1")
		m.mu.Unlock()
		w.Header().Set("Location", mURL(r, "/account/1"))
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "contact": []string{"mailto:ops@example.com"}})
	case "/order":
		m.nonceHeader(w)
		m.mu.Lock()
		m.order = mURL(r, "/order/1")
		m.authz = mURL(r, "/authz/1")
		m.challenge = mURL(r, "/challenge/1")
		m.finalize = mURL(r, "/finalize/1")
		m.certURL = mURL(r, "/cert/1")
		m.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "pending", "authorizations": []string{mURL(r, "/authz/1")}, "finalize": mURL(r, "/finalize/1"),
		})
	case "/authz/1":
		m.nonceHeader(w)
		m.mu.Lock()
		valid := m.valid
		token := m.token
		m.mu.Unlock()
		status := "pending"
		if valid {
			status = "valid"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status, "identifier": map[string]any{"type": "dns", "value": "localhost.test"},
			"challenges": []map[string]any{{"type": "http-01", "url": mURL(r, "/challenge/1"), "token": token, "status": status}},
		})
	case "/challenge/1":
		m.nonceHeader(w)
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
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "http-01", "url": mURL(r, "/challenge/1"), "token": token, "status": "valid"})
	case "/finalize/1":
		m.nonceHeader(w)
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
			NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(90 * 24 * time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, csr.PublicKey, m.caKey)
		if err != nil {
			m.t.Errorf("mock CA sign: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		m.mu.Lock()
		m.certURL = mURL(r, "/cert/1")
		m.issuedDER = der
		certURL := m.certURL
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid", "certificate": certURL})
	case "/cert/1":
		m.nonceHeader(w)
		m.mu.Lock()
		issued := append([]byte(nil), m.issuedDER...)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issued}))
	default:
		m.nonceHeader(w)
		http.NotFound(w, r)
	}
}

func mURL(r *http.Request, path string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + path
}
