package acme

import (
	"bytes"
	"context"
	"crypto"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	xacme "golang.org/x/crypto/acme"
)

// DNSRecord identifies a provider-created TXT record for cleanup.
type DNSRecord struct {
	ZoneID   string
	RecordID string
}

// DNSProvider is the minimal provider surface needed for ACME DNS-01.
type DNSProvider interface {
	CreateTXT(ctx context.Context, fqdn, value string) (DNSRecord, error)
	DeleteTXT(ctx context.Context, record DNSRecord) error
}

// CloudflareProvider talks to the Cloudflare v4 API with a scoped API token.
// BaseURL is overridable only for loopback test fixtures.
type CloudflareProvider struct {
	Token      string
	BaseURL    string
	HTTPClient *http.Client
}

func NewCloudflareProvider(token, baseURL string) (*CloudflareProvider, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("DNS provider API token is required")
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.cloudflare.com/client/v4"
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("DNS provider API base URL is invalid")
	}
	if u.Scheme == "http" {
		if os.Getenv("H2MP_ACME_ALLOW_LOOPBACK") != "1" {
			return nil, errors.New("plain HTTP DNS provider base URL is test-only")
		}
		host := u.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, errors.New("plain HTTP DNS provider base URL must target loopback in tests")
		}
	}
	client := &http.Client{Timeout: 15 * time.Second}
	return &CloudflareProvider{Token: token, BaseURL: base, HTTPClient: client}, nil
}

func (p *CloudflareProvider) do(ctx context.Context, method, path string, body any, out any) error {
	if p == nil || strings.TrimSpace(p.Token) == "" {
		return errors.New("DNS provider is not configured")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return errors.New("DNS provider request encoding failed")
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.BaseURL+path, reader)
	if err != nil {
		return errors.New("DNS provider request failed")
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Content-Type", "application/json")
	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("DNS provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("DNS provider returned HTTP %d", resp.StatusCode)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return errors.New("DNS provider response was invalid")
		}
	}
	return nil
}

func (p *CloudflareProvider) zoneFor(ctx context.Context, fqdn string) (string, error) {
	parts := strings.Split(strings.TrimSuffix(fqdn, "."), ".")
	for i := 0; i < len(parts)-1; i++ {
		candidate := strings.Join(parts[i:], ".")
		q := url.Values{}
		q.Set("name", candidate)
		q.Set("status", "active")
		var out struct {
			Result []struct {
				ID string `json:"id"`
			} `json:"result"`
		}
		if err := p.do(ctx, http.MethodGet, "/zones?"+q.Encode(), nil, &out); err != nil {
			return "", err
		}
		if len(out.Result) > 0 && out.Result[0].ID != "" {
			return out.Result[0].ID, nil
		}
	}
	return "", errors.New("DNS zone was not found for the requested domain")
}

func (p *CloudflareProvider) CreateTXT(ctx context.Context, fqdn, value string) (DNSRecord, error) {
	zoneID, err := p.zoneFor(ctx, fqdn)
	if err != nil {
		return DNSRecord{}, err
	}
	var out struct {
		Result struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if err := p.do(ctx, http.MethodPost, "/zones/"+url.PathEscape(zoneID)+"/dns_records", map[string]any{
		"type": "TXT", "name": fqdn, "content": value, "ttl": 120,
	}, &out); err != nil {
		return DNSRecord{}, err
	}
	if out.Result.ID == "" {
		return DNSRecord{}, errors.New("DNS provider did not return a record id")
	}
	return DNSRecord{ZoneID: zoneID, RecordID: out.Result.ID}, nil
}

func (p *CloudflareProvider) DeleteTXT(ctx context.Context, record DNSRecord) error {
	if record.ZoneID == "" || record.RecordID == "" {
		return errors.New("DNS record reference is incomplete")
	}
	return p.do(ctx, http.MethodDelete, "/zones/"+url.PathEscape(record.ZoneID)+"/dns_records/"+url.PathEscape(record.RecordID), nil, nil)
}

// DNS01Request is a bounded ACME DNS-01 request.
type DNS01Request struct {
	DirectoryURL       string
	Email              string
	Domains            []string
	Provider           DNSProvider
	PropagationTimeout time.Duration
}

// IssueDNS01 obtains a certificate using ACME DNS-01 and cleans up TXT records.
func IssueDNS01(ctx context.Context, accountKey crypto.Signer, req DNS01Request) (IssueResult, error) {
	var result IssueResult
	if accountKey == nil {
		return result, errors.New("ACME account key is required")
	}
	if req.Provider == nil {
		return result, errors.New("DNS provider is required")
	}
	directory, err := ValidateDirectoryURL(req.DirectoryURL)
	if err != nil {
		return result, err
	}
	if len(req.Domains) == 0 || len(req.Domains) > 32 {
		return result, errors.New("one to 32 domains are required")
	}
	for _, domain := range req.Domains {
		if strings.ContainsAny(domain, " \t\r\n/\\:@?#[]") {
			return result, errors.New("invalid ACME domain")
		}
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
		// The stored account key may already be registered with the CA (e.g. a
		// previous issuance attempt registered the account but failed later).
		// x/crypto has then already cached the account KID on the client, so
		// continuing is safe and makes issuance retryable.
		if !errors.Is(err, xacme.ErrAccountAlreadyExists) {
			return result, fmt.Errorf("ACME account registration failed: %w", err)
		}
	}
	order, err := client.AuthorizeOrder(ctx, xacme.DomainIDs(req.Domains...))
	if err != nil {
		return result, fmt.Errorf("ACME order creation failed: %w", err)
	}
	propagationTimeout := req.PropagationTimeout
	if propagationTimeout <= 0 || propagationTimeout > 10*time.Minute {
		propagationTimeout = 60 * time.Second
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
			if c.Type == "dns-01" {
				challenge = c
				break
			}
		}
		if challenge == nil {
			return result, errors.New("ACME server did not offer dns-01")
		}
		value, err := client.DNS01ChallengeRecord(challenge.Token)
		if err != nil {
			return result, errors.New("ACME DNS-01 challenge response generation failed")
		}
		domainName := strings.TrimPrefix(authz.Identifier.Value, "*.")
		fqdn := "_acme-challenge." + domainName
		record, err := req.Provider.CreateTXT(ctx, fqdn, value)
		if err != nil {
			return result, fmt.Errorf("DNS-01 record creation failed: %w", err)
		}
		cleanup := func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = req.Provider.DeleteTXT(cleanupCtx, record)
		}
		if err := waitDNS01Propagation(ctx, fqdn, value, propagationTimeout); err != nil {
			cleanup()
			return result, err
		}
		if _, err := client.Accept(ctx, challenge); err != nil {
			cleanup()
			return result, fmt.Errorf("ACME challenge accept failed: %w", err)
		}
		if _, err := client.WaitAuthorization(ctx, authURL); err != nil {
			cleanup()
			return result, fmt.Errorf("ACME challenge validation failed: %w", err)
		}
		cleanup()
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
	return result, nil
}

func waitDNS01Propagation(ctx context.Context, fqdn, value string, timeout time.Duration) error {
	if os.Getenv("H2MP_ACME_SKIP_DNS_PROPAGATION") == "1" {
		return nil
	}
	// Query the zone's authoritative nameservers directly: a recursive
	// resolver can cache the NXDOMAIN it saw immediately after the provider
	// created the record (negative TTL is commonly minutes), which would make
	// the whole wait fail even though the record is published. The default
	// resolver stays as a fallback when NS discovery is unavailable.
	resolvers := authoritativeResolvers(ctx, fqdn)
	resolvers = append(resolvers, net.DefaultResolver)
	// Wait a short grace period before the first lookup: providers publish a
	// new record on their edges within a few seconds, and an immediate query
	// can receive (and cache) the pre-publish NXDOMAIN for the zone's SOA
	// negative TTL, which would fail the whole wait despite correct DNS.
	grace := 8 * time.Second
	if timeout/4 < grace {
		grace = timeout / 4
	}
	if grace > 0 {
		select {
		case <-ctx.Done():
			return errors.New("DNS-01 propagation cancelled")
		case <-time.After(grace):
		}
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		for _, resolver := range resolvers {
			lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			records, err := resolver.LookupTXT(lookupCtx, fqdn)
			cancel()
			if err == nil {
				for _, rec := range records {
					if rec == value {
						return nil
					}
				}
				lastErr = fmt.Errorf("TXT records present but challenge value not matched (%d records)", len(records))
			} else {
				lastErr = err
			}
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return fmt.Errorf("DNS-01 TXT propagation timed out (resolvers=%d, last lookup: %v)", len(resolvers), lastErr)
			}
			return errors.New("DNS-01 TXT propagation timed out")
		}
		select {
		case <-ctx.Done():
			return errors.New("DNS-01 propagation cancelled")
		case <-time.After(2 * time.Second):
		}
	}
}

// authoritativeResolvers discovers the authoritative nameservers for fqdn and
// returns resolvers that query them directly (bypassing recursive caches).
func authoritativeResolvers(ctx context.Context, fqdn string) []*net.Resolver {
	labels := strings.Split(strings.TrimSuffix(fqdn, "."), ".")
	for i := 0; i < len(labels)-1; i++ {
		candidate := strings.Join(labels[i:], ".")
		nsCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		nsList, err := net.DefaultResolver.LookupNS(nsCtx, candidate)
		cancel()
		if err != nil || len(nsList) == 0 {
			continue
		}
		out := make([]*net.Resolver, 0, len(nsList))
		for _, ns := range nsList {
			host := strings.TrimSuffix(ns.Host, ".")
			if host == "" {
				continue
			}
			// Resolve NS hostnames to concrete addresses ourselves and query
			// IPv4 addresses first: on IPv4-only hosts (common for servers)
			// the resolver's hostname dial may select an unreachable IPv6
			// address, and UDP dialing does not iterate all addresses.
			hostCtx, cancelLookup := context.WithTimeout(ctx, 4*time.Second)
			addrs, lookupErr := net.DefaultResolver.LookupIPAddr(hostCtx, host)
			cancelLookup()
			if lookupErr != nil || len(addrs) == 0 {
				continue
			}
			for _, want4 := range []bool{true, false} {
				for _, ia := range addrs {
					is4 := ia.IP.To4() != nil
					if is4 != want4 || ia.IP.IsUnspecified() || ia.IP.IsMulticast() || ia.IP.IsLinkLocalUnicast() {
						continue
					}
					ip := ia.IP
					out = append(out, &net.Resolver{
						PreferGo: true,
						Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
							d := net.Dialer{Timeout: 4 * time.Second}
							return d.DialContext(ctx, network, net.JoinHostPort(ip.String(), "53"))
						},
					})
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}
