// Package store defines dialect-neutral persistence contracts and shared
// domain-to-store result types. All dialect-specific SQL lives in the
// sqlite and postgres subpackages.
package store

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store/migrations"
)

// Options injects clock and ID generation for repositories.
type Options struct {
	Clock   domain.Clock
	IDs     domain.IDGenerator
	Version string // platform/product version for installation records
}

// Dialect returns the SQL dialect of a store.
type Dialect = migrations.Dialect

// Store is the persistence boundary used by M1/M2 and later modules.
type Store interface {
	Dialect() migrations.Dialect
	Close() error
	Ping(ctx context.Context) error
	Migrate(ctx context.Context, target int) (int, error)
	SchemaVersion(ctx context.Context) (int, error)
	// WithTx runs fn in a transaction. The Store passed to fn is bound to the
	// transaction; nested WithTx calls reuse the current transaction.
	WithTx(ctx context.Context, fn func(tx Store) error) error

	Installation() InstallationRepository
	Tenants() TenantRepository
	Administrators() AdministratorRepository
	Roles() RoleRepository
	Sessions() AdminSessionRepository
	APIKeys() APIKeyRepository
	Idempotency() IdempotencyRepository
	Audit() AuditRepository
	Tasks() OperationTaskRepository
	Assignments() AgentAssignmentRepository
	Usage() UsageRepository
}

// InstallationRepository manages the singleton installation record.
type InstallationRepository interface {
	Create(ctx context.Context, installation domain.Installation) error
	Get(ctx context.Context) (domain.Installation, error)
	Update(ctx context.Context, installation domain.Installation) error
}

// TenantRepository manages root tenant records.
type TenantRepository interface {
	Create(ctx context.Context, tenant domain.Tenant) error
	Get(ctx context.Context, id domain.ID) (domain.Tenant, error)
	GetBySlug(ctx context.Context, slug string) (domain.Tenant, error)
	Update(ctx context.Context, tenant domain.Tenant) error
}

// AdministratorRepository manages tenant-scoped administrators.
type AdministratorRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, admin domain.Administrator) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Administrator, error)
	GetByUsername(ctx context.Context, scope domain.TenantScope, username string) (domain.Administrator, error)
}

// RoleRepository manages roles, permissions and role bindings.
type RoleRepository interface {
	CreateRole(ctx context.Context, role domain.Role) error
	GetRole(ctx context.Context, roleID domain.ID) (domain.Role, error)
	CreatePermission(ctx context.Context, permission domain.Permission) error
	GetPermissionByCode(ctx context.Context, code string) (domain.Permission, error)
	GrantPermission(ctx context.Context, roleID, permissionID domain.ID, createdAt time.Time) error
	AssignRole(ctx context.Context, scope domain.TenantScope, binding domain.RoleBinding) error
}

// AdminSessionRepository manages opaque admin sessions.
type AdminSessionRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, session domain.AdminSession) error
	GetByTokenHash(ctx context.Context, tokenHash string) (domain.AdminSession, error)
	Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error
}

// APIKeyRepository manages scoped hashed API keys.
type APIKeyRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, key domain.APIKey) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.APIKey, error)
	GetByPrefix(ctx context.Context, prefix string) (domain.APIKey, error)
	Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason *string) error
}

// IdempotencyRepository stores and retrieves idempotency results.
type IdempotencyRepository interface {
	Get(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) (domain.IdempotencyRecord, error)
	Insert(ctx context.Context, record domain.IdempotencyRecord) error
}

// AuditRepository appends and verifies hash-chained audit events.
// A nil scope denotes the installation-level chain (tenant_id IS NULL).
type AuditRepository interface {
	Append(ctx context.Context, input domain.AuditAppend) (domain.AuditEvent, error)
	List(ctx context.Context, scope *domain.TenantScope, limit int) ([]domain.AuditEvent, error)
	VerifyChain(ctx context.Context, scope *domain.TenantScope) error
}

// OperationTaskRepository manages durable operation tasks and leases.
type OperationTaskRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, task domain.OperationTask) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTask, error)
	// Claim leases up to limit queued tasks (or tasks whose lease expired).
	Claim(ctx context.Context, worker string, limit int, leaseDuration time.Duration) ([]domain.OperationTask, error)
	// SetStatus transitions a task to a new status using the domain state machine.
	SetStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.OperationTaskStatus) (domain.OperationTask, error)
	// Finish sets a terminal status after validating the state transition.
	Finish(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.OperationTaskStatus, result *string, errorCode, errorMessage *string) (domain.OperationTask, error)
}

// AgentAssignmentRepository manages per-attempt task assignments.
type AgentAssignmentRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, assignment domain.AgentAssignment) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AgentAssignment, error)
}

// UsageOutcome classifies a usage event insert.
type UsageOutcome string

const (
	UsageApplied   UsageOutcome = "applied"
	UsageDuplicate UsageOutcome = "duplicate"
	UsageConflict  UsageOutcome = "conflict"
)

// UsageInsertResult is returned by InsertEvent.
type UsageInsertResult struct {
	Outcome UsageOutcome
	Detail  string
	Event   domain.TrafficUsageEvent
}

// UsageRepository handles immutable usage events and rollups.
type UsageRepository interface {
	// InsertEvent inserts an event once and updates its hourly bucket in one
	// transaction; duplicates are idempotent and conflicting reuse is rejected.
	InsertEvent(ctx context.Context, scope domain.TenantScope, event domain.TrafficUsageEvent) (UsageInsertResult, error)
	// Totals returns event and bucket sums for a user in the tenant scope.
	Totals(ctx context.Context, scope domain.TenantScope, userID domain.ID) (domain.UsageTotals, error)
}
