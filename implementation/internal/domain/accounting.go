package domain

import (
	"strings"
	"time"
)

// QuotaPeriod is a quota reset period.
type QuotaPeriod string

const (
	QuotaDaily   QuotaPeriod = "daily"
	QuotaWeekly  QuotaPeriod = "weekly"
	QuotaMonthly QuotaPeriod = "monthly"
	QuotaTotal   QuotaPeriod = "total"
)

func (p QuotaPeriod) Valid() bool {
	return p == QuotaDaily || p == QuotaWeekly || p == QuotaMonthly || p == QuotaTotal
}

// QuotaWindow returns the [start, end) window containing now for period/anchor.
// For QuotaTotal it returns zero start/end (no reset window). All calculations use UTC.
func QuotaWindow(period QuotaPeriod, anchor, now time.Time) (time.Time, time.Time, error) {
	if !period.Valid() {
		return time.Time{}, time.Time{}, ValidationError("period", "invalid quota period %q", period)
	}
	now = now.UTC()
	anchor = anchor.UTC()
	if period == QuotaTotal {
		return time.Time{}, time.Time{}, nil
	}
	if anchor.IsZero() || now.IsZero() {
		return time.Time{}, time.Time{}, ValidationError("quota_window", "anchor and now must be non-zero")
	}
	switch period {
	case QuotaDaily:
		start := time.Date(now.Year(), now.Month(), now.Day(), anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), time.UTC)
		if now.Before(start) {
			start = start.AddDate(0, 0, -1)
		}
		return start, start.AddDate(0, 0, 1), nil
	case QuotaWeekly:
		start := time.Date(now.Year(), now.Month(), now.Day(), anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), time.UTC)
		deltaDays := (int(now.Weekday()) - int(anchor.Weekday()) + 7) % 7
		start = start.AddDate(0, 0, -deltaDays)
		if now.Before(start) {
			start = start.AddDate(0, 0, -7)
		}
		return start, start.AddDate(0, 0, 7), nil
	case QuotaMonthly:
		day := anchor.Day()
		start := monthDate(now.Year(), now.Month(), day, anchor)
		if now.Before(start) {
			prevYear, prevMonth := previousMonth(now.Year(), now.Month())
			start = monthDate(prevYear, prevMonth, day, anchor)
		}
		nextYear, nextMonth := nextMonth(start.Year(), start.Month())
		end := monthDate(nextYear, nextMonth, day, anchor)
		return start, end, nil
	default:
		return time.Time{}, time.Time{}, ValidationError("period", "invalid quota period %q", period)
	}
}

func monthDate(year int, month time.Month, day int, anchor time.Time) time.Time {
	last := daysInMonth(year, month)
	if day > last {
		day = last
	}
	return time.Date(year, month, day, anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), time.UTC)
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func previousMonth(year int, month time.Month) (int, time.Month) {
	if month == time.January {
		return year - 1, time.December
	}
	return year, month - 1
}

func nextMonth(year int, month time.Month) (int, time.Month) {
	if month == time.December {
		return year + 1, time.January
	}
	return year, month + 1
}

// BucketGranularity is a traffic rollup granularity.
type BucketGranularity string

const (
	GranularityHour  BucketGranularity = "hour"
	GranularityDay   BucketGranularity = "day"
	GranularityMonth BucketGranularity = "month"
)

func (g BucketGranularity) Valid() bool {
	return g == GranularityHour || g == GranularityDay || g == GranularityMonth
}

// TrafficUsageEvent is an immutable raw traffic delta event from an agent.
type TrafficUsageEvent struct {
	ID             ID        `json:"id"`
	TenantID       ID        `json:"tenant_id"`
	UserID         ID        `json:"user_id"`
	SubscriptionID *ID       `json:"subscription_id,omitempty"`
	InstanceID    ID        `json:"instance_id"`
	ServerID      ID        `json:"server_id"`
	AgentID       ID        `json:"agent_id"`
	AgentSequence int64     `json:"agent_sequence"`
	EventID       string    `json:"event_id"`
	TxBytes       int64     `json:"tx_bytes"`
	RxBytes       int64     `json:"rx_bytes"`
	CounterReset  bool      `json:"counter_reset"`
	PayloadHash   string    `json:"payload_hash"`
	WindowStart   time.Time `json:"window_start"`
	WindowEnd     time.Time `json:"window_end"`
	ReceivedAt    time.Time `json:"received_at"`
	Source        string    `json:"source,omitempty"`
	RestartID     string    `json:"restart_id,omitempty"`
}

func (e TrafficUsageEvent) Validate() error {
	if err := e.ID.Validate("id"); err != nil {
		return err
	}
	if err := e.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := e.UserID.Validate("user_id"); err != nil {
		return err
	}
	if err := e.InstanceID.Validate("instance_id"); err != nil {
		return err
	}
	if err := e.ServerID.Validate("server_id"); err != nil {
		return err
	}
	if err := e.AgentID.Validate("agent_id"); err != nil {
		return err
	}
	if e.AgentSequence < 1 {
		return ValidationError("agent_sequence", "must be >= 1")
	}
	if strings.TrimSpace(e.EventID) == "" || len(e.EventID) > 128 {
		return ValidationError("event_id", "must be non-empty up to 128 characters")
	}
	if err := ValidateNonNegativeBytes("tx_bytes", e.TxBytes); err != nil {
		return err
	}
	if err := ValidateNonNegativeBytes("rx_bytes", e.RxBytes); err != nil {
		return err
	}
	if e.Source != "" && e.Source != "core.traffic" {
		return ValidationError("source", "unsupported usage event source")
	}
	if len(e.RestartID) > 128 {
		return ValidationError("restart_id", "must be <= 128 characters")
	}
	if strings.TrimSpace(e.PayloadHash) == "" || len(e.PayloadHash) > 128 {
		return ValidationError("payload_hash", "must be non-empty up to 128 characters")
	}
	if err := ValidateTimeRange("window", e.WindowStart, e.WindowEnd); err != nil {
		return err
	}
	if e.ReceivedAt.IsZero() {
		return ValidationError("received_at", "must be set")
	}
	return nil
}

// TrafficUsageBucket is a rollup bucket.
type TrafficUsageBucket struct {
	TenantID        ID                `json:"tenant_id"`
	UserID          ID                `json:"user_id"`
	InstanceID      ID                `json:"instance_id"`
	SubscriptionKey string            `json:"subscription_key,omitempty"`
	BucketStart     time.Time         `json:"bucket_start"`
	Granularity BucketGranularity `json:"granularity"`
	TxBytes     int64             `json:"tx_bytes"`
	RxBytes     int64             `json:"rx_bytes"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

func (b TrafficUsageBucket) Validate() error {
	if err := b.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := b.UserID.Validate("user_id"); err != nil {
		return err
	}
	if err := b.InstanceID.Validate("instance_id"); err != nil {
		return err
	}
	if !b.Granularity.Valid() {
		return ValidationError("granularity", "invalid granularity")
	}
	if err := ValidateNonNegativeBytes("tx_bytes", b.TxBytes); err != nil {
		return err
	}
	if err := ValidateNonNegativeBytes("rx_bytes", b.RxBytes); err != nil {
		return err
	}
	if b.BucketStart.IsZero() || b.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "bucket_start and updated_at must be set")
	}
	return nil
}

// UsageTotals summarizes event and bucket totals for a user.
type UsageTotals struct {
	EventCount int64 `json:"event_count"`
	EventTx    int64 `json:"event_tx"`
	EventRx    int64 `json:"event_rx"`
	BucketTx   int64 `json:"bucket_tx"`
	BucketRx   int64 `json:"bucket_rx"`
	// Bucket rows may include hour/day/month granularities; HourBucketTx/Rx
	// isolates the hourly rollup updated by InsertUsageEvent for verification.
	HourBucketTx int64 `json:"hour_bucket_tx"`
	HourBucketRx int64 `json:"hour_bucket_rx"`
}

// UserStatus is a client user lifecycle status.
type UserStatus string

const (
	UserActive        UserStatus = "active"
	UserDisabled      UserStatus = "disabled"
	UserExpired       UserStatus = "expired"
	UserQuotaExceeded UserStatus = "quota_exceeded"
	UserDeleted       UserStatus = "deleted"
)

func (s UserStatus) Valid() bool {
	switch s {
	case UserActive, UserDisabled, UserExpired, UserQuotaExceeded, UserDeleted:
		return true
	default:
		return false
	}
}
