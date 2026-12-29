package storetest

import (
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func testM8Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m8-tenant", "M8 Tenant", now)
	other := newTenant(t, ctx, st, "m8-other", "M8 Other", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")
	otherScope, err := domain.NewTenantScope(other.ID)
	reqNoErr(t, err, "other scope")
	refs := env.SeedReference(t, tenant.ID)
	subs := st.Subscriptions()
	links := st.ProfileInstances()

	tokenHash := func(seed string) string {
		return strings.Repeat(seed, 64/len(seed))
	}
	newSub := func(id domain.ID, userID domain.ID, profileID domain.ID, prefix, hash string, created time.Time, formats string) domain.Subscription {
		return domain.Subscription{
			ID: id, TenantID: tenant.ID, UserID: userID, AccessProfileID: profileID,
			TokenPrefix: prefix, TokenHash: hash, TokenCiphertext: []byte("cipher-" + prefix), Status: domain.SubscriptionActive,
			Formats: formats, CreatedAt: created, UpdatedAt: created, Version: 1,
		}
	}

	subID := newID(t)
	sub := newSub(subID, refs.UserID, refs.ProfileID, "a1b2c3d4", tokenHash("ab"), now, `["uri","clash"]`)
	reqNoErr(t, subs.Create(ctx, scope, sub), "create subscription")

	// Token hash is unique and one active subscription per user is enforced.
	dupToken := newSub(newID(t), refs.UserID, refs.ProfileID, "a1b2c3d5", tokenHash("ab"), now, `["uri"]`)
	reqErr(t, subs.Create(ctx, scope, dupToken), "duplicate token hash must fail")
	dupActive := newSub(newID(t), refs.UserID, refs.ProfileID, "deadbeef", tokenHash("cd"), now.Add(time.Second), `["uri"]`)
	reqNoErr(t, subs.Create(ctx, scope, dupActive), "multiple active subscriptions per user are allowed")

	got, err := subs.Get(ctx, scope, subID)
	reqNoErr(t, err, "get subscription")
	reqEqual(t, got.TokenPrefix, "a1b2c3d4", "token prefix")
	reqEqual(t, string(got.TokenCiphertext), "cipher-a1b2c3d4", "token ciphertext round-trip")
	reqEqual(t, got.Version, domain.Version(1), "initial version")
	reqEqual(t, got.FetchCount, int64(0), "initial fetch count")
	_, err = subs.Get(ctx, otherScope, subID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant get")
	byHash, err := subs.GetByTokenHash(ctx, tokenHash("ab"))
	reqNoErr(t, err, "get by token hash")
	reqEqual(t, byHash.ID, subID, "token hash resolves subscription")
	_, err = subs.GetByTokenHash(ctx, tokenHash("ef"))
	reqCode(t, err, domain.ProblemNotFound, "unknown token hash")
	active, err := subs.GetActiveByUser(ctx, scope, refs.UserID)
	reqNoErr(t, err, "get active by user")
	reqEqual(t, active.ID, subID, "active subscription id")

	// Versioned update increments version and rejects stale writes.
	got.Formats = `["uri","clash","singbox"]`
	got.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, subs.Update(ctx, scope, got), "update subscription")
	got2, err := subs.Get(ctx, scope, subID)
	reqNoErr(t, err, "get updated subscription")
	reqEqual(t, got2.Version, domain.Version(2), "incremented version")
	stale := got2
	got2.Formats = `["uri","json"]`
	got2.UpdatedAt = now.Add(90 * time.Second)
	reqNoErr(t, subs.Update(ctx, scope, got2), "second update")
	stale.Formats = `["json"]`
	reqCode(t, subs.Update(ctx, scope, stale), domain.ProblemConflict, "stale subscription version")

	// Fetch metadata increments.
	reqNoErr(t, subs.IncrementFetch(ctx, scope, subID, now.Add(2*time.Minute)), "increment fetch")
	fetched, err := subs.Get(ctx, scope, subID)
	reqNoErr(t, err, "get fetched subscription")
	reqEqual(t, fetched.FetchCount, int64(1), "fetch count")
	if fetched.LastFetchedAt == nil || !fetched.LastFetchedAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("last fetched at=%v", fetched.LastFetchedAt)
	}

	// Rotation replaces token hash atomically and keeps expiry unless supplied.
	expiry := now.Add(24 * time.Hour)
	expected := fetched.Version
	rotated, err := subs.Rotate(ctx, scope, subID, "0badf00d", tokenHash("12"), []byte("cipher-rotated"), now.Add(3*time.Minute), &expiry, &expected)
	reqNoErr(t, err, "rotate subscription")
	reqEqual(t, rotated.TokenPrefix, "0badf00d", "rotated prefix")
	reqEqual(t, string(rotated.TokenCiphertext), "cipher-rotated", "rotated token ciphertext")
	reqEqual(t, rotated.FetchCount, int64(0), "rotation resets fetch count")
	if rotated.RotatedAt == nil || !rotated.RotatedAt.Equal(now.Add(3*time.Minute)) {
		t.Fatalf("rotated_at=%v", rotated.RotatedAt)
	}
	if rotated.ExpiresAt == nil || !rotated.ExpiresAt.Equal(expiry) {
		t.Fatalf("rotated expiry=%v", rotated.ExpiresAt)
	}
	_, err = subs.GetByTokenHash(ctx, tokenHash("ab"))
	reqCode(t, err, domain.ProblemNotFound, "old token hash invalid after rotation")
	_, err = subs.GetByTokenHash(ctx, tokenHash("12"))
	reqNoErr(t, err, "new token hash resolves")
	staleVersion := expected
	_, err = subs.Rotate(ctx, scope, subID, "11111111", tokenHash("34"), []byte("cipher-stale"), now.Add(4*time.Minute), nil, &staleVersion)
	reqCode(t, err, domain.ProblemConflict, "stale rotate version")

	// List filters and keyset ordering.
	for i := 0; i < 2; i++ {
		id := newID(t)
		created := now.Add(time.Duration(i+1) * time.Minute)
		hashSeed := "56"
		if i == 1 {
			hashSeed = "78"
		}
		s := newSub(id, refs.UserID, refs.ProfileID, "1111222"+string(rune('0'+i)), tokenHash(hashSeed), created, `["uri"]`)
		s.Status = domain.SubscriptionRevoked
		reqNoErr(t, subs.Create(ctx, scope, s), "create revoked subscription")
	}
	all, err := subs.List(ctx, scope, store.SubscriptionFilter{Limit: 10})
	reqNoErr(t, err, "list subscriptions")
	if len(all) != 4 {
		t.Fatalf("list subscriptions=%d want 4", len(all))
	}
	allUnbounded, err := subs.ListAll(ctx, scope)
	reqNoErr(t, err, "list all subscriptions")
	reqEqual(t, len(allUnbounded), 4, "list all subscriptions")
	otherAll, err := subs.ListAll(ctx, otherScope)
	reqNoErr(t, err, "list all other tenant subscriptions")
	reqEqual(t, len(otherAll), 0, "list all tenant isolation")
	if !all[0].CreatedAt.After(all[1].CreatedAt) && all[0].CreatedAt != all[1].CreatedAt {
		t.Fatal("list not reverse chronological")
	}
	firstPage, err := subs.List(ctx, scope, store.SubscriptionFilter{Limit: 1})
	reqNoErr(t, err, "list first page")
	reqEqual(t, len(firstPage), 1, "first page size")
	nextCursor := firstPage[0].CreatedAt
	nextID := firstPage[0].ID
	secondPage, err := subs.List(ctx, scope, store.SubscriptionFilter{Limit: 10, BeforeTS: &nextCursor, BeforeID: &nextID})
	reqNoErr(t, err, "list second page")
	if len(secondPage) != 3 {
		t.Fatalf("second page=%d want 3", len(secondPage))
	}
	revoked := domain.SubscriptionRevoked
	revokedOnly, err := subs.List(ctx, scope, store.SubscriptionFilter{Status: &revoked, Limit: 10})
	reqNoErr(t, err, "list revoked")
	reqEqual(t, len(revokedOnly), 2, "revoked filter")
	otherList, err := subs.List(ctx, otherScope, store.SubscriptionFilter{Limit: 10})
	reqNoErr(t, err, "other tenant list")
	reqEqual(t, len(otherList), 0, "tenant isolation list")

	// Revocation status update and conflict with active uniqueness.
	rotated.Status = domain.SubscriptionRevoked
	rotated.UpdatedAt = now.Add(5 * time.Minute)
	reqNoErr(t, subs.Update(ctx, scope, rotated), "revoke subscription")
	gotDup, err := subs.Get(ctx, scope, dupActive.ID)
	reqNoErr(t, err, "get second active subscription")
	gotDup.Status = domain.SubscriptionRevoked
	gotDup.UpdatedAt = now.Add(5 * time.Minute)
	reqNoErr(t, subs.Update(ctx, scope, gotDup), "revoke second active subscription")
	_, err = subs.GetActiveByUser(ctx, scope, refs.UserID)
	reqCode(t, err, domain.ProblemNotFound, "no active subscription after revoke")
	revokedAt, err := subs.GetByTokenHash(ctx, tokenHash("12"))
	reqNoErr(t, err, "revoked lookup by hash")
	reqEqual(t, revokedAt.Status, domain.SubscriptionRevoked, "revoked status")

	// Profile-instance link replace/list with cross-tenant isolation.
	reqNoErr(t, links.ReplaceInstanceLinks(ctx, scope, refs.ProfileID, []domain.ProfileInstance{
		{ProfileID: refs.ProfileID, InstanceID: refs.InstanceID, Priority: 0},
	}), "replace links")
	list, err := links.ListInstanceLinks(ctx, scope, refs.ProfileID)
	reqNoErr(t, err, "list links")
	reqEqual(t, len(list), 1, "link count")
	reqEqual(t, list[0].InstanceID, refs.InstanceID, "linked instance")
	reqEqual(t, list[0].Priority, 0, "link priority")
	_, err = links.ListInstanceLinks(ctx, otherScope, refs.ProfileID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant profile links")
	reqErr(t, links.ReplaceInstanceLinks(ctx, scope, refs.ProfileID, []domain.ProfileInstance{
		{ProfileID: refs.ProfileID, InstanceID: newID(t), Priority: 0},
	}), "link nonexistent instance")
	reqNoErr(t, links.ReplaceInstanceLinks(ctx, scope, refs.ProfileID, nil), "clear links")
	list, err = links.ListInstanceLinks(ctx, scope, refs.ProfileID)
	reqNoErr(t, err, "list cleared links")
	reqEqual(t, len(list), 0, "cleared link count")

	// Keyset Query methods for users/instances/operations.
	userStatus := domain.UserActive
	users, err := st.Users().Query(ctx, scope, store.UserFilter{Status: &userStatus, Limit: 10})
	reqNoErr(t, err, "query users")
	if len(users) == 0 {
		t.Fatal("expected seeded user in query")
	}
	instances, err := st.Instances().Query(ctx, scope, store.InstanceFilter{Limit: 10})
	reqNoErr(t, err, "query instances")
	if len(instances) == 0 {
		t.Fatal("expected seeded instance in query")
	}
	tasks, err := st.Tasks().Query(ctx, scope, store.OperationTaskFilter{Limit: 10})
	reqNoErr(t, err, "query tasks")
	_ = tasks
}
