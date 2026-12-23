package store

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// NotificationRepository manages tenant-scoped external notification channels
// and durable delivery attempts.
type NotificationRepository interface {
	CreateChannel(ctx context.Context, scope domain.TenantScope, channel domain.NotificationChannel) error
	GetChannel(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.NotificationChannel, error)
	GetChannelByName(ctx context.Context, scope domain.TenantScope, name string) (domain.NotificationChannel, error)
	ListChannels(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.NotificationChannel, error)
	ListEnabledChannelsForSeverity(ctx context.Context, scope domain.TenantScope, severity string) ([]domain.NotificationChannel, error)
	UpdateChannel(ctx context.Context, scope domain.TenantScope, channel domain.NotificationChannel) error
	DeleteChannel(ctx context.Context, scope domain.TenantScope, id domain.ID) error

	CreateDelivery(ctx context.Context, scope domain.TenantScope, delivery domain.NotificationDelivery) error
	GetDelivery(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.NotificationDelivery, error)
	GetDeliveryByDedupe(ctx context.Context, scope domain.TenantScope, channelID domain.ID, dedupeKey string) (domain.NotificationDelivery, error)
	ListDeliveries(ctx context.Context, scope domain.TenantScope, channelID *domain.ID, limit int) ([]domain.NotificationDelivery, error)
	ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]domain.NotificationDelivery, error)
	UpdateDelivery(ctx context.Context, scope domain.TenantScope, delivery domain.NotificationDelivery) error
}

// RetentionRepository performs controlled, auditable data pruning.
type RetentionRepository interface {
	// PruneAuditBefore removes audit events older than the applicable policy
	// cutoff while recording tombstones for chain verification. Security/admin
	// events use securityCutoff and general events use generalCutoff.
	PruneAuditBefore(ctx context.Context, scope *domain.TenantScope, generalCutoff, securityCutoff, now time.Time) (int64, error)
	// PruneUsageBefore rolls up and prunes raw/hourly/rollup usage data while
	// preserving all-time and windowed quota totals.
	PruneUsageBefore(ctx context.Context, scope domain.TenantScope, rawCutoff, hourlyCutoff, rollupCutoff, now time.Time) (raw, hourly, rollups int64, err error)
}
