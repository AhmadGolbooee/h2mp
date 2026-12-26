package domain

import (
	"strings"
	"time"
)

// Connection reservation statuses are closed and safe to expose.
const (
	ConnectionReservationActive   = "active"
	ConnectionReservationReleased = "released"
	ConnectionReservationExpired  = "expired"
	ConnectionReservationRevoked  = "revoked"
)

// Connection reservation sources distinguish real auth callbacks from
// reservations re-established from authoritative Core /online evidence.
const (
	ConnectionSourceAuth     = "auth"
	ConnectionSourceObserved = "observed"
)

// ConnectionReservation is one atomic concurrent-connection slot owned by a
// subscription across all of its linked Interfaces. A slot is reserved during
// the live authentication decision, renewed only while Core /online evidence
// confirms the connection exists, and released on disconnect, timeout,
// revocation or subscription expiry.
type ConnectionReservation struct {
	ID             ID         `json:"id"`
	TenantID       ID         `json:"tenant_id"`
	SubscriptionID ID         `json:"subscription_id"`
	UserID         ID         `json:"user_id"`
	InstanceID     ID         `json:"instance_id"`
	DecisionID     string     `json:"decision_id"`
	Source         string     `json:"source"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	ReleasedAt     *time.Time `json:"released_at,omitempty"`
	ReleaseReason  string     `json:"release_reason,omitempty"`
}

func (r ConnectionReservation) Validate() error {
	if err := r.ID.Validate("id"); err != nil {
		return err
	}
	if err := r.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := r.SubscriptionID.Validate("subscription_id"); err != nil {
		return err
	}
	if err := r.UserID.Validate("user_id"); err != nil {
		return err
	}
	if err := r.InstanceID.Validate("instance_id"); err != nil {
		return err
	}
	if strings.TrimSpace(r.DecisionID) == "" || len(r.DecisionID) > 192 || strings.ContainsAny(r.DecisionID, "\x00\r\n") {
		return ValidationError("decision_id", "invalid decision id")
	}
	if r.Source != ConnectionSourceAuth && r.Source != ConnectionSourceObserved {
		return ValidationError("source", "must be auth or observed")
	}
	switch r.Status {
	case ConnectionReservationActive, ConnectionReservationReleased, ConnectionReservationExpired, ConnectionReservationRevoked:
	default:
		return ValidationError("status", "invalid connection reservation status")
	}
	if r.CreatedAt.IsZero() || r.ExpiresAt.IsZero() || r.LastSeenAt.IsZero() || r.ExpiresAt.Before(r.CreatedAt) {
		return ValidationError("timestamps", "invalid connection reservation timestamps")
	}
	if len(r.ReleaseReason) > 64 || strings.ContainsAny(r.ReleaseReason, "\x00\r\n") {
		return ValidationError("release_reason", "invalid release reason")
	}
	return nil
}
