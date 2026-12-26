// Package agentproto freezes the canonical /agent/v1 local/remote protocol DTOs
// for M4. Mode A uses the same JSON schemas over a peercred-protected Unix
// socket; remote mTLS enrollment/rotation remains M12.
package agentproto

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// ProtocolVersion is the baseline major.minor contract.
	ProtocolVersion = "1.0"
	// HeaderAgentID identifies the agent; optional only for Mode A bootstrap heartbeat.
	HeaderAgentID   = "X-H2MP-Agent-Id"
	HeaderRequestID = "X-H2MP-Request-Id"
	HeaderTimestamp = "X-H2MP-Timestamp"
	MaxBodyBytes    = 64 * 1024
	// MaxTaskPayloadDepth allows bounded nested task parameters (for example a
	// compiled managed firewall plan) inside poll responses and results while
	// still rejecting adversarial deep JSON.
	MaxTaskPayloadDepth = 16
	MaxSkew             = 5 * time.Minute
	MaxReplayRetention  = 24 * time.Hour
	MaxResultBytes      = 16 * 1024
	MaxPollWaitSeconds  = 25
	MaxUsageEvents      = 64
	MaxUsageGaps        = 64
	MaxUsageOnline      = 32
	MaxOnlineUsers      = 256
)

// Closed task error classes.
const (
	ErrorClassTransient      = "transient"
	ErrorClassValidation     = "validation"
	ErrorClassPrecondition   = "precondition"
	ErrorClassPermission     = "permission"
	ErrorClassConflict       = "conflict"
	ErrorClassPermanent      = "permanent"
	ErrorClassRollbackFailed = "rollback_failed"
)

// ValidErrorClass reports whether class is in the closed enum.
func ValidErrorClass(class string) bool {
	switch class {
	case ErrorClassTransient, ErrorClassValidation, ErrorClassPrecondition, ErrorClassPermission, ErrorClassConflict, ErrorClassPermanent, ErrorClassRollbackFailed:
		return true
	default:
		return false
	}
}

// Closed local problem codes.
const (
	ProblemInvalidRequest       = "invalid_request"
	ProblemSchemaInvalid        = "schema_invalid"
	ProblemUnsupportedOperation = "unsupported_operation"
	ProblemAgentUnauthenticated = "agent_unauthenticated"
	ProblemPermissionDenied     = "permission_denied"
	ProblemUnknownTask          = "task_unknown"
	ProblemLeaseMismatch        = "lease_mismatch"
	ProblemLeaseExpired         = "lease_expired"
	ProblemDuplicateResult      = "duplicate_result_conflict"
	ProblemTaskTerminal         = "task_terminal"
	ProblemReplay               = "replay_conflict"
	ProblemInvalidEnrollment    = "invalid_enrollment"
	ProblemCertRevoked          = "certificate_revoked"
	ProblemServerRevoked        = "server_revoked"
	ProblemProtocolMismatch     = "protocol_version_unsupported"
	ProblemPayloadTooLarge      = "payload_too_large"
	ProblemTooManyPolls         = "too_many_polls"
	ProblemTemporarilyUnavail   = "temporarily_unavailable"
	ProblemInternal             = "internal_error"
	ProblemMethodNotAllowed     = "method_not_allowed"
	ProblemNotFound             = "not_found"
	ProblemArtifactUnavailable  = "artifact_unavailable"
)

// HostInfo is bounded non-secret heartbeat host data.
type HostInfo struct {
	OS             string  `json:"os,omitempty"`
	Arch           string  `json:"arch,omitempty"`
	Kernel         string  `json:"kernel,omitempty"`
	Load1          float64 `json:"load1,omitempty"`
	DiskFreeBytes  int64   `json:"disk_free_bytes,omitempty"`
	DiskTotalBytes int64   `json:"disk_total_bytes,omitempty"`
}

// BufferInfo reports local pending buffer depths.
type BufferInfo struct {
	UsagePendingEvents int `json:"usage_pending_events,omitempty"`
	AuditPending       int `json:"audit_pending,omitempty"`
}

// EnrollRequest is the one-time remote Agent enrollment request (POST /agent/v1/enroll).
// The enrollment token is sent only over TLS and is never persisted in plaintext.
type EnrollRequest struct {
	ProtocolVersion string    `json:"protocol_version"`
	EnrollmentToken string    `json:"enrollment_token"`
	CSR             string    `json:"csr"`
	AgentVersion    string    `json:"agent_version"`
	OS              string    `json:"os,omitempty"`
	Arch            string    `json:"arch,omitempty"`
	Hostname        string    `json:"hostname,omitempty"`
	Capabilities    []string  `json:"capabilities,omitempty"`
	Nonce           string    `json:"nonce"`
	Timestamp       time.Time `json:"timestamp"`
}

// EnrollResponse is returned by POST /agent/v1/enroll.
type EnrollResponse struct {
	AgentID                  string    `json:"agent_id"`
	ServerID                 string    `json:"server_id"`
	TenantID                 string    `json:"tenant_id,omitempty"`
	CertificatePEM           string    `json:"certificate_pem"`
	CABundlePEM              string    `json:"ca_bundle_pem"`
	CertificateExpiresAt     time.Time `json:"certificate_expires_at"`
	ProtocolVersion          string    `json:"protocol_version"`
	HeartbeatIntervalSeconds int       `json:"heartbeat_interval_s"`
	PollTimeoutSeconds       int       `json:"poll_timeout_s"`
	MaxPollItems             int       `json:"max_poll_items"`
}

// BackupKeyResponse is returned over mTLS to the owning Agent for an assigned
// node backup/restore task. The one-time archive key is never persisted in
// task parameters or logs.
type BackupKeyResponse struct {
	BackupID string `json:"backup_id"`
	KeyHex   string `json:"key_hex"`
}

// RotateCredentialRequest is the mTLS-authenticated Agent certificate rotation request.
type RotateCredentialRequest struct {
	CSR       string    `json:"csr"`
	Nonce     string    `json:"nonce,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// RotateCredentialResponse returns the replacement certificate. The old
// certificate remains valid only until OverlapUntil (or its prior expiry).
type RotateCredentialResponse struct {
	CertificatePEM       string    `json:"certificate_pem"`
	CABundlePEM          string    `json:"ca_bundle_pem"`
	CertificateExpiresAt time.Time `json:"certificate_expires_at"`
	OverlapUntil         time.Time `json:"overlap_until"`
}

// HeartbeatRequest is the POST /agent/v1/heartbeat body.
type HeartbeatRequest struct {
	Sequence        int64       `json:"sequence"`
	AgentVersion    string      `json:"agent_version"`
	ProtocolVersion string      `json:"protocol_version"`
	Capabilities    []string    `json:"capabilities,omitempty"`
	ClockOffsetMS   *int64      `json:"clock_offset_ms,omitempty"`
	Host            *HostInfo   `json:"host,omitempty"`
	Buffers         *BufferInfo `json:"buffers,omitempty"`
}

// RuntimeConfig is CP-provided polling configuration.
type RuntimeConfig struct {
	PollTimeoutSeconds int `json:"poll_timeout_s"`
	MaxPollItems       int `json:"max_poll_items"`
}

// HeartbeatResponse includes Mode A identity bootstrap fields additively.
type HeartbeatResponse struct {
	ServerTime           time.Time      `json:"server_time"`
	NextHeartbeatSeconds int            `json:"next_heartbeat_seconds"`
	ProtocolVersion      string         `json:"protocol_version"`
	AgentID              string         `json:"agent_id,omitempty"`
	ServerID             string         `json:"server_id,omitempty"`
	TenantID             string         `json:"tenant_id,omitempty"`
	Config               *RuntimeConfig `json:"config,omitempty"`
}

// PollRequest is the POST /agent/v1/channel/poll body.
type PollRequest struct {
	WaitSeconds int `json:"wait_seconds"`
	MaxItems    int `json:"max_items"`
}

// Assignment is one typed task delivery.
type Assignment struct {
	AssignmentID   string          `json:"assignment_id"`
	TaskID         string          `json:"task_id"`
	Attempt        int             `json:"attempt"`
	LeaseID        string          `json:"lease_id"`
	Type           string          `json:"type"`
	TargetType     string          `json:"target_type"`
	TargetID       string          `json:"target_id"`
	ServerID       string          `json:"server_id,omitempty"`
	Parameters     json.RawMessage `json:"parameters"`
	Preconditions  json.RawMessage `json:"preconditions,omitempty"`
	Deadline       *time.Time      `json:"deadline,omitempty"`
	IdempotencyKey *string         `json:"idempotency_key,omitempty"`
	IssuedAt       time.Time       `json:"issued_at"`
}

// PollResponse is returned by POST /agent/v1/channel/poll.
type PollResponse struct {
	Assignments []Assignment `json:"assignments"`
	ServerTime  time.Time    `json:"server_time"`
}

// AckRequest is the POST /agent/v1/operations/{task_id}/ack body.
type AckRequest struct {
	Attempt int    `json:"attempt"`
	LeaseID string `json:"lease_id"`
}

// AckResponse is returned by ack.
type AckResponse struct {
	TaskID  string `json:"task_id"`
	Attempt int    `json:"attempt"`
	Status  string `json:"status"`
	Stored  bool   `json:"stored"`
}

// ResultRequest is the POST /agent/v1/operations/{task_id}/result body.
type ResultRequest struct {
	Attempt      int             `json:"attempt"`
	LeaseID      string          `json:"lease_id"`
	Success      bool            `json:"success"`
	Result       json.RawMessage `json:"result,omitempty"`
	ErrorClass   string          `json:"error_class,omitempty"`
	ErrorCode    string          `json:"error_code,omitempty"`
	ErrorMessage string          `json:"error_message,omitempty"`
}

// ResultResponse is returned by result reporting.
type ResultResponse struct {
	TaskID      string `json:"task_id"`
	Attempt     int    `json:"attempt"`
	Status      string `json:"status"`
	Stored      bool   `json:"stored"`
	RetryTaskID string `json:"retry_task_id,omitempty"`
}

// DesiredCertificate is the M5 desired-state certificate payload. KeyPEM is
// write-only secret material delivered only over the authenticated local socket.
type DesiredCertificate struct {
	CertPEM           string    `json:"cert_pem"`
	KeyPEM            string    `json:"key_pem"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	Serial            string    `json:"serial"`
	SANs              []string  `json:"sans"`
	NotBefore         time.Time `json:"not_before"`
	NotAfter          time.Time `json:"not_after"`
}

// DesiredStateResponse is returned by GET /agent/v1/desired-state/{instance_id}.
type DesiredStateResponse struct {
	InstanceID   string             `json:"instance_id"`
	InstanceName string             `json:"instance_name"`
	Generation   int64              `json:"generation"`
	UnitName     string             `json:"unit_name"`
	ConfigSHA256 string             `json:"config_sha256"`
	ConfigYAML   string             `json:"config_yaml"`
	Certificate  DesiredCertificate `json:"certificate"`
	ClientCAPEM  string             `json:"client_ca_pem,omitempty"`
	ECHKeyPEM    string             `json:"ech_key_pem,omitempty"`
}

// AccountingTarget is one instance whose loopback Core stats endpoint the
// Agent must poll for M7 traffic accounting. StatsSecret is write-only secret
// material delivered only over the authenticated local Agent socket.
type AccountingTarget struct {
	InstanceID            string `json:"instance_id"`
	InstanceName          string `json:"instance_name"`
	TenantID              string `json:"tenant_id"`
	ServerID              string `json:"server_id"`
	StatsListen           string `json:"stats_listen"`
	StatsSecret           string `json:"stats_secret"`
	PollIntervalSeconds   int    `json:"poll_interval_seconds"`
	ConfigGeneration      int64  `json:"config_generation"`
	ConfigSHA256          string `json:"config_sha256"`
	ReservationBytes      int64  `json:"reservation_bytes,omitempty"`
	ReservationTTLSeconds int    `json:"reservation_ttl_seconds,omitempty"`
}

// AccountingTargetsResponse is returned by GET /agent/v1/accounting/targets.
type AccountingTargetsResponse struct {
	Targets     []AccountingTarget `json:"targets"`
	ServerTime  time.Time          `json:"server_time"`
	GeneratedAt time.Time          `json:"generated_at"`
}

// UsageEvent is one immutable accounting delta event in POST /agent/v1/usage.
type UsageEvent struct {
	EventID       string    `json:"event_id"`
	AgentSequence int64     `json:"agent_sequence"`
	InstanceID    string    `json:"instance_id"`
	UserID        string    `json:"user_id"`
	TxBytes       int64     `json:"tx_bytes"`
	RxBytes       int64     `json:"rx_bytes"`
	WindowStart   time.Time `json:"window_start"`
	WindowEnd     time.Time `json:"window_end"`
	CounterReset  bool      `json:"counter_reset"`
	Source        string    `json:"source"`
	RestartID     string    `json:"restart_id,omitempty"`
	PayloadHash   string    `json:"payload_hash"`
}

// UsageGap is one explicit Agent gap marker (unknown usage interval).
type UsageGap struct {
	GapID      string     `json:"gap_id"`
	InstanceID string     `json:"instance_id,omitempty"`
	UserID     string     `json:"user_id,omitempty"`
	Kind       string     `json:"kind"`
	Detail     string     `json:"detail,omitempty"`
	StartAt    *time.Time `json:"start_at,omitempty"`
	EndAt      *time.Time `json:"end_at,omitempty"`
	ObservedAt time.Time  `json:"observed_at"`
}

// OnlineObservation is one Agent-observed Core /online snapshot.
type OnlineObservation struct {
	InstanceID string           `json:"instance_id"`
	Counts     map[string]int64 `json:"counts"`
	ObservedAt time.Time        `json:"observed_at"`
}

// UsageUploadRequest is the POST /agent/v1/usage body.
type UsageUploadRequest struct {
	Events []UsageEvent        `json:"events,omitempty"`
	Gaps   []UsageGap          `json:"gaps,omitempty"`
	Online []OnlineObservation `json:"online,omitempty"`
}

// UsageEventResult classifies one event outcome.
type UsageEventResult struct {
	EventID string `json:"event_id"`
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
}

// UsageUploadResponse is returned by POST /agent/v1/usage. Agent removes WAL
// events/gaps only after a durable CP acknowledgement.
type UsageUploadResponse struct {
	Results                 []UsageEventResult `json:"results"`
	AcceptedGapIDs          []string           `json:"accepted_gap_ids,omitempty"`
	AcceptedThroughSequence int64              `json:"accepted_through_sequence"`
	ServerTime              time.Time          `json:"server_time"`
}

// LocalUsageDelta is one durable Agent-local usage aggregate exposed over the
// secure Agent accounting IPC socket to authd for offline enforcement.
type LocalUsageDelta struct {
	UserID      string     `json:"user_id"`
	InstanceID  string     `json:"instance_id"`
	WindowStart time.Time  `json:"window_start"`
	TxBytes     int64      `json:"tx_bytes"`
	RxBytes     int64      `json:"rx_bytes"`
	Pending     bool       `json:"pending"`
	LastEventAt time.Time  `json:"last_event_at"`
	AckedAt     *time.Time `json:"acked_at,omitempty"`
}

// LocalAccountingStateResponse is returned by GET /v1/accounting/local-state on
// the Agent accounting IPC socket.
type LocalAccountingStateResponse struct {
	InstanceID  string            `json:"instance_id"`
	GeneratedAt time.Time         `json:"generated_at"`
	Deltas      []LocalUsageDelta `json:"deltas"`
	Pending     int               `json:"pending_events"`
	Overflow    bool              `json:"overflow"`
}

// Problem is the local JSON problem response.
type Problem struct {
	Code      string `json:"code"`
	Detail    string `json:"detail,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	Status    int    `json:"status,omitempty"`
}

// BodyHash returns the SHA-256 hex digest used in request replay records.
func BodyHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RequestHash binds method/path/body hash for agent request replay records.
func RequestHash(method, path string, body []byte) string {
	sum := sha256.Sum256([]byte(method + "\n" + path + "\n" + BodyHash(body)))
	return hex.EncodeToString(sum[:])
}

var (
	errDuplicate = errors.New("duplicate key")
	errDepth     = errors.New("depth exceeded")
)

// DecodeStrict validates UTF-8, duplicate keys, nesting depth, trailing data,
// and unknown fields for one JSON object body.
func DecodeStrict(data []byte, dst any, maxDepth int) error {
	if len(data) > MaxBodyBytes {
		return errors.New("body too large")
	}
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8")
	}
	if maxDepth <= 0 {
		maxDepth = 8
	}
	value, err := parseStrict(data, maxDepth)
	if err != nil {
		return err
	}
	if _, ok := value.(map[string]any); !ok {
		return errors.New("JSON object required")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func parseStrict(data []byte, maxDepth int) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseToken(dec, 0, maxDepth)
	if err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return value, nil
}

func parseToken(dec *json.Decoder, depth, maxDepth int) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	switch delim {
	case '{':
		if depth+1 > maxDepth {
			return nil, errDepth
		}
		out := map[string]any{}
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("invalid object key")
			}
			if _, exists := out[key]; exists {
				return nil, errDuplicate
			}
			val, err := parseToken(dec, depth+1, maxDepth)
			if err != nil {
				return nil, err
			}
			out[key] = val
		}
		if end, err := dec.Token(); err != nil || end != json.Delim('}') {
			return nil, errors.New("unterminated object")
		}
		return out, nil
	case '[':
		if depth+1 > maxDepth {
			return nil, errDepth
		}
		var out []any
		for dec.More() {
			val, err := parseToken(dec, depth+1, maxDepth)
			if err != nil {
				return nil, err
			}
			out = append(out, val)
		}
		if end, err := dec.Token(); err != nil || end != json.Delim(']') {
			return nil, errors.New("unterminated array")
		}
		return out, nil
	default:
		return nil, errors.New("unexpected delimiter")
	}
}

// ValidateRequestID validates the request correlation ID shape.
func ValidateRequestID(id string) bool {
	if len(id) < 8 || len(id) > 128 {
		return false
	}
	for _, ch := range id {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.') {
			return false
		}
	}
	return true
}

// ValidateProtocol accepts protocol 1.x.
func ValidateProtocol(version string) bool {
	return strings.HasPrefix(version, "1.")
}
