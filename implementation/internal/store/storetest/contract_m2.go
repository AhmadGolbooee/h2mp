package storetest

import (
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func testM2Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	tenantA := newTenant(t, ctx, st, "m2-a", "M2 A", now)
	tenantB := newTenant(t, ctx, st, "m2-b", "M2 B", now)
	scopeA, err := domain.NewTenantScope(tenantA.ID)
	reqNoErr(t, err, "scope A")
	scopeB, err := domain.NewTenantScope(tenantB.ID)
	reqNoErr(t, err, "scope B")

	// Administrator M2 fields (must_change_password, bootstrap_expires_at).
	expires := now.Add(15 * time.Minute)
	adminA := domain.Administrator{
		ID: newID(t), TenantID: tenantA.ID, Username: "m2admin", DisplayName: "M2 Admin",
		PasswordHash: "$argon2id$test$not-a-real-hash", Status: domain.AdministratorActive, Locale: "en",
		MustChangePassword: true, BootstrapExpiresAt: &expires, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Administrators().Create(ctx, scopeA, adminA), "create M2 admin")
	got, err := st.Administrators().Get(ctx, scopeA, adminA.ID)
	reqNoErr(t, err, "get M2 admin")
	reqEqual(t, got.MustChangePassword, true, "must_change_password persisted")
	if got.BootstrapExpiresAt == nil || !got.BootstrapExpiresAt.Equal(expires) {
		t.Fatalf("bootstrap_expires_at=%v want %v", got.BootstrapExpiresAt, expires)
	}
	got.MustChangePassword = false
	got.BootstrapExpiresAt = nil
	got.UpdatedAt = now.Add(time.Minute)
	got.Version++
	reqNoErr(t, st.Administrators().Update(ctx, scopeA, got), "clear bootstrap fields")
	got, err = st.Administrators().Get(ctx, scopeA, adminA.ID)
	reqNoErr(t, err, "reload M2 admin")
	if got.MustChangePassword || got.BootstrapExpiresAt != nil {
		t.Fatalf("bootstrap fields not cleared: %+v", got)
	}
	adminA = got
	adminA2 := newAdmin(t, ctx, st, tenantA.ID, "m2admin2", now)
	adminB := newAdmin(t, ctx, st, tenantB.ID, "m2adminb", now)
	_ = adminB

	// Recovery codes: replace, count, single-use consume, tenant isolation, delete.
	reqNoErr(t, st.Administrators().ReplaceRecoveryCodes(ctx, scopeA, adminA.ID, []string{"hash-1", "hash-2", "hash-3"}, now), "replace recovery codes")
	count, err := st.Administrators().CountUnusedRecoveryCodes(ctx, scopeA, adminA.ID)
	reqNoErr(t, err, "count recovery codes")
	reqEqual(t, count, 3, "recovery code count")
	reqNoErr(t, st.Administrators().ConsumeRecoveryCode(ctx, scopeA, adminA.ID, "hash-2", now.Add(time.Second)), "consume recovery code")
	count, _ = st.Administrators().CountUnusedRecoveryCodes(ctx, scopeA, adminA.ID)
	reqEqual(t, count, 2, "count after consume")
	reqCode(t, st.Administrators().ConsumeRecoveryCode(ctx, scopeA, adminA.ID, "hash-2", now.Add(2*time.Second)), domain.ProblemNotFound, "reused recovery code")
	reqCode(t, st.Administrators().ConsumeRecoveryCode(ctx, scopeA, adminA.ID, "missing", now), domain.ProblemNotFound, "unknown recovery code")
	reqCode(t, st.Administrators().ConsumeRecoveryCode(ctx, scopeB, adminA.ID, "hash-1", now), domain.ProblemNotFound, "cross-tenant recovery consume")
	reqNoErr(t, st.Administrators().ReplaceRecoveryCodes(ctx, scopeA, adminA.ID, []string{"hash-4"}, now), "replace recovery codes again")
	count, _ = st.Administrators().CountUnusedRecoveryCodes(ctx, scopeA, adminA.ID)
	reqEqual(t, count, 1, "replacement recovery count")
	reqNoErr(t, st.Administrators().DeleteRecoveryCodes(ctx, scopeA, adminA.ID), "delete recovery codes")
	count, _ = st.Administrators().CountUnusedRecoveryCodes(ctx, scopeA, adminA.ID)
	reqEqual(t, count, 0, "deleted recovery count")

	// Role bindings: list, replace (dedupe), counts (active holders vs all bindings), cross-tenant isolation.
	role1 := domain.Role{ID: newID(t), TenantID: &tenantA.ID, Name: "m2-role-1", Description: "R1", IsBuiltin: false}
	role2 := domain.Role{ID: newID(t), TenantID: &tenantA.ID, Name: "m2-role-2", Description: "R2", IsBuiltin: false}
	reqNoErr(t, st.Roles().CreateRole(ctx, role1), "create role 1")
	reqNoErr(t, st.Roles().CreateRole(ctx, role2), "create role 2")
	perm := domain.Permission{ID: newID(t), Code: "m2:test", Description: "M2 test permission", Category: "m2"}
	reqNoErr(t, st.Roles().CreatePermission(ctx, perm), "create permission")
	reqNoErr(t, st.Roles().GrantPermission(ctx, role1.ID, perm.ID, now), "grant permission")
	reqNoErr(t, st.Roles().ReplaceAdministratorRoles(ctx, scopeA, adminA.ID, []domain.ID{role1.ID, role2.ID, role1.ID}, now, &adminA2.ID), "replace roles")
	roleIDs, err := st.Roles().ListAdministratorRoleIDs(ctx, scopeA, adminA.ID)
	reqNoErr(t, err, "list admin role ids")
	reqEqual(t, len(roleIDs), 2, "deduped role bindings")
	perms, err := st.Roles().ListAdministratorPermissions(ctx, scopeA, adminA.ID)
	reqNoErr(t, err, "list admin permissions")
	if len(perms) != 1 || perms[0] != "m2:test" {
		t.Fatalf("unexpected admin permissions: %v", perms)
	}
	roleIDsB, err := st.Roles().ListAdministratorRoleIDs(ctx, scopeB, adminA.ID)
	reqNoErr(t, err, "cross-tenant role ids")
	reqEqual(t, len(roleIDsB), 0, "cross-tenant role ids empty")
	holders, err := st.Roles().CountRoleHolders(ctx, scopeA, role1.ID)
	reqNoErr(t, err, "count role holders")
	reqEqual(t, holders, 1, "active role holders")
	bindings, err := st.Roles().CountRoleBindings(ctx, scopeA, role1.ID)
	reqNoErr(t, err, "count role bindings")
	reqEqual(t, bindings, 1, "role bindings")
	// Disabled admin still has a binding but is not an active holder.
	adminA.Status = domain.AdministratorDisabled
	adminA.UpdatedAt = now.Add(2 * time.Minute)
	adminA.Version++
	reqNoErr(t, st.Administrators().Update(ctx, scopeA, adminA), "disable admin")
	holders, _ = st.Roles().CountRoleHolders(ctx, scopeA, role1.ID)
	reqEqual(t, holders, 0, "disabled admin not a holder")
	bindings, _ = st.Roles().CountRoleBindings(ctx, scopeA, role1.ID)
	reqEqual(t, bindings, 1, "disabled admin binding retained")
	reqNoErr(t, st.Roles().ReplaceAdministratorRoles(ctx, scopeA, adminA.ID, []domain.ID{role2.ID}, now, nil), "replace roles to one")
	roleIDs, _ = st.Roles().ListAdministratorRoleIDs(ctx, scopeA, adminA.ID)
	reqEqual(t, len(roleIDs), 1, "role count after replacement")
	reqEqual(t, roleIDs[0], role2.ID, "replacement role id")
	bindings, _ = st.Roles().CountRoleBindings(ctx, scopeA, role1.ID)
	reqEqual(t, bindings, 0, "old role binding removed")
	reqErr(t, st.Roles().DeleteRole(ctx, role2.ID), "delete assigned role should fail FK")

	// TOTP challenges: create, get, decrement to zero, consume single-use, tenant isolation.
	challenge := domain.TOTPChallenge{
		ID: newID(t), TenantID: tenantA.ID, AdministratorID: adminA.ID, ChallengeHash: "challenge-hash-1",
		ExpiresAt: now.Add(5 * time.Minute), AttemptsRemaining: 2, CreatedAt: now,
	}
	reqNoErr(t, st.Challenges().Create(ctx, scopeA, challenge), "create challenge")
	dupChallenge := challenge
	dupChallenge.ID = newID(t)
	reqErr(t, st.Challenges().Create(ctx, scopeA, dupChallenge), "duplicate challenge hash")
	gotChallenge, err := st.Challenges().GetByHash(ctx, "challenge-hash-1")
	reqNoErr(t, err, "get challenge")
	reqEqual(t, gotChallenge.AttemptsRemaining, 2, "challenge attempts")
	remaining, err := st.Challenges().DecrementAttempts(ctx, scopeA, challenge.ID)
	reqNoErr(t, err, "decrement attempts 1")
	reqEqual(t, remaining, 1, "attempts remaining 1")
	remaining, err = st.Challenges().DecrementAttempts(ctx, scopeB, challenge.ID)
	reqNoErr(t, err, "cross-tenant decrement")
	reqEqual(t, remaining, 0, "cross-tenant decrement no-op")
	remaining, err = st.Challenges().DecrementAttempts(ctx, scopeA, challenge.ID)
	reqNoErr(t, err, "decrement attempts 2")
	reqEqual(t, remaining, 0, "attempts remaining 0")
	remaining, err = st.Challenges().DecrementAttempts(ctx, scopeA, challenge.ID)
	reqNoErr(t, err, "decrement at zero")
	reqEqual(t, remaining, 0, "attempts stay zero")
	reqCode(t, st.Challenges().Consume(ctx, scopeB, challenge.ID, now), domain.ProblemNotFound, "cross-tenant consume")
	reqNoErr(t, st.Challenges().Consume(ctx, scopeA, challenge.ID, now.Add(time.Second)), "consume challenge")
	reqCode(t, st.Challenges().Consume(ctx, scopeA, challenge.ID, now.Add(2*time.Second)), domain.ProblemNotFound, "double consume")
	gotChallenge, _ = st.Challenges().GetByHash(ctx, "challenge-hash-1")
	if gotChallenge.ConsumedAt == nil {
		t.Fatal("consumed_at not set")
	}

	// API keys: list all/own, mark used, revoke reason, cross-tenant isolation.
	key1 := domain.APIKey{ID: newID(t), TenantID: tenantA.ID, AdministratorID: adminA.ID, Name: "k1", Prefix: "h2mp_p1", KeyHash: "kh1", Scopes: []string{"server:read"}, CreatedAt: now}
	key2 := domain.APIKey{ID: newID(t), TenantID: tenantA.ID, AdministratorID: adminA2.ID, Name: "k2", Prefix: "h2mp_p2", KeyHash: "kh2", Scopes: []string{"audit:read"}, CreatedAt: now}
	reqNoErr(t, st.APIKeys().Create(ctx, scopeA, key1), "create key1")
	reqNoErr(t, st.APIKeys().Create(ctx, scopeA, key2), "create key2")
	allKeys, err := st.APIKeys().List(ctx, scopeA, nil)
	reqNoErr(t, err, "list all keys")
	reqEqual(t, len(allKeys), 2, "all keys count")
	ownKeys, err := st.APIKeys().List(ctx, scopeA, &adminA.ID)
	reqNoErr(t, err, "list own keys")
	reqEqual(t, len(ownKeys), 1, "own key count")
	reqEqual(t, ownKeys[0].ID, key1.ID, "own key id")
	otherTenantKeys, err := st.APIKeys().List(ctx, scopeB, nil)
	reqNoErr(t, err, "list other tenant keys")
	reqEqual(t, len(otherTenantKeys), 0, "other tenant keys empty")
	ipHash := "iphash-1"
	reqNoErr(t, st.APIKeys().MarkUsed(ctx, scopeA, key1.ID, now.Add(5*time.Minute), &ipHash), "mark key used")
	usedKey, err := st.APIKeys().Get(ctx, scopeA, key1.ID)
	reqNoErr(t, err, "get used key")
	if usedKey.LastUsedAt == nil || !usedKey.LastUsedAt.Equal(now.Add(5*time.Minute)) || usedKey.LastUsedIPHash == nil || *usedKey.LastUsedIPHash != ipHash {
		t.Fatalf("last used metadata not persisted: %+v", usedKey)
	}
	reqCode(t, st.APIKeys().MarkUsed(ctx, scopeB, key1.ID, now, nil), domain.ProblemNotFound, "cross-tenant mark used")
	reason := "test-reason"
	reqNoErr(t, st.APIKeys().Revoke(ctx, scopeA, key1.ID, now.Add(6*time.Minute), &reason), "revoke key1")
	revoked, err := st.APIKeys().Get(ctx, scopeA, key1.ID)
	reqNoErr(t, err, "get revoked key")
	if revoked.RevokedAt == nil || revoked.RevokedReason == nil || *revoked.RevokedReason != reason {
		t.Fatalf("revocation metadata missing: %+v", revoked)
	}
	reqCode(t, st.APIKeys().Revoke(ctx, scopeA, key1.ID, now.Add(7*time.Minute), &reason), domain.ProblemNotFound, "double revoke")
	byPrefix, err := st.APIKeys().GetByPrefix(ctx, key1.Prefix)
	reqNoErr(t, err, "revoked key lookup by prefix")
	reqEqual(t, byPrefix.ID, key1.ID, "prefix lookup finds revoked key")

	// Audit chain sequencing, independent chains and filtered keyset queries.
	appendEvent := func(tenantID *domain.ID, at time.Time, action string, outcome domain.AuditOutcome, resourceType string) domain.AuditEvent {
		ev, appendErr := st.Audit().Append(ctx, domain.AuditAppend{
			TenantID: tenantID, TS: at, ActorType: domain.ActorAdmin, ActorID: ptr("actor-1"),
			Action: action, ResourceType: resourceType, ResourceID: ptr("res-1"), Outcome: outcome,
			UserAgent: "ua", RequestID: ptr("req-1"), Metadata: `{"k":"v"}`,
		})
		reqNoErr(t, appendErr, "append audit "+action)
		return ev
	}
	ev1 := appendEvent(&tenantA.ID, now.Add(1*time.Second), "instance.create", domain.AuditSuccess, "instance")
	ev2 := appendEvent(&tenantA.ID, now.Add(2*time.Second), "instance.update", domain.AuditSuccess, "instance")
	ev3 := appendEvent(&tenantA.ID, now.Add(3*time.Second), "instance.delete", domain.AuditFailure, "instance")
	ev4 := appendEvent(&tenantA.ID, now.Add(4*time.Second), "user.create", domain.AuditSuccess, "user")
	ev5 := appendEvent(&tenantA.ID, now.Add(5*time.Second), "user.delete", domain.AuditSuccess, "user")
	for i, ev := range []domain.AuditEvent{ev1, ev2, ev3, ev4, ev5} {
		reqEqual(t, ev.ChainSeq, int64(i+1), "audit chain seq")
	}
	if ev2.PrevHash != ev1.EventHash || ev5.PrevHash != ev4.EventHash {
		t.Fatal("audit prev_hash linkage broken")
	}
	reqNoErr(t, st.Audit().VerifyChain(ctx, &scopeA), "verify chain A")
	evB1 := appendEvent(&tenantB.ID, now.Add(time.Second), "instance.create", domain.AuditSuccess, "instance")
	reqEqual(t, evB1.ChainSeq, int64(1), "tenant B chain seq independent")
	if evB1.PrevHash != "" {
		t.Fatalf("tenant B first prev_hash=%q", evB1.PrevHash)
	}
	evInstall := appendEvent(nil, now.Add(time.Second), "installation.bootstrap", domain.AuditSuccess, "installation")
	reqEqual(t, evInstall.ChainSeq, int64(1), "installation chain seq independent")
	reqNoErr(t, st.Audit().VerifyChain(ctx, &scopeB), "verify chain B")
	reqNoErr(t, st.Audit().VerifyChain(ctx, nil), "verify installation chain")
	// Duplicate chain_seq for same chain rejected by unique partial index.
	reqErr(t, env.Exec(t, `INSERT INTO audit_events (id, tenant_id, ts, actor_type, action, resource_type, outcome, metadata, chain_seq, prev_hash, event_hash) VALUES (?, ?, ?, 'system', 'dup', 'x', 'success', '{}', 1, '', ?)`,
		string(newID(t)), string(tenantA.ID), now.Add(6*time.Second), ev1.EventHash), "duplicate tenant chain_seq should fail")

	// Keyset pagination in reverse chronological order.
	page1, err := st.Audit().Query(ctx, scopeA, store.AuditFilter{Limit: 2})
	reqNoErr(t, err, "query page 1")
	if len(page1) != 2 || page1[0].ID != ev5.ID || page1[1].ID != ev4.ID {
		t.Fatalf("unexpected page1: %+v", page1)
	}
	page2, err := st.Audit().Query(ctx, scopeA, store.AuditFilter{Limit: 2, BeforeTS: &page1[1].TS, BeforeID: &page1[1].ID})
	reqNoErr(t, err, "query page 2")
	if len(page2) != 2 || page2[0].ID != ev3.ID || page2[1].ID != ev2.ID {
		t.Fatalf("unexpected page2: %+v", page2)
	}
	page3, err := st.Audit().Query(ctx, scopeA, store.AuditFilter{Limit: 2, BeforeTS: &page2[1].TS, BeforeID: &page2[1].ID})
	reqNoErr(t, err, "query page 3")
	if len(page3) != 1 || page3[0].ID != ev1.ID {
		t.Fatalf("unexpected page3: %+v", page3)
	}
	// Filters.
	action := "instance.update"
	filtered, err := st.Audit().Query(ctx, scopeA, store.AuditFilter{Limit: 10, Action: &action})
	reqNoErr(t, err, "query action filter")
	if len(filtered) != 1 || filtered[0].ID != ev2.ID {
		t.Fatalf("action filter mismatch: %+v", filtered)
	}
	outcome := domain.AuditFailure
	failed, err := st.Audit().Query(ctx, scopeA, store.AuditFilter{Limit: 10, Outcome: &outcome})
	reqNoErr(t, err, "query outcome filter")
	if len(failed) != 1 || failed[0].ID != ev3.ID {
		t.Fatalf("outcome filter mismatch: %+v", failed)
	}
	resourceType := "user"
	actorType := domain.ActorAdmin
	actorID := "actor-1"
	resourceID := "res-1"
	from := now.Add(3 * time.Second)
	to := now.Add(5 * time.Second)
	complex, err := st.Audit().Query(ctx, scopeA, store.AuditFilter{
		Limit: 10, ResourceType: &resourceType, ActorType: &actorType, ActorID: &actorID, ResourceID: &resourceID, From: &from, To: &to,
	})
	reqNoErr(t, err, "query complex filters")
	if len(complex) != 1 || complex[0].ID != ev4.ID {
		t.Fatalf("complex filter mismatch: %+v", complex)
	}
	crossTenant, err := st.Audit().Query(ctx, scopeB, store.AuditFilter{Limit: 10})
	reqNoErr(t, err, "query tenant B")
	if len(crossTenant) != 1 || crossTenant[0].ID != evB1.ID {
		t.Fatalf("tenant B query leaked/missed events: %+v", crossTenant)
	}
	// Cross-tenant scope validation fails closed.
	if _, err := st.Audit().Query(ctx, domain.TenantScope{}, store.AuditFilter{}); err == nil {
		t.Fatal("invalid empty scope accepted")
	}

	// Idempotency reservation lifecycle: pending insert, hash-bound completion,
	// single completion, pending-only release, and tenant isolation.
	pending := domain.IdempotencyRecord{
		ID: newID(t), TenantID: tenantA.ID, PrincipalID: "owner:test", EndpointScope: "v2:pending-scope",
		Key: "pending-key", RequestHash: "v2:pending-hash", CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	reqNoErr(t, st.Idempotency().Insert(ctx, pending), "insert pending idempotency record")
	gotPending, err := st.Idempotency().Get(ctx, scopeA, pending.PrincipalID, pending.EndpointScope, pending.Key)
	reqNoErr(t, err, "get pending idempotency record")
	if gotPending.ResponseStatus != nil || len(gotPending.ResponseBody) != 0 {
		t.Fatalf("pending idempotency record has a response: %+v", gotPending)
	}
	reqCode(t, st.Idempotency().Complete(ctx, scopeA, pending.PrincipalID, pending.EndpointScope, pending.Key, "v2:wrong-hash", 201, []byte(`{"wrong":true}`)), domain.ProblemNotFound, "complete with wrong request hash")
	reqNoErr(t, st.Idempotency().Complete(ctx, scopeA, pending.PrincipalID, pending.EndpointScope, pending.Key, "v2:pending-hash", 201, []byte(`{"ok":true}`)), "complete pending idempotency record")
	completed, err := st.Idempotency().Get(ctx, scopeA, pending.PrincipalID, pending.EndpointScope, pending.Key)
	reqNoErr(t, err, "get completed idempotency record")
	if completed.ResponseStatus == nil || *completed.ResponseStatus != 201 || string(completed.ResponseBody) != `{"ok":true}` {
		t.Fatalf("completed idempotency record mismatch: %+v", completed)
	}
	reqCode(t, st.Idempotency().Complete(ctx, scopeA, pending.PrincipalID, pending.EndpointScope, pending.Key, "v2:pending-hash", 202, nil), domain.ProblemNotFound, "double complete idempotency record")
	reqCode(t, st.Idempotency().DeletePending(ctx, scopeA, pending.PrincipalID, pending.EndpointScope, pending.Key), domain.ProblemNotFound, "delete completed idempotency record")
	pending2 := pending
	pending2.ID = newID(t)
	pending2.Key = "pending-key-2"
	reqNoErr(t, st.Idempotency().Insert(ctx, pending2), "insert second pending idempotency record")
	reqCode(t, st.Idempotency().DeletePending(ctx, scopeB, pending2.PrincipalID, pending2.EndpointScope, pending2.Key), domain.ProblemNotFound, "cross-tenant delete pending")
	reqNoErr(t, st.Idempotency().DeletePending(ctx, scopeA, pending2.PrincipalID, pending2.EndpointScope, pending2.Key), "delete pending idempotency record")
	_, err = st.Idempotency().Get(ctx, scopeA, pending2.PrincipalID, pending2.EndpointScope, pending2.Key)
	reqCode(t, err, domain.ProblemNotFound, "deleted pending idempotency record")

	// Tenant role locking is callable inside a transaction on both engines.
	reqNoErr(t, st.WithTx(ctx, func(tx store.Store) error {
		return tx.Roles().LockTenantRoles(ctx, scopeA)
	}), "lock tenant roles inside transaction")
}
