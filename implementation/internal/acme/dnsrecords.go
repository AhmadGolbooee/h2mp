// Address-record management (A/AAAA) on the existing Cloudflare provider.
// This extends the DNS-01 CloudflareProvider with idempotent, narrowly
// scoped record upserts for installer-driven hostnames. It intentionally
// does NOT introduce a second DNS provider and never touches unrelated
// records: every operation is bound to one zone (resolved from the target
// hostname) and one exact record name.
package acme

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// AddressRecordType enumerates the supported address record types.
type AddressRecordType string

const (
	RecordTypeA    AddressRecordType = "A"
	RecordTypeAAAA AddressRecordType = "AAAA"
)

// ZoneRef identifies a resolved Cloudflare zone.
type ZoneRef struct {
	ID   string
	Name string
}

// AddressRecord mirrors one A/AAAA record as stored by the provider.
type AddressRecord struct {
	ZoneID   string            `json:"zone_id"`
	RecordID string            `json:"id"`
	Name     string            `json:"name"`
	Type     AddressRecordType `json:"type"`
	Content  string            `json:"content"`
	Proxied  bool              `json:"proxied"`
	TTL      int               `json:"ttl"`
}

// ErrAddressConflict reports a same-type record with different content.
// The wizard must stop and ask; the provider never silently replaces it.
var ErrAddressConflict = errors.New("conflicting DNS record exists with different content")

// ConflictError carries the offending record contents for safe display.
type ConflictError struct {
	Name    string
	Type    AddressRecordType
	Content string
	Extra   []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s: %s record %s points to %q (existing related records: %v)",
		ErrAddressConflict.Error(), e.Type, e.Name, e.Content, e.Extra)
}

// NormalizeHostname lowercases, strips the trailing dot and validates label
// structure. Wildcards are rejected: address records are for exact hosts.
func NormalizeHostname(input string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(input), ".")))
	if host == "" {
		return "", errors.New("hostname is required")
	}
	if strings.Contains(host, "*") {
		return "", errors.New("wildcard hostnames are not supported for address records")
	}
	if len(host) > 253 {
		return "", errors.New("hostname exceeds 253 characters")
	}
	if strings.ContainsAny(host, " \t\r\n/\\:@?#[]_%") {
		return "", errors.New("hostname contains invalid characters")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return "", errors.New("hostname has an empty or oversized label")
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return "", fmt.Errorf("hostname label %q contains invalid characters", label)
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("hostname label %q must not start or end with a hyphen", label)
		}
	}
	return host, nil
}

// ValidateAddressContent checks that content is a literal IP matching the
// record type. Content-based safety rules depend on literal addresses.
func ValidateAddressContent(recordType AddressRecordType, content string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(content))
	if ip == nil {
		return "", errors.New("record content must be a literal IP address")
	}
	switch recordType {
	case RecordTypeA:
		if ip.To4() == nil {
			return "", errors.New("A record content must be an IPv4 address")
		}
	case RecordTypeAAAA:
		if ip.To4() != nil {
			return "", errors.New("AAAA record content must be an IPv6 address")
		}
	default:
		return "", errors.New("unsupported address record type")
	}
	return ip.String(), nil
}

// ResolveZone finds the active zone owning fqdn (longest suffix match on the
// Cloudflare side) and returns its ID and name. It is the same resolution the
// DNS-01 challenge uses, exposed for installer scoping and preflight.
func (p *CloudflareProvider) ResolveZone(ctx context.Context, fqdn string) (ZoneRef, error) {
	parts := strings.Split(strings.TrimSuffix(fqdn, "."), ".")
	for i := 0; i < len(parts)-1; i++ {
		candidate := strings.Join(parts[i:], ".")
		q := url.Values{}
		q.Set("name", candidate)
		q.Set("status", "active")
		var out struct {
			Result []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"result"`
		}
		if err := p.do(ctx, http.MethodGet, "/zones?"+q.Encode(), nil, &out); err != nil {
			return ZoneRef{}, err
		}
		if len(out.Result) > 0 && out.Result[0].ID != "" {
			return ZoneRef{ID: out.Result[0].ID, Name: out.Result[0].Name}, nil
		}
	}
	return ZoneRef{}, errors.New("DNS zone was not found for the requested domain")
}

// PreflightToken verifies the token can enumerate zones (Zone:Read).
func (p *CloudflareProvider) PreflightToken(ctx context.Context) error {
	var out struct {
		Result []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	q := url.Values{}
	q.Set("per_page", "1")
	if err := p.do(ctx, http.MethodGet, "/zones?"+q.Encode(), nil, &out); err != nil {
		return fmt.Errorf("token cannot list zones (Zone:Read missing or invalid token): %w", err)
	}
	return nil
}

// PreflightZone verifies the token can resolve the target zone and, when
// probe is true, performs a create/delete TXT round trip under
// _acme-challenge-wizard.<fqdn> to prove DNS:Edit without touching real
// records. The probe record name is install-specific and never used by ACME.
func (p *CloudflareProvider) PreflightZone(ctx context.Context, fqdn string, probe bool) (ZoneRef, error) {
	zone, err := p.ResolveZone(ctx, fqdn)
	if err != nil {
		return ZoneRef{}, fmt.Errorf("zone lookup for %s failed: %w", fqdn, err)
	}
	if !probe {
		return zone, nil
	}
	// The user-controlled part is validated; the fixed probe label keeps the
	// underscore mandated by the DNS-01 TXT convention (RFC 1035 allows "_"
	// labels, but NormalizeHostname rejects them for operator input).
	if _, err := NormalizeHostname(fqdn); err != nil {
		return ZoneRef{}, err
	}
	probeHost := "_acme-challenge-wizard." + fqdn
	record, err := p.CreateTXT(ctx, probeHost, "h2mp-wizard-preflight-delete-me")
	if err != nil {
		return ZoneRef{}, fmt.Errorf("token cannot create records in zone %s (DNS:Edit missing): %w", zone.Name, err)
	}
	if err := p.DeleteTXT(ctx, record); err != nil {
		// Leave no probe garbage behind; a failed delete is still a hard error.
		return ZoneRef{}, fmt.Errorf("probe record cleanup failed in zone %s: %w", zone.Name, err)
	}
	return zone, nil
}

type cfRecordListOut struct {
	Result []AddressRecord `json:"result"`
}

// NameHasRecords reports whether any DNS record already exists at the exact
// hostname (any type). Used for panel-label collision checks before activation.
func (p *CloudflareProvider) NameHasRecords(ctx context.Context, hostname string) (bool, error) {
	host, err := NormalizeHostname(hostname)
	if err != nil {
		return false, err
	}
	zone, err := p.ResolveZone(ctx, host)
	if err != nil {
		return false, err
	}
	q := url.Values{}
	q.Set("name", host)
	q.Set("per_page", "100")
	var out struct {
		Result []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"result"`
	}
	if err := p.do(ctx, http.MethodGet, "/zones/"+url.PathEscape(zone.ID)+"/dns_records?"+q.Encode(), nil, &out); err != nil {
		return false, err
	}
	for _, rec := range out.Result {
		if strings.TrimSuffix(strings.ToLower(rec.Name), ".") == host {
			return true, nil
		}
	}
	return false, nil
}

func (p *CloudflareProvider) listAddressRecords(ctx context.Context, zoneID, name string, recordType AddressRecordType) ([]AddressRecord, error) {
	q := url.Values{}
	q.Set("type", string(recordType))
	q.Set("name", name)
	q.Set("per_page", "100")
	var out cfRecordListOut
	if err := p.do(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/dns_records?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// UpsertAddressRecordResult reports what the upsert did. Idempotent: an
// existing exact record is returned unchanged; exact duplicates created by
// earlier interrupted runs are pruned; a same-type record with different
// content aborts with ErrAddressConflict and touches nothing.
type UpsertAddressRecordResult struct {
	Zone          ZoneRef
	Record        AddressRecord
	Created       bool
	Updated       bool
	FoundExisting bool
	PrunedDupes   int
}

// UpsertAddressRecord creates or verifies exactly one address record:
// zone = ResolveZone(hostname), scope = {type, exact name}, content must be
// a literal IP. Unrelated records (other names, other types, TXT, MX, ...)
// are never read or modified. Proxied records force TTL auto (1) as the
// Cloudflare API requires.
func (p *CloudflareProvider) UpsertAddressRecord(ctx context.Context, hostname string, recordType AddressRecordType, content string, proxied bool, ttl int) (UpsertAddressRecordResult, error) {
	return p.upsertAddressRecord(ctx, hostname, recordType, content, proxied, ttl, false)
}

// ReplaceAddressRecord creates/verifies an address record like
// UpsertAddressRecord, but when exactly one same-type/same-name record exists
// with a different content it updates that record to the requested content.
// It is used by Remote Node DNS provisioning so a node can take ownership of
// the apex endpoint record; ambiguous multiple conflicting records still fail
// closed.
func (p *CloudflareProvider) ReplaceAddressRecord(ctx context.Context, hostname string, recordType AddressRecordType, content string, proxied bool, ttl int) (UpsertAddressRecordResult, error) {
	return p.upsertAddressRecord(ctx, hostname, recordType, content, proxied, ttl, true)
}

func (p *CloudflareProvider) upsertAddressRecord(ctx context.Context, hostname string, recordType AddressRecordType, content string, proxied bool, ttl int, replace bool) (UpsertAddressRecordResult, error) {
	var result UpsertAddressRecordResult
	host, err := NormalizeHostname(hostname)
	if err != nil {
		return result, err
	}
	ip, err := ValidateAddressContent(recordType, content)
	if err != nil {
		return result, err
	}
	zone, err := p.ResolveZone(ctx, host)
	if err != nil {
		return result, err
	}
	result.Zone = zone
	existing, err := p.listAddressRecords(ctx, zone.ID, host, recordType)
	if err != nil {
		return result, err
	}
	var matches, conflicts []AddressRecord
	for _, rec := range existing {
		if rec.Type != recordType || strings.TrimSuffix(rec.Name, ".") != host {
			continue
		}
		if strings.TrimSpace(rec.Content) == ip {
			matches = append(matches, rec)
		} else {
			conflicts = append(conflicts, rec)
		}
	}
	if len(conflicts) > 0 {
		contents := make([]string, 0, len(conflicts))
		for _, rec := range conflicts {
			contents = append(contents, rec.Content)
		}
		if !replace || len(conflicts) != 1 {
			return result, &ConflictError{Name: host, Type: recordType, Content: conflicts[0].Content, Extra: contents}
		}
		existingRec := conflicts[0]
		if ttl <= 0 {
			ttl = 300
		}
		if proxied {
			ttl = 1
		}
		var out struct {
			Result AddressRecord `json:"result"`
		}
		body := map[string]any{
			"type": string(recordType), "name": host, "content": ip, "ttl": ttl, "proxied": proxied,
		}
		if err := p.do(ctx, http.MethodPut, "/zones/"+url.PathEscape(zone.ID)+"/dns_records/"+url.PathEscape(existingRec.RecordID), body, &out); err != nil {
			return result, fmt.Errorf("update %s record for %s failed: %w", recordType, host, err)
		}
		if out.Result.RecordID == "" {
			out.Result.RecordID = existingRec.RecordID
		}
		out.Result.ZoneID = zone.ID
		out.Result.Name = host
		out.Result.Type = recordType
		out.Result.Content = ip
		out.Result.Proxied = proxied
		out.Result.TTL = ttl
		result.Record = out.Result
		result.Updated = true
		return result, nil
	}
	if len(matches) > 0 {
		result.Record = matches[0]
		result.FoundExisting = true
		// Prune identical duplicates from earlier interrupted runs; the kept
		// record is verified below, so behavior stays deterministic.
		for _, dupe := range matches[1:] {
			if err := p.do(ctx, http.MethodDelete, "/zones/"+url.PathEscape(zone.ID)+"/dns_records/"+url.PathEscape(dupe.RecordID), nil, nil); err != nil {
				return result, fmt.Errorf("duplicate record cleanup failed: %w", err)
			}
			result.PrunedDupes++
		}
		return result, nil
	}
	if ttl <= 0 {
		ttl = 300
	}
	if proxied {
		ttl = 1 // Cloudflare "auto" TTL, required for proxied records.
	}
	var out struct {
		Result AddressRecord `json:"result"`
	}
	body := map[string]any{
		"type": string(recordType), "name": host, "content": ip, "ttl": ttl, "proxied": proxied,
	}
	if err := p.do(ctx, http.MethodPost, "/zones/"+url.PathEscape(zone.ID)+"/dns_records", body, &out); err != nil {
		return result, fmt.Errorf("create %s record for %s failed: %w", recordType, host, err)
	}
	if out.Result.RecordID == "" {
		return result, errors.New("DNS provider did not return a record id")
	}
	out.Result.ZoneID = zone.ID
	out.Result.Name = host
	out.Result.Content = ip
	result.Record = out.Result
	result.Created = true
	return result, nil
}

// lookupAddressIPs resolves via the system resolver, or via the deterministic
// test-only H2MP_ACME_DNS_FIXTURE map ("host=ip,host=ip") when set.
func lookupAddressIPs(ctx context.Context, network, host string) ([]net.IP, error) {
	if fixture := strings.TrimSpace(os.Getenv("H2MP_ACME_DNS_FIXTURE")); fixture != "" {
		var ips []net.IP
		foundHost := false
		for _, pair := range strings.Split(fixture, ",") {
			parts := strings.SplitN(strings.TrimSpace(pair), "=", 2)
			if len(parts) != 2 {
				continue
			}
			name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(parts[0]), "."))
			if name != host {
				continue
			}
			foundHost = true
			ip := net.ParseIP(strings.TrimSpace(parts[1]))
			if ip == nil {
				continue
			}
			if network == "ip4" && ip.To4() == nil {
				continue
			}
			if network == "ip6" && ip.To4() != nil {
				continue
			}
			ips = append(ips, ip)
		}
		if !foundHost || len(ips) == 0 {
			return nil, fmt.Errorf("test DNS fixture has no matching %s address for %s", network, host)
		}
		return ips, nil
	}
	return net.DefaultResolver.LookupIP(ctx, network, host)
}

// CheckAddressRecordResolution verifies public DNS resolution. For DNS-only
// records the resolved address must equal content; for proxied records any
// non-empty answer set is accepted (Cloudflare edge IPs are expected) — the
// origin IP must never leak through proxied resolution.
func CheckAddressRecordResolution(ctx context.Context, hostname string, recordType AddressRecordType, content string, requireContentMatch bool, timeout time.Duration) ([]net.IP, error) {
	host, err := NormalizeHostname(hostname)
	if err != nil {
		return nil, err
	}
	ip, err := ValidateAddressContent(recordType, content)
	if err != nil {
		return nil, err
	}
	want := net.ParseIP(ip)
	network := "ip4"
	if recordType == RecordTypeAAAA {
		network = "ip6"
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		addrs, lookupErr := lookupAddressIPs(lookupCtx, network, host)
		cancel()
		if lookupErr == nil && len(addrs) > 0 {
			if !requireContentMatch {
				leaked := false
				for _, addr := range addrs {
					if addr.Equal(want) {
						leaked = true
						break
					}
				}
				if !leaked {
					return addrs, nil
				}
				lastErr = fmt.Errorf("%s is proxied but resolves to origin address %s", host, ip)
			} else {
				for _, addr := range addrs {
					if addr.Equal(want) {
						return addrs, nil
					}
				}
				lastErr = fmt.Errorf("%s resolves to %v, want %s", host, addrs, ip)
			}
		} else if lookupErr != nil {
			lastErr = lookupErr
		}
		if time.Now().After(deadline) {
			if lastErr == nil {
				lastErr = errors.New("DNS resolution timed out")
			}
			return nil, fmt.Errorf("address record verification failed: %w", lastErr)
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("address record verification cancelled")
		case <-time.After(2 * time.Second):
		}
	}
}
