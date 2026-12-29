package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
)

var (
	manualDNSPerAttemptTimeout = 60 * time.Second
	manualDNSTotalTimeout      = 10 * time.Minute
	manualDNSRetryDelay        = time.Second
	// wizardHTTP01Listen overrides the HTTP-01 challenge listener address
	// (default empty -> panel default :80); tests point it at a loopback port.
	wizardHTTP01Listen = ""
)

func validateACMEContactEmail(raw string) (string, error) {
	return acme.ValidateContactEmail(raw)
}

// resolveDNSMethod resolves the installer DNS configuration method. Backward
// compatible: supplying a Cloudflare token via env/fd implies cloudflare.
func resolveDNSMethod(opts *wizardOptions, stdout io.Writer) (string, error) {
	if opts.DNSMethod != "" {
		return opts.DNSMethod, nil
	}
	if opts.CFTokenEnv != "" || opts.CFTokenFD > 0 {
		opts.DNSMethod = "cloudflare"
		return opts.DNSMethod, nil
	}
	if opts.Yes {
		return "", errors.New("DNS method is required in non-interactive mode: pass --dns-method cloudflare (with a Cloudflare token) or --dns-method manual")
	}
	fmt.Fprintln(stdout, "Choose the DNS configuration method:")
	fmt.Fprintln(stdout, "  1) Cloudflare API  (automatic DNS records + DNS-01 certificates; requires a Cloudflare API token)")
	fmt.Fprintln(stdout, "  2) Manual DNS      (you create the displayed DNS records; certificates use HTTP-01)")
	for attempt := 0; attempt < 5; attempt++ {
		answer := strings.ToLower(strings.TrimSpace(promptLine(opts.Stdin, stdout, "Select DNS method [1-2] (default 1)", "1")))
		switch answer {
		case "", "1", "cloudflare", "cloudflare api":
			opts.DNSMethod = "cloudflare"
			return opts.DNSMethod, nil
		case "2", "manual", "manual dns":
			opts.DNSMethod = "manual"
			return opts.DNSMethod, nil
		default:
			fmt.Fprintln(stdout, "  invalid choice; enter 1 or 2")
		}
	}
	return "", errors.New("DNS method selection aborted")
}

func generateWizardPanelLabel() (string, error) {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	const alnum = "abcdefghijklmnopqrstuvwxyz0123456789"
	var buf [5]byte
	for i := range buf {
		alphabet := alnum
		if i == 0 {
			alphabet = letters
		}
		for {
			b := make([]byte, 1)
			if _, err := rand.Read(b); err != nil {
				return "", errors.New("panel label generation failed")
			}
			limit := byte(256 - (256 % len(alphabet)))
			if b[0] >= limit {
				continue
			}
			buf[i] = alphabet[int(b[0])%len(alphabet)]
			break
		}
	}
	return string(buf[:]), nil
}

func normalizeWizardPanelLabel(raw, apex string) (string, error) {
	label := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if strings.HasSuffix(label, "."+apex) {
		label = strings.TrimSuffix(label, "."+apex)
	}
	if label == "" {
		generated, err := generateWizardPanelLabel()
		if err != nil {
			return "", err
		}
		return generated, nil
	}
	// Match the API validation: lowercase labels, optionally dotted.
	for _, part := range strings.Split(label, ".") {
		if part == "" || len(part) > 63 || strings.HasPrefix(part, "-") || strings.HasSuffix(part, "-") {
			return "", fmt.Errorf("invalid panel subdomain: %s", raw)
		}
		for _, r := range part {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return "", fmt.Errorf("invalid panel subdomain: %s", raw)
		}
	}
	return label, nil
}

type manualDNSRecord struct {
	Type    string
	Name    string
	Value   string
	TTL     string
	Proxied string
	Purpose string
}

func manualAddressRecords(apex, panelHost string, panelOnly bool, ipv4, ipv6 string) []manualDNSRecord {
	var records []manualDNSRecord
	add := func(rtype, name, value, purpose string) {
		records = append(records, manualDNSRecord{
			Type: rtype, Name: name, Value: value, TTL: "300 (or automatic)", Proxied: "DNS only (unproxied)", Purpose: purpose,
		})
	}
	if ipv4 != "" {
		if !panelOnly && apex != "" && apex != panelHost {
			add("A", apex, ipv4, "Hysteria2 configuration/apex endpoint (IPv4); used as subscription server address and TLS identity")
		} else if !panelOnly && apex != "" && panelHost == "" {
			add("A", apex, ipv4, "Hysteria2 configuration/apex endpoint (IPv4); used as subscription server address and TLS identity")
		}
		if panelHost != "" {
			add("A", panelHost, ipv4, "Panel HTTPS, subscription delivery and ACME HTTP-01 hostname (IPv4)")
		}
	}
	if ipv6 != "" {
		if !panelOnly && apex != "" && apex != panelHost {
			add("AAAA", apex, ipv6, "Hysteria2 configuration/apex endpoint (IPv6); used as subscription server address and TLS identity")
		} else if !panelOnly && apex != "" && panelHost == "" {
			add("AAAA", apex, ipv6, "Hysteria2 configuration/apex endpoint (IPv6); used as subscription server address and TLS identity")
		}
		if panelHost != "" {
			add("AAAA", panelHost, ipv6, "Panel HTTPS, subscription delivery and ACME HTTP-01 hostname (IPv6)")
		}
	}
	return records
}

func printManualDNSRecords(w io.Writer, records []manualDNSRecord) {
	if len(records) == 0 {
		return
	}
	fmt.Fprintln(w, "  Manual DNS: create these records at your DNS provider:")
	for _, r := range records {
		fmt.Fprintf(w, "    - Type: %s | Name: %s | Value: %s | TTL: %s | Proxy: %s | Purpose: %s\n",
			r.Type, r.Name, r.Value, r.TTL, r.Proxied, r.Purpose)
	}
}

func verifyManualDNSRecords(c *wizardAPIClient, records []manualDNSRecord, stdout io.Writer) error {
	deadline := time.Now().Add(manualDNSTotalTimeout)
	for _, r := range records {
		verified := false
		var lastErr error
		for {
			attemptTimeout := manualDNSPerAttemptTimeout
			if remaining := time.Until(deadline); remaining < attemptTimeout {
				attemptTimeout = remaining
			}
			if attemptTimeout <= 0 {
				break
			}
			fmt.Fprintf(stdout, "  waiting for DNS propagation: %s %s -> %s ...\n", r.Type, r.Name, r.Value)
			if err := c.dnsVerify(r.Name, r.Type, r.Value, false, attemptTimeout); err == nil {
				fmt.Fprintf(stdout, "  DNS verified: %s %s -> %s\n", r.Type, r.Name, r.Value)
				verified = true
				break
			} else {
				lastErr = err
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(manualDNSRetryDelay)
		}
		if !verified {
			if lastErr == nil {
				lastErr = errors.New("timed out waiting for DNS propagation")
			}
			return fmt.Errorf("manual DNS record %s %s -> %s was not verified: %w", r.Type, r.Name, r.Value, lastErr)
		}
	}
	return nil
}

// ensureManualWizardCertificate reuses an existing wizard certificate with the
// expected inventory name or issues a new one via HTTP-01 or manual DNS-01.
func ensureManualWizardCertificate(c *wizardAPIClient, host, certName, challenge, directory, email string, stdout, stderr io.Writer) (certificateOut, error) {
	if existing, findErr := c.findPanelCertificate(host); findErr == nil && existing.ID != "" && existing.Name == certName {
		fmt.Fprintf(stdout, "  reusing existing certificate %s (id %s, expires %s)\n", existing.Name, existing.ID, existing.NotAfter)
		return existing, nil
	}
	switch challenge {
	case "http01":
		fmt.Fprintf(stdout, "  issuing certificate for %s via ACME HTTP-01 (port 80)...\n", host)
		return c.issuePanelCertificateChallenge("", host, certName, "http01", wizardHTTP01Listen, "", directory, email, true)
	case "dns01-manual":
		fmt.Fprintf(stdout, "  preparing manual DNS-01 challenge for %s...\n", host)
		ch, err := c.prepareManualDNSChallenge(host, certName, directory, email, true)
		if err != nil {
			return certificateOut{}, err
		}
		fmt.Fprintln(stdout, "  Manual DNS: create this TXT record for ACME DNS-01 certificate issuance:")
		fmt.Fprintf(stdout, "    - Type: TXT | Name: %s | Value: %s | TTL: 300 (or automatic) | Proxy: DNS only | Purpose: ACME DNS-01 challenge for %s\n",
			ch.TXTName, ch.TXTValue, host)
		fmt.Fprintf(stdout, "  waiting up to 10 minutes for TXT propagation and certificate issuance...\n")
		cert, err := c.completeManualDNSChallenge(ch.ID)
		if err != nil {
			return certificateOut{}, err
		}
		fmt.Fprintf(stdout, "  certificate %s issued via manual DNS-01 (id %s, expires %s)\n", cert.Name, cert.ID, cert.NotAfter)
		return cert, nil
	default:
		return certificateOut{}, fmt.Errorf("unsupported manual certificate challenge %q", challenge)
	}
}
