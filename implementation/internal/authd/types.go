// Package authd implements the independent unprivileged H2MP authentication
// daemon (callback decode/decision/loopback HTTPS), signed offline snapshot
// verification and the local CP control protocol. It never embeds host
// mutation or Agent/helper behavior.
package authd

import (
	"encoding/json"
	"time"
)

const (
	// SnapshotFormat is the current signed offline snapshot payload format.
	SnapshotFormat = 1
	// DefaultTTLSeconds is the approved offline snapshot TTL (15 minutes).
	DefaultTTLSeconds = 900
	// MaxFutureSkewSeconds is the approved maximum future clock skew.
	MaxFutureSkewSeconds = 60
	// MaxSnapshotBytes bounds a signed snapshot payload/envelope.
	MaxSnapshotBytes = 2 * 1024 * 1024
	// MaxCallbackBodyBytes bounds one Core callback body.
	MaxCallbackBodyBytes = 4 * 1024
	// MaxCallbackAuthBytes bounds the submitted auth string.
	MaxCallbackAuthBytes = 2048
	// MaxCallbackAddrBytes bounds the Core-observed peer address string.
	MaxCallbackAddrBytes = 256
	// MaxControlBodyBytes bounds local CP control requests.
	MaxControlBodyBytes = 8 * 1024 * 1024
)

// Closed decision reasons. They are safe to log/audit but are never returned
// to the Core callback (which only receives ok/id).
const (
	ReasonOK                      = "ok"
	ReasonNoSnapshot              = "no_snapshot"
	ReasonSnapshotExpiredWall     = "snapshot_wall_expired"
	ReasonSnapshotExpiredMono     = "snapshot_ttl_elapsed_monotonic"
	ReasonUnknownUser             = "unknown_user"
	ReasonBadCredential           = "bad_credential"
	ReasonUserDisabled            = "user_disabled"
	ReasonUserExpired             = "user_expired"
	ReasonUserDeleted             = "user_deleted"
	ReasonUserQuotaExceededStatus = "user_quota_exceeded"
	ReasonCredentialExpired       = "credential_expired"
	ReasonCredentialRevoked       = "credential_revoked"
	ReasonRateLimited             = "rate_limited"
	ReasonMalformedRequest        = "malformed_request"
	ReasonUnauthorizedInstance    = "unauthorized_instance"
	ReasonUnsupportedMethod       = "unsupported_method"
	ReasonWrongRoute              = "wrong_route"
	ReasonUnsupportedMediaType    = "unsupported_media_type"
	ReasonPayloadTooLarge         = "payload_too_large"
	ReasonDependencyUnavailable   = "dependency_unavailable"
	ReasonInternalError           = "internal_error"
)

// SnapshotPolicy carries the effective authentication policy for an instance.
type SnapshotPolicy struct {
	Mode                      string `json:"mode"`
	FailClosed                bool   `json:"fail_closed"`
	OfflineSnapshotTTLSeconds int    `json:"offline_snapshot_ttl_seconds"`
}

// SnapshotCredential is the offline verification material for one active
// credential. Verifier is either an Argon2id PHC string or a keyed HMAC
// verifier; no raw password is ever present.
type SnapshotCredential struct {
	Kind         string     `json:"kind"`
	Version      int64      `json:"version"`
	Status       string     `json:"status"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	VerifierType string     `json:"verifier_type"`
	Verifier     string     `json:"verifier"`
}

// SnapshotUser is one client user in a signed offline snapshot.
type SnapshotUser struct {
	ID         string              `json:"id"`
	Username   string              `json:"username"`
	Status     string              `json:"status"`
	ExpiresAt  *time.Time          `json:"expires_at,omitempty"`
	Credential *SnapshotCredential `json:"credential,omitempty"`
}

// SnapshotPayload is the signed content of one instance snapshot.
type SnapshotPayload struct {
	Format         int            `json:"format"`
	SnapshotID     string         `json:"snapshot_id"`
	TenantID       string         `json:"tenant_id"`
	InstanceID     string         `json:"instance_id"`
	Version        int64          `json:"version"`
	IssuedAt       time.Time      `json:"issued_at"`
	TTLSeconds     int            `json:"ttl_seconds"`
	Policy         SnapshotPolicy `json:"policy"`
	VerifierPepper string         `json:"verifier_pepper"`
	Users          []SnapshotUser `json:"users"`
}

// SignedSnapshot is a signed snapshot envelope. Payload is the exact canonical
// JSON bytes that were signed.
type SignedSnapshot struct {
	Payload   json.RawMessage `json:"payload"`
	Signature string          `json:"signature"`
}

// AuthdInstanceState is the CP-authoritative configuration for one listener.
// SecretHash is SHA-256 of the per-instance callback secret; authd never needs
// the raw callback secret from CP.
type AuthdInstanceState struct {
	InstanceID   string         `json:"instance_id"`
	InstanceName string         `json:"instance_name"`
	TenantID     string         `json:"tenant_id"`
	Port         int            `json:"port"`
	SecretHash   string         `json:"secret_hash"`
	Snapshot     SignedSnapshot `json:"snapshot"`
}

// AuthdState is the full signed-snapshot state pushed by CP to authd.
type AuthdState struct {
	Revision  string               `json:"revision"`
	PublicKey string               `json:"public_key"`
	Instances []AuthdInstanceState `json:"instances"`
}

// InstanceHealth is per-instance non-secret health/readiness/statistics.
type InstanceHealth struct {
	InstanceID        string     `json:"instance_id"`
	InstanceName      string     `json:"instance_name"`
	Port              int        `json:"port"`
	Ready             bool       `json:"ready"`
	Error             string     `json:"error,omitempty"`
	SnapshotFresh     bool       `json:"snapshot_fresh"`
	SnapshotVersion   int64      `json:"snapshot_version,omitempty"`
	SnapshotExpiresAt *time.Time `json:"snapshot_expires_at,omitempty"`
	SuccessCount      uint64     `json:"success_count"`
	FailureCount      uint64     `json:"failure_count"`
	RateLimitedCount  uint64     `json:"rate_limited_count"`
}

// HealthResponse is returned by the local authd control /health endpoint.
type HealthResponse struct {
	Ready     bool             `json:"ready"`
	Instances []InstanceHealth `json:"instances"`
}

// StateApplyResponse is returned by the authd control PUT /v1/state endpoint.
type StateApplyResponse struct {
	Revision  string           `json:"revision"`
	Ready     bool             `json:"ready"`
	Instances []InstanceHealth `json:"instances"`
}

// CallbackRequest is the exact pinned Core HTTP callback JSON body.
type CallbackRequest struct {
	Addr string `json:"addr"`
	Auth string `json:"auth"`
	Tx   uint64 `json:"tx"`
}

// callbackRequestWire uses pointers to distinguish missing/null fields.
type callbackRequestWire struct {
	Addr *string `json:"addr"`
	Auth *string `json:"auth"`
	Tx   *uint64 `json:"tx"`
}

// CallbackResponse is the exact pinned Core HTTP callback response JSON body.
type CallbackResponse struct {
	OK bool   `json:"ok"`
	ID string `json:"id"`
}

// Decision is the internal authentication decision (never returned raw to Core).
type Decision struct {
	Allow             bool
	UserID            string
	Username          string
	CredentialKind    string
	CredentialVersion int64
	Reason            string
}

// CP internal decision channel DTOs.
type CPDecisionRequest struct {
	InstanceID string `json:"instance_id"`
	Addr       string `json:"addr"`
	Auth       string `json:"auth"`
	Tx         uint64 `json:"tx"`
}

type CPDecisionResponse struct {
	Allow             bool   `json:"allow"`
	ID                string `json:"id"`
	Reason            string `json:"reason"`
	Username          string `json:"username,omitempty"`
	CredentialKind    string `json:"credential_kind,omitempty"`
	CredentialVersion int64  `json:"credential_version,omitempty"`
}

// DecisionEvent is one auditable authentication decision. It never contains
// the submitted credential/Basic auth or any secret.
type DecisionEvent struct {
	EventID           string    `json:"event_id"`
	InstanceID        string    `json:"instance_id"`
	TenantID          string    `json:"tenant_id"`
	UserID            string    `json:"user_id,omitempty"`
	Username          string    `json:"username,omitempty"`
	Outcome           string    `json:"outcome"` // success | failure | denied
	Reason            string    `json:"reason"`
	ClientAddr        string    `json:"client_addr,omitempty"`
	CredentialKind    string    `json:"credential_kind,omitempty"`
	CredentialVersion int64     `json:"credential_version,omitempty"`
	Timestamp         time.Time `json:"timestamp"`
}

// AuditIngestRequest is sent by authd to the CP local audit socket.
type AuditIngestRequest struct {
	Events []DecisionEvent `json:"events"`
}

type AuditIngestResponse struct {
	Accepted int `json:"accepted"`
}
