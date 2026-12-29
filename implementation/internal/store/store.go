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
	Challenges() ChallengeRepository
	APIKeys() APIKeyRepository
	Idempotency() IdempotencyRepository
	Audit() AuditRepository
	Tasks() OperationTaskRepository
	Assignments() AgentAssignmentRepository
	Servers() ServerRepository
	AgentCredentials() AgentCredentialRepository
	RemoteLifecycle() RemoteLifecycleRepository
	LocalAgents() LocalAgentRepository
	CoreVersions() CoreVersionRepository
	Instances() InstanceRepository
	Configurations() ServerConfigurationRepository
	Usage() UsageRepository
	Accounting() AccountingRepository
	Users() ClientUserRepository
	Credentials() UserCredentialRepository
	AccessProfiles() AccessProfileRepository
	ProfileInstances() ProfileInstanceRepository
	Subscriptions() SubscriptionRepository
	DomainMappings() DomainMappingRepository
	AuthPolicies() AuthenticationPolicyRepository
	PortAllocations() PortAllocationRepository
	PortInventory() PortInventoryRepository
	Certificates() CertificateRepository
	ACMEAccounts() ACMEAccountRepository
	DNSProviders() DNSProviderRepository
	Firewall() FirewallRepository
	FirewallStates() FirewallStateRepository
	Hopping() HoppingRepository
	Preferences() PreferencesRepository
	UserAdmin() UserAdminRepository
	Plans() PlansRepository
	Alerts() AlertsRepository
	Templates() TemplatesRepository
	Monitoring() MonitoringRepository
	Backups() BackupsRepository
	Jobs() JobsRepository
	Search() SearchRepository
	Notifications() NotificationRepository
	Retention() RetentionRepository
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
	List(ctx context.Context) ([]domain.Tenant, error)
	Update(ctx context.Context, tenant domain.Tenant) error
}

// AdministratorRepository manages tenant-scoped administrators.
type AdministratorRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, admin domain.Administrator) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Administrator, error)
	GetByUsername(ctx context.Context, scope domain.TenantScope, username string) (domain.Administrator, error)
	Update(ctx context.Context, scope domain.TenantScope, admin domain.Administrator) error
	List(ctx context.Context, scope domain.TenantScope) ([]domain.Administrator, error)
	ReplaceRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID, codeHashes []string, createdAt time.Time) error
	ConsumeRecoveryCode(ctx context.Context, scope domain.TenantScope, adminID domain.ID, codeHash string, usedAt time.Time) error
	DeleteRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID) error
	CountUnusedRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID) (int, error)
}

// RoleRepository manages roles, permissions and role bindings.
type RoleRepository interface {
	CreateRole(ctx context.Context, role domain.Role) error
	GetRole(ctx context.Context, roleID domain.ID) (domain.Role, error)
	UpdateRole(ctx context.Context, role domain.Role) error
	DeleteRole(ctx context.Context, roleID domain.ID) error
	ListRoles(ctx context.Context, scope *domain.TenantScope) ([]domain.Role, error)
	CreatePermission(ctx context.Context, permission domain.Permission) error
	GetPermissionByCode(ctx context.Context, code string) (domain.Permission, error)
	ListPermissions(ctx context.Context) ([]domain.Permission, error)
	GrantPermission(ctx context.Context, roleID, permissionID domain.ID, createdAt time.Time) error
	ClearRolePermissions(ctx context.Context, roleID domain.ID) error
	ListRolePermissionCodes(ctx context.Context, roleID domain.ID) ([]string, error)
	AssignRole(ctx context.Context, scope domain.TenantScope, binding domain.RoleBinding) error
	// LockTenantRoles serializes last-owner/role-membership checks for a tenant
	// inside the current transaction (PostgreSQL advisory lock; SQLite write
	// transactions are already serialized by BEGIN IMMEDIATE).
	LockTenantRoles(ctx context.Context, scope domain.TenantScope) error
	ListAdministratorPermissions(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]string, error)
	ListAdministratorRoleIDs(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]domain.ID, error)
	ReplaceAdministratorRoles(ctx context.Context, scope domain.TenantScope, adminID domain.ID, roleIDs []domain.ID, now time.Time, createdBy *domain.ID) error
	CountRoleHolders(ctx context.Context, scope domain.TenantScope, roleID domain.ID) (int, error)
	CountRoleBindings(ctx context.Context, scope domain.TenantScope, roleID domain.ID) (int, error)
}

// AdminSessionRepository manages opaque admin sessions.
type AdminSessionRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, session domain.AdminSession) error
	GetByTokenHash(ctx context.Context, tokenHash string) (domain.AdminSession, error)
	GetByID(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AdminSession, error)
	ListByAdministrator(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]domain.AdminSession, error)
	UpdateLastUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, lastUsed, idleExpiresAt time.Time) error
	Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error
	RevokeAllForAdministrator(ctx context.Context, scope domain.TenantScope, adminID domain.ID, revokedAt time.Time, exceptID *domain.ID) (int64, error)
	RotateToken(ctx context.Context, scope domain.TenantScope, id domain.ID, newTokenHash, newCSRFSecretHash string, now, expiresAt, idleExpiresAt time.Time) (domain.AdminSession, error)
	SetStepUpExpiresAt(ctx context.Context, scope domain.TenantScope, id domain.ID, expiresAt *time.Time) error
}

// ChallengeRepository manages short-lived pending TOTP login challenges.
type ChallengeRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, challenge domain.TOTPChallenge) error
	GetByHash(ctx context.Context, challengeHash string) (domain.TOTPChallenge, error)
	Consume(ctx context.Context, scope domain.TenantScope, id domain.ID, consumedAt time.Time) error
	DecrementAttempts(ctx context.Context, scope domain.TenantScope, id domain.ID) (int, error)
}

// APIKeyRepository manages scoped hashed API keys.
type APIKeyRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, key domain.APIKey) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.APIKey, error)
	GetByPrefix(ctx context.Context, prefix string) (domain.APIKey, error)
	List(ctx context.Context, scope domain.TenantScope, administratorID *domain.ID) ([]domain.APIKey, error)
	MarkUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time, ipHash *string) error
	Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason *string) error
}

// IdempotencyRepository stores and retrieves idempotency results.
type IdempotencyRepository interface {
	Get(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) (domain.IdempotencyRecord, error)
	Insert(ctx context.Context, record domain.IdempotencyRecord) error
	// Complete stores the response for a pending reservation matching
	// requestHash. It returns not_found when the reservation is missing,
	// already completed, or has a different request hash.
	Complete(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key, requestHash string, status int, body []byte) error
	// DeletePending removes an incomplete reservation (failed/aborted request)
	// and never deletes a completed response.
	DeletePending(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) error
}

// AuditFilter selects and paginates audit events in reverse chronological
// (ts, id) keyset order.
type AuditFilter struct {
	ActorType    *domain.AuditActorType
	ActorID      *string
	Action       *string
	ResourceType *string
	ResourceID   *string
	Outcome      *domain.AuditOutcome
	From         *time.Time
	To           *time.Time
	BeforeTS     *time.Time
	BeforeID     *domain.ID
	Limit        int
}

// AuditRepository appends and verifies hash-chained audit events.
// A nil scope denotes the installation-level chain (tenant_id IS NULL).
type AuditRepository interface {
	Append(ctx context.Context, input domain.AuditAppend) (domain.AuditEvent, error)
	List(ctx context.Context, scope *domain.TenantScope, limit int) ([]domain.AuditEvent, error)
	Query(ctx context.Context, scope domain.TenantScope, filter AuditFilter) ([]domain.AuditEvent, error)
	VerifyChain(ctx context.Context, scope *domain.TenantScope) error
}

// OperationTaskRepository manages durable operation tasks and leases.
type OperationTaskRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, task domain.OperationTask) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTask, error)
	GetByIdempotencyKey(ctx context.Context, scope domain.TenantScope, key string) (domain.OperationTask, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OperationTask, error)
	Query(ctx context.Context, scope domain.TenantScope, filter OperationTaskFilter) ([]domain.OperationTask, error)
	// Claim leases up to limit queued tasks (or tasks whose lease expired).
	// The legacy method is global; Agent-facing code must use ClaimForServer.
	Claim(ctx context.Context, worker string, limit int, leaseDuration time.Duration) ([]domain.OperationTask, error)
	// ClaimForServer leases only tenant/server-bound tasks for the owning
	// Agent. unassigned includes legacy tasks with a NULL server_id for the
	// local standalone server only.
	ClaimForServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID, worker string, limit int, leaseDuration time.Duration, unassigned bool) ([]domain.OperationTask, error)
	// SetStatus transitions a task to a new status using the domain state machine.
	SetStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.OperationTaskStatus) (domain.OperationTask, error)
	// Finish sets a terminal status after validating the state transition.
	Finish(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.OperationTaskStatus, result *string, errorCode, errorMessage *string) (domain.OperationTask, error)
}

// AgentAssignmentRepository manages per-attempt task assignments.
type AgentAssignmentRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, assignment domain.AgentAssignment) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AgentAssignment, error)
	GetByTaskAttempt(ctx context.Context, scope domain.TenantScope, taskID domain.ID, attempt int) (domain.AgentAssignment, error)
	UpdateStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.AgentAssignmentStatus, deliveredAt, leaseExpiresAt *time.Time) error
	ListByTask(ctx context.Context, scope domain.TenantScope, taskID domain.ID) ([]domain.AgentAssignment, error)
}

// ServerRepository manages tenant-scoped local/remote node records.
type ServerRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, server domain.Server) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Server, error)
	GetByName(ctx context.Context, scope domain.TenantScope, name string) (domain.Server, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.Server, error)
	Update(ctx context.Context, scope domain.TenantScope, server domain.Server) error
}

// AgentCredentialRepository manages one-time enrollment tokens and issued
// mTLS client-certificate metadata for remote Agents. Private keys never enter
// this repository.
type AgentCredentialRepository interface {
	CreateEnrollmentToken(ctx context.Context, scope domain.TenantScope, cred domain.ServerCredential) error
	GetByTokenHash(ctx context.Context, tokenHash string) (domain.ServerCredential, error)
	ConsumeEnrollmentToken(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time) (bool, error)
	GetByID(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ServerCredential, error)
	GetByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprintSHA256 string) (domain.ServerCredential, error)
	ListByServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID) ([]domain.ServerCredential, error)
	CreateClientCertificate(ctx context.Context, scope domain.TenantScope, cred domain.ServerCredential) error
	MarkUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time) error
	SetExpiry(ctx context.Context, scope domain.TenantScope, id domain.ID, expiresAt time.Time) error
	Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason string) error
	RevokeAllForServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID, revokedAt time.Time, reason string) (int64, error)
	CreateAgent(ctx context.Context, scope domain.TenantScope, serverID, agentID domain.ID, protocolVersion, agentVersion, osName, arch string, capabilities []string, at time.Time) (domain.LocalAgent, error)
}

// RemoteLifecycleRepository persists wrapped node-backup keys, signed update
// artifacts and durable coordinated update plans.
type RemoteLifecycleRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, record domain.RemoteLifecycleRecord) error
	Get(ctx context.Context, scope domain.TenantScope, kind, id string) (domain.RemoteLifecycleRecord, error)
	Update(ctx context.Context, scope domain.TenantScope, record domain.RemoteLifecycleRecord) error
	List(ctx context.Context, scope domain.TenantScope, kind string, limit int) ([]domain.RemoteLifecycleRecord, error)
	// ListAll returns every record of kind for key-rotation completeness; callers
	// must not expose this unbounded list through request handlers.
	ListAll(ctx context.Context, scope domain.TenantScope, kind string) ([]domain.RemoteLifecycleRecord, error)
}

// LocalAgentRepository manages the Mode A local Server/ServerAgent identity.
type LocalAgentRepository interface {
	EnsureLocalAgent(ctx context.Context, scope domain.TenantScope, serverName, protocolVersion, agentVersion, osName, arch string, capabilities []string) (domain.LocalAgent, error)
	GetLocalAgent(ctx context.Context, scope domain.TenantScope) (domain.LocalAgent, error)
	GetAgent(ctx context.Context, scope domain.TenantScope, agentID domain.ID) (domain.LocalAgent, error)
	GetAgentByServerID(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (domain.LocalAgent, error)
	UpdateAgentHeartbeat(ctx context.Context, scope domain.TenantScope, agentID domain.ID, at time.Time, protocolVersion, agentVersion, osName, arch string, capabilities []string, clockOffset *int64, bufferDepth int64, status string) error
}

// CoreVersionRepository manages the global pinned Core artifact catalog.
type CoreVersionRepository interface {
	Create(ctx context.Context, version domain.CoreVersion) error
	Get(ctx context.Context, id domain.ID) (domain.CoreVersion, error)
	GetByVersion(ctx context.Context, version, osName, arch string) (domain.CoreVersion, error)
	List(ctx context.Context) ([]domain.CoreVersion, error)
}

// InstanceRepository manages tenant-scoped Hysteria instance records.
type InstanceRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, instance domain.HysteriaInstance) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.HysteriaInstance, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.HysteriaInstance, error)
	Query(ctx context.Context, scope domain.TenantScope, filter InstanceFilter) ([]domain.HysteriaInstance, error)
	// ListAll returns instances across tenants for the node-level authd state
	// builder. It is never exposed through tenant-facing API handlers.
	ListAll(ctx context.Context, limit int) ([]domain.HysteriaInstance, error)
	// Update applies mutable state fields with optimistic version matching and increments version.
	Update(ctx context.Context, scope domain.TenantScope, instance domain.HysteriaInstance) error
}

// ServerConfigurationRepository manages encrypted instance config revisions.
type ServerConfigurationRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, config domain.ServerConfiguration) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ServerConfiguration, error)
	GetByInstanceGeneration(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, generation int64) (domain.ServerConfiguration, error)
	ListByInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) ([]domain.ServerConfiguration, error)
	UpdateStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.ConfigStatus, appliedAt *time.Time, supersededBy *domain.ID) error
	UpdateConfigDocument(ctx context.Context, scope domain.TenantScope, id domain.ID, document []byte) error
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

// ClientUserRepository manages tenant-scoped client users.
type ClientUserRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, user domain.ClientUser) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ClientUser, error)
	GetByUsername(ctx context.Context, scope domain.TenantScope, username string) (domain.ClientUser, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.ClientUser, error)
	Query(ctx context.Context, scope domain.TenantScope, filter UserFilter) ([]domain.ClientUser, error)
	Update(ctx context.Context, scope domain.TenantScope, user domain.ClientUser) error
}

// UserCredentialRepository manages client credentials (active/revoked).
type UserCredentialRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, cred domain.UserCredential) error
	GetActiveForUser(ctx context.Context, scope domain.TenantScope, userID domain.ID, kind domain.UserCredentialKind) (domain.UserCredential, error)
	GetByLookupHash(ctx context.Context, scope domain.TenantScope, lookupHash string) (domain.UserCredential, error)
	ListByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) ([]domain.UserCredential, error)
	ListBySubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID) ([]domain.UserCredential, error)
	Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error
	UpdateSecretCiphertext(ctx context.Context, scope domain.TenantScope, id domain.ID, ciphertext []byte) error
}

// AccessProfileRepository manages access profiles.
type AccessProfileRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, profile domain.AccessProfile) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AccessProfile, error)
	GetByName(ctx context.Context, scope domain.TenantScope, name string) (domain.AccessProfile, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AccessProfile, error)
	Update(ctx context.Context, scope domain.TenantScope, profile domain.AccessProfile) error
	Delete(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	ClearDefault(ctx context.Context, scope domain.TenantScope, exceptID *domain.ID, now time.Time) error
}

// AuthenticationPolicyRepository manages per-tenant/instance auth policies.
type AuthenticationPolicyRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, policy domain.AuthenticationPolicy) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AuthenticationPolicy, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AuthenticationPolicy, error)
	Update(ctx context.Context, scope domain.TenantScope, policy domain.AuthenticationPolicy) error
	Delete(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	GetEffectiveForInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) (domain.AuthenticationPolicy, error)
}

// PortAllocationRepository manages loopback adapter port reservations in the
// existing port_allocations table. M6 only allocates TCP adapter ports.
type PortAllocationRepository interface {
	Allocate(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID, purpose string, start, end int, now time.Time) (int, error)
	Reserve(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID, purpose string, port int, now time.Time) error
	ReleaseByInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, now time.Time) error
}
