package app_test

import (
	"sort"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func roleByName(t *testing.T, e *testEnv, principal *app.Principal, name string) app.RoleWithPermissions {
	t.Helper()
	roles, err := e.svc.ListRoles(e.ctx, principal)
	testutil.RequireNoError(t, err, "list roles")
	for _, role := range roles {
		if role.Role.Name == name {
			return role
		}
	}
	t.Fatalf("role %q not found", name)
	return app.RoleWithPermissions{}
}

func (e *testEnv) ownerPrincipalAndPassword() (*app.Principal, string) {
	e.t.Helper()
	boot := e.bootstrap()
	newPassword := "owner-known-passphrase"
	first := e.changeBootstrapPassword(e.login("owner", boot.OneTimePassword).SessionToken, boot.OneTimePassword, newPassword)
	principal, err := e.svc.AuthenticateSession(e.ctx, first.SessionToken)
	testutil.RequireNoError(e.t, err, "owner principal")
	return principal, newPassword
}

func (e *testEnv) createActiveAdmin(owner *app.Principal, username string, roleIDs []domain.ID, password string) (*app.Principal, domain.Administrator) {
	e.t.Helper()
	admin, oneTime, err := e.svc.CreateAdmin(e.ctx, owner, app.CreateAdminInput{Username: username, RoleIDs: roleIDs})
	testutil.RequireNoError(e.t, err, "create admin "+username)
	login := e.login(username, oneTime)
	principal, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken)
	testutil.RequireNoError(e.t, err, "auth new admin "+username)
	if password != "" {
		if _, err := e.svc.ChangePassword(e.ctx, principal, oneTime, password); err != nil {
			e.t.Fatalf("change password for %s: %v", username, err)
		}
		login = e.login(username, password)
		principal, err = e.svc.AuthenticateSession(e.ctx, login.SessionToken)
		testutil.RequireNoError(e.t, err, "auth changed admin "+username)
	}
	return principal, admin
}

func TestRBACBuiltinRolesCustomRolesAndDenyByDefault(t *testing.T) {
	e := newTestEnv(t)
	owner, _ := e.ownerPrincipalAndPassword()
	roles, err := e.svc.ListRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list roles")
	byName := map[string]app.RoleWithPermissions{}
	for _, r := range roles {
		byName[r.Role.Name] = r
	}
	for _, name := range []string{"Owner", "Admin", "Operator", "Viewer", "Auditor"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("missing built-in role %s", name)
		}
	}
	allCodes := app.AllPermissionCodes()
	sortedOwner := append([]string(nil), byName["Owner"].Permissions...)
	sort.Strings(sortedOwner)
	if strings.Join(sortedOwner, ",") != strings.Join(allCodes, ",") {
		t.Fatalf("Owner permissions mismatch")
	}
	contains := func(list []string, code string) bool {
		for _, c := range list {
			if c == code {
				return true
			}
		}
		return false
	}
	// Admin/Operator/Viewer/Auditor boundaries.
	if !contains(byName["Admin"].Permissions, "admin:list") || contains(byName["Admin"].Permissions, "admin:write") || contains(byName["Admin"].Permissions, "role:write") || contains(byName["Admin"].Permissions, "audit:read") || contains(byName["Admin"].Permissions, "apikey:admin") {
		t.Fatalf("Admin built-in permissions unexpected: %v", byName["Admin"].Permissions)
	}
	if !contains(byName["Auditor"].Permissions, "audit:read") || contains(byName["Auditor"].Permissions, "admin:write") || contains(byName["Auditor"].Permissions, "server:write") {
		t.Fatalf("Auditor built-in permissions unexpected: %v", byName["Auditor"].Permissions)
	}
	if contains(byName["Viewer"].Permissions, "server:write") || contains(byName["Viewer"].Permissions, "user:write") || !contains(byName["Viewer"].Permissions, "server:read") {
		t.Fatalf("Viewer built-in permissions unexpected: %v", byName["Viewer"].Permissions)
	}
	// Unknown permission is denied even for Owner (deny by default).
	if err := e.svc.Authorize(e.ctx, owner, "does:not_exist"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("unknown permission: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, nil, "server:read"); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("nil principal: %v", err)
	}
	// Viewer cannot mutate admins/roles.
	viewer, _ := e.createActiveAdmin(owner, "viewer1", []domain.ID{byName["Viewer"].Role.ID}, "viewer-one-passphrase")
	if err := e.svc.Authorize(e.ctx, viewer, "server:read"); err != nil {
		t.Fatalf("viewer server:read: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, viewer, "admin:write"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("viewer admin:write allowed: %v", err)
	}
	if _, err := e.svc.ListAdmins(e.ctx, viewer); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("viewer list admins allowed: %v", err)
	}
	if _, err := e.svc.CreateRole(e.ctx, viewer, app.CreateRoleInput{Name: "x", Permissions: []string{"server:read"}}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("viewer create role allowed: %v", err)
	}
	// Custom role create/read/update and immediate effective permission reload.
	custom, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{Name: "Auditor Lite", Description: "read audit", Permissions: []string{"audit:read", "server:read"}})
	testutil.RequireNoError(t, err, "create custom role")
	if custom.Role.IsBuiltin || len(custom.Permissions) != 2 {
		t.Fatalf("unexpected custom role: %+v", custom)
	}
	// Invalid permission / duplicate / empty rejected.
	if _, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{Name: "bad", Permissions: []string{"nope"}}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("unknown permission accepted: %v", err)
	}
	if _, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{Name: "dup", Permissions: []string{"server:read", "server:read"}}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("duplicate permission accepted: %v", err)
	}
	if _, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{Name: "empty"}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("empty permission list accepted: %v", err)
	}
	customPrincipal, customAdmin := e.createActiveAdmin(owner, "custom1", []domain.ID{custom.Role.ID}, "custom-one-passphrase")
	if err := e.svc.Authorize(e.ctx, customPrincipal, "audit:read"); err != nil {
		t.Fatalf("custom audit:read: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, customPrincipal, "server:write"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("custom server:write allowed: %v", err)
	}
	newPerms := []string{"server:read"}
	updated, err := e.svc.UpdateRole(e.ctx, owner, custom.Role.ID, app.UpdateRoleInput{Permissions: &newPerms})
	testutil.RequireNoError(t, err, "update custom role")
	if len(updated.Permissions) != 1 || updated.Permissions[0] != "server:read" {
		t.Fatalf("role permissions not updated: %+v", updated.Permissions)
	}
	// Existing principal reloads permissions on each Authorize call.
	if err := e.svc.Authorize(e.ctx, customPrincipal, "audit:read"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("revoked permission still effective: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, customPrincipal, "server:read"); err != nil {
		t.Fatalf("retained permission lost: %v", err)
	}
	// Built-in roles are immutable and undeletable.
	name := "Hacked"
	if _, err := e.svc.UpdateRole(e.ctx, owner, byName["Viewer"].Role.ID, app.UpdateRoleInput{Name: &name}); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("builtin role updated: %v", err)
	}
	if err := e.svc.DeleteRole(e.ctx, owner, byName["Viewer"].Role.ID); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("builtin role deleted: %v", err)
	}
	// Custom role assigned to admin cannot be deleted; unused can.
	if err := e.svc.DeleteRole(e.ctx, owner, custom.Role.ID); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("assigned custom role deleted: %v", err)
	}
	unused, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{Name: "Unused", Permissions: []string{"server:read"}})
	testutil.RequireNoError(t, err, "create unused role")
	testutil.RequireNoError(t, e.svc.DeleteRole(e.ctx, owner, unused.Role.ID), "delete unused role")
	if _, err := e.svc.GetRole(e.ctx, owner, unused.Role.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("deleted role still readable: %v", err)
	}
	// Inactive/deleted role holder protection: soft-delete admin still blocks role deletion.
	testutil.RequireNoError(t, e.svc.DeleteAdmin(e.ctx, owner, customAdmin.ID), "delete custom admin")
	if err := e.svc.DeleteRole(e.ctx, owner, custom.Role.ID); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("role with soft-deleted holder binding deleted: %v", err)
	}
}

func TestLastOwnerProtectionAndAdminLifecycle(t *testing.T) {
	e := newTestEnv(t)
	owner, ownerPassword := e.ownerPrincipalAndPassword()
	boot := e.boot
	roles, err := e.svc.ListRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list roles")
	roleID := map[string]domain.ID{}
	for _, r := range roles {
		roleID[r.Role.Name] = r.Role.ID
	}
	// Cannot disable/delete self or remove own last Owner role.
	if err := e.svc.DisableAdmin(e.ctx, owner, boot.AdministratorID); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("self disable: %v", err)
	}
	if err := e.svc.DeleteAdmin(e.ctx, owner, boot.AdministratorID); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("self delete: %v", err)
	}
	viewerIDs := []domain.ID{roleID["Viewer"]}
	if _, err := e.svc.UpdateAdmin(e.ctx, owner, boot.AdministratorID, app.UpdateAdminInput{RoleIDs: &viewerIDs}); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("last owner role removal: %v", err)
	}
	// Create second Owner, verify version conflict and role replacement.
	second, _ := e.createActiveAdmin(owner, "owner2", []domain.ID{roleID["Owner"]}, "owner2-passphrase")
	secondSession := e.login("owner2", "owner2-passphrase")
	if _, err := e.svc.AuthenticateSession(e.ctx, secondSession.SessionToken); err != nil {
		t.Fatalf("second owner session invalid before demotion: %v", err)
	}
	admins, err := e.svc.ListAdminsWithRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list admins with roles")
	var secondID domain.ID
	var secondVersion domain.Version
	var secondOneTime string
	for _, d := range admins {
		if d.Administrator.Username == "owner2" {
			secondID = d.Administrator.ID
			secondVersion = d.Administrator.Version
		}
	}
	if secondID == "" {
		t.Fatal("second owner missing")
	}
	_ = second
	newDisplay := "Owner Two"
	updated, err := e.svc.UpdateAdmin(e.ctx, owner, secondID, app.UpdateAdminInput{DisplayName: &newDisplay, ExpectedVersion: &secondVersion})
	testutil.RequireNoError(t, err, "update second owner")
	if updated.DisplayName != "Owner Two" || updated.Version == secondVersion {
		t.Fatalf("admin update/version unexpected: %+v", updated)
	}
	if _, err := e.svc.UpdateAdmin(e.ctx, owner, secondID, app.UpdateAdminInput{DisplayName: &newDisplay, ExpectedVersion: &secondVersion}); !domain.IsCode(err, domain.ProblemPreconditionFailed) {
		t.Fatalf("stale version accepted: %v", err)
	}
	// Remove Owner role from second owner while two owners exist -> allowed.
	adminViewer := []domain.ID{roleID["Viewer"]}
	if _, err := e.svc.UpdateAdmin(e.ctx, owner, secondID, app.UpdateAdminInput{RoleIDs: &adminViewer}); err != nil {
		t.Fatalf("demote second owner: %v", err)
	}
	// Privilege change revokes existing sessions and removes admin:write immediately.
	if _, err := e.svc.AuthenticateSession(e.ctx, secondSession.SessionToken); err == nil {
		t.Fatal("demoted owner's session remained valid after role change")
	}
	if err := e.svc.Authorize(e.ctx, second, "admin:write"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("demoted second owner kept admin:write: %v", err)
	}
	// Reset password revokes sessions and forces change.
	third, thirdAdmin := e.createActiveAdmin(owner, "admin3", []domain.ID{roleID["Owner"]}, "admin3-passphrase")
	login3 := e.login("admin3", "admin3-passphrase")
	_ = login3
	resetPassword, err := e.svc.ResetAdminPassword(e.ctx, owner, thirdAdmin.ID)
	testutil.RequireNoError(t, err, "reset password")
	if resetPassword == "" || resetPassword == "admin3-passphrase" {
		t.Fatal("reset password not regenerated")
	}
	if _, err := e.svc.AuthenticateSession(e.ctx, login3.SessionToken); err == nil {
		t.Fatal("session survived password reset")
	}
	_ = third
	// Disable third owner; only boot owner remains.
	testutil.RequireNoError(t, e.svc.DisableAdmin(e.ctx, owner, thirdAdmin.ID), "disable second owner")
	if err := e.svc.Authorize(e.ctx, owner, "admin:write"); err != nil {
		t.Fatalf("last owner lost permission: %v", err)
	}
	// Bootstrap admin login still works with known password and can change display.
	loginOwner, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: ownerPassword})
	testutil.RequireNoError(t, err, "owner login")
	if loginOwner.SessionToken == "" {
		t.Fatal("owner login failed")
	}
	// Audit trail for admin mutations exists and omits one-time passwords.
	events := e.allAuditEvents()
	assertNoSecretInAudit(t, events, secondOneTime, resetPassword, ownerPassword)
	actions := map[string]bool{}
	for _, ev := range events {
		actions[ev.Action] = true
	}
	for _, action := range []string{"admin.create", "admin.update", "admin.reset_password", "admin.disable"} {
		if !actions[action] {
			t.Fatalf("missing audit action %s", action)
		}
	}
	_ = secondVersion
	_ = time.Now
}

func TestAPIKeysScopesIntersectionRotationExpiryAndOwnership(t *testing.T) {
	e := newTestEnv(t)
	owner, _ := e.ownerPrincipalAndPassword()
	roles, err := e.svc.ListRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list roles")
	roleID := map[string]domain.ID{}
	for _, r := range roles {
		roleID[r.Role.Name] = r.Role.ID
	}
	key, plaintext, err := e.svc.CreateAPIKey(e.ctx, owner, app.CreateAPIKeyInput{Name: "automation", Scopes: []string{"server:read", "audit:read"}})
	testutil.RequireNoError(t, err, "create api key")
	if !strings.HasPrefix(plaintext, "h2mp_") || strings.HasPrefix(key.Prefix, plaintext) || key.KeyHash == plaintext {
		t.Fatal("API key generated/stored insecurely")
	}
	// Plaintext is not stored in the database.
	var storedHash string
	testutil.RequireNoError(t, e.st.DB().QueryRowContext(e.ctx, `SELECT key_hash FROM api_keys WHERE id = ?`, string(key.ID)).Scan(&storedHash), "query key hash")
	if storedHash == plaintext || strings.Contains(plaintext, storedHash) || len(storedHash) != 64 {
		t.Fatal("API key hash storage insecure")
	}
	ip := "203.0.113.9"
	keyPrincipal, err := e.svc.AuthenticateAPIKey(e.ctx, plaintext, &ip)
	testutil.RequireNoError(t, err, "authenticate api key")
	if keyPrincipal.ActorType != domain.ActorAPIKey || keyPrincipal.APIKeyID == nil || *keyPrincipal.APIKeyID != key.ID {
		t.Fatalf("unexpected key principal: %+v", keyPrincipal)
	}
	if err := e.svc.Authorize(e.ctx, keyPrincipal, "server:read"); err != nil {
		t.Fatalf("scoped permission denied: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, keyPrincipal, "admin:write"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("out-of-scope permission allowed: %v", err)
	}
	// Invalid key formats/fabricated keys fail.
	if _, err := e.svc.AuthenticateAPIKey(e.ctx, plaintext+"x", nil); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("tampered key accepted: %v", err)
	}
	if _, err := e.svc.AuthenticateAPIKey(e.ctx, "not-a-key", nil); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("malformed key accepted: %v", err)
	}
	// Scope exceeding current permissions rejected.
	if _, _, err := e.svc.CreateAPIKey(e.ctx, owner, app.CreateAPIKeyInput{Name: "bad", Scopes: []string{"unknown:perm"}}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("unknown scope accepted: %v", err)
	}
	adminPrincipal, adminAdmin := e.createActiveAdmin(owner, "admin1", []domain.ID{roleID["Admin"]}, "admin1-passphrase")
	if _, _, err := e.svc.CreateAPIKey(e.ctx, adminPrincipal, app.CreateAPIKeyInput{Name: "escalate", Scopes: []string{"admin:write"}}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("scope escalation accepted: %v", err)
	}
	// Key creator loses permission -> key effective scope shrinks immediately.
	custom, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{Name: "Key Role", Permissions: []string{"audit:read", "server:read"}})
	testutil.RequireNoError(t, err, "create key role")
	customPrincipal, _ := e.createActiveAdmin(owner, "keyowner", []domain.ID{custom.Role.ID}, "keyowner-passphrase")
	// apikey:write missing from custom role -> cannot create.
	if _, _, err := e.svc.CreateAPIKey(e.ctx, customPrincipal, app.CreateAPIKeyInput{Name: "nope", Scopes: []string{"audit:read"}}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role without apikey:write created key: %v", err)
	}
	// Grant apikey:write, create key, then remove audit:read from role.
	codes := []string{"audit:read", "server:read", "apikey:write"}
	if _, err := e.svc.UpdateRole(e.ctx, owner, custom.Role.ID, app.UpdateRoleInput{Permissions: &codes}); err != nil {
		t.Fatalf("grant apikey:write: %v", err)
	}
	shrinkingKey, shrinkingPlain, err := e.svc.CreateAPIKey(e.ctx, customPrincipal, app.CreateAPIKeyInput{Name: "shrink", Scopes: []string{"audit:read", "server:read"}})
	testutil.RequireNoError(t, err, "create shrinking key")
	shrinkingPrincipal, err := e.svc.AuthenticateAPIKey(e.ctx, shrinkingPlain, nil)
	testutil.RequireNoError(t, err, "auth shrinking key")
	if err := e.svc.Authorize(e.ctx, shrinkingPrincipal, "audit:read"); err != nil {
		t.Fatalf("initial key permission: %v", err)
	}
	remaining := []string{"server:read", "apikey:write"}
	if _, err := e.svc.UpdateRole(e.ctx, owner, custom.Role.ID, app.UpdateRoleInput{Permissions: &remaining}); err != nil {
		t.Fatalf("remove audit:read: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, shrinkingPrincipal, "audit:read"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("key scope did not shrink with owner: %v", err)
	}
	// Rotate: old key revoked, replacement has same scopes.
	rotated, rotatedPlain, err := e.svc.RotateAPIKey(e.ctx, owner, key.ID)
	testutil.RequireNoError(t, err, "rotate key")
	if rotatedPlain == plaintext || rotated.ID == key.ID || len(rotated.Scopes) != 2 {
		t.Fatalf("unexpected rotated key: %+v", rotated)
	}
	if _, err := e.svc.AuthenticateAPIKey(e.ctx, plaintext, nil); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("old key valid after rotation: %v", err)
	}
	if _, err := e.svc.AuthenticateAPIKey(e.ctx, rotatedPlain, nil); err != nil {
		t.Fatalf("rotated key rejected: %v", err)
	}
	// Expiry enforced both at authentication and per request.
	now := e.clock.Now().Add(10 * time.Minute)
	_, expiringPlain, err := e.svc.CreateAPIKey(e.ctx, owner, app.CreateAPIKeyInput{Name: "expiring", Scopes: []string{"server:read"}, ExpiresAt: &now})
	testutil.RequireNoError(t, err, "create expiring key")
	expiringPrincipal, err := e.svc.AuthenticateAPIKey(e.ctx, expiringPlain, nil)
	testutil.RequireNoError(t, err, "auth expiring key")
	e.clock.Advance(11 * time.Minute)
	if _, err := e.svc.AuthenticateAPIKey(e.ctx, expiringPlain, nil); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("expired key authenticated: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, expiringPrincipal, "server:read"); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("expired key authorized: %v", err)
	}
	// Past expiry rejected at creation.
	past := e.clock.Now().Add(-time.Minute)
	if _, _, err := e.svc.CreateAPIKey(e.ctx, owner, app.CreateAPIKeyInput{Name: "past", Scopes: []string{"server:read"}, ExpiresAt: &past}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("past expiry accepted: %v", err)
	}
	// Revoke immediate.
	if err := e.svc.RevokeAPIKey(e.ctx, owner, rotated.ID); err != nil {
		t.Fatalf("revoke rotated key: %v", err)
	}
	if _, err := e.svc.AuthenticateAPIKey(e.ctx, rotatedPlain, nil); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("revoked key accepted: %v", err)
	}
	// Ownership: Admin (non apikey:admin) only sees own keys.
	otherAdminPrincipal, _ := e.createActiveAdmin(owner, "admin2", []domain.ID{roleID["Admin"]}, "admin2-passphrase")
	ownKey, _, err := e.svc.CreateAPIKey(e.ctx, adminPrincipal, app.CreateAPIKeyInput{Name: "admin1 key", Scopes: []string{"server:read"}})
	testutil.RequireNoError(t, err, "create admin1 key")
	admin1Keys, err := e.svc.ListAPIKeys(e.ctx, adminPrincipal)
	testutil.RequireNoError(t, err, "list admin1 keys")
	if len(admin1Keys) != 1 || admin1Keys[0].ID != ownKey.ID {
		t.Fatalf("Admin listing leaked/omitted keys: %+v", admin1Keys)
	}
	admin2Keys, err := e.svc.ListAPIKeys(e.ctx, otherAdminPrincipal)
	testutil.RequireNoError(t, err, "list admin2 keys")
	if len(admin2Keys) != 0 {
		t.Fatalf("other admin saw admin1 keys: %+v", admin2Keys)
	}
	if _, err := e.svc.GetAPIKey(e.ctx, otherAdminPrincipal, ownKey.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("other admin read key: %v", err)
	}
	if err := e.svc.RevokeAPIKey(e.ctx, otherAdminPrincipal, ownKey.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("other admin revoked key: %v", err)
	}
	allKeys, err := e.svc.ListAPIKeys(e.ctx, owner)
	testutil.RequireNoError(t, err, "owner list all keys")
	if len(allKeys) < 5 {
		t.Fatalf("owner expected all keys, got %d", len(allKeys))
	}
	_ = adminAdmin
	_ = shrinkingKey
	// API key tenant isolation.
	tenantB, adminB := e.createTenantOwner("tenant-key", "owner-key-b", "tenant-key-b-passphrase")
	loginB, err := e.svc.Login(e.ctx, app.LoginInput{TenantSlug: "tenant-key", Username: "owner-key-b", Password: "tenant-key-b-passphrase"})
	testutil.RequireNoError(t, err, "login tenant key owner")
	principalB, err := e.svc.AuthenticateSession(e.ctx, loginB.SessionToken)
	testutil.RequireNoError(t, err, "auth tenant key owner")
	keyB, plainB, err := e.svc.CreateAPIKey(e.ctx, principalB, app.CreateAPIKeyInput{Name: "b", Scopes: []string{"audit:read", "admin:list"}})
	testutil.RequireNoError(t, err, "create key B")
	principalKeyB, err := e.svc.AuthenticateAPIKey(e.ctx, plainB, nil)
	testutil.RequireNoError(t, err, "auth key B")
	if principalKeyB.TenantID != tenantB.ID {
		t.Fatalf("key B wrong tenant")
	}
	if _, err := e.svc.GetAdmin(e.ctx, principalKeyB, e.boot.AdministratorID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("key B read tenant A admin: %v", err)
	}
	page, err := e.svc.QueryAudit(e.ctx, principalKeyB, app.AuditQueryInput{})
	testutil.RequireNoError(t, err, "audit with key B")
	for _, ev := range page.Events {
		if ev.TenantID == nil || *ev.TenantID != tenantB.ID {
			t.Fatalf("key B audit leaked other tenant: %+v", ev)
		}
	}
	_ = adminB
	_ = keyB
	events := e.allAuditEvents()
	assertNoSecretInAudit(t, events, plaintext, rotatedPlain, expiringPlain, plainB, shrinkingPlain)
}
