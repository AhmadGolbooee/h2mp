package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// SubscriptionStatus is the closed subscription lifecycle state.
type SubscriptionStatus string

const (
	SubscriptionActive        SubscriptionStatus = "active"
	SubscriptionExpired       SubscriptionStatus = "expired"
	SubscriptionQuotaExceeded SubscriptionStatus = "quota_exceeded"
	SubscriptionRevoked       SubscriptionStatus = "revoked"
)

func (s SubscriptionStatus) Valid() bool {
	return s == SubscriptionActive || s == SubscriptionExpired || s == SubscriptionQuotaExceeded || s == SubscriptionRevoked
}

// Subscription format identifiers accepted by the renderer/public endpoint.
// The first four are legacy compatibility fragments; the last three are
// complete native client configurations.
const (
	SubscriptionFormatURI         = "uri"
	SubscriptionFormatClash       = "clash"
	SubscriptionFormatSingBox     = "singbox"
	SubscriptionFormatJSON        = "json"
	SubscriptionFormatXray        = "xray"
	SubscriptionFormatSingBoxFull = "singbox-full"
	SubscriptionFormatMihomo      = "mihomo"
	// Fragment delivery aliases for the two JSON client formats. They are
	// resolved at render time to the base format with TLS/TCP fragmentation
	// fields enabled for backward compatibility only and are not persisted in
	// subscription format lists. Hysteria2 runs over QUIC/UDP, so these
	// TCP/TLS fragmentation fields are inert and the aliases are deprecated
	// and never recommended or auto-selected.
	SubscriptionFormatXrayFragment        = "xray-fragment"
	SubscriptionFormatSingBoxFullFragment = "singbox-full-fragment"
)

// NormalizeSubscriptionFormat resolves fragment-mode aliases to their base
// format identifier and reports whether fragment mode was requested.
func NormalizeSubscriptionFormat(format string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case SubscriptionFormatXrayFragment:
		return SubscriptionFormatXray, true
	case SubscriptionFormatSingBoxFullFragment:
		return SubscriptionFormatSingBoxFull, true
	default:
		return strings.ToLower(strings.TrimSpace(format)), false
	}
}

// SupportedSubscriptionFormats is the closed format allowlist.
func SupportedSubscriptionFormats() []string {
	return []string{
		SubscriptionFormatURI, SubscriptionFormatClash, SubscriptionFormatSingBox, SubscriptionFormatJSON,
		SubscriptionFormatXray, SubscriptionFormatSingBoxFull, SubscriptionFormatMihomo,
	}
}

// NativeSubscriptionFormats returns the three complete native client formats.
func NativeSubscriptionFormats() []string {
	return []string{SubscriptionFormatXray, SubscriptionFormatSingBoxFull, SubscriptionFormatMihomo}
}

// DefaultSubscriptionFormats returns the formats enabled for new profiles and
// subscriptions when none are explicitly configured.
func DefaultSubscriptionFormats() []string {
	return []string{
		SubscriptionFormatURI, SubscriptionFormatClash, SubscriptionFormatSingBox, SubscriptionFormatJSON,
		SubscriptionFormatXray, SubscriptionFormatSingBoxFull, SubscriptionFormatMihomo,
	}
}

// IsNativeSubscriptionFormat reports whether f is a complete native format.
func IsNativeSubscriptionFormat(f string) bool {
	switch f {
	case SubscriptionFormatXray, SubscriptionFormatSingBoxFull, SubscriptionFormatMihomo:
		return true
	default:
		return false
	}
}

// ValidSubscriptionFormat reports whether f is in the closed format allowlist.
func ValidSubscriptionFormat(f string) bool {
	switch f {
	case SubscriptionFormatURI, SubscriptionFormatClash, SubscriptionFormatSingBox, SubscriptionFormatJSON,
		SubscriptionFormatXray, SubscriptionFormatSingBoxFull, SubscriptionFormatMihomo:
		return true
	default:
		return false
	}
}

// Subscription is a client subscription token record. TokenHash is a keyed
// HMAC verifier and TokenCiphertext is an envelope-encrypted copy of the full
// token under the master key (record-bound AAD) so the administrator Web Panel
// can display subscription links persistently. Neither field is serialized.
type Subscription struct {
	ID              ID                 `json:"id"`
	TenantID        ID                 `json:"tenant_id"`
	UserID          ID                 `json:"user_id"`
	AccessProfileID ID                 `json:"access_profile_id"`
	Label           string             `json:"label"`
	TokenPrefix     string             `json:"token_prefix"`
	TokenHash       string             `json:"-"`
	TokenCiphertext []byte             `json:"-"`
	Status          SubscriptionStatus `json:"status"`
	Formats         string             `json:"formats"`
	ExpiresAt       *time.Time         `json:"expires_at,omitempty"`
	LastFetchedAt   *time.Time         `json:"last_fetched_at,omitempty"`
	FetchCount      int64              `json:"fetch_count"`
	RotatedAt       *time.Time         `json:"rotated_at,omitempty"`
	// MaxConcurrentConnections is the per-subscription live connection cap
	// shared across every Interface linked to the subscription's access
	// profile. Zero explicitly means unlimited.
	MaxConcurrentConnections int       `json:"max_concurrent_connections"`
	CreatedAt                time.Time `json:"created_at"`
	UpdatedAt                time.Time `json:"updated_at"`
	Version                  Version   `json:"version"`
}

// MaxSubscriptionConcurrentConnectionsUpperBound bounds stored limits.
const MaxSubscriptionConcurrentConnectionsUpperBound = 100000

// ValidateMaxConcurrentConnections validates an explicit concurrent
// connection limit: 0 means unlimited, positive integers are bounded.
func ValidateMaxConcurrentConnections(limit int) error {
	if limit < 0 || limit > MaxSubscriptionConcurrentConnectionsUpperBound {
		return ValidationError("max_concurrent_connections", "must be 0 (unlimited) or between 1 and %d", MaxSubscriptionConcurrentConnectionsUpperBound)
	}
	return nil
}

// ParseSubscriptionFormats parses and validates the stored JSON formats array.
func ParseSubscriptionFormats(raw string, requireNonEmpty bool) ([]string, error) {
	if err := validateJSONStringArray("formats", raw, 16, 32); err != nil {
		return nil, err
	}
	var formats []string
	if err := json.Unmarshal([]byte(raw), &formats); err != nil {
		return nil, ValidationError("formats", "invalid JSON array")
	}
	if requireNonEmpty && len(formats) == 0 {
		return nil, ValidationError("formats", "at least one format is required")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(formats))
	for _, f := range formats {
		f = strings.ToLower(strings.TrimSpace(f))
		if !ValidSubscriptionFormat(f) {
			return nil, ValidationError("formats", "unsupported subscription format %q", f)
		}
		if seen[f] {
			return nil, ValidationError("formats", "duplicate subscription format")
		}
		seen[f] = true
		out = append(out, f)
	}
	return out, nil
}

// SubscriptionFormatsJSON normalizes an allowlisted format list to JSON.
func SubscriptionFormatsJSON(formats []string, requireNonEmpty bool) (string, error) {
	if len(formats) > 16 {
		return "", ValidationError("formats", "too many formats")
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(formats))
	for _, f := range formats {
		f = strings.ToLower(strings.TrimSpace(f))
		if !ValidSubscriptionFormat(f) {
			return "", ValidationError("formats", "unsupported subscription format %q", f)
		}
		if seen[f] {
			return "", ValidationError("formats", "duplicate subscription format")
		}
		seen[f] = true
		clean = append(clean, f)
	}
	if requireNonEmpty && len(clean) == 0 {
		return "", ValidationError("formats", "at least one format is required")
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return "", ValidationError("formats", "invalid format list")
	}
	return string(raw), nil
}

func (s Subscription) Validate() error {
	if err := s.ID.Validate("id"); err != nil {
		return err
	}
	if err := s.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := s.UserID.Validate("user_id"); err != nil {
		return err
	}
	if err := s.AccessProfileID.Validate("access_profile_id"); err != nil {
		return err
	}
	if len(s.Label) > 128 || strings.ContainsAny(s.Label, "\x00\r\n") {
		return ValidationError("label", "invalid label")
	}
	if len(s.TokenPrefix) < 1 || len(s.TokenPrefix) > 32 || strings.ContainsAny(s.TokenPrefix, "\x00\r\n") {
		return ValidationError("token_prefix", "invalid token prefix")
	}
	if len(s.TokenHash) < 32 || len(s.TokenHash) > 128 || strings.ContainsAny(s.TokenHash, "\x00\r\n") {
		return ValidationError("token_hash", "invalid token verifier")
	}
	if len(s.TokenCiphertext) > 2048 {
		return ValidationError("token_ciphertext", "exceeds limit")
	}
	if !s.Status.Valid() {
		return ValidationError("status", "invalid subscription status")
	}
	if _, err := ParseSubscriptionFormats(s.Formats, true); err != nil {
		return err
	}
	if s.FetchCount < 0 {
		return ValidationError("fetch_count", "must be non-negative")
	}
	if err := ValidateMaxConcurrentConnections(s.MaxConcurrentConnections); err != nil {
		return err
	}
	if s.CreatedAt.IsZero() || s.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if s.UpdatedAt.Before(s.CreatedAt) {
		return ValidationError("updated_at", "must not be before created_at")
	}
	if s.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// ProfileInstance links an access profile to an instance with display priority.
type ProfileInstance struct {
	ProfileID  ID  `json:"profile_id"`
	InstanceID ID  `json:"instance_id"`
	Priority   int `json:"priority"`
}

func (p ProfileInstance) Validate() error {
	if err := p.ProfileID.Validate("profile_id"); err != nil {
		return err
	}
	if err := p.InstanceID.Validate("instance_id"); err != nil {
		return err
	}
	if p.Priority < -1000 || p.Priority > 1000 {
		return ValidationError("priority", "must be between -1000 and 1000")
	}
	return nil
}
