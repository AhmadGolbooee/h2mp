package domain

import (
	"regexp"
	"strings"
	"time"
)

var panelLabelPattern = regexp.MustCompile(`^[a-z0-9]{5}$`)
var panelSubdomainLabelPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// TenantDomainMapping stores the separated Panel hostname and Hysteria2 apex
// domain configuration for a tenant. The apex domain is used in all Hysteria2
// client subscriptions/configs; the panel is served on an explicitly chosen or
// randomly generated subdomain under the same apex. Existing installations
// without a mapping retain legacy behavior.
type TenantDomainMapping struct {
	TenantID           ID         `json:"tenant_id"`
	ApexDomain         string     `json:"apex_domain"`
	PanelLabel         string     `json:"panel_label"`
	PanelHostname      string     `json:"panel_hostname"`
	DNSProviderID      *ID        `json:"dns_provider_id,omitempty"`
	PanelCertificateID *ID        `json:"panel_certificate_id,omitempty"`
	ApexCertificateID  *ID        `json:"apex_certificate_id,omitempty"`
	DNSAddresses       []string   `json:"dns_addresses"`
	VerifiedAt         *time.Time `json:"verified_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	Version            Version    `json:"version"`
}

// ValidPanelLabel reports whether label is exactly five lowercase
// alphanumeric characters and not all digits.
func ValidPanelLabel(label string) bool {
	if !panelLabelPattern.MatchString(label) {
		return false
	}
	hasLetter := false
	for _, ch := range label {
		if ch >= 'a' && ch <= 'z' {
			hasLetter = true
			break
		}
	}
	return hasLetter
}

// ValidPanelSubdomain reports whether label is a valid lowercase relative DNS
// subdomain under the apex domain (one or more DNS labels, no wildcard/scheme/
// port). Single-label and multi-label panel subdomains are supported; the
// legacy 5-character random labels remain valid.
func ValidPanelSubdomain(label string) bool {
	if label == "" || len(label) > 253 || strings.HasPrefix(label, ".") || strings.HasSuffix(label, ".") || strings.Contains(label, "..") {
		return false
	}
	labels := strings.Split(label, ".")
	for _, part := range labels {
		if !panelSubdomainLabelPattern.MatchString(part) {
			return false
		}
	}
	return true
}

// NormalizePanelHostname lowercases and validates a panel hostname under apex.
func NormalizePanelHostname(hostname string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
}

func (m TenantDomainMapping) Validate() error {
	if err := m.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := ValidateDomainName("apex_domain", m.ApexDomain); err != nil {
		return err
	}
	apex := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(m.ApexDomain), "."))
	if apex != m.ApexDomain {
		return ValidationError("apex_domain", "must be normalized lowercase")
	}
	if !ValidPanelSubdomain(m.PanelLabel) {
		return ValidationError("panel_label", "must be a valid lowercase panel subdomain under the apex domain")
	}
	panel := NormalizePanelHostname(m.PanelHostname)
	if panel == "" || panel == m.ApexDomain {
		return ValidationError("panel_hostname", "must be distinct from the apex domain")
	}
	if err := ValidateDomainName("panel_hostname", panel); err != nil {
		return err
	}
	if panel != m.PanelLabel+"."+m.ApexDomain {
		return ValidationError("panel_hostname", "must equal <panel_label>.<apex_domain>")
	}
	if len(m.DNSAddresses) > 16 {
		return ValidationError("dns_addresses", "too many addresses")
	}
	for _, addr := range m.DNSAddresses {
		if strings.ContainsAny(addr, " \t\r\n\x00") || len(addr) > 64 {
			return ValidationError("dns_addresses", "invalid address")
		}
	}
	if m.CreatedAt.IsZero() || m.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if m.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}
