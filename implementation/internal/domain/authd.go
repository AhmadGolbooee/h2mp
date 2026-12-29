package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// UserCredentialKind is the closed client credential kind enum.
type UserCredentialKind string

const (
	CredentialProxyPassword UserCredentialKind = "proxy_password"
	CredentialUserPass      UserCredentialKind = "userpass"
)

func (k UserCredentialKind) Valid() bool {
	return k == CredentialProxyPassword || k == CredentialUserPass
}

// UserCredentialStatus is the closed client credential status enum.
type UserCredentialStatus string

const (
	UserCredentialActive  UserCredentialStatus = "active"
	UserCredentialRevoked UserCredentialStatus = "revoked"
)

func (s UserCredentialStatus) Valid() bool {
	return s == UserCredentialActive || s == UserCredentialRevoked
}

// NormalizeClientUsername lowercases and trims a client username.
func NormalizeClientUsername(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// ValidateClientUsername validates a client username (1-64 lowercase
// alphanumeric plus '.', '_' or '-', starting/ending alphanumeric).
func ValidateClientUsername(field, value string) error {
	if len(value) < 1 || len(value) > 64 {
		return ValidationError(field, "must be 1-64 characters")
	}
	for i, ch := range value {
		alnum := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')
		if i == 0 || i == len(value)-1 {
			if !alnum {
				return ValidationError(field, "must start and end with a lowercase letter or digit")
			}
			continue
		}
		if !alnum && ch != '.' && ch != '_' && ch != '-' {
			return ValidationError(field, "contains unsupported characters")
		}
	}
	return nil
}

// ClientUser is a Hysteria client user. Client users are never administrators
// and cannot authenticate to the admin API.
type ClientUser struct {
	ID              ID         `json:"id"`
	TenantID        ID         `json:"tenant_id"`
	Username        string     `json:"username"`
	DisplayName     string     `json:"display_name"`
	Status          UserStatus `json:"status"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	AccessProfileID ID         `json:"access_profile_id"`
	AuthPolicyID    *ID        `json:"auth_policy_id,omitempty"`
	Notes           string     `json:"notes"`
	Tags            string     `json:"tags"`
	LastAuthAt      *time.Time `json:"last_auth_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at,omitempty"`
	Version         Version    `json:"version"`
}

// Validate checks client user fields and bounds.
func (u ClientUser) Validate() error {
	if err := u.ID.Validate("id"); err != nil {
		return err
	}
	if err := u.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := ValidateClientUsername("username", u.Username); err != nil {
		return err
	}
	if len(u.DisplayName) > 200 || strings.ContainsAny(u.DisplayName, "\x00\r\n") {
		return ValidationError("display_name", "must be at most 200 characters without control characters")
	}
	if !u.Status.Valid() {
		return ValidationError("status", "invalid user status")
	}
	if err := u.AccessProfileID.Validate("access_profile_id"); err != nil {
		return err
	}
	if u.AuthPolicyID != nil {
		if err := u.AuthPolicyID.Validate("auth_policy_id"); err != nil {
			return err
		}
	}
	if len(u.Notes) > 2000 || strings.ContainsRune(u.Notes, 0) {
		return ValidationError("notes", "must be at most 2000 characters")
	}
	if err := validateJSONStringArray("tags", u.Tags, 64, 64); err != nil {
		return err
	}
	if u.CreatedAt.IsZero() || u.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if u.UpdatedAt.Before(u.CreatedAt) {
		return ValidationError("updated_at", "must not be before created_at")
	}
	if u.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// UserCredential is a client authentication credential. SecretCiphertext is
// envelope-encrypted recoverable material for generated credentials; for
// Argon2id human passwords LookupHash holds the one-way PHC verifier and
// SecretCiphertext is empty. Neither field is ever serialized to API output.
type UserCredential struct {
	ID               ID                   `json:"id"`
	TenantID         ID                   `json:"tenant_id"`
	UserID           ID                   `json:"user_id"`
	SubscriptionID   *ID                  `json:"subscription_id,omitempty"`
	Kind             UserCredentialKind   `json:"kind"`
	SecretCiphertext []byte               `json:"-"`
	LookupHash       string               `json:"-"`
	Version          int64                `json:"version"`
	Status           UserCredentialStatus `json:"status"`
	RotatedAt        *time.Time           `json:"rotated_at,omitempty"`
	ExpiresAt        *time.Time           `json:"expires_at,omitempty"`
	CreatedAt        time.Time            `json:"created_at"`
}

// Validate checks credential fields and bounds.
func (c UserCredential) Validate() error {
	if err := c.ID.Validate("id"); err != nil {
		return err
	}
	if err := c.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := c.UserID.Validate("user_id"); err != nil {
		return err
	}
	if c.SubscriptionID != nil {
		if err := c.SubscriptionID.Validate("subscription_id"); err != nil {
			return err
		}
	}
	if !c.Kind.Valid() {
		return ValidationError("kind", "invalid credential kind")
	}
	if len(c.LookupHash) < 16 || len(c.LookupHash) > 1024 || strings.ContainsAny(c.LookupHash, "\x00\r\n") {
		return ValidationError("lookup_hash", "must be a bounded verifier")
	}
	if c.Version < 1 {
		return ValidationError("version", "must be >= 1")
	}
	if !c.Status.Valid() {
		return ValidationError("status", "invalid credential status")
	}
	if c.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	if len(c.SecretCiphertext) > 16*1024 {
		return ValidationError("secret_ciphertext", "exceeds limit")
	}
	return nil
}

// AccessProfile is a client profile template container.
type AccessProfile struct {
	ID                  ID        `json:"id"`
	TenantID            ID        `json:"tenant_id"`
	Name                string    `json:"name"`
	Description         string    `json:"description"`
	ClientTemplate      string    `json:"client_template"`
	SubscriptionFormats string    `json:"subscription_formats"`
	IsDefault           bool      `json:"is_default"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
	Version             Version   `json:"version"`
}

// Validate checks access profile fields and JSON shapes.
func (p AccessProfile) Validate() error {
	if err := p.ID.Validate("id"); err != nil {
		return err
	}
	if err := p.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if len(p.Description) > 1000 || strings.ContainsRune(p.Description, 0) {
		return ValidationError("description", "must be at most 1000 characters")
	}
	if err := ValidateJSONObject("client_template", p.ClientTemplate, false); err != nil {
		return err
	}
	if err := validateJSONStringArray("subscription_formats", p.SubscriptionFormats, 16, 32); err != nil {
		return err
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if p.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// AuthPolicyMode is the closed authentication policy mode enum. Command auth
// is intentionally absent.
type AuthPolicyMode string

const (
	AuthPolicyHTTP           AuthPolicyMode = "http"
	AuthPolicyStaticUserPass AuthPolicyMode = "static_userpass"
	AuthPolicyStaticPassword AuthPolicyMode = "static_password"
)

func (m AuthPolicyMode) Valid() bool {
	return m == AuthPolicyHTTP || m == AuthPolicyStaticUserPass || m == AuthPolicyStaticPassword
}

// AuthenticationPolicy controls per-instance/tenant authentication behavior.
type AuthenticationPolicy struct {
	ID                        ID             `json:"id"`
	TenantID                  ID             `json:"tenant_id"`
	Name                      string         `json:"name"`
	InstanceID                *ID            `json:"instance_id,omitempty"`
	Mode                      AuthPolicyMode `json:"mode"`
	OfflineSnapshotTTLSeconds int            `json:"offline_snapshot_ttl_seconds"`
	FailClosed                bool           `json:"fail_closed"`
	DeviceLimitDefault        *int           `json:"device_limit_default,omitempty"`
	OnlineLimitDefault        *int           `json:"online_limit_default,omitempty"`
	IPLimitDefault            *int           `json:"ip_limit_default,omitempty"`
	AllowHWID                 bool           `json:"allow_hwid"`
	Priority                  int            `json:"priority"`
	Enabled                   bool           `json:"enabled"`
	CreatedAt                 time.Time      `json:"created_at"`
	UpdatedAt                 time.Time      `json:"updated_at"`
	Version                   Version        `json:"version"`
}

// Validate checks authentication policy fields and bounds.
func (p AuthenticationPolicy) Validate() error {
	if err := p.ID.Validate("id"); err != nil {
		return err
	}
	if err := p.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if p.InstanceID != nil {
		if err := p.InstanceID.Validate("instance_id"); err != nil {
			return err
		}
	}
	if !p.Mode.Valid() {
		return ValidationError("mode", "must be http, static_userpass or static_password")
	}
	if p.OfflineSnapshotTTLSeconds < 0 || p.OfflineSnapshotTTLSeconds > 7*24*3600 {
		return ValidationError("offline_snapshot_ttl_seconds", "must be between 0 and 604800")
	}
	for field, value := range map[string]*int{
		"device_limit_default": p.DeviceLimitDefault,
		"online_limit_default": p.OnlineLimitDefault,
		"ip_limit_default":     p.IPLimitDefault,
	} {
		if value != nil && (*value < 0 || *value > 1000000) {
			return ValidationError(field, "must be between 0 and 1000000")
		}
	}
	if p.Priority < -1000 || p.Priority > 1000 {
		return ValidationError("priority", "must be between -1000 and 1000")
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if p.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

func validateJSONStringArray(field, value string, maxItems, maxItemLen int) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ValidationError(field, "must be a JSON array")
	}
	var items []string
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return ValidationError(field, "must be a JSON string array")
	}
	if items == nil {
		return ValidationError(field, "must be a JSON array")
	}
	if len(items) > maxItems {
		return ValidationError(field, "has too many items")
	}
	for _, item := range items {
		if len(item) > maxItemLen || strings.ContainsAny(item, "\x00\r\n") {
			return ValidationError(field, "contains an invalid item")
		}
	}
	return nil
}
