package acme

import (
	"context"
	"crypto"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	xacme "golang.org/x/crypto/acme"
)

// ManualDNS01Record is one TXT record the operator must create manually for a
// DNS-01 challenge.
type ManualDNS01Record struct {
	FQDN  string `json:"fqdn"`
	Value string `json:"value"`
}

type manualDNS01Auth struct {
	authURL   string
	fqdn      string
	value     string
	challenge *xacme.Challenge
}

// ManualDNS01Session is a prepared ACME DNS-01 order waiting for the operator
// to publish the TXT records and call Complete.
type ManualDNS01Session struct {
	client  *xacme.Client
	order   *xacme.Order
	auths   []manualDNS01Auth
	domains []string
}

// PrepareManualDNS01 creates an ACME order and returns the TXT records the
// operator must create in their DNS provider. Complete() validates
// propagation, answers the challenges and finalizes the certificate.
func PrepareManualDNS01(ctx context.Context, accountKey crypto.Signer, directoryURL, email string, domains []string) (*ManualDNS01Session, []ManualDNS01Record, error) {
	if accountKey == nil {
		return nil, nil, errors.New("ACME account key is required")
	}
	directory, err := ValidateDirectoryURL(directoryURL)
	if err != nil {
		return nil, nil, err
	}
	if len(domains) == 0 || len(domains) > 32 {
		return nil, nil, errors.New("one to 32 domains are required")
	}
	for _, d := range domains {
		if strings.ContainsAny(d, " \t\r\n/\\:@?#[]") {
			return nil, nil, errors.New("invalid ACME domain")
		}
	}
	contact := strings.TrimSpace(email)
	if contact == "" || !strings.Contains(contact, "@") {
		return nil, nil, errors.New("ACME contact email is required")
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
		return nil, nil, fmt.Errorf("ACME directory discovery failed: %w", err)
	}
	if _, err := client.Register(ctx, &xacme.Account{Contact: []string{"mailto:" + contact}}, func(string) bool { return true }); err != nil {
		if !errors.Is(err, xacme.ErrAccountAlreadyExists) {
			return nil, nil, fmt.Errorf("ACME account registration failed: %w", err)
		}
	}
	order, err := client.AuthorizeOrder(ctx, xacme.DomainIDs(domains...))
	if err != nil {
		return nil, nil, fmt.Errorf("ACME order creation failed: %w", err)
	}
	session := &ManualDNS01Session{client: client, order: order, domains: append([]string(nil), domains...)}
	var records []ManualDNS01Record
	for _, authURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authURL)
		if err != nil {
			return nil, nil, fmt.Errorf("ACME authorization failed: %w", err)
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
			return nil, nil, errors.New("ACME server did not offer dns-01")
		}
		value, err := client.DNS01ChallengeRecord(challenge.Token)
		if err != nil {
			return nil, nil, errors.New("ACME DNS-01 challenge response generation failed")
		}
		domainName := strings.TrimPrefix(authz.Identifier.Value, "*.")
		fqdn := "_acme-challenge." + domainName
		session.auths = append(session.auths, manualDNS01Auth{authURL: authURL, fqdn: fqdn, value: value, challenge: challenge})
		records = append(records, ManualDNS01Record{FQDN: fqdn, Value: value})
	}
	if len(session.auths) == 0 {
		return nil, nil, errors.New("ACME order has no pending DNS-01 authorizations")
	}
	return session, records, nil
}

// Complete waits for the manually-created TXT records to propagate, accepts
// the challenges and finalizes the certificate.
func (s *ManualDNS01Session) Complete(ctx context.Context, propagationTimeout time.Duration) (IssueResult, error) {
	var result IssueResult
	if s == nil || s.client == nil || s.order == nil {
		return result, errors.New("manual DNS-01 session is not prepared")
	}
	if propagationTimeout <= 0 || propagationTimeout > 10*time.Minute {
		propagationTimeout = 60 * time.Second
	}
	for _, auth := range s.auths {
		if err := waitDNS01Propagation(ctx, auth.fqdn, auth.value, propagationTimeout); err != nil {
			return result, err
		}
	}
	for _, auth := range s.auths {
		if _, err := s.client.Accept(ctx, auth.challenge); err != nil {
			return result, fmt.Errorf("ACME challenge accept failed: %w", err)
		}
		if _, err := s.client.WaitAuthorization(ctx, auth.authURL); err != nil {
			return result, fmt.Errorf("ACME challenge validation failed: %w", err)
		}
	}
	csr, keyPEM, err := createCSR(s.domains)
	if err != nil {
		return result, err
	}
	derChain, _, err := s.client.CreateOrderCert(ctx, s.order.FinalizeURL, csr, true)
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
