package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"
)

// QuotaSubjectType identifies the subject a traffic quota applies to.
type QuotaSubjectType string

const (
	QuotaSubjectUser          QuotaSubjectType = "user"
	QuotaSubjectAccessProfile QuotaSubjectType = "access_profile"
	QuotaSubjectSubscription  QuotaSubjectType = "subscription"
)

func (s QuotaSubjectType) Valid() bool {
	return s == QuotaSubjectUser || s == QuotaSubjectAccessProfile || s == QuotaSubjectSubscription
}

// QuotaAction is the closed quota enforcement action.
type QuotaAction string

const (
	QuotaActionDisable    QuotaAction = "disable"
	QuotaActionBlockAuth  QuotaAction = "block_auth"
	QuotaActionNotifyOnly QuotaAction = "notify_only"
)

func (a QuotaAction) Valid() bool {
	return a == QuotaActionDisable || a == QuotaActionBlockAuth || a == QuotaActionNotifyOnly
}

// Rank orders actions by approved precedence: disable > block_auth > notify_only.
func (a QuotaAction) Rank() int {
	switch a {
	case QuotaActionDisable:
		return 3
	case QuotaActionBlockAuth:
		return 2
	case QuotaActionNotifyOnly:
		return 1
	default:
		return 0
	}
}

// BlocksAuth reports whether exhaustion of this quota denies new authentication.
func (a QuotaAction) BlocksAuth() bool {
	return a == QuotaActionDisable || a == QuotaActionBlockAuth
}

// TrafficQuota is one active/inactive quota definition. LimitBytes may be zero.
type TrafficQuota struct {
	ID          ID               `json:"id"`
	OriginKey   string           `json:"origin_key,omitempty"`
	TenantID    ID               `json:"tenant_id"`
	SubjectType QuotaSubjectType `json:"subject_type"`
	SubjectID   ID               `json:"subject_id"`
	Period      QuotaPeriod      `json:"period"`
	LimitBytes  int64            `json:"limit_bytes"`
	ResetAnchor time.Time        `json:"reset_anchor"`
	Action      QuotaAction      `json:"action"`
	Enabled     bool             `json:"enabled"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
	Version     int64            `json:"version"`
}

// FormatResetAnchor formats a reset anchor as RFC3339 UTC second precision.
func FormatResetAnchor(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

// ParseResetAnchor parses an RFC3339 UTC second-precision reset anchor.
func ParseResetAnchor(value string) (time.Time, error) {
	if value == "" || len(value) > 40 || !strings.HasSuffix(value, "Z") {
		return time.Time{}, ValidationError("reset_anchor", "must be RFC3339 UTC (Z) with second precision")
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, ValidationError("reset_anchor", "must be RFC3339 UTC with second precision")
	}
	if parsed.Nanosecond() != 0 || parsed.Location() != time.UTC {
		return time.Time{}, ValidationError("reset_anchor", "must be UTC with second precision")
	}
	if parsed.Year() < 1970 || parsed.Year() > 9999 {
		return time.Time{}, ValidationError("reset_anchor", "year out of range")
	}
	return parsed.UTC(), nil
}

// Validate checks quota fields and closed enums.
func (q TrafficQuota) Validate() error {
	if err := q.ID.Validate("id"); err != nil {
		return err
	}
	if err := q.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if !q.SubjectType.Valid() {
		return ValidationError("subject_type", "must be user or access_profile")
	}
	if err := q.SubjectID.Validate("subject_id"); err != nil {
		return err
	}
	if !q.Period.Valid() {
		return ValidationError("period", "must be daily, weekly, monthly or total")
	}
	if q.LimitBytes < 0 {
		return ValidationError("limit_bytes", "must be >= 0")
	}
	if q.ResetAnchor.IsZero() {
		return ValidationError("reset_anchor", "must be set")
	}
	if q.ResetAnchor.Nanosecond() != 0 {
		return ValidationError("reset_anchor", "must have second precision")
	}
	if !q.Action.Valid() {
		return ValidationError("action", "must be disable, block_auth or notify_only")
	}
	if q.CreatedAt.IsZero() || q.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if q.Version < 1 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// QuotaWindowFor returns the UTC window for a quota at now.
func QuotaWindowFor(period QuotaPeriod, anchor, now time.Time) (time.Time, time.Time, error) {
	return QuotaWindow(period, anchor, now)
}

// QuotaUsageState is the evaluated state of one quota. UsedBytes and
// ReservedBytes are kept separate from aggregated usage and committed usage.
type QuotaUsageState struct {
	Quota         TrafficQuota `json:"quota"`
	UsedBytes     int64        `json:"used_bytes"`
	ReservedBytes int64        `json:"reserved_bytes"`
	Remaining     int64        `json:"remaining_bytes"`
	Exhausted     bool         `json:"exhausted"`
	WindowStart   *time.Time   `json:"window_start,omitempty"`
	WindowEnd     *time.Time   `json:"window_end,omitempty"`
}

// QuotaDecision is the atomic multi-quota evaluation result.
type QuotaDecision struct {
	Allowed         bool              `json:"allowed"`
	Action          QuotaAction       `json:"action,omitempty"`
	LimitingQuotaID ID                `json:"limiting_quota_id,omitempty"`
	Exhausted       []QuotaUsageState `json:"exhausted,omitempty"`
	States          []QuotaUsageState `json:"states,omitempty"`
	NotifyOnly      bool              `json:"notify_only_exhausted,omitempty"`
	OverrunBytes    int64             `json:"overrun_bytes,omitempty"`
}

// SafeAddBytes adds two non-negative int64 values and reports overflow.
func SafeAddBytes(a, b int64) (int64, bool) {
	if a < 0 || b < 0 {
		return 0, false
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64, false
	}
	return a + b, true
}

// EffectiveQuotaUsage combines used and reserved bytes, saturating on overflow.
func EffectiveQuotaUsage(used, reserved int64) (int64, bool) {
	return SafeAddBytes(used, reserved)
}

// EvaluateQuotaState computes remaining/exhausted for one quota. A quota is
// exhausted at the exact boundary (used + reserved >= limit), including limit 0.
func EvaluateQuotaState(quota TrafficQuota, used, reserved int64, now time.Time) (QuotaUsageState, error) {
	state := QuotaUsageState{Quota: quota, UsedBytes: used, ReservedBytes: reserved}
	if used < 0 || reserved < 0 || quota.LimitBytes < 0 {
		return state, ValidationError("quota", "byte values must be non-negative")
	}
	start, end, err := QuotaWindowFor(quota.Period, quota.ResetAnchor, now)
	if err != nil {
		return state, err
	}
	if quota.Period != QuotaTotal {
		s, e := start, end
		state.WindowStart, state.WindowEnd = &s, &e
	}
	effective, ok := EffectiveQuotaUsage(used, reserved)
	if !ok {
		state.Exhausted = true
		state.Remaining = 0
		return state, nil
	}
	state.Exhausted = effective >= quota.LimitBytes
	if !state.Exhausted {
		state.Remaining = quota.LimitBytes - effective
	}
	return state, nil
}

// EvaluateQuotaSet evaluates all active quotas atomically. usage maps quota ID
// to accepted committed usage for that quota's current window. reserved is the
// user-level active/held reservation bytes applied to every quota. amount is
// the reservation requested for a new authentication; pass 0 for a pure
// status check. Notify-only quotas never deny; blocking quotas require
// used + reserved + amount <= limit.
func EvaluateQuotaSet(quotas []TrafficQuota, usage map[ID]int64, reserved, amount int64, now time.Time) (QuotaDecision, error) {
	var decision QuotaDecision
	if amount < 0 || reserved < 0 {
		return decision, ValidationError("quota", "reservation bytes must be non-negative")
	}
	decision.Allowed = true
	var blockingAction QuotaAction
	var blockingQuota ID
	var maxOverrun int64
	for _, quota := range quotas {
		if !quota.Enabled {
			continue
		}
		used := usage[quota.ID]
		state, err := EvaluateQuotaState(quota, used, reserved, now)
		if err != nil {
			return decision, err
		}
		decision.States = append(decision.States, state)
		effective, ok := EffectiveQuotaUsage(used, reserved)
		exhaustedForAuth := state.Exhausted
		if ok {
			withReservation, addOK := SafeAddBytes(effective, amount)
			if !addOK || withReservation > quota.LimitBytes {
				exhaustedForAuth = true
			}
		} else {
			exhaustedForAuth = true
		}
		if state.Exhausted {
			decision.Exhausted = append(decision.Exhausted, state)
			if quota.Action == QuotaActionNotifyOnly {
				decision.NotifyOnly = true
			}
		}
		if !quota.Action.BlocksAuth() {
			if exhaustedForAuth && quota.Action == QuotaActionNotifyOnly {
				decision.NotifyOnly = true
			}
			continue
		}
		if exhaustedForAuth {
			decision.Allowed = false
			if quota.Action.Rank() > blockingAction.Rank() {
				blockingAction = quota.Action
				blockingQuota = quota.ID
			}
			if effective > quota.LimitBytes {
				if over := effective - quota.LimitBytes; over > maxOverrun {
					maxOverrun = over
				}
			}
		}
	}
	if !decision.Allowed {
		decision.Action = blockingAction
		decision.LimitingQuotaID = blockingQuota
	}
	decision.OverrunBytes = maxOverrun
	return decision, nil
}

// UsagePayloadHash computes the canonical SHA-256 binding an Agent usage event
// payload. CP and Agent use the same function; conflicts on event ID/sequence
// compare this hash and never overwrite accepted bytes.
func UsagePayloadHash(e TrafficUsageEvent) string {
	source := e.Source
	if source == "" {
		source = "core.traffic"
	}
	canonical := fmt.Sprintf("h2mp:usage:v1|%s|%d|%s|%s|%d|%d|%t|%s|%s|%s|%s",
		e.EventID, e.AgentSequence, e.InstanceID, e.UserID, e.TxBytes, e.RxBytes,
		e.CounterReset, source, e.RestartID,
		e.WindowStart.UTC().Format(time.RFC3339Nano), e.WindowEnd.UTC().Format(time.RFC3339Nano))
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// QuotaReservationStatus is the closed reservation ledger state.
type QuotaReservationStatus string

const (
	ReservationActive    QuotaReservationStatus = "active"
	ReservationCommitted QuotaReservationStatus = "committed"
	ReservationReleased  QuotaReservationStatus = "released"
	ReservationHeld      QuotaReservationStatus = "held"
)

func (s QuotaReservationStatus) Valid() bool {
	return s == ReservationActive || s == ReservationCommitted || s == ReservationReleased || s == ReservationHeld
}

// ReservationSource distinguishes CP-live and offline authd reservations.
type ReservationSource string

const (
	ReservationSourceLive    ReservationSource = "live"
	ReservationSourceOffline ReservationSource = "offline"
)

func (s ReservationSource) Valid() bool {
	return s == ReservationSourceLive || s == ReservationSourceOffline
}

// QuotaReservation is one TTL reservation hold. AmountBytes is reserved quota,
// not committed usage. Held reservations continue to count until evidence-based
// reconciliation resolves them.
type QuotaReservation struct {
	ID             ID                     `json:"id"`
	SubscriptionID *ID                    `json:"subscription_id,omitempty"`
	TenantID       ID                     `json:"tenant_id"`
	UserID         ID                     `json:"user_id"`
	InstanceID     *ID                    `json:"instance_id,omitempty"`
	IdempotencyKey string                 `json:"idempotency_key"`
	Source         ReservationSource      `json:"source"`
	Status         QuotaReservationStatus `json:"status"`
	AmountBytes    int64                  `json:"amount_bytes"`
	CommittedBytes int64                  `json:"committed_bytes"`
	ReleasedBytes  int64                  `json:"released_bytes"`
	HeldBytes      int64                  `json:"held_bytes"`
	CreatedAt      time.Time              `json:"created_at"`
	ExpiresAt      time.Time              `json:"expires_at"`
	RenewedAt      *time.Time             `json:"renewed_at,omitempty"`
	LastActivityAt *time.Time             `json:"last_activity_at,omitempty"`
	HoldReason     string                 `json:"hold_reason,omitempty"`
	ResolvedAt     *time.Time             `json:"resolved_at,omitempty"`
	Resolution     string                 `json:"resolution,omitempty"`
	EvidenceSHA256 string                 `json:"evidence_sha256,omitempty"`
	Version        int64                  `json:"version"`
}

func (r QuotaReservation) Validate() error {
	if err := r.ID.Validate("id"); err != nil {
		return err
	}
	if err := r.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := r.UserID.Validate("user_id"); err != nil {
		return err
	}
	if r.InstanceID != nil {
		if err := r.InstanceID.Validate("instance_id"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(r.IdempotencyKey) == "" || len(r.IdempotencyKey) > 200 {
		return ValidationError("idempotency_key", "must be 1-200 characters")
	}
	if !r.Source.Valid() {
		return ValidationError("source", "must be live or offline")
	}
	if !r.Status.Valid() {
		return ValidationError("status", "invalid reservation status")
	}
	if r.AmountBytes <= 0 {
		return ValidationError("amount_bytes", "must be greater than zero")
	}
	if r.CommittedBytes < 0 || r.ReleasedBytes < 0 || r.HeldBytes < 0 {
		return ValidationError("reservation_bytes", "must be non-negative")
	}
	if r.CreatedAt.IsZero() || r.ExpiresAt.IsZero() || !r.ExpiresAt.After(r.CreatedAt) {
		return ValidationError("expires_at", "must be after created_at")
	}
	if r.Version < 1 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// ReservationCounts reports whether the reservation holds quota.
func (r QuotaReservation) CountsAgainstQuota() bool {
	return r.Status == ReservationActive || r.Status == ReservationHeld
}

// AccountingGapStatus is the closed gap lifecycle.
type AccountingGapStatus string

const (
	GapOpen       AccountingGapStatus = "open"
	GapReconciled AccountingGapStatus = "reconciled"
)

func (s AccountingGapStatus) Valid() bool { return s == GapOpen || s == GapReconciled }

// AccountingGap is durable, queryable evidence that some usage interval is
// unknown. Unknown bytes are never converted to zero and gaps are never deleted.
type AccountingGap struct {
	ID             ID                  `json:"id"`
	SubscriptionID *ID                 `json:"subscription_id,omitempty"`
	TenantID       ID                  `json:"tenant_id"`
	AgentID        ID                  `json:"agent_id"`
	UserID         *ID                 `json:"user_id,omitempty"`
	InstanceID     *ID                 `json:"instance_id,omitempty"`
	Kind           string              `json:"kind"`
	Detail         string              `json:"detail,omitempty"`
	StartAt        *time.Time          `json:"start_at,omitempty"`
	EndAt          *time.Time          `json:"end_at,omitempty"`
	Status         AccountingGapStatus `json:"status"`
	GapKey         string              `json:"gap_key,omitempty"`
	ResolvedAt     *time.Time          `json:"resolved_at,omitempty"`
	ResolvedBy     string              `json:"resolved_by,omitempty"`
	Resolution     string              `json:"resolution,omitempty"`
	EvidenceSHA256 string              `json:"evidence_sha256,omitempty"`
	CreatedAt      time.Time           `json:"created_at"`
}

func (g AccountingGap) Validate() error {
	if err := g.ID.Validate("id"); err != nil {
		return err
	}
	if err := g.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := g.AgentID.Validate("agent_id"); err != nil {
		return err
	}
	if g.UserID != nil {
		if err := g.UserID.Validate("user_id"); err != nil {
			return err
		}
	}
	if g.InstanceID != nil {
		if err := g.InstanceID.Validate("instance_id"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(g.Kind) == "" || len(g.Kind) > 64 {
		return ValidationError("kind", "must be 1-64 characters")
	}
	if len(g.Detail) > 1024 {
		return ValidationError("detail", "must be <= 1024 characters")
	}
	if !g.Status.Valid() {
		return ValidationError("status", "must be open or reconciled")
	}
	if len(g.GapKey) > 200 {
		return ValidationError("gap_key", "must be <= 200 characters")
	}
	if g.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	if g.StartAt != nil && g.EndAt != nil && g.EndAt.Before(*g.StartAt) {
		return ValidationError("gap_window", "end must not be before start")
	}
	if g.Status == GapReconciled {
		if g.ResolvedAt == nil || strings.TrimSpace(g.Resolution) == "" || strings.TrimSpace(g.EvidenceSHA256) == "" {
			return ValidationError("resolution", "reconciled gaps require resolution and evidence")
		}
		if err := ValidateSHA256Hex("evidence_sha256", g.EvidenceSHA256); err != nil {
			return err
		}
	}
	return nil
}

// UsageReset is an auditable admin reset marker for current-period quota usage.
// Raw events remain immutable; quota evaluation ignores events before the
// latest reset timestamp inside the current window.
type UsageReset struct {
	ID             ID         `json:"id"`
	SubscriptionID *ID        `json:"subscription_id,omitempty"`
	TenantID       ID         `json:"tenant_id"`
	UserID         ID         `json:"user_id"`
	ResetAt        time.Time  `json:"reset_at"`
	WindowStart    *time.Time `json:"window_start,omitempty"`
	WindowEnd      *time.Time `json:"window_end,omitempty"`
	PriorUsedBytes int64      `json:"prior_used_bytes"`
	ActorID        string     `json:"actor_id,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// AccountingCheckpoint is CP-side per-agent ingestion state.
type AccountingCheckpoint struct {
	TenantID        ID        `json:"tenant_id"`
	AgentID         ID        `json:"agent_id"`
	HighestSequence int64     `json:"highest_sequence"`
	LastReceivedAt  time.Time `json:"last_received_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// OnlineSession is Agent-derived /online evidence for one user/instance.
type OnlineSession struct {
	TenantID       ID        `json:"tenant_id"`
	InstanceID     ID        `json:"instance_id"`
	AuthID         ID        `json:"auth_id,omitempty"`
	UserID         ID        `json:"user_id"`
	SubscriptionID *ID       `json:"subscription_id,omitempty"`
	OnlineCount int64     `json:"online_count"`
	ObservedAt  time.Time `json:"observed_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// OfflineOverrun records an offline quota overrun reported by authd.
type OfflineOverrun struct {
	ID             string    `json:"id"`
	TenantID       ID        `json:"tenant_id"`
	UserID         ID        `json:"user_id"`
	SubscriptionID *ID       `json:"subscription_id,omitempty"`
	InstanceID *ID       `json:"instance_id,omitempty"`
	QuotaID    *ID       `json:"quota_id,omitempty"`
	Bytes      int64     `json:"bytes"`
	RecordedAt time.Time `json:"recorded_at"`
	ReceivedAt time.Time `json:"received_at"`
}

// OfflineConflict records a stale/lower CP snapshot baseline compared with
// authd's durable local maximum (local maximum wins until reconciliation).
type OfflineConflict struct {
	ID             string    `json:"id"`
	TenantID       ID        `json:"tenant_id"`
	UserID         ID        `json:"user_id"`
	SubscriptionID *ID       `json:"subscription_id,omitempty"`
	InstanceID    *ID       `json:"instance_id,omitempty"`
	QuotaID       *ID       `json:"quota_id,omitempty"`
	SnapshotBytes int64     `json:"snapshot_bytes"`
	LocalBytes    int64     `json:"local_bytes"`
	RecordedAt    time.Time `json:"recorded_at"`
	ReceivedAt    time.Time `json:"received_at"`
}

// UsageBucketRow is one hourly bucket row returned by aggregation queries.
type UsageBucketRow struct {
	UserID      ID        `json:"user_id"`
	InstanceID  ID        `json:"instance_id"`
	BucketStart time.Time `json:"bucket_start"`
	TxBytes     int64     `json:"tx_bytes"`
	RxBytes     int64     `json:"rx_bytes"`
}

// UsageUserDirectionTotal is per-user accepted traffic totals over a window.
type UsageUserDirectionTotal struct {
	UserID  ID    `json:"user_id"`
	TxBytes int64 `json:"tx_bytes"`
	RxBytes int64 `json:"rx_bytes"`
}

// UsageFilter selects usage buckets for aggregation/export.
type UsageFilter struct {
	UserID     *ID
	ServerID   *ID
	InstanceID *ID
	From       *time.Time
	To         *time.Time
}

// UsageAggregate is one aggregated usage row; TotalBytes = Tx + Rx.
type UsageAggregate struct {
	BucketStart time.Time `json:"bucket_start"`
	UserID      ID        `json:"user_id,omitempty"`
	InstanceID  ID        `json:"instance_id,omitempty"`
	TxBytes     int64     `json:"tx_bytes"`
	RxBytes     int64     `json:"rx_bytes"`
	TotalBytes  int64     `json:"total_bytes"`
}
