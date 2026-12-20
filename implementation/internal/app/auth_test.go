package app_test

import (
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func TestNewRequiresMasterKeyAndBootstrapFirstLogin(t *testing.T) {
	e := newTestEnv(t)
	if _, err := app.New(app.Options{Store: e.st, MasterKey: crypto.MasterKey{}}); err == nil {
		t.Fatal("app.New accepted missing master key")
	}
	metaCtx := app.WithRequestMeta(e.ctx, app.RequestMeta{RequestID: "req_bootstrap", ClientIP: "198.51.100.7", UserAgent: "bootstrap-cli"})
	res, err := e.svc.Bootstrap(metaCtx, app.BootstrapInput{})
	testutil.RequireNoError(t, err, "bootstrap")
	e.boot = res
	if res.TenantSlug != "default" || res.AdminUsername != "owner" || len(res.OneTimePassword) < 20 {
		t.Fatalf("unexpected bootstrap result: %+v", res)
	}
	if _, err := e.svc.Bootstrap(e.ctx, app.BootstrapInput{}); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("second bootstrap: got %v, want conflict", err)
	}
	scope, err := domain.NewTenantScope(res.TenantID)
	testutil.RequireNoError(t, err, "scope")
	admin, err := e.st.Administrators().Get(e.ctx, scope, res.AdministratorID)
	testutil.RequireNoError(t, err, "get admin")
	if !admin.MustChangePassword || admin.BootstrapExpiresAt == nil {
		t.Fatalf("bootstrap admin must force password change with expiry: %+v", admin)
	}
	if !strings.HasPrefix(admin.PasswordHash, "$argon2id$") || strings.Contains(admin.PasswordHash, res.OneTimePassword) {
		t.Fatal("password must be stored as Argon2id hash, never plaintext")
	}
	roles, err := e.st.Roles().ListRoles(e.ctx, &scope)
	testutil.RequireNoError(t, err, "list roles")
	if len(roles) != 5 {
		t.Fatalf("expected 5 built-in roles, got %d", len(roles))
	}
	codes, err := e.st.Roles().ListAdministratorPermissions(e.ctx, scope, res.AdministratorID)
	testutil.RequireNoError(t, err, "owner perms")
	if len(codes) != len(app.AllPermissionCodes()) {
		t.Fatalf("owner should hold all %d permissions, got %d", len(app.AllPermissionCodes()), len(codes))
	}
	events := e.allAuditEvents()
	if len(events) == 0 || events[0].Action != "installation.bootstrap" {
		t.Fatalf("bootstrap audit missing: %+v", events)
	}
	ev := events[0]
	if ev.RequestID == nil || *ev.RequestID != "req_bootstrap" || ev.IP == nil || *ev.IP != "198.51.100.7" || ev.UserAgent != "bootstrap-cli" {
		t.Fatalf("bootstrap audit request metadata missing: %+v", ev)
	}
	assertNoSecretInAudit(t, events, res.OneTimePassword)

	login := e.login("owner", res.OneTimePassword)
	if login.RequiresTOTP || !login.Admin.MustChangePassword || login.SessionToken == "" || login.CSRFSecret == "" || login.SessionToken == login.CSRFSecret {
		t.Fatalf("unexpected bootstrap login result: %+v", login)
	}
	principal, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken)
	testutil.RequireNoError(t, err, "authenticate login session")
	if !principal.MustChangePassword {
		t.Fatal("principal must carry must-change flag")
	}
	if !e.svc.VerifyCSRFToken(e.ctx, principal, login.CSRFSecret) || e.svc.VerifyCSRFToken(e.ctx, principal, "wrong-csrf") {
		t.Fatal("CSRF verification mismatch")
	}

	// Second session to verify revocation/rotation on password change.
	other := e.login("owner", res.OneTimePassword)
	newPassword := "a-brand-new-owner-passphrase"
	result, err := e.svc.ChangePassword(e.ctx, principal, res.OneTimePassword, newPassword)
	testutil.RequireNoError(t, err, "change password")
	if result.SessionToken == "" || result.SessionToken == login.SessionToken || result.CSRFSecret == login.CSRFSecret {
		t.Fatal("password change did not rotate session/CSRF tokens")
	}
	if _, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken); err == nil {
		t.Fatal("old session token remained valid after password change")
	}
	if _, err := e.svc.AuthenticateSession(e.ctx, other.SessionToken); err == nil {
		t.Fatal("other sessions were not revoked on password change")
	}
	newPrincipal, err := e.svc.AuthenticateSession(e.ctx, result.SessionToken)
	testutil.RequireNoError(t, err, "authenticate rotated session")
	if newPrincipal.MustChangePassword {
		t.Fatal("must_change_password not cleared")
	}
	if !e.svc.VerifyCSRFToken(e.ctx, newPrincipal, result.CSRFSecret) {
		t.Fatal("rotated CSRF secret rejected")
	}
	admin, err = e.st.Administrators().Get(e.ctx, scope, res.AdministratorID)
	testutil.RequireNoError(t, err, "reload admin")
	if admin.MustChangePassword || admin.PasswordChangedAt == nil || admin.BootstrapExpiresAt != nil {
		t.Fatalf("password change fields not cleared: %+v", admin)
	}
	ok, err := crypto.VerifyPassword(newPassword, admin.PasswordHash)
	testutil.RequireNoError(t, err, "verify new password hash")
	if !ok {
		t.Fatal("new password hash does not verify")
	}
	// Wrong current password and same/weak password are rejected.
	if _, err := e.svc.ChangePassword(e.ctx, newPrincipal, "definitely-wrong", "another-long-password"); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("wrong current password: got %v", err)
	}
	if _, err := e.svc.ChangePassword(e.ctx, newPrincipal, newPassword, newPassword); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("same password: got %v", err)
	}
	if _, err := e.svc.ChangePassword(e.ctx, newPrincipal, newPassword, "short"); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("weak password: got %v", err)
	}
	events = e.allAuditEvents()
	assertNoSecretInAudit(t, events, res.OneTimePassword, newPassword)
	foundFailure := false
	for _, ev := range events {
		if ev.Action == "auth.password_change" && ev.Outcome == domain.AuditFailure {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatal("failed password change was not audited")
	}
}

func TestLoginLockoutAndGenericErrors(t *testing.T) {
	e := newTestEnv(t)
	res := e.bootstrap()
	wrongErr := func() error {
		_, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: "wrong-password-value"})
		return err
	}
	_, unknownErr := e.svc.Login(e.ctx, app.LoginInput{Username: "nobody", Password: "wrong-password-value"})
	if unknownErr == nil {
		t.Fatal("unknown user login succeeded")
	}
	for i := 0; i < e.cfg.MaxFailedLogins; i++ {
		err := wrongErr()
		if !domain.IsCode(err, domain.ProblemUnauthenticated) || !strings.Contains(err.Error(), "invalid credentials") {
			t.Fatalf("attempt %d: got %v", i+1, err)
		}
		if err.Error() != unknownErr.Error() {
			t.Fatalf("login errors reveal user existence: %q vs %q", err.Error(), unknownErr.Error())
		}
	}
	// Correct password is refused during lockout and does not extend it.
	if _, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: res.OneTimePassword}); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("locked account accepted correct password: %v", err)
	}
	e.clock.Advance(e.cfg.LockoutDuration - time.Second)
	if _, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: res.OneTimePassword}); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("account unlocked early: %v", err)
	}
	e.clock.Advance(2 * time.Second)
	login, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: res.OneTimePassword})
	testutil.RequireNoError(t, err, "login after lockout expiry")
	if login.Admin.FailedLoginCount != 0 || login.Admin.LockedUntil != nil || login.Admin.LastLoginAt == nil {
		t.Fatalf("lockout state not reset: %+v", login.Admin)
	}
	// Wrong tenant slug yields the same generic error.
	_, wrongTenant := e.svc.Login(e.ctx, app.LoginInput{TenantSlug: "missing", Username: "owner", Password: res.OneTimePassword})
	if wrongTenant == nil || wrongTenant.Error() != unknownErr.Error() {
		t.Fatalf("tenant error differs: %v", wrongTenant)
	}
	e.clock.Advance(time.Second)
	ev := e.allAuditEvents()
	for _, evt := range ev {
		if evt.Action == "auth.login" && evt.Outcome == domain.AuditFailure {
			assertNoSecretInAudit(t, []domain.AuditEvent{evt}, res.OneTimePassword)
		}
	}
}

func TestBootstrapSecretExpires(t *testing.T) {
	e := newTestEnv(t)
	res := e.bootstrap()
	e.clock.Advance(e.cfg.BootstrapTTL + time.Second)
	if _, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: res.OneTimePassword}); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("expired bootstrap credential accepted: %v", err)
	}
}

func TestSessionLifecycleIdleAbsoluteRevokeAndHashing(t *testing.T) {
	e := newTestEnv(t)
	res := e.bootstrap()
	newPassword := "session-lifecycle-passphrase"
	first := e.changeBootstrapPassword(e.login("owner", res.OneTimePassword).SessionToken, res.OneTimePassword, newPassword)
	e.clock.Advance(time.Second)
	second := e.login("owner", newPassword)
	if second.SessionToken == first.SessionToken {
		t.Fatal("new login reused session token")
	}
	// Session tokens are stored only as keyed hashes.
	rows, err := e.st.DB().QueryContext(e.ctx, `SELECT token_hash FROM admin_sessions`)
	testutil.RequireNoError(t, err, "query sessions")
	defer rows.Close()
	count := 0
	for rows.Next() {
		var hash string
		testutil.RequireNoError(t, rows.Scan(&hash), "scan session hash")
		count++
		if hash == first.SessionToken || hash == second.SessionToken || len(hash) != 64 {
			t.Fatalf("session token stored insecurely: hash len=%d", len(hash))
		}
	}
	if count != 2 {
		t.Fatalf("expected 2 sessions, got %d", count)
	}

	// Idle timeout.
	e.clock.Advance(e.cfg.SessionIdleTimeout + time.Second)
	if _, err := e.svc.AuthenticateSession(e.ctx, second.SessionToken); err == nil {
		t.Fatal("idle-expired session was accepted")
	}

	// Absolute timeout with activity refreshing idle expiry.
	e.clock.Advance(time.Minute)
	login := e.login("owner", newPassword)
	principal, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken)
	testutil.RequireNoError(t, err, "authenticate fresh session")
	step := e.cfg.SessionIdleTimeout - 30*time.Second
	for elapsed := time.Duration(0); elapsed+step < e.cfg.SessionAbsoluteTimeout; elapsed += step {
		e.clock.Advance(step)
		if _, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken); err != nil {
			t.Fatalf("active session expired early at %s: %v", elapsed, err)
		}
	}
	e.clock.Advance(e.cfg.SessionAbsoluteTimeout)
	if _, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken); err == nil {
		t.Fatal("absolute-expired session was accepted")
	}

	// List and revoke own sessions.
	active := e.login("owner", newPassword)
	activePrincipal, err := e.svc.AuthenticateSession(e.ctx, active.SessionToken)
	testutil.RequireNoError(t, err, "authenticate active session")
	sessions, err := e.svc.ListSessions(e.ctx, activePrincipal)
	testutil.RequireNoError(t, err, "list sessions")
	if len(sessions) < 2 {
		t.Fatalf("expected sessions, got %d", len(sessions))
	}
	testutil.RequireNoError(t, e.svc.RevokeSession(e.ctx, activePrincipal, sessions[1].ID), "revoke other session")
	// Logout revokes the current session.
	testutil.RequireNoError(t, e.svc.Logout(e.ctx, activePrincipal), "logout")
	if _, err := e.svc.AuthenticateSession(e.ctx, active.SessionToken); err == nil {
		t.Fatal("logged-out session remained valid")
	}
	testutil.RequireNoError(t, e.svc.Logout(e.ctx, activePrincipal), "logout twice is idempotent")
	_ = principal

	// Self-service profile update.
	relogin := e.login("owner", newPassword)
	p2, err := e.svc.AuthenticateSession(e.ctx, relogin.SessionToken)
	testutil.RequireNoError(t, err, "relogin")
	updated, err := e.svc.UpdateMe(e.ctx, p2, "Renamed Owner", "fa")
	testutil.RequireNoError(t, err, "update me")
	if updated.DisplayName != "Renamed Owner" || updated.Locale != "fa" {
		t.Fatalf("profile not updated: %+v", updated)
	}
	info, err := e.svc.Me(e.ctx, p2)
	testutil.RequireNoError(t, err, "me")
	if info.Administrator.DisplayName != "Renamed Owner" || len(info.Permissions) == 0 || len(info.Roles) == 0 {
		t.Fatalf("unexpected me info: %+v", info)
	}
}

func TestSecondTenantIsolationAtServiceLayer(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	tenantB, adminB := e.createTenantOwner("tenant-b", "owner-b", "tenant-b-owner-passphrase")
	scopeA, _ := domain.NewTenantScope(boot.TenantID)
	scopeB, _ := domain.NewTenantScope(tenantB.ID)
	// Login to tenant B with explicit slug works; default tenant does not see user B.
	loginB, err := e.svc.Login(e.ctx, app.LoginInput{TenantSlug: "tenant-b", Username: "owner-b", Password: "tenant-b-owner-passphrase"})
	testutil.RequireNoError(t, err, "tenant B login")
	principalB, err := e.svc.AuthenticateSession(e.ctx, loginB.SessionToken)
	testutil.RequireNoError(t, err, "auth tenant B")
	if principalB.TenantID != tenantB.ID {
		t.Fatalf("wrong tenant: %s", principalB.TenantID)
	}
	if _, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner-b", Password: "tenant-b-owner-passphrase"}); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("cross-tenant username login succeeded: %v", err)
	}
	// Admin A cannot read or mutate admin B.
	loginA := e.login("owner", boot.OneTimePassword)
	principalA, err := e.svc.AuthenticateSession(e.ctx, loginA.SessionToken)
	testutil.RequireNoError(t, err, "auth tenant A")
	if _, err := e.svc.GetAdmin(e.ctx, principalA, adminB.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("cross-tenant admin read: %v", err)
	}
	if err := e.svc.DisableAdmin(e.ctx, principalA, adminB.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("cross-tenant disable: %v", err)
	}
	// Direct store lookup with wrong scope also fails closed.
	if _, err := e.st.Administrators().Get(e.ctx, scopeA, adminB.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("store cross-tenant read: %v", err)
	}
	if _, err := e.st.Administrators().Get(e.ctx, scopeB, adminB.ID); err != nil {
		t.Fatalf("store own-tenant read: %v", err)
	}
	// Audit query is tenant-scoped.
	pageB, err := e.svc.QueryAudit(e.ctx, principalB, app.AuditQueryInput{})
	testutil.RequireNoError(t, err, "audit B")
	for _, ev := range pageB.Events {
		if ev.TenantID == nil || *ev.TenantID != tenantB.ID {
			t.Fatalf("audit B leaked tenant event: %+v", ev)
		}
	}
	// Disabling admin B revokes B's sessions immediately (performed by a second Owner in tenant B).
	ownerRoleB, err := e.svc.OwnerRole(e.ctx, scopeB)
	testutil.RequireNoError(t, err, "owner role B")
	_, passwordB2, err := e.svc.CreateAdmin(e.ctx, principalB, app.CreateAdminInput{Username: "owner-b2", RoleIDs: []domain.ID{ownerRoleB.ID}})
	testutil.RequireNoError(t, err, "create second owner B")
	loginB2, err := e.svc.Login(e.ctx, app.LoginInput{TenantSlug: "tenant-b", Username: "owner-b2", Password: passwordB2})
	testutil.RequireNoError(t, err, "login owner-b2")
	principalB2, err := e.svc.AuthenticateSession(e.ctx, loginB2.SessionToken)
	testutil.RequireNoError(t, err, "auth owner-b2")
	testutil.RequireNoError(t, e.svc.DisableAdmin(e.ctx, principalB2, adminB.ID), "disable admin B")
	if _, err := e.svc.AuthenticateSession(e.ctx, loginB.SessionToken); err == nil {
		t.Fatal("disabled admin's session remained valid")
	}
}
