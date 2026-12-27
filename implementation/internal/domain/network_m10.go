package domain

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

// CertificateOrigin identifies how certificate material entered the platform.
// The existing certificates.kind column remains the storage compatibility
// class; origin is the precise inventory classification used by M10.
type CertificateOrigin string

const (
	CertificateOriginSelfSigned CertificateOrigin = "self_signed"
	CertificateOriginImported   CertificateOrigin = "imported"
	CertificateOriginACME       CertificateOrigin = "acme"
)

// Certificate is the persisted certificate inventory row. CertPEM is public
// material; KeyCiphertext is envelope-encrypted and never serialized by APIs.
type Certificate struct {
	ID                 ID                `json:"id"`
	TenantID           ID                `json:"tenant_id"`
	Name               string            `json:"name"`
	Kind               string            `json:"kind"`
	Origin             CertificateOrigin `json:"origin"`
	DomainID           *ID               `json:"domain_id,omitempty"`
	ServerID           *ID               `json:"server_id,omitempty"`
	InstanceID         *ID               `json:"instance_id,omitempty"`
	Subject            string            `json:"subject"`
	SANs               []string          `json:"sans"`
	FingerprintSHA256  string            `json:"fingerprint_sha256"`
	Serial             string            `json:"serial"`
	Issuer             string            `json:"issuer"`
	NotBefore          time.Time         `json:"not_before"`
	NotAfter           time.Time         `json:"not_after"`
	CertPEM            string            `json:"cert_pem"`
	KeyCiphertext      []byte            `json:"-"`
	Status             string            `json:"status"`
	Challenge          string            `json:"challenge"`
	ACMEAccountRef     *ID               `json:"acme_account_ref,omitempty"`
	DNSProviderRef     *ID               `json:"dns_provider_ref,omitempty"`
	AutoRenew          bool              `json:"auto_renew"`
	DeployedGeneration *int64            `json:"deployed_generation,omitempty"`
	LastRenewError     string            `json:"last_renew_error,omitempty"`
	LastVerifiedAt     *time.Time        `json:"last_verified_at,omitempty"`
	RenewalStatus      string            `json:"renewal_status"`
	RenewalAttempts    int               `json:"renewal_attempts"`
	RenewalNextAt      *time.Time        `json:"renewal_next_at,omitempty"`
	KeyAlgorithm       string            `json:"key_algorithm,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
}

// ACMEAccount is tenant-scoped ACME account metadata. AccountKeyCiphertext is
// envelope-encrypted and never returned by APIs/logs.
type ACMEAccount struct {
	ID                   ID         `json:"id"`
	TenantID             ID         `json:"tenant_id"`
	Name                 string     `json:"name"`
	DirectoryURL         string     `json:"directory_url"`
	ContactEmail         string     `json:"contact_email"`
	AccountKeyCiphertext []byte     `json:"-"`
	Status               string     `json:"status"`
	LastUsedAt           *time.Time `json:"last_used_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// DNSProvider is tenant-scoped ACME DNS-01 provider metadata. Credentials are
// write-only envelope-encrypted and never serialized by APIs.
type DNSProvider struct {
	ID                    ID         `json:"id"`
	TenantID              ID         `json:"tenant_id"`
	Name                  string     `json:"name"`
	Type                  string     `json:"type"`
	Config                string     `json:"config"`
	CredentialsCiphertext []byte     `json:"-"`
	Status                string     `json:"status"`
	LastUsedAt            *time.Time `json:"last_used_at,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

func (p DNSProvider) Validate() error {
	if err := p.ID.Validate("id"); err != nil {
		return err
	}
	if err := p.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 100 || strings.ContainsAny(p.Name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if p.Type != "cloudflare" {
		return ValidationError("type", "unsupported DNS provider type")
	}
	if len(p.Config) > 8192 || !json.Valid([]byte(p.Config)) {
		return ValidationError("config", "must be valid JSON up to 8 KiB")
	}
	if p.Status != "active" && p.Status != "invalid" {
		return ValidationError("status", "must be active or invalid")
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	return nil
}

// FirewallRule is a typed H2MP-managed desired firewall rule. It never carries
// raw nftables, chain names, shell strings or arbitrary paths.
type FirewallRule struct {
	ID                ID        `json:"id"`
	TenantID          ID        `json:"tenant_id"`
	ServerID          ID        `json:"server_id"`
	InstanceID        *ID       `json:"instance_id,omitempty"`
	RuleSetGeneration int64     `json:"rule_set_generation"`
	RuleGroup         string    `json:"rule_group"`
	Description       string    `json:"description"`
	Priority          int       `json:"priority"`
	Family            string    `json:"family"`
	Protocol          string    `json:"protocol"`
	PortStart         int       `json:"port_start"`
	PortEnd           int       `json:"port_end"`
	Action            string    `json:"action"`
	SourceCIDRs       []string  `json:"source_cidrs"`
	RedirectToPort    *int      `json:"redirect_to_port,omitempty"`
	OwnerTag          string    `json:"owner_tag"`
	Enabled           bool      `json:"enabled"`
	AppliedHash       string    `json:"applied_hash,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// FirewallVerifiedRule is one bounded rule actually observed in the
// H2MP-owned inet h2mp table. It is derived from the Helper's live nftables
// read-back and is never fabricated from desired rows.
type FirewallVerifiedRule struct {
	Protocol       string `json:"protocol"`
	PortStart      int    `json:"port_start"`
	PortEnd        int    `json:"port_end"`
	Action         string `json:"action"`
	RedirectToPort int    `json:"redirect_to_port,omitempty"`
}

// FirewallState is the last observed actual inet h2mp state for a server.
type FirewallState struct {
	ServerID      ID                    `json:"server_id"`
	TenantID      ID                    `json:"tenant_id"`
	TablePresent  bool                  `json:"table_present"`
	ActualSHA256  string                `json:"actual_sha256"`
	DesiredSHA256 string                `json:"desired_sha256,omitempty"`
	ObservedAt    *time.Time            `json:"observed_at,omitempty"`
	Source        string                `json:"source"`
	LastError     string                `json:"last_error,omitempty"`
	Verification  []FirewallVerifiedRule `json:"verification,omitempty"`
}

// PortAllocation is the generalized M10 view over the existing
// port_allocations table (TCP adapter rows from M6 remain valid).
type PortAllocation struct {
	ID            ID         `json:"id"`
	TenantID      ID         `json:"tenant_id"`
	ServerID      ID         `json:"server_id"`
	InstanceID    *ID        `json:"instance_id,omitempty"`
	Protocol      string     `json:"protocol"`
	PortStart     int        `json:"port_start"`
	PortEnd       int        `json:"port_end"`
	Purpose       string     `json:"purpose"`
	Status        string     `json:"status"`
	CreatedAt     time.Time  `json:"created_at"`
	ReleasedAt    *time.Time `json:"released_at,omitempty"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	CheckStatus   string     `json:"check_status"`
}

// HoppingProfile is a validated Hysteria 2 client port-hopping profile. The
// server Core keeps one base listen port; the helper manages redirect rules.
type HoppingProfile struct {
	ID         ID     `json:"id"`
	TenantID   ID     `json:"tenant_id"`
	ServerID   ID     `json:"server_id"`
	InstanceID ID     `json:"instance_id"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	// PortSet is the canonical normalized UDP port set (individual ports and
	// inclusive ranges separated by commas, e.g. "443,8443,2053-2096").
	// PortStart/PortEnd are compatibility bounds derived from the first and
	// last port of PortSet; contiguous range semantics come only from PortSet.
	PortSet            string     `json:"port_set"`
	PortStart          int        `json:"port_start"`
	PortEnd            int        `json:"port_end"`
	IntervalMode       string     `json:"interval_mode"`
	IntervalSeconds    *int       `json:"interval_seconds,omitempty"`
	MinIntervalSeconds *int       `json:"min_interval_seconds,omitempty"`
	MaxIntervalSeconds *int       `json:"max_interval_seconds,omitempty"`
	Enabled            bool       `json:"enabled"`
	Status             string     `json:"status"`
	Version            uint64     `json:"version"`
	LastError          string     `json:"last_error,omitempty"`
	AppliedAt          *time.Time `json:"applied_at,omitempty"`
	LastSnapshotID     string     `json:"last_snapshot_id,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	DeletedAt          *time.Time `json:"deleted_at,omitempty"`
}

var fqdnLabelPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidateDomainName validates a lowercase FQDN suitable for a certificate
// SAN / ACME order. Wildcards are rejected for HTTP-01.
func ValidateDomainName(field, value string) error {
	v := strings.TrimSpace(value)
	if len(v) < 1 || len(v) > 253 || strings.ContainsAny(v, " \t\r\n/\\:@?#[]*") {
		return ValidationError(field, "must be a valid FQDN without wildcard/scheme/port")
	}
	v = strings.ToLower(v)
	labels := strings.Split(v, ".")
	if len(labels) < 2 {
		return ValidationError(field, "must contain at least two DNS labels")
	}
	for _, label := range labels {
		if !fqdnLabelPattern.MatchString(label) {
			return ValidationError(field, "contains an invalid DNS label")
		}
	}
	if _, err := netip.ParseAddr(v); err == nil {
		return ValidationError(field, "must be a DNS name, not an IP address")
	}
	return nil
}

// ValidateEmail validates a bounded ASCII contact email for ACME account
// registration without accepting header/control injection.
func ValidateEmail(field, value string) error {
	v := strings.TrimSpace(value)
	if len(v) < 5 || len(v) > 254 || strings.ContainsAny(v, " \t\r\n<>\"'\\") || strings.Count(v, "@") != 1 {
		return ValidationError(field, "must be a valid contact email address")
	}
	local, domain, _ := strings.Cut(v, "@")
	if local == "" || len(local) > 64 || strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") {
		return ValidationError(field, "must be a valid contact email address")
	}
	if err := ValidateDomainName(field, domain); err != nil {
		return ValidationError(field, "must be a valid contact email address")
	}
	return nil
}

// ValidateCertificateSANs validates and normalizes certificate SANs.
func ValidateCertificateSANs(sans []string) ([]string, error) {
	if len(sans) == 0 || len(sans) > 32 {
		return nil, ValidationError("sans", "1-32 SANs are required")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(sans))
	for _, raw := range sans {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" || len(v) > 253 || strings.ContainsAny(v, "\x00\r\n /\\:") {
			return nil, ValidationError("sans", "invalid SAN value")
		}
		if ip, err := netip.ParseAddr(v); err == nil {
			normalized := ip.String()
			if !seen[normalized] {
				seen[normalized] = true
				out = append(out, normalized)
			}
			continue
		}
		if err := ValidateDomainName("sans", v); err != nil {
			return nil, err
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}

// ValidateFirewallRule validates a desired rule row. M10 intentionally
// restricts managed rules to accept/redirect (no drop) to avoid accidental
// administrator lockout; no arbitrary nft expressions are representable.
func ValidateFirewallRule(rule *FirewallRule) error {
	if rule == nil {
		return ValidationError("rule", "rule is required")
	}
	rule.RuleGroup = strings.TrimSpace(rule.RuleGroup)
	if rule.RuleGroup == "" {
		rule.RuleGroup = "default"
	}
	if len(rule.RuleGroup) > 64 || !regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`).MatchString(rule.RuleGroup) {
		return ValidationError("rule_group", "must be 1-64 lowercase safe characters")
	}
	if len(rule.Description) > 256 || strings.ContainsAny(rule.Description, "\x00\r\n") {
		return ValidationError("description", "must be at most 256 safe characters")
	}
	if rule.Priority == 0 {
		rule.Priority = 100
	}
	if rule.Priority < 1 || rule.Priority > 1000 {
		return ValidationError("priority", "must be between 1 and 1000")
	}
	if rule.Family != "ipv4" && rule.Family != "ipv6" {
		return ValidationError("family", "must be ipv4 or ipv6")
	}
	if rule.Protocol != "udp" && rule.Protocol != "tcp" {
		return ValidationError("protocol", "must be udp or tcp")
	}
	if err := ValidatePortRange("port_range", rule.PortStart, rule.PortEnd); err != nil {
		return err
	}
	switch rule.Action {
	case "accept", "redirect":
	default:
		return ValidationError("action", "only accept and redirect are allowed for managed rules")
	}
	if len(rule.SourceCIDRs) > 16 {
		return ValidationError("source_cidrs", "at most 16 source CIDRs")
	}
	normalized := make([]string, 0, len(rule.SourceCIDRs))
	for _, raw := range rule.SourceCIDRs {
		prefix, err := parseCIDR(raw)
		if err != nil {
			return ValidationError("source_cidrs", "invalid source CIDR")
		}
		normalized = append(normalized, prefix)
	}
	rule.SourceCIDRs = normalized
	if rule.Action == "redirect" {
		if rule.RedirectToPort == nil || *rule.RedirectToPort < 1 || *rule.RedirectToPort > 65535 {
			return ValidationError("redirect_to_port", "redirect rules require a target port 1-65535")
		}
		if rule.Protocol != "udp" && rule.Protocol != "tcp" {
			return ValidationError("protocol", "invalid protocol")
		}
	} else if rule.RedirectToPort != nil {
		return ValidationError("redirect_to_port", "only redirect rules may set redirect_to_port")
	}
	if rule.OwnerTag != "" && rule.OwnerTag != "h2mp" {
		return ValidationError("owner_tag", "only h2mp-owned rules are allowed")
	}
	rule.OwnerTag = "h2mp"
	return nil
}

func parseCIDR(raw string) (string, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	return prefix.Masked().String(), nil
}

// ValidateHoppingProfile validates pinned-Core port-hopping semantics:
// UDP port set (individual ports/ranges, 1..65535, at most 4096 unique ports);
// fixed interval >=5s; random min/max both set with 5 <= min <= max.
// Legacy callers that only supply PortStart/PortEnd are migrated to PortSet.
func ValidateHoppingProfile(p *HoppingProfile) error {
	if p == nil {
		return ValidationError("profile", "profile is required")
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len(p.Name) > 100 || strings.ContainsAny(p.Name, "\x00\r\n") {
		return ValidationError("name", "must be 1-100 safe characters")
	}
	if p.Protocol == "" {
		p.Protocol = "udp"
	}
	if p.Protocol != "udp" {
		return ValidationError("protocol", "only udp port hopping is supported")
	}
	if strings.TrimSpace(p.PortSet) == "" {
		if p.PortStart < 1 || p.PortEnd > 65535 || p.PortStart > p.PortEnd {
			return ValidationError("port_range", "must be a valid UDP port range")
		}
		if p.PortEnd-p.PortStart+1 > MaxHoppingPorts {
			return ValidationError("port_range", "range may contain at most %d ports", MaxHoppingPorts)
		}
		p.PortSet = PortSetFromRange(p.PortStart, p.PortEnd)
	}
	intervals, err := ParsePortSet(p.PortSet)
	if err != nil {
		return err
	}
	p.PortSet = FormatPortSet(intervals)
	p.PortStart = intervals[0].Start
	p.PortEnd = intervals[len(intervals)-1].End
	switch p.IntervalMode {
	case "fixed":
		if p.IntervalSeconds == nil || *p.IntervalSeconds < 5 || *p.IntervalSeconds > 86400 {
			return ValidationError("interval_seconds", "fixed interval must be 5-86400 seconds")
		}
		if p.MinIntervalSeconds != nil || p.MaxIntervalSeconds != nil {
			return ValidationError("interval_seconds", "random interval fields must not be set in fixed mode")
		}
	case "random":
		if p.MinIntervalSeconds == nil || p.MaxIntervalSeconds == nil {
			return ValidationError("interval_seconds", "random mode requires both min and max intervals")
		}
		if *p.MinIntervalSeconds < 5 || *p.MaxIntervalSeconds < *p.MinIntervalSeconds || *p.MaxIntervalSeconds > 86400 {
			return ValidationError("interval_seconds", "random interval must satisfy 5 <= min <= max <= 86400")
		}
		if p.IntervalSeconds != nil {
			return ValidationError("interval_seconds", "fixed interval must not be set in random mode")
		}
	default:
		return ValidationError("interval_mode", "must be fixed or random")
	}
	if p.Status == "" {
		p.Status = "pending"
	}
	return nil
}
