package app_test

import (
	"sync"
	"testing"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func TestDelegationBoundariesPreventPermissionAndRoleEscalation(t *testing.T) {
	e := newTestEnv(t)
	owner, _ := e.ownerPrincipalAndPassword()
	roles, err := e.svc.ListRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list roles")
	roleIDs := map[string]domain.ID{}
	for _, role := range roles {
		roleIDs[role.Role.Name] = role.Role.ID
	}

	// A custom role manager with only role:write must not be able to grant
	// admin:write (or any permission it does not hold) to itself or new roles.
	roleManagerRole, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{
		Name: "Delegated Role Manager", Permissions: []string{"role:write"},
	})
	testutil.RequireNoError(t, err, "create role manager role")
	roleManager, _ := e.createActiveAdmin(owner, "delegated-role-manager", []domain.ID{roleManagerRole.Role.ID}, "role-manager-passphrase")

	if _, err := e.svc.CreateRole(e.ctx, roleManager, app.CreateRoleInput{
		Name: "Escalated Role", Permissions: []string{"role:write", "admin:write"},
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role manager created role with unheld permission: %v", err)
	}
	if _, err := e.svc.CreateRole(e.ctx, roleManager, app.CreateRoleInput{
		Name: "Admin Only Escalation", Permissions: []string{"admin:write"},
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role manager created admin:write role: %v", err)
	}
	escalatedPerms := []string{"role:write", "admin:write"}
	if _, err := e.svc.UpdateRole(e.ctx, roleManager, roleManagerRole.Role.ID, app.UpdateRoleInput{Permissions: &escalatedPerms}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role manager self-escalated via role update: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, roleManager, "admin:write"); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role manager gained admin:write: %v", err)
	}
	if err := e.svc.Authorize(e.ctx, roleManager, "role:write"); err != nil {
		t.Fatalf("role manager lost role:write: %v", err)
	}
	// Authorized delegation within the caller's own permissions still works.
	delegated, err := e.svc.CreateRole(e.ctx, roleManager, app.CreateRoleInput{
		Name: "Role Manager Subrole", Permissions: []string{"role:write"},
	})
	testutil.RequireNoError(t, err, "authorized role delegation")
	if len(delegated.Permissions) != 1 || delegated.Permissions[0] != "role:write" {
		t.Fatalf("unexpected delegated permissions: %v", delegated.Permissions)
	}
	// Current role permissions beyond caller authority cannot be altered/deleted.
	highRole, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{
		Name: "High Audit Role", Permissions: []string{"audit:read"},
	})
	testutil.RequireNoError(t, err, "create high role")
	renamed := "High Audit Renamed"
	if _, err := e.svc.UpdateRole(e.ctx, roleManager, highRole.Role.ID, app.UpdateRoleInput{Name: &renamed}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role manager altered higher-permission role: %v", err)
	}
	if err := e.svc.DeleteRole(e.ctx, roleManager, highRole.Role.ID); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("role manager deleted higher-permission role: %v", err)
	}
	// Renaming its own role within authority is allowed.
	desc := "delegated role manager updated"
	if _, err := e.svc.UpdateRole(e.ctx, roleManager, roleManagerRole.Role.ID, app.UpdateRoleInput{Description: &desc}); err != nil {
		t.Fatalf("authorized own-role update: %v", err)
	}

	// A delegated administrator with admin:write/admin:list/role:write/audit:read
	// cannot assign Owner/Admin/Viewer roles or grant permissions it lacks.
	delegatorRole, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{
		Name: "Delegated Admin", Permissions: []string{"admin:write", "admin:list", "role:write", "audit:read"},
	})
	testutil.RequireNoError(t, err, "create delegator role")
	delegator, _ := e.createActiveAdmin(owner, "delegated-admin", []domain.ID{delegatorRole.Role.ID}, "delegated-admin-passphrase")

	if _, err := e.svc.CreateRole(e.ctx, delegator, app.CreateRoleInput{
		Name: "Indirect Escalation", Permissions: []string{"admin:write", "role:write", "settings:write"},
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("delegator created role with unheld settings:write: %v", err)
	}
	if _, _, err := e.svc.CreateAdmin(e.ctx, delegator, app.CreateAdminInput{
		Username: "escalated-owner", RoleIDs: []domain.ID{roleIDs["Owner"]},
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("delegator assigned Owner role: %v", err)
	}
	if _, _, err := e.svc.CreateAdmin(e.ctx, delegator, app.CreateAdminInput{
		Username: "escalated-viewer", RoleIDs: []domain.ID{roleIDs["Viewer"]},
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("delegator assigned Viewer role with unheld permissions: %v", err)
	}
	if _, _, err := e.svc.CreateAdmin(e.ctx, delegator, app.CreateAdminInput{
		Username: "escalated-default-viewer",
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("delegator defaulted to Viewer beyond authority: %v", err)
	}
	// Assigning a role within authority still works.
	delegatedAdmin, _, err := e.svc.CreateAdmin(e.ctx, delegator, app.CreateAdminInput{
		Username: "delegated-peer", RoleIDs: []domain.ID{delegatorRole.Role.ID},
	})
	testutil.RequireNoError(t, err, "authorized admin delegation")
	if _, err := e.svc.UpdateAdmin(e.ctx, delegator, delegatedAdmin.ID, app.UpdateAdminInput{
		RoleIDs: &[]domain.ID{roleIDs["Owner"]},
	}); !domain.IsCode(err, domain.ProblemForbidden) {
		t.Fatalf("delegator assigned Owner via update: %v", err)
	}

	// Owner retains full delegation authority; built-in behavior is unchanged.
	if _, err := e.svc.CreateRole(e.ctx, owner, app.CreateRoleInput{
		Name: "Owner Managed Settings", Permissions: []string{"settings:write"},
	}); err != nil {
		t.Fatalf("owner authorized role creation failed: %v", err)
	}
	if _, _, err := e.svc.CreateAdmin(e.ctx, owner, app.CreateAdminInput{
		Username: "owner-assigned", RoleIDs: []domain.ID{roleIDs["Owner"]},
	}); err != nil {
		t.Fatalf("owner authorized role assignment failed: %v", err)
	}
	if _, _, err := e.svc.CreateAdmin(e.ctx, owner, app.CreateAdminInput{
		Username: "viewer-assigned", RoleIDs: []domain.ID{roleIDs["Viewer"]},
	}); err != nil {
		t.Fatalf("owner authorized Viewer assignment failed: %v", err)
	}
}

func TestConcurrentLastOwnerRemovalKeepsAnOwner(t *testing.T) {
	e := newTestEnv(t)
	owner, _ := e.ownerPrincipalAndPassword()
	roles, err := e.svc.ListRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list roles")
	var ownerRoleID domain.ID
	for _, role := range roles {
		if role.Role.Name == "Owner" {
			ownerRoleID = role.Role.ID
		}
	}
	if ownerRoleID == "" {
		t.Fatal("Owner role missing")
	}
	second, secondAdmin := e.createActiveAdmin(owner, "concurrent-owner", []domain.ID{ownerRoleID}, "concurrent-owner-passphrase")
	secondLogin := e.login("concurrent-owner", "concurrent-owner-passphrase")
	secondPrincipal, err := e.svc.AuthenticateSession(e.ctx, secondLogin.SessionToken)
	testutil.RequireNoError(t, err, "auth second owner")
	_ = second

	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		results <- e.svc.DisableAdmin(e.ctx, owner, secondAdmin.ID)
	}()
	go func() {
		defer wg.Done()
		results <- e.svc.DisableAdmin(e.ctx, secondPrincipal, e.boot.AdministratorID)
	}()
	wg.Wait()
	close(results)
	successes, failures := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("concurrent last-owner removal successes=%d failures=%d; want exactly one success and one rejection", successes, failures)
	}
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	testutil.RequireNoError(t, err, "scope")
	holders, err := e.st.Roles().CountRoleHolders(e.ctx, scope, ownerRoleID)
	testutil.RequireNoError(t, err, "count owners")
	if holders < 1 {
		t.Fatalf("concurrent removal left no active Owner (holders=%d)", holders)
	}
}
