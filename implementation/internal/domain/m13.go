package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// NotificationChannel is a tenant-scoped external alert delivery target.
// SecretCiphertext is write-only and must never be serialized in API responses.
type NotificationChannel struct {
	ID               ID         `json:"id"`
	TenantID         ID         `json:"tenant_id"`
	Name             string     `json:"name"`
	Type             string     `json:"type"`
	Config           string     `json:"config"`
	SecretCiphertext []byte     `json:"-"`
	Enabled          bool       `json:"enabled"`
	EventTypes       string     `json:"event_types"`
	MinSeverity      string     `json:"min_severity"`
	LastSuccessAt    *time.Time `json:"last_success_at,omitempty"`
	LastFailureAt    *time.Time `json:"last_failure_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func ValidNotificationChannelType(s string) bool {
	return s == "webhook" || s == "email"
}

func (c NotificationChannel) Validate() error {
	if err := c.ID.Validate("id"); err != nil {
		return err
	}
	if err := c.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(c.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if !ValidNotificationChannelType(c.Type) {
		return ValidationError("type", "unsupported notification channel type")
	}
	if len(c.Config) > 8192 || !json.Valid([]byte(c.Config)) {
		return ValidationError("config", "must be valid JSON up to 8 KiB")
	}
	if len(c.EventTypes) > 4096 || !json.Valid([]byte(c.EventTypes)) {
		return ValidationError("event_types", "must be valid JSON array up to 4 KiB")
	}
	if !ValidAlertSeverity(c.MinSeverity) {
		return ValidationError("min_severity", "must be info, warning or critical")
	}
	if c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	return nil
}

// NotificationDelivery is one durable delivery attempt for a channel/alert pair.
type NotificationDelivery struct {
	ID             ID         `json:"id"`
	TenantID       ID         `json:"tenant_id"`
	ChannelID      ID         `json:"channel_id"`
	AlertID        *ID        `json:"alert_id,omitempty"`
	DedupeKey      string     `json:"dedupe_key"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextAttemptAt  time.Time  `json:"next_attempt_at"`
	LastError      string     `json:"last_error"`
	Payload        string     `json:"payload"`
	ResponseStatus *int       `json:"response_status,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	DeliveredAt    *time.Time `json:"delivered_at,omitempty"`
}

func ValidNotificationDeliveryStatus(s string) bool {
	return s == "pending" || s == "delivered" || s == "failed" || s == "dead_letter"
}

func (d NotificationDelivery) Validate() error {
	if err := d.ID.Validate("id"); err != nil {
		return err
	}
	if err := d.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := d.ChannelID.Validate("channel_id"); err != nil {
		return err
	}
	if strings.TrimSpace(d.DedupeKey) == "" || len(d.DedupeKey) > 256 || strings.ContainsAny(d.DedupeKey, "\x00\r\n") {
		return ValidationError("dedupe_key", "invalid dedupe key")
	}
	if !ValidNotificationDeliveryStatus(d.Status) {
		return ValidationError("status", "invalid delivery status")
	}
	if d.Attempts < 0 {
		return ValidationError("attempts", "must be >= 0")
	}
	if d.NextAttemptAt.IsZero() || d.CreatedAt.IsZero() || d.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "delivery timestamps must be set")
	}
	if len(d.Payload) > 16384 || !json.Valid([]byte(d.Payload)) {
		return ValidationError("payload", "must be valid JSON up to 16 KiB")
	}
	return nil
}

// SeverityRank provides deterministic ordering for notification severity filters.
func SeverityRank(severity string) int {
	switch severity {
	case "critical":
		return 3
	case "warning":
		return 2
	case "info":
		return 1
	}
	return 0
}
