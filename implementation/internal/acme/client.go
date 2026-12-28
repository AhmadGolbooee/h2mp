// Package acme implements the bounded M10 ACME HTTP-01 issuance client.
// DNS-01 provider automation is intentionally out of scope (G-B16/OQ-19).
package acme

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	xacme "golang.org/x/crypto/acme"
)

// IssueRequest is a closed ACME HTTP-01 request.
type IssueRequest struct {
	DirectoryURL string
	Email        string
	Domains      []string
	HTTP01Listen string
	// SetToken/ClearTokens, when SetToken is non-nil, register the HTTP-01
	// challenge responses with an already-running HTTP server (for example the
	// panel's port-80 listener after installation) instead of binding a
	// temporary listener on HTTP01Listen.
	SetToken    func(token, response string)
	ClearTokens func()
}

// IssueResult contains PEM certificate chain and a fresh private key.
type IssueResult struct {
	CertPEM string
	KeyPEM  string
}

// NewAccountKey generates an ECDSA P-256 ACME account key.
func NewAccountKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}

// ValidateDirectoryURL enforces HTTPS for real ACME and permits loopback HTTP
// only when the test-only environment flag is set.
func ValidateDirectoryURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("directory URL is invalid")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("directory URL must use HTTPS")
	}
	if u.Scheme == "http" {
		if os.Getenv("H2MP_ACME_ALLOW_LOOPBACK") != "1" {
			return "", errors.New("plain HTTP ACME directory URLs are test-only")
		}
		host := u.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", errors.New("plain HTTP ACME directory URL must target loopback in tests")
		}
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

// ValidateHTTP01Listen validates a bounded local challenge listener.
func ValidateHTTP01Listen(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ":80", nil
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil || port == "" {
		return "", errors.New("HTTP-01 listen must be host:port")
	}
	if host != "" && host != "0.0.0.0" && host != "::" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return "", errors.New("HTTP-01 listen host must be wildcard or loopback")
		}
	}
	if port == "0" {
		return value, nil
	}
	for _, ch := range port {
		if ch < '0' || ch > '9' {
			return "", errors.New("HTTP-01 listen port is invalid")
		}
	}
	return value, nil
}

// IssueHTTP01 obtains a certificate using the ACME HTTP-01 challenge. It never
// downloads with insecure TLS and never writes account/challenge material to
// logs. The caller supplies the encrypted account key already decrypted.
func IssueHTTP01(ctx context.Context, accountKey crypto.Signer, req IssueRequest) (IssueResult, error) {
	var result IssueResult
	if accountKey == nil {
		return result, errors.New("ACME account key is required")
	}
	directory, err := ValidateDirectoryURL(req.DirectoryURL)
	if err != nil {
		return result, err
	}
	if len(req.Domains) == 0 || len(req.Domains) > 32 {
		return result, errors.New("one to 32 domains are required")
	}
	for _, domain := range req.Domains {
		if strings.Contains(domain, "*") || strings.ContainsAny(domain, " \t\r\n/\\:@?#[]") {
			return result, errors.New("invalid ACME domain")
		}
	}
	listenAddr, err := ValidateHTTP01Listen(req.HTTP01Listen)
	if err != nil {
		return result, err
	}
	contact := strings.TrimSpace(req.Email)
	if contact == "" || !strings.Contains(contact, "@") {
		return result, errors.New("ACME contact email is required")
	}
	client := &xacme.Client{
		Key:          accountKey,
		DirectoryURL: directory,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, _ []*http.Request) error {
				if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
					return errors.New("unsafe ACME redirect")
				}
				return nil
			},
		},
		RetryBackoff: func(n int, _ *http.Request, _ *http.Response) time.Duration {
			if n > 5 {
				return -1
			}
			return time.Duration(n) * 500 * time.Millisecond
		},
	}
	if _, err := client.Discover(ctx); err != nil {
		return result, fmt.Errorf("ACME directory discovery failed: %w", err)
	}
	if _, err := client.Register(ctx, &xacme.Account{Contact: []string{"mailto:" + contact}}, func(string) bool { return true }); err != nil {
		// Same idempotency rule as IssueDNS01: a re-run against an already
		// registered key must continue (the KID is cached by x/crypto).
		if !errors.Is(err, xacme.ErrAccountAlreadyExists) {
			return result, fmt.Errorf("ACME account registration failed: %w", err)
		}
	}
	order, err := client.AuthorizeOrder(ctx, xacme.DomainIDs(req.Domains...))
	if err != nil {
		return result, fmt.Errorf("ACME order creation failed: %w", err)
	}
	externalTokens := req.SetToken != nil
	var tokens *tokenStore
	serveErr := make(chan error, 1)
	if externalTokens {
		defer func() {
			if req.ClearTokens != nil {
				req.ClearTokens()
			}
		}()
	} else {
		tokens = &tokenStore{tokens: map[string]string{}}
		listener, listenErr := net.Listen("tcp", listenAddr)
		if listenErr != nil {
			return result, fmt.Errorf("HTTP-01 challenge listener failed: %w", listenErr)
		}
		server := &http.Server{Handler: http.HandlerFunc(tokens.handler)}
		go func() {
			err := server.Serve(listener)
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				serveErr <- err
			}
			close(serveErr)
		}()
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = server.Shutdown(shutdownCtx)
		}()
	}
	for _, authURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authURL)
		if err != nil {
			return result, fmt.Errorf("ACME authorization failed: %w", err)
		}
		if authz.Status == xacme.StatusValid {
			continue
		}
		var challenge *xacme.Challenge
		for _, c := range authz.Challenges {
			if c.Type == "http-01" {
				challenge = c
				break
			}
		}
		if challenge == nil {
			return result, errors.New("ACME server did not offer http-01")
		}
		response, err := client.HTTP01ChallengeResponse(challenge.Token)
		if err != nil {
			return result, errors.New("ACME challenge response generation failed")
		}
		if externalTokens {
			req.SetToken(challenge.Token, response)
		} else {
			tokens.set(challenge.Token, response)
		}
		if _, err := client.Accept(ctx, challenge); err != nil {
			return result, fmt.Errorf("ACME challenge accept failed: %w", err)
		}
		if _, err := client.WaitAuthorization(ctx, authURL); err != nil {
			return result, fmt.Errorf("ACME challenge validation failed: %w", err)
		}
		if !externalTokens {
			select {
			case err, ok := <-serveErr:
				if ok && err != nil {
					return result, errors.New("HTTP-01 challenge listener failed")
				}
			default:
			}
		}
	}
	csr, keyPEM, err := createCSR(req.Domains)
	if err != nil {
		return result, err
	}
	derChain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return result, fmt.Errorf("ACME certificate finalization failed: %w", err)
	}
	var certPEM strings.Builder
	for _, der := range derChain {
		certPEM.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	result = IssueResult{CertPEM: certPEM.String(), KeyPEM: keyPEM}
	if result.CertPEM == "" || result.KeyPEM == "" {
		return IssueResult{}, errors.New("ACME returned empty certificate material")
	}
	return result, nil
}

type tokenStore struct {
	mu     sync.RWMutex
	tokens map[string]string
}

func (t *tokenStore) set(token, value string) {
	t.mu.Lock()
	t.tokens[token] = value
	t.mu.Unlock()
}

func (t *tokenStore) handler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	const prefix = "/.well-known/acme-challenge/"
	if !strings.HasPrefix(r.URL.Path, prefix) || strings.Contains(r.URL.Path[len(prefix):], "/") {
		http.NotFound(w, r)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, prefix)
	t.mu.RLock()
	value, ok := t.tokens[token]
	t.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(value))
}

func createCSR(domains []string) ([]byte, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", errors.New("certificate key generation failed")
	}
	tmpl := &x509.CertificateRequest{DNSNames: append([]string(nil), domains...)}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, key)
	if err != nil {
		return nil, "", errors.New("certificate CSR generation failed")
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, "", errors.New("certificate key encoding failed")
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return der, keyPEM, nil
}

// AccountKeyPEM encodes an account key for encrypted storage.
func AccountKeyPEM(key *ecdsa.PrivateKey) (string, error) {
	if key == nil {
		return "", errors.New("account key is required")
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", errors.New("account key encoding failed")
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), nil
}

// ParseAccountKeyPEM parses a stored account key.
func ParseAccountKeyPEM(value string) (*ecdsa.PrivateKey, error) {
	if len(value) == 0 || len(value) > 16*1024 {
		return nil, errors.New("account key missing or too large")
	}
	block, rest := pem.Decode([]byte(value))
	if block == nil || strings.TrimSpace(string(rest)) != "" || block.Type != "EC PRIVATE KEY" {
		return nil, errors.New("invalid account key PEM")
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil || key.Curve != elliptic.P256() {
		return nil, errors.New("unsupported account key")
	}
	return key, nil
}
