package domain

import (
	"strings"
	"time"
)

// InstallationProfile identifies the deployment profile.
type InstallationProfile string

const (
	ProfileStandalone  InstallationProfile = "standalone"
	ProfileCentralized InstallationProfile = "centralized"
)

func (p InstallationProfile) Valid() bool {
	return p == ProfileStandalone || p == ProfileCentralized
}

// Installation is the singleton installation record.
type Installation struct {
	ID                   ID                  `json:"id"`
	SingletonKey         int                 `json:"-"`
	Profile              InstallationProfile `json:"profile"`
	InstanceName         string              `json:"instance_name"`
	ProductVersion       string              `json:"product_version"`
	SchemaVersion        int                 `json:"schema_version"`
	Timezone             string              `json:"timezone"`
	Settings             string              `json:"settings"`
	BootstrapCompletedAt *time.Time          `json:"bootstrap_completed_at,omitempty"`
	CreatedAt            time.Time           `json:"created_at"`
	UpdatedAt            time.Time           `json:"updated_at"`
}

func (i Installation) Validate() error {
	if err := i.ID.Validate("id"); err != nil {
		return err
	}
	if !i.Profile.Valid() {
		return ValidationError("profile", "must be standalone or centralized")
	}
	if strings.TrimSpace(i.InstanceName) == "" || len(i.InstanceName) > 200 {
		return ValidationError("instance_name", "must be non-empty up to 200 characters")
	}
	if strings.TrimSpace(i.ProductVersion) == "" {
		return ValidationError("product_version", "must not be empty")
	}
	if i.SchemaVersion <= 0 {
		return ValidationError("schema_version", "must be positive")
	}
	if strings.TrimSpace(i.Timezone) == "" {
		return ValidationError("timezone", "must not be empty")
	}
	if err := ValidateJSONObject("settings", i.Settings, true); err != nil {
		return err
	}
	if i.CreatedAt.IsZero() || i.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if i.UpdatedAt.Before(i.CreatedAt) {
		return ValidationError("updated_at", "must not be before created_at")
	}
	return nil
}

// ControlPlaneRole identifies an active/standby control plane.
type ControlPlaneRole string

const (
	ControlPlaneActive  ControlPlaneRole = "active"
	ControlPlaneStandby ControlPlaneRole = "standby"
)

func (r ControlPlaneRole) Valid() bool { return r == ControlPlaneActive || r == ControlPlaneStandby }

// TenantStatus is a tenant lifecycle status.
type TenantStatus string

const (
	TenantActive    TenantStatus = "active"
	TenantSuspended TenantStatus = "suspended"
	TenantDeleted   TenantStatus = "deleted"
)

func (s TenantStatus) Valid() bool {
	return s == TenantActive || s == TenantSuspended || s == TenantDeleted
}

// Tenant is a root scope for tenant-owned data.
type Tenant struct {
	ID        ID           `json:"id"`
	Slug      string       `json:"slug"`
	Name      string       `json:"name"`
	Status    TenantStatus `json:"status"`
	Settings  string       `json:"settings"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
	DeletedAt *time.Time   `json:"deleted_at,omitempty"`
}

func (t Tenant) Validate() error {
	if err := t.ID.Validate("id"); err != nil {
		return err
	}
	if err := ValidateTenantSlug(t.Slug); err != nil {
		return err
	}
	if strings.TrimSpace(t.Name) == "" || len(t.Name) > 200 {
		return ValidationError("name", "must be non-empty up to 200 characters")
	}
	if !t.Status.Valid() {
		return ValidationError("status", "invalid tenant status")
	}
	if err := ValidateJSONObject("settings", t.Settings, true); err != nil {
		return err
	}
	if t.CreatedAt.IsZero() || t.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if t.UpdatedAt.Before(t.CreatedAt) {
		return ValidationError("updated_at", "must not be before created_at")
	}
	return nil
}

// AdministratorStatus is an administrator account status.
type AdministratorStatus string

const (
	AdministratorActive   AdministratorStatus = "active"
	AdministratorDisabled AdministratorStatus = "disabled"
	AdministratorLocked   AdministratorStatus = "locked"
)

func (s AdministratorStatus) Valid() bool {
	return s == AdministratorActive || s == AdministratorDisabled || s == AdministratorLocked
}

// Administrator is a platform administrator account.
type Administrator struct {
	ID                   ID                  `json:"id"`
	TenantID             ID                  `json:"tenant_id"`
	Username             string              `json:"username"`
	Email                *string             `json:"email,omitempty"`
	DisplayName          string              `json:"display_name"`
	PasswordHash         string              `json:"-"`
	PasswordChangedAt    *time.Time          `json:"password_changed_at,omitempty"`
	Status               AdministratorStatus `json:"status"`
	TOTPEnabled          bool                `json:"totp_enabled"`
	TOTPSecretCiphertext []byte              `json:"-"`
	TOTPLastCounter      *int64              `json:"-"`
	FailedLoginCount     int                 `json:"failed_login_count"`
	LockedUntil          *time.Time          `json:"locked_until,omitempty"`
	LastLoginAt          *time.Time          `json:"last_login_at,omitempty"`
	Locale               string              `json:"locale"`
	MustChangePassword   bool                `json:"must_change_password,omitempty"`
	BootstrapExpiresAt   *time.Time          `json:"bootstrap_expires_at,omitempty"`
	CreatedAt            time.Time           `json:"created_at"`
	UpdatedAt            time.Time           `json:"updated_at"`
	DeletedAt            *time.Time          `json:"deleted_at,omitempty"`
	Version              Version             `json:"version"`
}

func (a Administrator) Validate() error {
	if err := a.ID.Validate("id"); err != nil {
		return err
	}
	if err := a.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := ValidateUsername("username", a.Username); err != nil {
		return err
	}
	if a.Email != nil {
		email := strings.TrimSpace(*a.Email)
		if email == "" || !strings.Contains(email, "@") || len(email) > 320 {
			return ValidationError("email", "must be a valid non-empty email up to 320 characters")
		}
	}
	if strings.TrimSpace(a.DisplayName) == "" || len(a.DisplayName) > 200 {
		return ValidationError("display_name", "must be non-empty up to 200 characters")
	}
	if strings.TrimSpace(a.PasswordHash) == "" {
		return ValidationError("password_hash", "must not be empty")
	}
	if !a.Status.Valid() {
		return ValidationError("status", "invalid administrator status")
	}
	if a.FailedLoginCount < 0 {
		return ValidationError("failed_login_count", "must be non-negative")
	}
	if a.CreatedAt.IsZero() || a.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if a.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// SessionAuthMethod is the authentication method used for an admin session.
type SessionAuthMethod string

const (
	SessionPassword        SessionAuthMethod = "password"
	SessionPasswordAndTOTP SessionAuthMethod = "password+totp"
)

func (m SessionAuthMethod) Valid() bool { return m == SessionPassword || m == SessionPasswordAndTOTP }

// AdminSession is an opaque DB-backed admin session.
type AdminSession struct {
	ID              ID                `json:"id"`
	TenantID        ID                `json:"tenant_id"`
	AdministratorID ID                `json:"administrator_id"`
	TokenHash       string            `json:"-"`
	CSRFSecretHash  *string           `json:"-"`
	CreatedAt       time.Time         `json:"created_at"`
	LastUsedAt      time.Time         `json:"last_used_at"`
	ExpiresAt       time.Time         `json:"expires_at"`
	IdleExpiresAt   time.Time         `json:"idle_expires_at"`
	RevokedAt       *time.Time        `json:"revoked_at,omitempty"`
	IPHash          *string           `json:"-"`
	UserAgent       string            `json:"user_agent"`
	AuthMethod      SessionAuthMethod `json:"auth_method"`
	IP              *string           `json:"ip,omitempty"`
	StepUpExpiresAt *time.Time        `json:"step_up_expires_at,omitempty"`
}

func (s AdminSession) Validate() error {
	if err := s.ID.Validate("id"); err != nil {
		return err
	}
	if err := s.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := s.AdministratorID.Validate("administrator_id"); err != nil {
		return err
	}
	if strings.TrimSpace(s.TokenHash) == "" {
		return ValidationError("token_hash", "must not be empty")
	}
	if !s.AuthMethod.Valid() {
		return ValidationError("auth_method", "invalid session auth method")
	}
	if s.CreatedAt.IsZero() || s.LastUsedAt.IsZero() || s.ExpiresAt.IsZero() || s.IdleExpiresAt.IsZero() {
		return ValidationError("timestamps", "session timestamps must be set")
	}
	if !s.ExpiresAt.After(s.CreatedAt) || s.ExpiresAt.Before(s.LastUsedAt) || s.IdleExpiresAt.Before(s.LastUsedAt) {
		return ValidationError("timestamps", "session expiry timestamps are inconsistent")
	}
	return nil
}

// Role is a named permission set (tenant-scoped or built-in template).
type Role struct {
	ID          ID     `json:"id"`
	TenantID    *ID    `json:"tenant_id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	IsBuiltin   bool   `json:"is_builtin"`
}

func (r Role) Validate() error {
	if err := r.ID.Validate("id"); err != nil {
		return err
	}
	if r.TenantID != nil {
		if err := r.TenantID.Validate("tenant_id"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 100 {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	return nil
}

// Permission is a static permission catalogue entry.
type Permission struct {
	ID          ID     `json:"id"`
	Code        string `json:"code"`
	Description string `json:"description"`
	Category    string `json:"category"`
}

func (p Permission) Validate() error {
	if err := p.ID.Validate("id"); err != nil {
		return err
	}
	if strings.TrimSpace(p.Code) == "" || len(p.Code) > 128 {
		return ValidationError("code", "must be non-empty up to 128 characters")
	}
	if strings.TrimSpace(p.Category) == "" {
		return ValidationError("category", "must not be empty")
	}
	return nil
}

// TOTPChallenge is a short-lived, single-use pending TOTP login challenge.
type TOTPChallenge struct {
	ID                ID         `json:"id"`
	TenantID          ID         `json:"tenant_id"`
	AdministratorID   ID         `json:"administrator_id"`
	ChallengeHash     string     `json:"-"`
	ExpiresAt         time.Time  `json:"expires_at"`
	AttemptsRemaining int        `json:"attempts_remaining"`
	ConsumedAt        *time.Time `json:"consumed_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

func (c TOTPChallenge) Validate() error {
	if err := c.ID.Validate("id"); err != nil {
		return err
	}
	if err := c.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := c.AdministratorID.Validate("administrator_id"); err != nil {
		return err
	}
	if strings.TrimSpace(c.ChallengeHash) == "" {
		return ValidationError("challenge_hash", "must not be empty")
	}
	if c.ExpiresAt.IsZero() || c.CreatedAt.IsZero() || !c.ExpiresAt.After(c.CreatedAt) {
		return ValidationError("timestamps", "challenge timestamps are invalid")
	}
	if c.AttemptsRemaining < 0 {
		return ValidationError("attempts_remaining", "must be non-negative")
	}
	return nil
}

// RoleBinding assigns a role to an administrator in a tenant.
type RoleBinding struct {
	ID              ID        `json:"id"`
	TenantID        ID        `json:"tenant_id"`
	AdministratorID ID        `json:"administrator_id"`
	RoleID          ID        `json:"role_id"`
	CreatedAt       time.Time `json:"created_at"`
	CreatedBy       *ID       `json:"created_by,omitempty"`
}

func (b RoleBinding) Validate() error {
	if err := b.ID.Validate("id"); err != nil {
		return err
	}
	if err := b.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := b.AdministratorID.Validate("administrator_id"); err != nil {
		return err
	}
	if err := b.RoleID.Validate("role_id"); err != nil {
		return err
	}
	if b.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	return nil
}

// APIKey is a scoped, hashed automation/API credential.
type APIKey struct {
	ID              ID         `json:"id"`
	TenantID        ID         `json:"tenant_id"`
	AdministratorID ID         `json:"administrator_id"`
	Name            string     `json:"name"`
	Prefix          string     `json:"prefix"`
	KeyHash         string     `json:"-"`
	Scopes          []string   `json:"scopes"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	LastUsedIPHash  *string    `json:"-"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	RevokedReason   *string    `json:"revoked_reason,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

func (k APIKey) Validate() error {
	if err := k.ID.Validate("id"); err != nil {
		return err
	}
	if err := k.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := k.AdministratorID.Validate("administrator_id"); err != nil {
		return err
	}
	if strings.TrimSpace(k.Name) == "" || len(k.Name) > 200 {
		return ValidationError("name", "must be non-empty up to 200 characters")
	}
	if strings.TrimSpace(k.Prefix) == "" || len(k.Prefix) > 32 {
		return ValidationError("prefix", "must be non-empty up to 32 characters")
	}
	if strings.TrimSpace(k.KeyHash) == "" {
		return ValidationError("key_hash", "must not be empty")
	}
	if k.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	return nil
}

// IdempotencyRecord stores a mutating request's idempotency result.
type IdempotencyRecord struct {
	ID             ID        `json:"id"`
	TenantID       ID        `json:"tenant_id"`
	PrincipalID    string    `json:"principal_id"`
	EndpointScope  string    `json:"endpoint_scope"`
	Key            string    `json:"key"`
	RequestHash    string    `json:"request_hash"`
	ResponseStatus *int      `json:"response_status,omitempty"`
	ResponseBody   []byte    `json:"-"`
	ResourceID     *ID       `json:"resource_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	ExpiresAt      time.Time `json:"expires_at"`
}

func (r IdempotencyRecord) Validate() error {
	if err := r.ID.Validate("id"); err != nil {
		return err
	}
	if err := r.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if strings.TrimSpace(r.PrincipalID) == "" || strings.TrimSpace(r.EndpointScope) == "" || strings.TrimSpace(r.Key) == "" || strings.TrimSpace(r.RequestHash) == "" {
		return ValidationError("idempotency", "principal_id, endpoint_scope, key and request_hash must be non-empty")
	}
	if r.CreatedAt.IsZero() || r.ExpiresAt.IsZero() || !r.ExpiresAt.After(r.CreatedAt) {
		return ValidationError("timestamps", "expires_at must be after created_at")
	}
	return nil
}
