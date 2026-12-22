package domain

import (
	"strings"
	"time"
)

// ServerKind distinguishes the implicit standalone server from a remotely
// managed Agent node.
type ServerKind string

const (
	ServerKindLocal  ServerKind = "local"
	ServerKindRemote ServerKind = "remote"
)

func (k ServerKind) Valid() bool { return k == ServerKindLocal || k == ServerKindRemote }

// ServerStatus is the externally visible node lifecycle/connectivity state.
type ServerStatus string

const (
	ServerPending  ServerStatus = "pending"
	ServerOnline   ServerStatus = "online"
	ServerOffline  ServerStatus = "offline"
	ServerDegraded ServerStatus = "degraded"
	ServerRevoked  ServerStatus = "revoked"
)

func (s ServerStatus) Valid() bool {
	switch s {
	case ServerPending, ServerOnline, ServerOffline, ServerDegraded, ServerRevoked:
		return true
	default:
		return false
	}
}

// Server is the tenant-scoped node record shared by Mode A and Mode B.
type Server struct {
	ID                 ID           `json:"id"`
	TenantID           ID           `json:"tenant_id"`
	Name               string       `json:"name"`
	Location           string       `json:"location,omitempty"`
	Tags               []string     `json:"tags,omitempty"`
	Kind               ServerKind   `json:"kind"`
	Status             ServerStatus `json:"status"`
	DesiredGeneration  int64        `json:"desired_generation"`
	ObservedGeneration int64        `json:"observed_generation"`
	CoreAgentVersion   string       `json:"core_agent_version,omitempty"`
	LastSeenAt         *time.Time   `json:"last_seen_at,omitempty"`
	Labels             string       `json:"labels,omitempty"`
	RevokedAt          *time.Time   `json:"revoked_at,omitempty"`
	RevokedReason      *string      `json:"revoked_reason,omitempty"`
	DecommissionedAt   *time.Time   `json:"decommissioned_at,omitempty"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
	Version            int64        `json:"version"`
}

// Validate checks tenant-scoped node fields and closed enums.
func (s Server) Validate() error {
	if err := s.ID.Validate("id"); err != nil {
		return err
	}
	if err := s.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if strings.TrimSpace(s.Name) == "" || len(s.Name) > 128 || strings.ContainsAny(s.Name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 128 characters")
	}
	if !s.Kind.Valid() {
		return ValidationError("kind", "invalid server kind")
	}
	if !s.Status.Valid() {
		return ValidationError("status", "invalid server status")
	}
	if s.DesiredGeneration < 0 || s.ObservedGeneration < 0 {
		return ValidationError("generation", "must be non-negative")
	}
	if len(s.Location) > 128 || strings.ContainsAny(s.Location, "\x00\r\n") {
		return ValidationError("location", "invalid location")
	}
	if len(s.Labels) > 16*1024 {
		return ValidationError("labels", "exceeds limit")
	}
	if s.CreatedAt.IsZero() || s.UpdatedAt.IsZero() {
		return ValidationError("timestamp", "created_at and updated_at are required")
	}
	if s.Version < 1 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// RemoteLifecycleRecord is a tenant-scoped durable record used by M12 remote
// backup key custody and coordinated update lifecycle orchestration. Payload
// is bounded JSON and must never contain plaintext credentials or private keys.
type RemoteLifecycleRecord struct {
	TenantID  ID        `json:"tenant_id"`
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Payload   string    `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Version   int64     `json:"version"`
}

func ValidRemoteLifecycleKind(kind string) bool {
	return kind == "backup_key" || kind == "update_artifact" || kind == "update_plan"
}

func (r RemoteLifecycleRecord) Validate() error {
	if err := r.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if !ValidRemoteLifecycleKind(r.Kind) {
		return ValidationError("kind", "invalid remote lifecycle record kind")
	}
	if strings.TrimSpace(r.ID) == "" || len(r.ID) > 128 || strings.ContainsAny(r.ID, "\x00\r\n") {
		return ValidationError("id", "invalid record id")
	}
	if strings.TrimSpace(r.Status) == "" || len(r.Status) > 64 || strings.ContainsAny(r.Status, "\x00\r\n") {
		return ValidationError("status", "invalid status")
	}
	if len(r.Payload) > 256*1024 {
		return ValidationError("payload", "must be a bounded JSON object")
	}
	if err := ValidateJSONObject("payload", r.Payload, true); err != nil {
		return ValidationError("payload", "must be a bounded JSON object")
	}
	if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() || r.Version < 1 {
		return ValidationError("record", "timestamps and version are required")
	}
	return nil
}

// ServerCredentialKind identifies one-time enrollment tokens and issued Agent
// client certificates. Tokens are stored only as keyed hashes; certificate
// private keys never enter the control plane database.
type ServerCredentialKind string

const (
	ServerCredentialEnrollment ServerCredentialKind = "enrollment_token"
	ServerCredentialClientCert ServerCredentialKind = "client_cert"
	ServerCredentialCABundle   ServerCredentialKind = "ca_bundle"
)

func (k ServerCredentialKind) Valid() bool {
	switch k {
	case ServerCredentialEnrollment, ServerCredentialClientCert, ServerCredentialCABundle:
		return true
	default:
		return false
	}
}

// ServerCredential is one credential record for a remote node/Agent.
type ServerCredential struct {
	ID                    ID                   `json:"id"`
	TenantID              ID                   `json:"tenant_id"`
	ServerID              ID                   `json:"server_id"`
	AgentID               *ID                  `json:"agent_id,omitempty"`
	Kind                  ServerCredentialKind `json:"kind"`
	TokenHash             *string              `json:"-"`
	UsedAt                *time.Time           `json:"used_at,omitempty"`
	CertSerial            *string              `json:"cert_serial,omitempty"`
	CertFingerprintSHA256 *string              `json:"cert_fingerprint_sha256,omitempty"`
	NotBefore             *time.Time           `json:"not_before,omitempty"`
	ExpiresAt             *time.Time           `json:"expires_at,omitempty"`
	RevokedAt             *time.Time           `json:"revoked_at,omitempty"`
	RevokedReason         *string              `json:"revoked_reason,omitempty"`
	IssuedBy              *string              `json:"issued_by,omitempty"`
	LastUsedAt            *time.Time           `json:"last_used_at,omitempty"`
	RotatedFrom           *ID                  `json:"rotated_from,omitempty"`
	CreatedAt             time.Time            `json:"created_at"`
}

// Validate checks credential shape and kind-specific requirements.
func (c ServerCredential) Validate() error {
	if err := c.ID.Validate("id"); err != nil {
		return err
	}
	if err := c.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := c.ServerID.Validate("server_id"); err != nil {
		return err
	}
	if !c.Kind.Valid() {
		return ValidationError("kind", "invalid credential kind")
	}
	if c.CreatedAt.IsZero() {
		return ValidationError("created_at", "is required")
	}
	switch c.Kind {
	case ServerCredentialEnrollment:
		if c.TokenHash == nil || strings.TrimSpace(*c.TokenHash) == "" {
			return ValidationError("token_hash", "is required for enrollment tokens")
		}
		if c.ExpiresAt == nil {
			return ValidationError("expires_at", "is required for enrollment tokens")
		}
	case ServerCredentialClientCert:
		if c.AgentID == nil || c.CertSerial == nil || c.CertFingerprintSHA256 == nil {
			return ValidationError("certificate", "agent_id, cert_serial and cert_fingerprint_sha256 are required")
		}
		if c.NotBefore == nil || c.ExpiresAt == nil {
			return ValidationError("certificate", "not_before and expires_at are required")
		}
	}
	return nil
}
