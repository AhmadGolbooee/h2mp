// Package storetest provides the shared dual-dialect persistence contract
// suite executed by both SQLite and PostgreSQL adapter tests.
package storetest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// ReferenceIDs are seeded rows needed by FK-bearing feature tables.
type ReferenceIDs struct {
	TenantID      domain.ID
	ServerID      domain.ID
	AgentID       domain.ID
	CoreVersionID domain.ID
	InstanceID    domain.ID
	ProfileID     domain.ID
	UserID        domain.ID
}

// Env is the adapter-specific test environment supplied to the contract suite.
type Env struct {
	Store store.Store
	DB    *sql.DB
	// Advance moves the injected fixed clock forward.
	Advance func(d time.Duration)
	// Exec runs raw test SQL using '?' placeholders (adapters rebind them).
	Exec func(t *testing.T, query string, args ...any) error
	// SeedReference inserts minimal FK reference rows for tenantID.
	SeedReference func(t *testing.T, tenantID domain.ID) ReferenceIDs
	// ForgeAuditEvent inserts an invalid audit row bypassing the repository
	// (used to prove VerifyChain detects tampering).
	ForgeAuditEvent func(t *testing.T, tenantID domain.ID, id domain.ID, ts time.Time) error
}

// Run executes the full shared contract suite.
func Run(t *testing.T, newEnv func(t *testing.T) *Env) {
	t.Helper()
	t.Run("IdentityPersistenceAndTenantIsolation", func(t *testing.T) { testIdentity(t, newEnv(t)) })
	t.Run("OperationTasksClaimLeaseAndTransitions", func(t *testing.T) { testTasks(t, newEnv(t)) })
	t.Run("UsageDedupeConcurrencyAndTotals", func(t *testing.T) { testUsage(t, newEnv(t)) })
	t.Run("AuditAppendChainAndAppendOnly", func(t *testing.T) { testAudit(t, newEnv(t)) })
	t.Run("M2IdentityAndAuditContracts", func(t *testing.T) { testM2Contracts(t, newEnv(t)) })
	t.Run("M4LocalAgentAndTaskQueryContracts", func(t *testing.T) { testM4Contracts(t, newEnv(t)) })
	t.Run("M5CoreInstanceAndConfigContracts", func(t *testing.T) { testM5Contracts(t, newEnv(t)) })
	t.Run("M6ClientUserPolicyAndPortContracts", func(t *testing.T) { testM6Contracts(t, newEnv(t)) })
	t.Run("M7AccountingQuotaContracts", func(t *testing.T) { testM7Contracts(t, newEnv(t)) })
	t.Run("M8SubscriptionAndPaginationContracts", func(t *testing.T) { testM8Contracts(t, newEnv(t)) })
	t.Run("M9PlatformContracts", func(t *testing.T) { testM9Contracts(t, newEnv(t)) })
	t.Run("M10NetworkContracts", func(t *testing.T) { testM10Contracts(t, newEnv(t)) })
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func ptr[T any](v T) *T { return &v }

func reqNoErr(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func reqErr(t *testing.T, err error, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected error, got nil", msg)
	}
}

func reqCode(t *testing.T, err error, code domain.ProblemCode, msg string) {
	t.Helper()
	if !domain.IsCode(err, code) {
		t.Fatalf("%s: got error %v (code %q), want code %q", msg, err, domain.CodeOf(err), code)
	}
}

func newID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	reqNoErr(t, err, "new id")
	return id
}

func newTenant(t *testing.T, ctx context.Context, st store.Store, slug, name string, now time.Time) domain.Tenant {
	t.Helper()
	tenant := domain.Tenant{
		ID: newID(t), Slug: slug, Name: name, Status: domain.TenantActive, Settings: "{}",
		CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.Tenants().Create(ctx, tenant), "create tenant")
	return tenant
}

func newAdmin(t *testing.T, ctx context.Context, st store.Store, tenantID domain.ID, username string, now time.Time) domain.Administrator {
	t.Helper()
	scope, err := domain.NewTenantScope(tenantID)
	reqNoErr(t, err, "tenant scope")
	admin := domain.Administrator{
		ID: newID(t), TenantID: tenantID, Username: username,
		DisplayName: "Admin " + username, PasswordHash: "$argon2id$test$not-a-real-hash",
		Status: domain.AdministratorActive, Locale: "en",
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Administrators().Create(ctx, scope, admin), "create administrator")
	return admin
}

func testIdentity(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	// Installation singleton.
	inst := domain.Installation{
		ID: newID(t), Profile: domain.ProfileStandalone, InstanceName: "m1-test",
		ProductVersion: "0.0.0-m1", SchemaVersion: 4, Timezone: "UTC", Settings: "{}",
		CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.Installation().Create(ctx, inst), "create installation")
	gotInst, err := st.Installation().Get(ctx)
	reqNoErr(t, err, "get installation")
	reqEqual(t, gotInst.ID, inst.ID, "installation id")
	reqEqual(t, gotInst.Profile, domain.ProfileStandalone, "installation profile")
	inst.InstanceName = "m1-test-renamed"
	inst.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Installation().Update(ctx, inst), "update installation")
	gotInst, err = st.Installation().Get(ctx)
	reqNoErr(t, err, "get updated installation")
	reqEqual(t, gotInst.InstanceName, "m1-test-renamed", "installation name updated")
	// Singleton constraint via duplicate key (raw).
	reqErr(t, env.Exec(t, `INSERT INTO installation (id, profile, instance_name, product_version, schema_version, timezone, settings, created_at, updated_at) VALUES (?, 'standalone', 'dup', 'v', 1, 'UTC', '{}', ?, ?)`,
		string(newID(t)), domain.FormatTimestamp(now), domain.FormatTimestamp(now)), "duplicate installation should fail")

	// Tenants.
	tenantA := newTenant(t, ctx, st, "tenant-a", "Tenant A", now)
	tenantB := newTenant(t, ctx, st, "tenant-b", "Tenant B", now)
	reqErr(t, env.Exec(t, `INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, ?, ?, 'active', '{}', ?, ?)`,
		string(newID(t)), "tenant-a", "Duplicate slug", domain.FormatTimestamp(now), domain.FormatTimestamp(now)), "duplicate tenant slug should fail")
	gotTenant, err := st.Tenants().GetBySlug(ctx, "tenant-a")
	reqNoErr(t, err, "get tenant by slug")
	reqEqual(t, gotTenant.ID, tenantA.ID, "tenant slug lookup")
	_, err = st.Tenants().Get(ctx, newID(t))
	reqCode(t, err, domain.ProblemNotFound, "unknown tenant")
	tenantA.Name = "Tenant A Updated"
	tenantA.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Tenants().Update(ctx, tenantA), "update tenant")

	// Foreign-key and CHECK constraint enforcement (raw SQL paths).
	reqErr(t, env.Exec(t, `INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES (?, ?, ?, 'local', 'pending', '2026-12-20T00:00:00Z', '2026-12-20T00:00:00Z', 1)`,
		string(newID(t)), string(newID(t)), "orphan-server"), "FK missing tenant should fail")
	reqErr(t, env.Exec(t, `INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES (?, ?, ?, 'local', 'bogus', '2026-12-20T00:00:00Z', '2026-12-20T00:00:00Z', 1)`,
		string(newID(t)), string(tenantA.ID), "bad-status-server"), "server status CHECK should fail")

	scopeA, err := domain.NewTenantScope(tenantA.ID)
	reqNoErr(t, err, "scope A")
	scopeB, err := domain.NewTenantScope(tenantB.ID)
	reqNoErr(t, err, "scope B")

	// Administrators + tenant isolation.
	adminA := newAdmin(t, ctx, st, tenantA.ID, "alice", now)
	adminB := newAdmin(t, ctx, st, tenantB.ID, "bob", now)
	gotAdmin, err := st.Administrators().Get(ctx, scopeA, adminA.ID)
	reqNoErr(t, err, "get admin A")
	reqEqual(t, gotAdmin.Username, "alice", "admin username")
	_, err = st.Administrators().Get(ctx, scopeB, adminA.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant admin get")
	_, err = st.Administrators().GetByUsername(ctx, scopeB, "alice")
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant admin by username")
	gotAdmin, err = st.Administrators().GetByUsername(ctx, scopeA, "alice")
	reqNoErr(t, err, "get admin by username")
	reqEqual(t, gotAdmin.ID, adminA.ID, "admin username lookup")
	// Duplicate username in same tenant fails, same username in other tenant is allowed.
	dup := adminA
	dup.ID = newID(t)
	reqErr(t, st.Administrators().Create(ctx, scopeA, dup), "duplicate username same tenant")
	other := adminA
	other.ID = newID(t)
	other.TenantID = tenantB.ID
	other.Username = "alice"
	reqNoErr(t, st.Administrators().Create(ctx, scopeB, other), "same username across tenants allowed")
	_ = adminB

	// Roles, permissions, bindings.
	role := domain.Role{ID: newID(t), TenantID: &tenantA.ID, Name: "owner", Description: "Owner", IsBuiltin: false}
	reqNoErr(t, st.Roles().CreateRole(ctx, role), "create role")
	gotRole, err := st.Roles().GetRole(ctx, role.ID)
	reqNoErr(t, err, "get role")
	reqEqual(t, gotRole.Name, "owner", "role name")
	dupRole := role
	dupRole.ID = newID(t)
	reqErr(t, st.Roles().CreateRole(ctx, dupRole), "duplicate role name in tenant")
	builtin1 := domain.Role{ID: newID(t), Name: "viewer", Description: "Viewer template", IsBuiltin: true}
	builtin2 := domain.Role{ID: newID(t), Name: "viewer", Description: "Duplicate template", IsBuiltin: true}
	reqNoErr(t, st.Roles().CreateRole(ctx, builtin1), "create builtin role")
	reqErr(t, st.Roles().CreateRole(ctx, builtin2), "duplicate builtin role name")
	perm := domain.Permission{ID: newID(t), Code: "instance:read", Description: "Read instances", Category: "instance"}
	reqNoErr(t, st.Roles().CreatePermission(ctx, perm), "create permission")
	dupPerm := perm
	dupPerm.ID = newID(t)
	reqErr(t, st.Roles().CreatePermission(ctx, dupPerm), "duplicate permission code")
	gotPerm, err := st.Roles().GetPermissionByCode(ctx, perm.Code)
	reqNoErr(t, err, "get permission by code")
	reqEqual(t, gotPerm.ID, perm.ID, "permission id")
	reqNoErr(t, st.Roles().GrantPermission(ctx, role.ID, perm.ID, now), "grant permission")
	reqErr(t, st.Roles().GrantPermission(ctx, role.ID, perm.ID, now), "duplicate grant")
	binding := domain.RoleBinding{ID: newID(t), TenantID: tenantA.ID, AdministratorID: adminA.ID, RoleID: role.ID, CreatedAt: now}
	reqNoErr(t, st.Roles().AssignRole(ctx, scopeA, binding), "assign role")
	reqErr(t, st.Roles().AssignRole(ctx, scopeA, binding), "duplicate role binding")
	bindingB := binding
	bindingB.ID = newID(t)
	reqCode(t, st.Roles().AssignRole(ctx, scopeB, bindingB), domain.ProblemValidationFailed, "binding scope mismatch")

	// Admin sessions.
	session := domain.AdminSession{
		ID: newID(t), TenantID: tenantA.ID, AdministratorID: adminA.ID, TokenHash: "session-token-hash-1",
		CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(30 * time.Minute),
		UserAgent: "test-agent", AuthMethod: domain.SessionPassword,
	}
	reqNoErr(t, st.Sessions().Create(ctx, scopeA, session), "create session")
	gotSession, err := st.Sessions().GetByTokenHash(ctx, session.TokenHash)
	reqNoErr(t, err, "get session")
	reqEqual(t, gotSession.ID, session.ID, "session id")
	_, err = st.Sessions().GetByTokenHash(ctx, "missing-hash")
	reqCode(t, err, domain.ProblemNotFound, "missing session")
	reqNoErr(t, st.Sessions().Revoke(ctx, scopeA, session.ID, now.Add(time.Minute)), "revoke session")
	reqCode(t, st.Sessions().Revoke(ctx, scopeA, session.ID, now.Add(2*time.Minute)), domain.ProblemNotFound, "double revoke")
	reqCode(t, st.Sessions().Revoke(ctx, scopeB, session.ID, now), domain.ProblemNotFound, "cross-tenant revoke")

	// API keys.
	apiKey := domain.APIKey{
		ID: newID(t), TenantID: tenantA.ID, AdministratorID: adminA.ID, Name: "automation",
		Prefix: "h2mp_test1", KeyHash: "key-hash-1", Scopes: []string{"instance:read"}, CreatedAt: now,
	}
	reqNoErr(t, st.APIKeys().Create(ctx, scopeA, apiKey), "create api key")
	gotKey, err := st.APIKeys().Get(ctx, scopeA, apiKey.ID)
	reqNoErr(t, err, "get api key")
	reqEqual(t, gotKey.Prefix, apiKey.Prefix, "api key prefix")
	if len(gotKey.Scopes) != 1 || gotKey.Scopes[0] != "instance:read" {
		t.Fatalf("unexpected api key scopes: %#v", gotKey.Scopes)
	}
	gotByPrefix, err := st.APIKeys().GetByPrefix(ctx, apiKey.Prefix)
	reqNoErr(t, err, "get api key by prefix")
	reqEqual(t, gotByPrefix.ID, apiKey.ID, "api key prefix lookup")
	_, err = st.APIKeys().Get(ctx, scopeB, apiKey.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant api key")
	reqNoErr(t, st.APIKeys().Revoke(ctx, scopeA, apiKey.ID, now.Add(time.Minute), ptr("rotated")), "revoke api key")
	reqErr(t, st.APIKeys().Revoke(ctx, scopeA, apiKey.ID, now.Add(2*time.Minute), nil), "double revoke api key")

	// Idempotency records.
	rec := domain.IdempotencyRecord{
		ID: newID(t), TenantID: tenantA.ID, PrincipalID: "admin:" + string(adminA.ID),
		EndpointScope: "POST /instances", Key: "idem-key-1", RequestHash: "req-hash-1",
		ResponseStatus: ptr(201), ResponseBody: []byte(`{"ok":true}`), ResourceID: ptr(newID(t)),
		CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour),
	}
	reqNoErr(t, st.Idempotency().Insert(ctx, rec), "insert idempotency record")
	gotRec, err := st.Idempotency().Get(ctx, scopeA, rec.PrincipalID, rec.EndpointScope, rec.Key)
	reqNoErr(t, err, "get idempotency record")
	reqEqual(t, gotRec.RequestHash, rec.RequestHash, "idempotency request hash")
	reqEqual(t, len(gotRec.ResponseBody), len(rec.ResponseBody), "idempotency response body len")
	reqErr(t, st.Idempotency().Insert(ctx, rec), "duplicate idempotency key")
	_, err = st.Idempotency().Get(ctx, scopeB, rec.PrincipalID, rec.EndpointScope, rec.Key)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant idempotency")
	// Transaction rollback must not persist partial writes.
	rollbackTenant := domain.Tenant{ID: newID(t), Slug: "rollback", Name: "Rollback", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	rollbackErr := st.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Tenants().Create(ctx, rollbackTenant); err != nil {
			return err
		}
		return errors.New("intentional rollback")
	})
	reqErr(t, rollbackErr, "rollback tx")
	_, err = st.Tenants().Get(ctx, rollbackTenant.ID)
	reqCode(t, err, domain.ProblemNotFound, "rolled back tenant must not exist")
}

func testTasks(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "tasks", "Tasks Tenant", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")

	// Create 20 queued tasks with unique targets and claim concurrently.
	const taskCount = 20
	for i := 0; i < taskCount; i++ {
		task := domain.OperationTask{
			ID: newID(t), TenantID: tenant.ID, Type: "config.apply", TargetType: "instance",
			TargetID: newID(t).String(), Parameters: "{}", Preconditions: "{}",
			Status: domain.TaskQueued, MaxAttempts: 3, CreatedAt: now,
		}
		reqNoErr(t, st.Tasks().Create(ctx, scope, task), "create task")
	}
	var mu sync.Mutex
	claimed := map[domain.ID]domain.OperationTask{}
	var claimErr error
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			workerName := "worker-" + string(rune('a'+worker))
			for {
				tasks, err := st.Tasks().Claim(ctx, workerName, 1, time.Minute)
				if err != nil {
					mu.Lock()
					claimErr = err
					mu.Unlock()
					return
				}
				if len(tasks) == 0 {
					return
				}
				mu.Lock()
				for _, task := range tasks {
					if _, exists := claimed[task.ID]; exists {
						claimErr = errors.New("duplicate claim for task " + string(task.ID))
					}
					claimed[task.ID] = task
				}
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()
	reqNoErr(t, claimErr, "concurrent claim")
	if len(claimed) != taskCount {
		t.Fatalf("claimed %d tasks, want %d", len(claimed), taskCount)
	}
	for id, task := range claimed {
		if task.Status != domain.TaskLeased || task.Attempt != 1 || task.LeaseOwner == nil {
			t.Fatalf("task %s claim state unexpected: status=%s attempt=%d lease=%v", id, task.Status, task.Attempt, task.LeaseOwner)
		}
		// Cancel the batch so later lease-expiry tests do not pick these older tasks.
		_, err := st.Tasks().SetStatus(ctx, scope, id, domain.TaskCancelled)
		reqNoErr(t, err, "cancel concurrent task batch")
	}

	// Lease expiry reclaim, transitions and terminal-state immutability.
	task := domain.OperationTask{
		ID: newID(t), TenantID: tenant.ID, Type: "instance.restart", TargetType: "instance",
		TargetID: newID(t).String(), Parameters: "{}", Preconditions: "{}",
		Status: domain.TaskQueued, MaxAttempts: 3, CreatedAt: now.Add(time.Minute),
	}
	reqNoErr(t, st.Tasks().Create(ctx, scope, task), "create lease task")
	first, err := st.Tasks().Claim(ctx, "worker-first", 1, time.Minute)
	reqNoErr(t, err, "claim first")
	if len(first) != 1 || first[0].ID != task.ID || first[0].Attempt != 1 {
		t.Fatalf("unexpected first claim: %#v", first)
	}
	// Claim while lease active should not return it.
	none, err := st.Tasks().Claim(ctx, "worker-too-early", 1, time.Minute)
	reqNoErr(t, err, "claim too early")
	if len(none) != 0 {
		t.Fatalf("active lease was claimed again: %#v", none)
	}
	env.Advance(2 * time.Minute)
	reclaimed, err := st.Tasks().Claim(ctx, "worker-second", 1, time.Minute)
	reqNoErr(t, err, "reclaim expired lease")
	if len(reclaimed) != 1 || reclaimed[0].ID != task.ID || reclaimed[0].Attempt != 2 || reclaimed[0].LeaseOwner == nil || *reclaimed[0].LeaseOwner != "worker-second" {
		t.Fatalf("unexpected reclaimed task: %#v", reclaimed)
	}
	dispatched, err := st.Tasks().SetStatus(ctx, scope, task.ID, domain.TaskDispatched)
	reqNoErr(t, err, "set dispatched")
	reqEqual(t, dispatched.Status, domain.TaskDispatched, "dispatched status")
	running, err := st.Tasks().SetStatus(ctx, scope, task.ID, domain.TaskRunning)
	reqNoErr(t, err, "set running")
	if running.StartedAt == nil {
		t.Fatal("running task should have started_at")
	}
	result := `{"ok":true}`
	succeeded, err := st.Tasks().Finish(ctx, scope, task.ID, domain.TaskSucceeded, &result, nil, nil)
	reqNoErr(t, err, "finish succeeded")
	reqEqual(t, succeeded.Status, domain.TaskSucceeded, "succeeded status")
	if succeeded.CompletedAt == nil || succeeded.Result == nil || !jsonEqual(t, *succeeded.Result, result) {
		t.Fatalf("unexpected succeeded task: %#v", succeeded)
	}
	_, err = st.Tasks().Finish(ctx, scope, task.ID, domain.TaskFailed, nil, nil, nil)
	reqCode(t, err, domain.ProblemConflict, "terminal task transition must fail")

	// One active task per target partial unique index; released after terminal.
	target := newID(t).String()
	active1 := domain.OperationTask{
		ID: newID(t), TenantID: tenant.ID, Type: "config.apply", TargetType: "instance", TargetID: target,
		Parameters: "{}", Preconditions: "{}", Status: domain.TaskQueued, MaxAttempts: 3, CreatedAt: now.Add(2 * time.Minute),
	}
	reqNoErr(t, st.Tasks().Create(ctx, scope, active1), "create active task")
	active2 := active1
	active2.ID = newID(t)
	reqErr(t, st.Tasks().Create(ctx, scope, active2), "duplicate active task target must fail")
	_, err = st.Tasks().SetStatus(ctx, scope, active1.ID, domain.TaskCancelled)
	reqNoErr(t, err, "cancel active task")
	active3 := active1
	active3.ID = newID(t)
	reqNoErr(t, st.Tasks().Create(ctx, scope, active3), "new task allowed after terminal")

	// Idempotency key uniqueness and agent assignment FK/unique constraints.
	idemTask := domain.OperationTask{
		ID: newID(t), TenantID: tenant.ID, Type: "config.apply", TargetType: "instance", TargetID: newID(t).String(),
		Parameters: "{}", Preconditions: "{}", Status: domain.TaskQueued, MaxAttempts: 3,
		IdempotencyKey: ptr("idem-1"), CreatedAt: now.Add(3 * time.Minute),
	}
	reqNoErr(t, st.Tasks().Create(ctx, scope, idemTask), "create idempotent task")
	idemDup := idemTask
	idemDup.ID = newID(t)
	idemDup.TargetID = newID(t).String()
	reqErr(t, st.Tasks().Create(ctx, scope, idemDup), "duplicate task idempotency key")

	refs := env.SeedReference(t, tenant.ID)
	// Active config partial unique index: only one active generation per instance.
	reqNoErr(t, env.Exec(t, `INSERT INTO server_configurations (id, tenant_id, instance_id, generation, status, config_document, config_sha256, created_at) VALUES (?, ?, ?, 1, 'active', ?, ?, '2026-12-20T01:00:00Z')`,
		string(newID(t)), string(tenant.ID), string(refs.InstanceID), []byte{0x01}, strings.Repeat("a", 64)), "insert first active config")
	reqErr(t, env.Exec(t, `INSERT INTO server_configurations (id, tenant_id, instance_id, generation, status, config_document, config_sha256, created_at) VALUES (?, ?, ?, 2, 'active', ?, ?, '2026-12-20T01:00:00Z')`,
		string(newID(t)), string(tenant.ID), string(refs.InstanceID), []byte{0x01}, strings.Repeat("b", 64)), "second active config for same instance must fail")
	reqNoErr(t, env.Exec(t, `INSERT INTO server_configurations (id, tenant_id, instance_id, generation, status, config_document, config_sha256, created_at) VALUES (?, ?, ?, 3, 'draft', ?, ?, '2026-12-20T01:00:00Z')`,
		string(newID(t)), string(tenant.ID), string(refs.InstanceID), []byte{0x01}, strings.Repeat("c", 64)), "draft config allowed beside active")

	assignment := domain.AgentAssignment{
		ID: newID(t), TenantID: tenant.ID, ServerID: refs.ServerID, AgentID: refs.AgentID,
		OperationTaskID: idemTask.ID, Status: domain.AssignmentPending, Attempt: 1, CreatedAt: now,
	}
	reqNoErr(t, st.Assignments().Create(ctx, scope, assignment), "create assignment")
	gotAssignment, err := st.Assignments().Get(ctx, scope, assignment.ID)
	reqNoErr(t, err, "get assignment")
	reqEqual(t, gotAssignment.Status, domain.AssignmentPending, "assignment status")
	dupAssignment := assignment
	dupAssignment.ID = newID(t)
	reqErr(t, st.Assignments().Create(ctx, scope, dupAssignment), "duplicate assignment attempt")
}

func testUsage(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	tenantA := newTenant(t, ctx, st, "usage-a", "Usage A", now)
	tenantB := newTenant(t, ctx, st, "usage-b", "Usage B", now)
	scopeA, err := domain.NewTenantScope(tenantA.ID)
	reqNoErr(t, err, "scope A")
	scopeB, err := domain.NewTenantScope(tenantB.ID)
	reqNoErr(t, err, "scope B")
	refsA := env.SeedReference(t, tenantA.ID)
	refsB := env.SeedReference(t, tenantB.ID)

	makeEvent := func(seq int64, eventID string, tx, rx int64, hash string) domain.TrafficUsageEvent {
		return domain.TrafficUsageEvent{
			ID: newID(t), TenantID: tenantA.ID, UserID: refsA.UserID, InstanceID: refsA.InstanceID,
			ServerID: refsA.ServerID, AgentID: refsA.AgentID, AgentSequence: seq, EventID: eventID,
			TxBytes: tx, RxBytes: rx, PayloadHash: hash,
			WindowStart: now, WindowEnd: now.Add(5 * time.Second), ReceivedAt: now,
		}
	}

	event1 := makeEvent(1, "evt-1", 100, 200, "hash-1")
	res, err := st.Usage().InsertEvent(ctx, scopeA, event1)
	reqNoErr(t, err, "insert event1")
	reqEqual(t, res.Outcome, store.UsageApplied, "event1 applied")
	totals, err := st.Usage().Totals(ctx, scopeA, refsA.UserID)
	reqNoErr(t, err, "totals after event1")
	reqEqual(t, totals.EventCount, int64(1), "event count")
	reqEqual(t, totals.EventTx, int64(100), "event tx")
	reqEqual(t, totals.EventRx, int64(200), "event rx")
	reqEqual(t, totals.BucketTx, int64(100), "bucket tx")
	reqEqual(t, totals.BucketRx, int64(200), "bucket rx")
	reqEqual(t, totals.HourBucketTx, int64(100), "hour bucket tx")

	// Duplicate, conflict on payload, conflict on sequence reuse.
	res, err = st.Usage().InsertEvent(ctx, scopeA, event1)
	reqNoErr(t, err, "duplicate insert")
	reqEqual(t, res.Outcome, store.UsageDuplicate, "duplicate outcome")
	conflictPayload := makeEvent(1, "evt-1", 100, 200, "hash-different")
	res, err = st.Usage().InsertEvent(ctx, scopeA, conflictPayload)
	reqNoErr(t, err, "conflict payload insert")
	reqEqual(t, res.Outcome, store.UsageConflict, "conflict payload outcome")
	conflictSeq := makeEvent(1, "evt-other", 5, 5, "hash-other")
	res, err = st.Usage().InsertEvent(ctx, scopeA, conflictSeq)
	reqNoErr(t, err, "conflict sequence insert")
	reqEqual(t, res.Outcome, store.UsageConflict, "conflict sequence outcome")
	totals, err = st.Usage().Totals(ctx, scopeA, refsA.UserID)
	reqNoErr(t, err, "totals after conflicts")
	reqEqual(t, totals.EventCount, int64(1), "event count unchanged")
	reqEqual(t, totals.EventTx, int64(100), "event tx unchanged")

	// Second distinct event and validation of negative bytes.
	res, err = st.Usage().InsertEvent(ctx, scopeA, makeEvent(2, "evt-2", 80, 100, "hash-2"))
	reqNoErr(t, err, "insert event2")
	reqEqual(t, res.Outcome, store.UsageApplied, "event2 applied")
	totals, err = st.Usage().Totals(ctx, scopeA, refsA.UserID)
	reqNoErr(t, err, "totals after event2")
	reqEqual(t, totals.EventCount, int64(2), "event count 2")
	reqEqual(t, totals.EventTx, int64(180), "event tx 180")
	reqEqual(t, totals.EventRx, int64(300), "event rx 300")
	reqEqual(t, totals.BucketTx, int64(180), "bucket tx 180")
	reqEqual(t, totals.BucketRx, int64(300), "bucket rx 300")
	bad := makeEvent(3, "evt-bad", -1, 10, "hash-bad")
	res, err = st.Usage().InsertEvent(ctx, scopeA, bad)
	reqCode(t, err, domain.ProblemValidationFailed, "negative bytes validation")
	reqEqual(t, res.Outcome, store.UsageOutcome(""), "invalid event outcome empty")

	// Concurrent duplicate inserts.
	concurrent := makeEvent(10, "evt-concurrent", 11, 22, "hash-concurrent")
	var wg sync.WaitGroup
	outcomes := make([]store.UsageOutcome, 8)
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r, e := st.Usage().InsertEvent(ctx, scopeA, concurrent)
			outcomes[idx], errs[idx] = r.Outcome, e
		}(i)
	}
	wg.Wait()
	applied, duplicate := 0, 0
	for i := 0; i < 8; i++ {
		reqNoErr(t, errs[i], "concurrent duplicate insert")
		switch outcomes[i] {
		case store.UsageApplied:
			applied++
		case store.UsageDuplicate:
			duplicate++
		default:
			t.Fatalf("unexpected concurrent outcome %q", outcomes[i])
		}
	}
	if applied != 1 || duplicate != 7 {
		t.Fatalf("concurrent duplicate outcomes applied=%d duplicate=%d", applied, duplicate)
	}
	totals, err = st.Usage().Totals(ctx, scopeA, refsA.UserID)
	reqNoErr(t, err, "totals after concurrent duplicate")
	reqEqual(t, totals.EventTx, int64(191), "event tx after concurrent")
	reqEqual(t, totals.EventRx, int64(322), "event rx after concurrent")
	reqEqual(t, totals.EventCount, int64(3), "event count after concurrent")

	// Concurrent distinct writers for the same user.
	baseSeq := int64(100)
	workerCount := 8
	perWorker := 5
	wg = sync.WaitGroup{}
	workerErrs := make([]error, workerCount)
	for w := 0; w < workerCount; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				seq := baseSeq + int64(worker*100+j)
				ev := makeEvent(seq, "evt-w-"+string(rune('a'+worker))+"-"+string(rune('0'+j)), 10, 20, "hash-w-"+string(rune('a'+worker))+"-"+string(rune('0'+j)))
				r, e := st.Usage().InsertEvent(ctx, scopeA, ev)
				if e != nil {
					workerErrs[worker] = e
					return
				}
				if r.Outcome != store.UsageApplied {
					workerErrs[worker] = errors.New("expected applied for unique event, got " + string(r.Outcome))
					return
				}
			}
		}(w)
	}
	wg.Wait()
	for i := 0; i < workerCount; i++ {
		reqNoErr(t, workerErrs[i], "concurrent writer")
	}
	totals, err = st.Usage().Totals(ctx, scopeA, refsA.UserID)
	reqNoErr(t, err, "totals after concurrent writers")
	expectedTx := int64(191 + workerCount*perWorker*10)
	expectedRx := int64(322 + workerCount*perWorker*20)
	expectedCount := int64(3 + workerCount*perWorker)
	reqEqual(t, totals.EventTx, expectedTx, "concurrent writer tx")
	reqEqual(t, totals.EventRx, expectedRx, "concurrent writer rx")
	reqEqual(t, totals.EventCount, expectedCount, "concurrent writer count")
	reqEqual(t, totals.BucketTx, expectedTx, "concurrent writer bucket tx")
	reqEqual(t, totals.BucketRx, expectedRx, "concurrent writer bucket rx")

	// Negative bucket bytes are rejected by the database CHECK constraint.
	reqErr(t, env.Exec(t, `INSERT INTO traffic_usage_buckets (tenant_id, user_id, instance_id, bucket_start, granularity, tx_bytes, rx_bytes, updated_at) VALUES (?, ?, ?, '2026-12-20T02:00:00Z', 'hour', -1, 0, '2026-12-20T02:00:00Z')`,
		string(tenantA.ID), string(refsA.UserID), string(refsA.InstanceID)), "negative bucket bytes should fail CHECK")

	// Tenant B totals are isolated from tenant A.
	emptyTotals, err := st.Usage().Totals(ctx, scopeB, refsB.UserID)
	reqNoErr(t, err, "tenant B totals")
	reqEqual(t, emptyTotals.EventCount, int64(0), "tenant B isolated")
	eventB := domain.TrafficUsageEvent{
		ID: newID(t), TenantID: tenantB.ID, UserID: refsB.UserID, InstanceID: refsB.InstanceID,
		ServerID: refsB.ServerID, AgentID: refsB.AgentID, AgentSequence: 1, EventID: "evt-b",
		TxBytes: 7, RxBytes: 8, PayloadHash: "hash-b",
		WindowStart: now, WindowEnd: now.Add(time.Second), ReceivedAt: now,
	}
	res, err = st.Usage().InsertEvent(ctx, scopeB, eventB)
	reqNoErr(t, err, "tenant B event")
	reqEqual(t, res.Outcome, store.UsageApplied, "tenant B applied")
	totalsA, err := st.Usage().Totals(ctx, scopeA, refsA.UserID)
	reqNoErr(t, err, "tenant A totals unchanged")
	reqEqual(t, totalsA.EventTx, expectedTx, "tenant A unaffected by B")
	totalsB, err := st.Usage().Totals(ctx, scopeB, refsB.UserID)
	reqNoErr(t, err, "tenant B totals")
	reqEqual(t, totalsB.EventTx, int64(7), "tenant B tx")
}

func testAudit(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	tenantA := newTenant(t, ctx, st, "audit-a", "Audit A", now)
	tenantB := newTenant(t, ctx, st, "audit-b", "Audit B", now)
	scopeA, err := domain.NewTenantScope(tenantA.ID)
	reqNoErr(t, err, "scope A")
	scopeB, err := domain.NewTenantScope(tenantB.ID)
	reqNoErr(t, err, "scope B")

	appendEvent := func(tenantID *domain.ID, clockAdvance time.Duration, action string) domain.AuditEvent {
		env.Advance(clockAdvance)
		ev, err := st.Audit().Append(ctx, domain.AuditAppend{
			TenantID: tenantID, ActorType: domain.ActorAdmin, ActorID: ptr("admin-1"),
			Action: action, ResourceType: "instance", ResourceID: ptr("res-1"), Outcome: domain.AuditSuccess,
			UserAgent: "test", RequestID: ptr("req-1"), Metadata: `{"b":2,"a":1}`,
		})
		reqNoErr(t, err, "append audit "+action)
		return ev
	}

	ev1 := appendEvent(&tenantA.ID, time.Second, "instance.create")
	ev2 := appendEvent(&tenantA.ID, time.Second, "instance.update")
	ev3 := appendEvent(&tenantA.ID, time.Second, "instance.delete")
	if ev1.PrevHash != "" {
		t.Fatalf("first event prev_hash=%q, want empty", ev1.PrevHash)
	}
	if ev2.PrevHash != ev1.EventHash || ev3.PrevHash != ev2.EventHash {
		t.Fatalf("audit chain linkage broken: %s -> %s -> %s", ev1.PrevHash, ev2.PrevHash, ev3.PrevHash)
	}
	reqNoErr(t, st.Audit().VerifyChain(ctx, &scopeA), "verify tenant A chain")
	events, err := st.Audit().List(ctx, &scopeA, 10)
	reqNoErr(t, err, "list tenant A audit")
	if len(events) != 3 || events[0].ID != ev3.ID || events[2].ID != ev1.ID {
		t.Fatalf("unexpected audit list order/len: %#v", events)
	}
	// Separate tenant and installation-level chains start independently.
	evB := appendEvent(&tenantB.ID, time.Second, "instance.create")
	if evB.PrevHash != "" {
		t.Fatalf("tenant B first prev_hash=%q, want empty", evB.PrevHash)
	}
	reqNoErr(t, st.Audit().VerifyChain(ctx, &scopeB), "verify tenant B chain")
	evInstall := appendEvent(nil, time.Second, "installation.bootstrap")
	if evInstall.PrevHash != "" {
		t.Fatalf("installation first prev_hash=%q, want empty", evInstall.PrevHash)
	}
	reqNoErr(t, st.Audit().VerifyChain(ctx, nil), "verify installation chain")
	// Invalid metadata fails validation.
	_, err = st.Audit().Append(ctx, domain.AuditAppend{
		TenantID: &tenantA.ID, ActorType: domain.ActorAdmin, Action: "bad.metadata", ResourceType: "x",
		Outcome: domain.AuditSuccess, Metadata: "not-json",
	})
	reqCode(t, err, domain.ProblemValidationFailed, "invalid audit metadata")

	// Append-only guard rejects UPDATE and DELETE.
	reqErr(t, env.Exec(t, `UPDATE audit_events SET action = ? WHERE id = ?`, "tampered", string(ev1.ID)), "audit UPDATE must fail")
	reqErr(t, env.Exec(t, `DELETE FROM audit_events WHERE id = ?`, string(ev1.ID)), "audit DELETE must fail")
	reqNoErr(t, st.Audit().VerifyChain(ctx, &scopeA), "chain still valid after blocked mutation")

	// A forged row with bad hashes is detected by VerifyChain.
	tenantC := newTenant(t, ctx, st, "audit-c", "Audit C", now)
	scopeC, err := domain.NewTenantScope(tenantC.ID)
	reqNoErr(t, err, "scope C")
	reqNoErr(t, env.ForgeAuditEvent(t, tenantC.ID, newID(t), now.Add(time.Minute)), "forge audit row")
	reqCode(t, st.Audit().VerifyChain(ctx, &scopeC), domain.ProblemChecksumMismatch, "forged audit event detection")

	// Rollback of an outer transaction must remove audit append.
	rollbackEv := domain.AuditAppend{
		TenantID: &tenantB.ID, ActorType: domain.ActorAdmin, Action: "rollback.test",
		ResourceType: "x", Outcome: domain.AuditSuccess, Metadata: "{}",
	}
	err = st.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.Audit().Append(ctx, rollbackEv); err != nil {
			return err
		}
		return errors.New("intentional rollback")
	})
	reqErr(t, err, "audit rollback tx")
	eventsB, err := st.Audit().List(ctx, &scopeB, 10)
	reqNoErr(t, err, "list tenant B after rollback")
	if len(eventsB) != 1 {
		t.Fatalf("tenant B audit rollback leaked events: len=%d", len(eventsB))
	}
	reqNoErr(t, st.Audit().VerifyChain(ctx, &scopeB), "tenant B chain after rollback")
}

func reqEqual[T comparable](t *testing.T, got, want T, msg string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", msg, got, want)
	}
}

func jsonEqual(t *testing.T, a, b string) bool {
	t.Helper()
	var av, bv any
	if err := json.Unmarshal([]byte(a), &av); err != nil {
		t.Fatalf("invalid json %q: %v", a, err)
	}
	if err := json.Unmarshal([]byte(b), &bv); err != nil {
		t.Fatalf("invalid json %q: %v", b, err)
	}
	return reflect.DeepEqual(av, bv)
}
