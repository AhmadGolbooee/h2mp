package domain

import (
	"strings"
	"time"
)

// CoreVersionStatus is the closed hysteria_core_versions status enum.
type CoreVersionStatus string

const (
	CoreVersionAvailable  CoreVersionStatus = "available"
	CoreVersionDeprecated CoreVersionStatus = "deprecated"
	CoreVersionRevoked    CoreVersionStatus = "revoked"
)

func (s CoreVersionStatus) Valid() bool {
	return s == CoreVersionAvailable || s == CoreVersionDeprecated || s == CoreVersionRevoked
}

// CoreVersion is a pinned official Hysteria core artifact catalog entry.
type CoreVersion struct {
	ID                 ID                `json:"id"`
	Version            string            `json:"version"`
	Channel            string            `json:"channel"`
	OS                 string            `json:"os"`
	Arch               string            `json:"arch"`
	ArtifactURL        string            `json:"artifact_url"`
	SHA256             string            `json:"sha256"`
	Signature          string            `json:"signature"`
	Manifest           string            `json:"manifest"`
	ReleasedAt         time.Time         `json:"released_at"`
	MinPlatformVersion *string           `json:"min_platform_version,omitempty"`
	Status             CoreVersionStatus `json:"status"`
	CreatedAt          time.Time         `json:"created_at"`
}

// Validate checks core version metadata.
func (v CoreVersion) Validate() error {
	if err := v.ID.Validate("id"); err != nil {
		return err
	}
	if strings.TrimSpace(v.Version) == "" || len(v.Version) > 64 {
		return ValidationError("version", "must be non-empty up to 64 characters")
	}
	if v.Channel != "stable" && v.Channel != "prerelease" {
		return ValidationError("channel", "must be stable or prerelease")
	}
	if v.OS != "linux" || (v.Arch != "amd64" && v.Arch != "arm64") {
		return ValidationError("platform", "unsupported core platform")
	}
	if strings.TrimSpace(v.ArtifactURL) == "" || len(v.ArtifactURL) > 512 {
		return ValidationError("artifact_url", "must be non-empty up to 512 characters")
	}
	if err := ValidateSHA256Hex("sha256", v.SHA256); err != nil {
		return err
	}
	if strings.TrimSpace(v.Signature) == "" || len(v.Signature) > 512 {
		return ValidationError("signature", "must be non-empty up to 512 characters")
	}
	if err := ValidateJSONObject("manifest", v.Manifest, true); err != nil {
		return err
	}
	if v.ReleasedAt.IsZero() || v.CreatedAt.IsZero() {
		return ValidationError("timestamps", "released_at and created_at must be set")
	}
	if !v.Status.Valid() {
		return ValidationError("status", "invalid core version status")
	}
	return nil
}

// InstanceStatus is the closed hysteria_instances status enum.
type InstanceStatus string

const (
	InstanceProvisioning   InstanceStatus = "provisioning"
	InstanceRunning        InstanceStatus = "running"
	InstanceStopped        InstanceStatus = "stopped"
	InstanceDegraded       InstanceStatus = "degraded"
	InstanceFailed         InstanceStatus = "failed"
	InstanceDecommissioned InstanceStatus = "decommissioned"
)

func (s InstanceStatus) Valid() bool {
	switch s {
	case InstanceProvisioning, InstanceRunning, InstanceStopped, InstanceDegraded, InstanceFailed, InstanceDecommissioned:
		return true
	default:
		return false
	}
}

// InstanceAuthMode is the closed hysteria_instances auth_mode enum.
type InstanceAuthMode string

const (
	AuthModeHTTP           InstanceAuthMode = "http"
	AuthModeStaticUserPass InstanceAuthMode = "static_userpass"
	AuthModeStaticPassword InstanceAuthMode = "static_password"
)

func (m InstanceAuthMode) Valid() bool {
	return m == AuthModeHTTP || m == AuthModeStaticUserPass || m == AuthModeStaticPassword
}

// HysteriaInstance is a managed Hysteria core instance record.
type HysteriaInstance struct {
	ID                   ID               `json:"id"`
	TenantID             ID               `json:"tenant_id"`
	ServerID             ID               `json:"server_id"`
	Name                 string           `json:"name"`
	CoreVersionID        ID               `json:"core_version_id"`
	Status               InstanceStatus   `json:"status"`
	AuthMode             InstanceAuthMode `json:"auth_mode"`
	UnitName             string           `json:"unit_name"`
	ActiveConfigID       *ID              `json:"active_config_id,omitempty"`
	ObservedConfigSHA256 *string          `json:"observed_config_sha256,omitempty"`
	Enabled              bool             `json:"enabled"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
	Version              Version          `json:"version"`
}

// Validate checks instance fields and unit/name consistency.
func (i HysteriaInstance) Validate() error {
	if err := i.ID.Validate("id"); err != nil {
		return err
	}
	if err := i.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := i.ServerID.Validate("server_id"); err != nil {
		return err
	}
	if err := ValidateInstanceName(i.Name); err != nil {
		return err
	}
	if err := i.CoreVersionID.Validate("core_version_id"); err != nil {
		return err
	}
	if !i.Status.Valid() {
		return ValidationError("status", "invalid instance status")
	}
	if !i.AuthMode.Valid() {
		return ValidationError("auth_mode", "invalid instance auth mode")
	}
	if err := ValidateUnitName(i.UnitName); err != nil {
		return err
	}
	if i.UnitName != "h2mp-instance@"+i.Name+".service" {
		return ValidationError("unit_name", "unit name must match instance name")
	}
	if i.ActiveConfigID != nil {
		if err := i.ActiveConfigID.Validate("active_config_id"); err != nil {
			return err
		}
	}
	if i.ObservedConfigSHA256 != nil {
		if err := ValidateSHA256Hex("observed_config_sha256", *i.ObservedConfigSHA256); err != nil {
			return err
		}
	}
	if i.CreatedAt.IsZero() || i.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if i.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// ConfigStatus is the closed server_configurations status enum.
type ConfigStatus string

const (
	ConfigDraft      ConfigStatus = "draft"
	ConfigValidated  ConfigStatus = "validated"
	ConfigApplying   ConfigStatus = "applying"
	ConfigActive     ConfigStatus = "active"
	ConfigFailed     ConfigStatus = "failed"
	ConfigSuperseded ConfigStatus = "superseded"
	ConfigRolledBack ConfigStatus = "rolled_back"
)

func (s ConfigStatus) Valid() bool {
	switch s {
	case ConfigDraft, ConfigValidated, ConfigApplying, ConfigActive, ConfigFailed, ConfigSuperseded, ConfigRolledBack:
		return true
	default:
		return false
	}
}

// ServerConfiguration is one encrypted config revision for an instance.
type ServerConfiguration struct {
	ID               ID           `json:"id"`
	TenantID         ID           `json:"tenant_id"`
	InstanceID       ID           `json:"instance_id"`
	Generation       int64        `json:"generation"`
	Status           ConfigStatus `json:"status"`
	ConfigDocument   []byte       `json:"-"`
	ConfigSHA256     string       `json:"config_sha256"`
	ValidationResult string       `json:"validation_result"`
	CreatedBy        *ID          `json:"created_by,omitempty"`
	CreatedAt        time.Time    `json:"created_at"`
	AppliedAt        *time.Time   `json:"applied_at,omitempty"`
	SupersededBy     *ID          `json:"superseded_by,omitempty"`
}

// Validate checks config revision fields.
func (c ServerConfiguration) Validate() error {
	if err := c.ID.Validate("id"); err != nil {
		return err
	}
	if err := c.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := c.InstanceID.Validate("instance_id"); err != nil {
		return err
	}
	if c.Generation < 1 {
		return ValidationError("generation", "must be >= 1")
	}
	if !c.Status.Valid() {
		return ValidationError("status", "invalid config status")
	}
	if len(c.ConfigDocument) == 0 {
		return ValidationError("config_document", "must not be empty")
	}
	if err := ValidateSHA256Hex("config_sha256", c.ConfigSHA256); err != nil {
		return err
	}
	if err := ValidateJSONObject("validation_result", c.ValidationResult, true); err != nil {
		return err
	}
	if c.CreatedBy != nil {
		if err := c.CreatedBy.Validate("created_by"); err != nil {
			return err
		}
	}
	if c.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	return nil
}
