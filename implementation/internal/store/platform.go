package store

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

type DeliveryStatsFilter struct {
	SubscriptionID *domain.ID
	From           *time.Time
	To             *time.Time
	Format         string
	Outcome        string
	Limit          int
}

type AlertFilter struct {
	Status           *string
	Severity         *string
	Category         *string
	From             *time.Time
	To               *time.Time
	IncludeDismissed bool
	BeforeTS         *time.Time
	BeforeID         *domain.ID
	Limit            int
}

type MetricFilter struct {
	ServerID    *domain.ID
	InstanceID  *domain.ID
	MetricNames []string
	From        *time.Time
	To          *time.Time
	Granularity string
	Limit       int
}

type BackupFilter struct {
	Status   string
	Scope    string
	BeforeTS *time.Time
	BeforeID *domain.ID
	Limit    int
}

type RestoreFilter struct {
	Status   string
	BeforeTS *time.Time
	BeforeID *domain.ID
	Limit    int
}

type PreferencesRepository interface {
	GetAdminPreference(ctx context.Context, scope domain.TenantScope, administratorID domain.ID) (domain.AdminPreference, error)
	UpsertAdminPreference(ctx context.Context, scope domain.TenantScope, pref domain.AdminPreference) error
	ListSavedViews(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, resource string) ([]domain.SavedView, error)
	GetSavedView(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, id domain.ID) (domain.SavedView, error)
	CreateSavedView(ctx context.Context, scope domain.TenantScope, view domain.SavedView) error
	UpdateSavedView(ctx context.Context, scope domain.TenantScope, view domain.SavedView) error
	DeleteSavedView(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, id domain.ID) error
	ClearDefaultSavedViews(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, resource string, exceptID domain.ID) error
}

type UserAdminRepository interface {
	CreateUserGroup(ctx context.Context, scope domain.TenantScope, group domain.UserGroup) error
	GetUserGroup(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.UserGroup, error)
	GetUserGroupByName(ctx context.Context, scope domain.TenantScope, name string) (domain.UserGroup, error)
	ListUserGroups(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.UserGroup, error)
	UpdateUserGroup(ctx context.Context, scope domain.TenantScope, group domain.UserGroup) error
	DeleteUserGroup(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	ListGroupMemberIDs(ctx context.Context, scope domain.TenantScope, groupID domain.ID) ([]domain.ID, error)
	ReplaceGroupMembers(ctx context.Context, scope domain.TenantScope, groupID domain.ID, userIDs []domain.ID, now time.Time) error
	ListGroupsForUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) ([]domain.UserGroup, error)
	ListUserNotes(ctx context.Context, scope domain.TenantScope, userID domain.ID, limit int) ([]domain.UserNote, error)
	GetUserNote(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.UserNote, error)
	CreateUserNote(ctx context.Context, scope domain.TenantScope, note domain.UserNote) error
	UpdateUserNote(ctx context.Context, scope domain.TenantScope, note domain.UserNote) error
	DeleteUserNote(ctx context.Context, scope domain.TenantScope, id domain.ID) error
}

type PlansRepository interface {
	CreateSubscriptionPlan(ctx context.Context, scope domain.TenantScope, plan domain.SubscriptionPlan) error
	GetSubscriptionPlan(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.SubscriptionPlan, error)
	GetSubscriptionPlanByName(ctx context.Context, scope domain.TenantScope, name string) (domain.SubscriptionPlan, error)
	ListSubscriptionPlans(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.SubscriptionPlan, error)
	UpdateSubscriptionPlan(ctx context.Context, scope domain.TenantScope, plan domain.SubscriptionPlan) error
	DeleteSubscriptionPlan(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	IncrementDeliveryStat(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID, bucketStart time.Time, format, outcome string, now time.Time) error
	ListDeliveryStats(ctx context.Context, scope domain.TenantScope, filter DeliveryStatsFilter) ([]domain.SubscriptionDeliveryStat, error)
}

type AlertsRepository interface {
	CreateAlertRule(ctx context.Context, scope domain.TenantScope, rule domain.AlertRule) error
	GetAlertRule(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AlertRule, error)
	GetAlertRuleByName(ctx context.Context, scope domain.TenantScope, name string) (domain.AlertRule, error)
	ListAlertRules(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AlertRule, error)
	UpdateAlertRule(ctx context.Context, scope domain.TenantScope, rule domain.AlertRule) error
	DeleteAlertRule(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	FindOpenAlertByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprint string) (domain.Alert, error)
	LatestAlertByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprint string) (domain.Alert, error)
	CreateAlert(ctx context.Context, scope domain.TenantScope, alert domain.Alert) error
	GetAlert(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Alert, error)
	UpdateAlert(ctx context.Context, scope domain.TenantScope, alert domain.Alert) error
	ListAlertsForAdmin(ctx context.Context, scope domain.TenantScope, administratorID domain.ID, filter AlertFilter) ([]domain.AlertWithState, error)
	CountUnreadAlerts(ctx context.Context, scope domain.TenantScope, administratorID domain.ID) (int, error)
	UpsertAlertUserState(ctx context.Context, scope domain.TenantScope, state domain.AlertUserState) error
	DeleteOldResolvedAlerts(ctx context.Context, scope domain.TenantScope, cutoff time.Time) (int64, error)
}

type TemplatesRepository interface {
	CreateOperationTemplate(ctx context.Context, scope domain.TenantScope, template domain.OperationTemplate) error
	GetOperationTemplate(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTemplate, error)
	GetOperationTemplateByName(ctx context.Context, scope domain.TenantScope, name string) (domain.OperationTemplate, error)
	ListOperationTemplates(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OperationTemplate, error)
	UpdateOperationTemplate(ctx context.Context, scope domain.TenantScope, template domain.OperationTemplate) error
	DeleteOperationTemplate(ctx context.Context, scope domain.TenantScope, id domain.ID) error
}

type MonitoringRepository interface {
	InsertMetrics(ctx context.Context, scope domain.TenantScope, metrics []domain.MonitoringMetric) error
	QueryMetrics(ctx context.Context, scope domain.TenantScope, filter MetricFilter) ([]domain.MonitoringMetric, error)
	ListMetricNames(ctx context.Context, scope domain.TenantScope, serverID *domain.ID) ([]string, error)
	DeleteMetricsBefore(ctx context.Context, scope domain.TenantScope, cutoff time.Time) (int64, error)
	LatestMetricTime(ctx context.Context, scope domain.TenantScope, serverID *domain.ID) (*time.Time, error)
}

type BackupsRepository interface {
	CreateBackup(ctx context.Context, scope domain.TenantScope, backup domain.Backup) error
	GetBackup(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Backup, error)
	ListBackups(ctx context.Context, scope domain.TenantScope, filter BackupFilter) ([]domain.Backup, error)
	UpdateBackup(ctx context.Context, scope domain.TenantScope, backup domain.Backup) error
	CreateRestoreOperation(ctx context.Context, scope domain.TenantScope, op domain.RestoreOperation) error
	GetRestoreOperation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.RestoreOperation, error)
	ListRestoreOperations(ctx context.Context, scope domain.TenantScope, filter RestoreFilter) ([]domain.RestoreOperation, error)
	UpdateRestoreOperation(ctx context.Context, scope domain.TenantScope, op domain.RestoreOperation) error
}

type JobsRepository interface {
	CreateScheduledJob(ctx context.Context, scope domain.TenantScope, job domain.ScheduledJob) error
	GetScheduledJob(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ScheduledJob, error)
	GetScheduledJobByName(ctx context.Context, scope domain.TenantScope, name string) (domain.ScheduledJob, error)
	ListScheduledJobs(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.ScheduledJob, error)
	UpdateScheduledJob(ctx context.Context, scope domain.TenantScope, job domain.ScheduledJob) error
	DeleteScheduledJob(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	ListDueScheduledJobs(ctx context.Context, now time.Time, limit int) ([]domain.ScheduledJob, error)
	TryLeaseScheduledJob(ctx context.Context, id domain.ID, owner string, now, leaseExpires time.Time) (bool, error)
	CompleteScheduledJob(ctx context.Context, id domain.ID, owner string, lastRun time.Time, nextRun *time.Time, status string) error
}

// SearchRepository provides bounded tenant-scoped search queries.
type SearchRepository interface {
	SearchUsers(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.ClientUser, error)
	SearchSubscriptions(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.Subscription, error)
	SearchInstances(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.HysteriaInstance, error)
	SearchOperations(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.OperationTask, error)
	SearchAudit(ctx context.Context, scope domain.TenantScope, query string, limit int) ([]domain.AuditEvent, error)
}
