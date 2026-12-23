package app_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type testEnv struct {
	t      *testing.T
	svc    *app.Service
	st     *sqlite.Store
	clock  *testutil.FixedClock
	master crypto.MasterKey
	cfg    app.Config
	boot   app.BootstrapResult
	ctx    context.Context
}

func fastPasswordParams() crypto.PasswordParams {
	return crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
}

func testAppConfig() app.Config {
	cfg := app.DefaultConfig()
	cfg.PasswordParams = fastPasswordParams()
	cfg.SessionIdleTimeout = 5 * time.Minute
	cfg.SessionAbsoluteTimeout = time.Hour
	cfg.BootstrapTTL = 15 * time.Minute
	cfg.TOTPChallengeTTL = 2 * time.Minute
	cfg.TOTPChallengeAttempts = 3
	cfg.MaxFailedLogins = 3
	cfg.LockoutDuration = 10 * time.Minute
	cfg.RecoveryCodeCount = 4
	cfg.CursorTTL = time.Hour
	return cfg
}

func newTestEnv(t *testing.T) *testEnv {
	return newTestEnvTuned(t, nil)
}

func newTestEnvTuned(t *testing.T, tune func(*app.Config)) *testEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	st, err := sqlite.Open(ctx, filepath.Join(dir, "app.db"), store.Options{Clock: clock})
	testutil.RequireNoError(t, err, "open sqlite")
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	master, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "master key")
	cfg := testAppConfig()
	cfg.BackupDir = filepath.Join(dir, "backups")
	cfg.RestoreDir = filepath.Join(dir, "restore-workspace")
	if tune != nil {
		tune(&cfg)
	}
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "test"})
	testutil.RequireNoError(t, err, "new service")
	return &testEnv{t: t, svc: svc, st: st, clock: clock, master: master, cfg: cfg, ctx: ctx}
}

func (e *testEnv) bootstrap() app.BootstrapResult {
	e.t.Helper()
	res, err := e.svc.Bootstrap(e.ctx, app.BootstrapInput{})
	testutil.RequireNoError(e.t, err, "bootstrap")
	e.boot = res
	return res
}

func (e *testEnv) login(username, password string) app.LoginResult {
	e.t.Helper()
	res, err := e.svc.Login(e.ctx, app.LoginInput{Username: username, Password: password, ClientIP: "192.0.2.10", UserAgent: "test-agent"})
	testutil.RequireNoError(e.t, err, "login")
	return res
}

func (e *testEnv) changeBootstrapPassword(token, current, next string) app.ChangePasswordResult {
	e.t.Helper()
	principal, err := e.svc.AuthenticateSession(e.ctx, token)
	testutil.RequireNoError(e.t, err, "authenticate bootstrap session")
	result, err := e.svc.ChangePassword(e.ctx, principal, current, next)
	testutil.RequireNoError(e.t, err, "change password")
	return result
}

func (e *testEnv) createTenantOwner(slug, username, password string) (domain.Tenant, domain.Administrator) {
	e.t.Helper()
	now := e.clock.Now().UTC()
	tenantID, err := domain.NewID()
	testutil.RequireNoError(e.t, err, "tenant id")
	adminID, err := domain.NewID()
	testutil.RequireNoError(e.t, err, "admin id")
	hash, err := crypto.HashPassword(password, e.cfg.PasswordParams)
	testutil.RequireNoError(e.t, err, "hash password")
	tenant := domain.Tenant{ID: tenantID, Slug: slug, Name: "Tenant " + slug, Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	admin := domain.Administrator{
		ID: adminID, TenantID: tenantID, Username: username, DisplayName: username, PasswordHash: hash,
		Status: domain.AdministratorActive, Locale: "en", CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	scope, err := domain.NewTenantScope(tenantID)
	testutil.RequireNoError(e.t, err, "scope")
	testutil.RequireNoError(e.t, e.st.Tenants().Create(e.ctx, tenant), "create tenant")
	testutil.RequireNoError(e.t, e.st.Administrators().Create(e.ctx, scope, admin), "create admin")
	testutil.RequireNoError(e.t, e.svc.SeedTenantRBAC(e.ctx, scope), "seed rbac")
	owner, err := e.svc.OwnerRole(e.ctx, scope)
	testutil.RequireNoError(e.t, err, "owner role")
	binding := domain.RoleBinding{ID: mustID(e.t), TenantID: tenantID, AdministratorID: adminID, RoleID: owner.ID, CreatedAt: now}
	testutil.RequireNoError(e.t, e.st.Roles().AssignRole(e.ctx, scope, binding), "assign owner")
	return tenant, admin
}

func mustID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	return id
}

func (e *testEnv) allAuditEvents() []domain.AuditEvent {
	e.t.Helper()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	testutil.RequireNoError(e.t, err, "scope")
	events, err := e.st.Audit().List(e.ctx, &scope, 1000)
	testutil.RequireNoError(e.t, err, "list audit")
	return events
}

func assertNoSecretInAudit(t *testing.T, events []domain.AuditEvent, secrets ...string) {
	t.Helper()
	for _, ev := range events {
		haystack := strings.Join([]string{
			ev.Metadata, ev.Action, ev.ResourceType, string(ev.ActorType), string(ev.Outcome),
			deref(ev.ActorID), deref(ev.ResourceID), deref(ev.RequestID), deref(ev.IP), ev.UserAgent,
		}, "\n")
		for _, secret := range secrets {
			if secret != "" && strings.Contains(haystack, secret) {
				t.Fatalf("secret leaked into audit event %s action=%s metadata=%s", ev.ID, ev.Action, ev.Metadata)
			}
		}
	}
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
