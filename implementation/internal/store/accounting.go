package store

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// ConnectionReservationFilter selects connection reservations for reconciler
// and diagnostic queries.
type ConnectionReservationFilter struct {
	SubscriptionID *domain.ID
	InstanceID     *domain.ID
	UserID         *domain.ID
	Statuses       []string
	ExpiresAfter   *time.Time
	Limit          int
}

// AccountingRepository persists M7 quotas, reservations, reset markers,
// checkpoints, online evidence, overruns and extended gaps. All multi-row
// invariants (dedupe, quota checks, reservations) are enforced by database
// constraints and transactions; no in-memory lock is required for correctness.
type AccountingRepository interface {
	// Quotas.
	CreateQuota(ctx context.Context, scope domain.TenantScope, quota domain.TrafficQuota) error
	GetQuota(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.TrafficQuota, error)
	UpdateQuota(ctx context.Context, scope domain.TenantScope, quota domain.TrafficQuota) error
	DisableQuota(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) error
	ListQuotasBySubject(ctx context.Context, scope domain.TenantScope, subjectType domain.QuotaSubjectType, subjectID domain.ID) ([]domain.TrafficQuota, error)
	ListEnabledQuotasForUser(ctx context.Context, scope domain.TenantScope, userID, accessProfileID domain.ID) ([]domain.TrafficQuota, error)
	ListEnabledQuotasForSubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID) ([]domain.TrafficQuota, error)

	// Usage aggregation/reset markers.
	UsageBytes(ctx context.Context, scope domain.TenantScope, userID domain.ID, start, end *time.Time) (int64, error)
	UsageDirectionTotals(ctx context.Context, scope domain.TenantScope, start, end *time.Time) (txBytes, rxBytes int64, err error)
	UsageDirectionTotalsByUser(ctx context.Context, scope domain.TenantScope, userID *domain.ID, serverID *domain.ID, start, end *time.Time) ([]domain.UsageUserDirectionTotal, error)
	LatestUsageEventAt(ctx context.Context, scope domain.TenantScope, userID domain.ID) (*time.Time, error)
	LatestUsageReset(ctx context.Context, scope domain.TenantScope, userID domain.ID) (*time.Time, error)
	InsertUsageReset(ctx context.Context, scope domain.TenantScope, reset domain.UsageReset) error
	ListUsageResets(ctx context.Context, scope domain.TenantScope, userID domain.ID, limit int) ([]domain.UsageReset, error)
	QueryUsageBuckets(ctx context.Context, scope domain.TenantScope, filter domain.UsageFilter) ([]domain.UsageBucketRow, error)

	// Reservations.
	LockUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) error
	CreateReservation(ctx context.Context, scope domain.TenantScope, reservation domain.QuotaReservation) error
	GetReservation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.QuotaReservation, error)
	GetReservationByIdempotency(ctx context.Context, scope domain.TenantScope, key string) (domain.QuotaReservation, error)
	UpdateReservation(ctx context.Context, scope domain.TenantScope, reservation domain.QuotaReservation) error
	ListReservations(ctx context.Context, scope domain.TenantScope, userID *domain.ID, statuses []domain.QuotaReservationStatus, limit int) ([]domain.QuotaReservation, error)
	ListExpiredReservations(ctx context.Context, scope domain.TenantScope, now time.Time, limit int) ([]domain.QuotaReservation, error)
	SumReservations(ctx context.Context, scope domain.TenantScope, userID domain.ID) (int64, error)

	// Agent ingestion and gaps.
	InsertUsageEvent(ctx context.Context, scope domain.TenantScope, event domain.TrafficUsageEvent) (UsageInsertResult, error)
	GetCheckpoint(ctx context.Context, scope domain.TenantScope, agentID domain.ID) (domain.AccountingCheckpoint, error)
	UpsertCheckpoint(ctx context.Context, scope domain.TenantScope, checkpoint domain.AccountingCheckpoint) error
	ListCheckpoints(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AccountingCheckpoint, error)
	RecordGap(ctx context.Context, scope domain.TenantScope, gap domain.AccountingGap) (bool, error)
	GetGap(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AccountingGap, error)
	ListGaps(ctx context.Context, scope domain.TenantScope, status *domain.AccountingGapStatus, limit int) ([]domain.AccountingGap, error)
	OpenGapsAffecting(ctx context.Context, scope domain.TenantScope, userID, instanceID domain.ID) ([]domain.AccountingGap, error)
	ResolveGap(ctx context.Context, scope domain.TenantScope, id domain.ID, resolution, evidenceSHA256, resolvedBy string, now time.Time) error

	// Online session evidence.
	UpsertOnlineSession(ctx context.Context, scope domain.TenantScope, session domain.OnlineSession) error
	ListOnlineSessions(ctx context.Context, scope domain.TenantScope, instanceID *domain.ID) ([]domain.OnlineSession, error)
	SumOnlineCount(ctx context.Context, scope domain.TenantScope, userID domain.ID, instanceID *domain.ID) (int64, error)
	LatestOnlineObservedAt(ctx context.Context, scope domain.TenantScope, userID domain.ID, instanceID *domain.ID) (*time.Time, error)

	// Per-subscription concurrent connection reservations.
	CreateConnectionReservation(ctx context.Context, scope domain.TenantScope, reservation domain.ConnectionReservation) error
	GetConnectionReservationByDecision(ctx context.Context, scope domain.TenantScope, decisionID string) (domain.ConnectionReservation, error)
	ListConnectionReservations(ctx context.Context, scope domain.TenantScope, filter ConnectionReservationFilter) ([]domain.ConnectionReservation, error)
	UpdateConnectionReservation(ctx context.Context, scope domain.TenantScope, reservation domain.ConnectionReservation) error
	CountActiveConnectionReservations(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID, now time.Time) (int64, error)
	ReleaseConnectionReservationsForSubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID, status, reason string, now time.Time) (int64, error)
	// UsageDirectionTotalsByUserInstance totals accepted usage events for an
	// optional user/instance over a window without mixing retained daily buckets
	// into live windows.
	UsageDirectionTotalsByUserInstance(ctx context.Context, scope domain.TenantScope, userID *domain.ID, instanceID *domain.ID, start, end *time.Time) ([]domain.UsageUserDirectionTotal, error)

	// Offline overrun records.
	InsertOfflineOverrun(ctx context.Context, scope domain.TenantScope, overrun domain.OfflineOverrun) (bool, error)
	ListOfflineOverruns(ctx context.Context, scope domain.TenantScope, userID domain.ID, limit int) ([]domain.OfflineOverrun, error)
	InsertOfflineConflict(ctx context.Context, scope domain.TenantScope, conflict domain.OfflineConflict) (bool, error)
	ListOfflineConflicts(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OfflineConflict, error)
}
