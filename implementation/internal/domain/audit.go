package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AuditActorType values.
type AuditActorType string

const (
	ActorAdmin              AuditActorType = "admin"
	ActorAPIKey             AuditActorType = "api_key"
	ActorAgent              AuditActorType = "agent"
	ActorSystem             AuditActorType = "system"
	ActorCLI                AuditActorType = "cli"
	ActorPublicSubscription AuditActorType = "public_subscription"
)

func (a AuditActorType) Valid() bool {
	switch a {
	case ActorAdmin, ActorAPIKey, ActorAgent, ActorSystem, ActorCLI, ActorPublicSubscription:
		return true
	default:
		return false
	}
}

// AuditOutcome values.
type AuditOutcome string

const (
	AuditSuccess AuditOutcome = "success"
	AuditFailure AuditOutcome = "failure"
	AuditDenied  AuditOutcome = "denied"
)

func (o AuditOutcome) Valid() bool {
	return o == AuditSuccess || o == AuditFailure || o == AuditDenied
}

// AuditEvent is an append-only, hash-chained audit record.
type AuditEvent struct {
	ID           ID             `json:"id"`
	TenantID     *ID            `json:"tenant_id,omitempty"`
	TS           time.Time      `json:"ts"`
	ActorType    AuditActorType `json:"actor_type"`
	ActorID      *string        `json:"actor_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   *string        `json:"resource_id,omitempty"`
	Outcome      AuditOutcome   `json:"outcome"`
	IP           *string        `json:"ip,omitempty"`
	UserAgent    string         `json:"user_agent"`
	RequestID    *string        `json:"request_id,omitempty"`
	TaskID       *ID            `json:"task_id,omitempty"`
	BeforeHash   *string        `json:"before_hash,omitempty"`
	AfterHash    *string        `json:"after_hash,omitempty"`
	Metadata     string         `json:"metadata"`
	ChainSeq     int64          `json:"chain_seq"`
	PrevHash     string         `json:"prev_hash"`
	EventHash    string         `json:"event_hash"`
}

// AuditAppend is the input to AuditRepository.Append; chain fields are computed by the repository.
type AuditAppend struct {
	ID           ID             `json:"id,omitempty"`
	TenantID     *ID            `json:"tenant_id,omitempty"`
	TS           time.Time      `json:"ts,omitempty"`
	ActorType    AuditActorType `json:"actor_type"`
	ActorID      *string        `json:"actor_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   *string        `json:"resource_id,omitempty"`
	Outcome      AuditOutcome   `json:"outcome"`
	IP           *string        `json:"ip,omitempty"`
	UserAgent    string         `json:"user_agent"`
	RequestID    *string        `json:"request_id,omitempty"`
	TaskID       *ID            `json:"task_id,omitempty"`
	BeforeHash   *string        `json:"before_hash,omitempty"`
	AfterHash    *string        `json:"after_hash,omitempty"`
	Metadata     string         `json:"metadata"`
}

func validateAuditFields(e AuditEvent) error {
	if err := e.ID.Validate("id"); err != nil {
		return err
	}
	if e.TenantID != nil {
		if err := e.TenantID.Validate("tenant_id"); err != nil {
			return err
		}
	}
	if e.TS.IsZero() {
		return ValidationError("ts", "must be set")
	}
	if !e.ActorType.Valid() {
		return ValidationError("actor_type", "invalid actor type")
	}
	if strings.TrimSpace(e.Action) == "" || len(e.Action) > 128 {
		return ValidationError("action", "must be non-empty up to 128 characters")
	}
	if strings.TrimSpace(e.ResourceType) == "" || len(e.ResourceType) > 128 {
		return ValidationError("resource_type", "must be non-empty up to 128 characters")
	}
	if !e.Outcome.Valid() {
		return ValidationError("outcome", "invalid outcome")
	}
	if e.TaskID != nil {
		if err := e.TaskID.Validate("task_id"); err != nil {
			return err
		}
	}
	if err := ValidateJSONObject("metadata", e.Metadata, true); err != nil {
		return err
	}
	if len(e.PrevHash) > 0 && len(e.PrevHash) != 64 {
		return ValidationError("prev_hash", "must be empty or 64 hex characters")
	}
	if e.ChainSeq < 0 {
		return ValidationError("chain_seq", "must be non-negative")
	}
	return nil
}

// Validate checks the event invariant fields including hashes.
func (e AuditEvent) Validate() error {
	if err := validateAuditFields(e); err != nil {
		return err
	}
	if e.EventHash == "" {
		return ValidationError("event_hash", "must be set")
	}
	if len(e.EventHash) != 64 {
		return ValidationError("event_hash", "must be 64 hex characters")
	}
	return nil
}

// ComputeAuditEventHash computes the deterministic chain hash for an event.
// PrevHash is included in the hash; the event's own EventHash is ignored.
func ComputeAuditEventHash(e AuditEvent) (string, error) {
	if err := validateAuditFields(e); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	writeField := func(name, value string) {
		fmt.Fprintf(&buf, "%s:%d:%s\n", name, len(value), value)
	}
	writeField("id", string(e.ID))
	writeField("tenant_id", idPtrString(e.TenantID))
	writeField("ts", FormatTimestamp(e.TS))
	writeField("actor_type", string(e.ActorType))
	writeField("actor_id", strPtrString(e.ActorID))
	writeField("action", e.Action)
	writeField("resource_type", e.ResourceType)
	writeField("resource_id", strPtrString(e.ResourceID))
	writeField("outcome", string(e.Outcome))
	writeField("ip", strPtrString(e.IP))
	writeField("user_agent", e.UserAgent)
	writeField("request_id", strPtrString(e.RequestID))
	writeField("task_id", idPtrString(e.TaskID))
	writeField("before_hash", strPtrString(e.BeforeHash))
	writeField("after_hash", strPtrString(e.AfterHash))
	writeField("metadata", canonicalJSONOrRaw(e.Metadata))
	writeField("prev_hash", e.PrevHash)
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:]), nil
}

func idPtrString(v *ID) string {
	if v == nil {
		return ""
	}
	return string(*v)
}

func strPtrString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// canonicalJSONOrRaw normalizes JSON objects for stable hashing when valid;
// invalid/empty values are returned as-is (validation rejects invalid JSON).
func canonicalJSONOrRaw(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	var generic any
	if err := json.Unmarshal([]byte(trimmed), &generic); err != nil {
		return trimmed
	}
	var buf bytes.Buffer
	if err := writeCanonicalJSON(&buf, generic); err != nil {
		return trimmed
	}
	return buf.String()
}

func writeCanonicalJSON(buf *bytes.Buffer, value any) error {
	switch typed := value.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if typed {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case float64:
		buf.WriteString(strconv.FormatFloat(typed, 'g', -1, 64))
	case string:
		buf.WriteString(strconv.Quote(typed))
	case []any:
		buf.WriteByte('[')
		for i, item := range typed {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalJSON(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for k := range typed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.WriteString(strconv.Quote(k))
			buf.WriteByte(':')
			if err := writeCanonicalJSON(buf, typed[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("unsupported JSON value %T", value)
	}
	return nil
}
