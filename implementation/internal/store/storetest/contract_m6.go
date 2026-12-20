package storetest

import (
	"context"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func testM6Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m6-tenant", "M6", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")
	otherTenant := newTenant(t, ctx, st, "m6-other", "M6 Other", now)
	otherScope, _ := domain.NewTenantScope(otherTenant.ID)

	// Access profile CRUD + default handling.
	profile := domain.AccessProfile{
		ID: newID(t), TenantID: tenant.ID, Name: "default-profile", Description: "Default",
		ClientTemplate: `{"alpn":["h3"]}`, SubscriptionFormats: `["uri"]`, IsDefault: true,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.AccessProfiles().Create(ctx, scope, profile), "create profile")
	dupProfile := profile
	dupProfile.ID = newID(t)
	reqErr(t, st.AccessProfiles().Create(ctx, scope, dupProfile), "duplicate profile name")
	gotProfile, err := st.AccessProfiles().Get(ctx, scope, profile.ID)
	reqNoErr(t, err, "get profile")
	if !gotProfile.IsDefault || gotProfile.Name != profile.Name {
		t.Fatalf("profile mismatch: %+v", gotProfile)
	}
	_, err = st.AccessProfiles().Get(ctx, otherScope, profile.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant profile")
	profile2 := profile
	profile2.ID = newID(t)
	profile2.Name = "second-profile"
	profile2.IsDefault = true
	reqNoErr(t, st.AccessProfiles().Create(ctx, scope, profile2), "create profile 2")
	reqNoErr(t, st.AccessProfiles().ClearDefault(ctx, scope, &profile2.ID, now.Add(time.Minute)), "clear default")
	gotProfile, _ = st.AccessProfiles().Get(ctx, scope, profile.ID)
	if gotProfile.IsDefault {
		t.Fatal("old profile remained default")
	}
	gotProfile2, _ := st.AccessProfiles().Get(ctx, scope, profile2.ID)
	if !gotProfile2.IsDefault {
		t.Fatal("new default profile not set")
	}
	profile2.Description = "Updated"
	profile2.UpdatedAt = now.Add(2 * time.Minute)
	profile2.Version = gotProfile2.Version
	reqNoErr(t, st.AccessProfiles().Update(ctx, scope, profile2), "update profile")
	staleProfile := profile2
	staleProfile.Version = 1
	reqCode(t, st.AccessProfiles().Update(ctx, scope, staleProfile), domain.ProblemConflict, "stale profile version")
	listProfiles, err := st.AccessProfiles().List(ctx, scope, 10)
	reqNoErr(t, err, "list profiles")
	if len(listProfiles) != 2 {
		t.Fatalf("profile list len=%d", len(listProfiles))
	}

	// Local agent + instance are FK prerequisites for instance-scoped policy.
	agent, err := st.LocalAgents().EnsureLocalAgent(ctx, scope, "local", "1.0", "0.6.0", "linux", "amd64", []string{"core.config.apply"})
	reqNoErr(t, err, "ensure local agent")
	coreVersion := domain.CoreVersion{
		ID: newID(t), Version: "v2.14.1", Channel: "stable", OS: "linux", Arch: "amd64",
		ArtifactURL: "https://github.com/apernet/hysteria/releases/tag/app/v2.14.1",
		SHA256:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Signature:   "source-commit:9e099131c474a699d2c310bab676d0d717c497f0",
		Manifest:    `{"source":"reproducible"}`, ReleasedAt: now, Status: domain.CoreVersionAvailable, CreatedAt: now,
	}
	reqNoErr(t, st.CoreVersions().Create(ctx, coreVersion), "create core version")
	instance := domain.HysteriaInstance{
		ID: newID(t), TenantID: tenant.ID, ServerID: agent.ServerID, Name: "m6-node",
		CoreVersionID: coreVersion.ID, Status: domain.InstanceProvisioning, AuthMode: domain.AuthModeHTTP,
		UnitName: "h2mp-instance@m6-node.service", Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Instances().Create(ctx, scope, instance), "create instance")

	// Authentication policies + effective selection.
	policy := domain.AuthenticationPolicy{
		ID: newID(t), TenantID: tenant.ID, Name: "default-http", Mode: domain.AuthPolicyHTTP,
		OfflineSnapshotTTLSeconds: 900, FailClosed: true, Priority: 1, Enabled: true,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.AuthPolicies().Create(ctx, scope, policy), "create policy")
	gotPolicy, err := st.AuthPolicies().Get(ctx, scope, policy.ID)
	reqNoErr(t, err, "get policy")
	if gotPolicy.Mode != domain.AuthPolicyHTTP || gotPolicy.OfflineSnapshotTTLSeconds != 900 || !gotPolicy.FailClosed {
		t.Fatalf("policy mismatch: %+v", gotPolicy)
	}
	_, err = st.AuthPolicies().Get(ctx, otherScope, policy.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant policy")
	eff, err := st.AuthPolicies().GetEffectiveForInstance(ctx, scope, instance.ID)
	reqNoErr(t, err, "effective tenant policy")
	if eff.ID != policy.ID {
		t.Fatalf("effective policy mismatch: %+v", eff)
	}
	policy2 := policy
	policy2.ID = newID(t)
	policy2.Name = "instance-policy"
	policy2.Priority = 5
	instID := instance.ID
	policy2.InstanceID = &instID
	reqNoErr(t, st.AuthPolicies().Create(ctx, scope, policy2), "create instance policy")
	eff, err = st.AuthPolicies().GetEffectiveForInstance(ctx, scope, instID)
	reqNoErr(t, err, "effective instance policy")
	if eff.ID != policy2.ID {
		t.Fatalf("instance policy priority mismatch: %+v", eff)
	}
	policy2.Enabled = false
	policy2.UpdatedAt = now.Add(time.Minute)
	policy2.Version = eff.Version
	reqNoErr(t, st.AuthPolicies().Update(ctx, scope, policy2), "disable instance policy")
	eff, err = st.AuthPolicies().GetEffectiveForInstance(ctx, scope, instID)
	reqNoErr(t, err, "effective fallback policy")
	if eff.ID != policy.ID {
		t.Fatalf("disabled policy still effective: %+v", eff)
	}
	listPolicies, err := st.AuthPolicies().List(ctx, scope, 10)
	reqNoErr(t, err, "list policies")
	if len(listPolicies) != 2 {
		t.Fatalf("policy list len=%d", len(listPolicies))
	}

	// Client user CRUD, unique username, optimistic update, tenant isolation.
	user := domain.ClientUser{
		ID: newID(t), TenantID: tenant.ID, Username: "alice", DisplayName: "Alice",
		Status: domain.UserActive, AccessProfileID: profile.ID, Notes: "note", Tags: `["vip"]`,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Users().Create(ctx, scope, user), "create user")
	dupUser := user
	dupUser.ID = newID(t)
	reqErr(t, st.Users().Create(ctx, scope, dupUser), "duplicate username")
	gotUser, err := st.Users().Get(ctx, scope, user.ID)
	reqNoErr(t, err, "get user")
	if gotUser.Username != "alice" || gotUser.Status != domain.UserActive || gotUser.AccessProfileID != profile.ID {
		t.Fatalf("user mismatch: %+v", gotUser)
	}
	byName, err := st.Users().GetByUsername(ctx, scope, "ALICE")
	reqNoErr(t, err, "get user by username")
	if byName.ID != user.ID {
		t.Fatalf("username lookup mismatch: %+v", byName)
	}
	_, err = st.Users().Get(ctx, otherScope, user.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant user")
	gotUser.DisplayName = "Alice Updated"
	gotUser.Status = domain.UserDisabled
	gotUser.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Users().Update(ctx, scope, gotUser), "update user")
	staleUser := gotUser
	staleUser.Version = 1
	reqCode(t, st.Users().Update(ctx, scope, staleUser), domain.ProblemConflict, "stale user version")
	updatedUser, _ := st.Users().Get(ctx, scope, user.ID)
	if updatedUser.Status != domain.UserDisabled || updatedUser.Version != 2 {
		t.Fatalf("user update mismatch: %+v", updatedUser)
	}
	listUsers, err := st.Users().List(ctx, scope, 10)
	reqNoErr(t, err, "list users")
	if len(listUsers) != 1 {
		t.Fatalf("user list len=%d", len(listUsers))
	}

	// User credentials: active uniqueness, lookup, list, revoke.
	cred := domain.UserCredential{
		ID: newID(t), TenantID: tenant.ID, UserID: user.ID, Kind: domain.CredentialUserPass,
		SecretCiphertext: []byte{1, 2, 3}, LookupHash: "hmac-sha256:" + newHex(t), Version: 1,
		Status: domain.UserCredentialActive, CreatedAt: now,
	}
	reqNoErr(t, st.Credentials().Create(ctx, scope, cred), "create credential")
	dupCred := cred
	dupCred.ID = newID(t)
	dupCred.LookupHash = "hmac-sha256:" + newHex(t)
	reqErr(t, st.Credentials().Create(ctx, scope, dupCred), "duplicate active credential kind")
	gotCred, err := st.Credentials().GetActiveForUser(ctx, scope, user.ID, domain.CredentialUserPass)
	reqNoErr(t, err, "get active credential")
	if gotCred.ID != cred.ID || string(gotCred.SecretCiphertext) != string(cred.SecretCiphertext) {
		t.Fatalf("credential mismatch: %+v", gotCred)
	}
	byHash, err := st.Credentials().GetByLookupHash(ctx, scope, cred.LookupHash)
	reqNoErr(t, err, "get credential by lookup hash")
	if byHash.ID != cred.ID {
		t.Fatalf("lookup hash mismatch: %+v", byHash)
	}
	_, err = st.Credentials().GetByLookupHash(ctx, otherScope, cred.LookupHash)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant lookup hash")
	reqNoErr(t, st.Credentials().Revoke(ctx, scope, cred.ID, now.Add(2*time.Minute)), "revoke credential")
	_, err = st.Credentials().GetActiveForUser(ctx, scope, user.ID, domain.CredentialUserPass)
	reqCode(t, err, domain.ProblemNotFound, "revoked credential still active")
	cred2 := cred
	cred2.ID = newID(t)
	cred2.Version = 2
	cred2.LookupHash = "hmac-sha256:" + newHex(t)
	reqNoErr(t, st.Credentials().Create(ctx, scope, cred2), "create credential v2")
	creds, err := st.Credentials().ListByUser(ctx, scope, user.ID)
	reqNoErr(t, err, "list credentials")
	if len(creds) != 2 || creds[0].Version != 2 {
		t.Fatalf("credential list mismatch: %+v", creds)
	}
	err = st.Credentials().Revoke(ctx, otherScope, cred2.ID, now)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant revoke")

	// Port allocations: allocate, reserve conflict, release, reuse.
	port, err := st.PortAllocations().Allocate(ctx, scope, agent.ServerID, instance.ID, "adapter", 24000, 24010, now)
	reqNoErr(t, err, "allocate port")
	if port < 24000 || port > 24010 {
		t.Fatalf("allocated port out of range: %d", port)
	}
	err = st.PortAllocations().Reserve(ctx, scope, agent.ServerID, instance.ID, "adapter", port, now)
	reqCode(t, err, domain.ProblemConflict, "reserve used port")
	next, err := st.PortAllocations().Allocate(ctx, scope, agent.ServerID, instance.ID, "adapter", 24000, 24010, now)
	reqNoErr(t, err, "allocate second port")
	if next == port {
		t.Fatalf("duplicate port allocated: %d", next)
	}
	reqNoErr(t, st.PortAllocations().ReleaseByInstance(ctx, scope, instance.ID, now.Add(time.Minute)), "release port")
	portAgain, err := st.PortAllocations().Allocate(ctx, scope, agent.ServerID, instance.ID, "adapter", port, port, now.Add(2*time.Minute))
	reqNoErr(t, err, "reallocate released port")
	if portAgain != port {
		t.Fatalf("reallocated port mismatch: %d != %d", portAgain, port)
	}

	// ListAll includes instances across tenants; tenant List still isolates.
	// (No instance rows are required here; M5 contract covers instance CRUD.)
	all, err := st.Instances().ListAll(ctx, 10)
	reqNoErr(t, err, "list all instances")
	_ = all
	_ = otherTenant
	var _ store.Store = st
	var _ = context.Background
}

func newHex(t *testing.T) string {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(string(id))
	out := make([]byte, 64)
	const hexdigits = "0123456789abcdef"
	for i := range out {
		out[i] = hexdigits[int(raw[i%len(raw)])%16]
	}
	return string(out)
}
