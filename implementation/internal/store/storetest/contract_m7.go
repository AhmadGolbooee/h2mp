package storetest

import (
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func testM7Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m7-tenant", "M7 Tenant", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")
	refs := env.SeedReference(t, tenant.ID)
	acct := st.Accounting()

	// Quota zero limit allowed and unique active period enforced.
	quota := domain.TrafficQuota{
		ID: newID(t), TenantID: tenant.ID, SubjectType: domain.QuotaSubjectUser, SubjectID: refs.UserID,
		Period: domain.QuotaTotal, LimitBytes: 0, ResetAnchor: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Action: domain.QuotaActionBlockAuth, Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, acct.CreateQuota(ctx, scope, quota), "create zero quota")
	gotQuota, err := acct.GetQuota(ctx, scope, quota.ID)
	reqNoErr(t, err, "get quota")
	reqEqual(t, gotQuota.LimitBytes, int64(0), "zero quota stored")
	reqEqual(t, gotQuota.Enabled, true, "quota enabled")
	dup := quota
	dup.ID = newID(t)
	reqErr(t, acct.CreateQuota(ctx, scope, dup), "duplicate active quota must fail")
	quotas, err := acct.ListEnabledQuotasForUser(ctx, scope, refs.UserID, refs.ProfileID)
	reqNoErr(t, err, "list enabled quotas")
	reqEqual(t, len(quotas), 1, "enabled quota count")
	gotQuota.LimitBytes = 500
	gotQuota.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, acct.UpdateQuota(ctx, scope, gotQuota), "update quota")
	stale := gotQuota
	stale.UpdatedAt = now.Add(2 * time.Minute)
	reqCode(t, acct.UpdateQuota(ctx, scope, stale), domain.ProblemConflict, "stale quota version")
	reqNoErr(t, acct.DisableQuota(ctx, scope, quota.ID, now.Add(3*time.Minute)), "disable quota")
	quotas, err = acct.ListEnabledQuotasForUser(ctx, scope, refs.UserID, refs.ProfileID)
	reqNoErr(t, err, "list after disable")
	reqEqual(t, len(quotas), 0, "disabled quota excluded")

	// Events with source/restart metadata, usage windows and bucket query.
	win1 := time.Date(2026, 12, 21, 11, 15, 0, 0, time.UTC)
	makeEv := func(seq int64, id string, tx, rx int64, ws time.Time) domain.TrafficUsageEvent {
		return domain.TrafficUsageEvent{
			ID: newID(t), TenantID: tenant.ID, UserID: refs.UserID, InstanceID: refs.InstanceID,
			ServerID: refs.ServerID, AgentID: refs.AgentID, AgentSequence: seq, EventID: id,
			TxBytes: tx, RxBytes: rx, PayloadHash: "hash-" + id, WindowStart: ws, WindowEnd: ws.Add(5 * time.Second),
			ReceivedAt: now, Source: "core.traffic", RestartID: "run-1",
		}
	}
	res, err := acct.InsertUsageEvent(ctx, scope, makeEv(1, "m7-e1", 10, 20, win1))
	reqNoErr(t, err, "insert accounting event 1")
	reqEqual(t, res.Outcome, store.UsageApplied, "event 1 applied")
	res, err = acct.InsertUsageEvent(ctx, scope, makeEv(2, "m7-e2", 30, 40, win1.Add(2*time.Hour)))
	reqNoErr(t, err, "insert accounting event 2")
	reqEqual(t, res.Outcome, store.UsageApplied, "event 2 applied")
	start := win1.Truncate(time.Hour)
	end := start.Add(time.Hour)
	used, err := acct.UsageBytes(ctx, scope, refs.UserID, &start, &end)
	reqNoErr(t, err, "usage bytes window")
	reqEqual(t, used, int64(30), "window excludes later event")
	allUsed, err := acct.UsageBytes(ctx, scope, refs.UserID, nil, nil)
	reqNoErr(t, err, "usage bytes all")
	reqEqual(t, allUsed, int64(100), "all events total")
	byUser, err := acct.UsageDirectionTotalsByUser(ctx, scope, &refs.UserID, &refs.ServerID, nil, nil)
	reqNoErr(t, err, "usage direction totals by user")
	reqEqual(t, len(byUser), 1, "by-user row count")
	reqEqual(t, byUser[0].UserID, refs.UserID, "by-user user id")
	reqEqual(t, byUser[0].TxBytes, int64(40), "by-user tx total")
	reqEqual(t, byUser[0].RxBytes, int64(60), "by-user rx total")
	byUserWindow, err := acct.UsageDirectionTotalsByUser(ctx, scope, &refs.UserID, &refs.ServerID, &start, &end)
	reqNoErr(t, err, "usage direction totals by user window")
	reqEqual(t, len(byUserWindow), 1, "by-user window row count")
	reqEqual(t, byUserWindow[0].TxBytes, int64(10), "by-user window tx")
	reqEqual(t, byUserWindow[0].RxBytes, int64(20), "by-user window rx")
	otherServer := newID(t)
	byUserOther, err := acct.UsageDirectionTotalsByUser(ctx, scope, &refs.UserID, &otherServer, nil, nil)
	reqNoErr(t, err, "usage direction totals by other server")
	reqEqual(t, len(byUserOther), 0, "by-user other server empty")
	buckets, err := acct.QueryUsageBuckets(ctx, scope, domain.UsageFilter{UserID: &refs.UserID, From: &start, To: &end})
	reqNoErr(t, err, "query buckets")
	reqEqual(t, len(buckets), 1, "bucket window count")
	reqEqual(t, buckets[0].TxBytes, int64(10), "bucket tx")
	latestEvent, err := acct.LatestUsageEventAt(ctx, scope, refs.UserID)
	reqNoErr(t, err, "latest usage event")
	reqEqual(t, latestEvent != nil && latestEvent.Equal(now), true, "latest event timestamp")

	resetID := newID(t)
	reset := domain.UsageReset{
		ID: resetID, TenantID: tenant.ID, UserID: refs.UserID, ResetAt: now,
		PriorUsedBytes: 100, ActorID: "admin", Reason: "test reset", CreatedAt: now,
	}
	reqNoErr(t, acct.InsertUsageReset(ctx, scope, reset), "insert reset marker")
	latestReset, err := acct.LatestUsageReset(ctx, scope, refs.UserID)
	reqNoErr(t, err, "latest reset")
	reqEqual(t, latestReset != nil && latestReset.Equal(now), true, "latest reset timestamp")

	// Reservations: idempotency unique, sum active/held, versioned updates.
	resID := newID(t)
	reservation := domain.QuotaReservation{
		ID: resID, TenantID: tenant.ID, UserID: refs.UserID, InstanceID: &refs.InstanceID,
		IdempotencyKey: "decision:test-1", Source: domain.ReservationSourceLive, Status: domain.ReservationActive,
		AmountBytes: 200, CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute), Version: 1,
	}
	reqNoErr(t, acct.CreateReservation(ctx, scope, reservation), "create reservation")
	dupRes := reservation
	dupRes.ID = newID(t)
	reqErr(t, acct.CreateReservation(ctx, scope, dupRes), "duplicate reservation idempotency key must fail")
	gotRes, err := acct.GetReservationByIdempotency(ctx, scope, "decision:test-1")
	reqNoErr(t, err, "get reservation by idempotency")
	reqEqual(t, gotRes.ID, resID, "reservation idempotency lookup")
	totalReserved, err := acct.SumReservations(ctx, scope, refs.UserID)
	reqNoErr(t, err, "sum reservations")
	reqEqual(t, totalReserved, int64(200), "active reservation sum")
	gotRes.Status = domain.ReservationHeld
	gotRes.HeldBytes = 200
	reqNoErr(t, acct.UpdateReservation(ctx, scope, gotRes), "hold reservation")
	held, err := acct.ListReservations(ctx, scope, &refs.UserID, []domain.QuotaReservationStatus{domain.ReservationHeld}, 10)
	reqNoErr(t, err, "list held reservations")
	reqEqual(t, len(held), 1, "held reservation count")
	reqEqual(t, held[0].Status, domain.ReservationHeld, "held status")
	totalReserved, _ = acct.SumReservations(ctx, scope, refs.UserID)
	reqEqual(t, totalReserved, int64(200), "held reservation still counted")
	reqCode(t, acct.UpdateReservation(ctx, scope, gotRes), domain.ProblemConflict, "stale reservation version")

	// Gaps: idempotent key, affect query, evidence resolve, no delete.
	gapID := newID(t)
	gap := domain.AccountingGap{
		ID: gapID, TenantID: tenant.ID, AgentID: refs.AgentID, InstanceID: &refs.InstanceID, UserID: &refs.UserID,
		Kind: "wal_overflow", Detail: "test gap", Status: domain.GapOpen, GapKey: "test-gap-1", CreatedAt: now,
	}
	inserted, err := acct.RecordGap(ctx, scope, gap)
	reqNoErr(t, err, "record gap")
	reqEqual(t, inserted, true, "first gap inserted")
	dupGap := gap
	dupGap.ID = newID(t)
	inserted, err = acct.RecordGap(ctx, scope, dupGap)
	reqNoErr(t, err, "duplicate gap")
	reqEqual(t, inserted, false, "duplicate gap key ignored")
	affecting, err := acct.OpenGapsAffecting(ctx, scope, refs.UserID, refs.InstanceID)
	reqNoErr(t, err, "open gaps affecting")
	reqEqual(t, len(affecting), 1, "open gap count")
	evidence := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	reqNoErr(t, acct.ResolveGap(ctx, scope, gapID, "resolved with evidence", evidence, "admin", now.Add(time.Minute)), "resolve gap")
	affecting, _ = acct.OpenGapsAffecting(ctx, scope, refs.UserID, refs.InstanceID)
	reqEqual(t, len(affecting), 0, "resolved gap no longer open")
	gotGap, err := acct.GetGap(ctx, scope, gapID)
	reqNoErr(t, err, "get resolved gap")
	reqEqual(t, gotGap.Status, domain.GapReconciled, "gap reconciled")
	reqEqual(t, gotGap.EvidenceSHA256, evidence, "gap evidence preserved")
	reqCode(t, acct.ResolveGap(ctx, scope, gapID, "again", evidence, "admin", now.Add(2*time.Minute)), domain.ProblemConflict, "double resolve conflict")

	// Checkpoint monotonic max.
	cp := domain.AccountingCheckpoint{TenantID: tenant.ID, AgentID: refs.AgentID, HighestSequence: 5, LastReceivedAt: now, UpdatedAt: now}
	reqNoErr(t, acct.UpsertCheckpoint(ctx, scope, cp), "upsert checkpoint")
	cp.HighestSequence = 3
	cp.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, acct.UpsertCheckpoint(ctx, scope, cp), "upsert lower checkpoint")
	gotCP, err := acct.GetCheckpoint(ctx, scope, refs.AgentID)
	reqNoErr(t, err, "get checkpoint")
	reqEqual(t, gotCP.HighestSequence, int64(5), "checkpoint never decreases")

	// Online sessions and offline overrun/conflict idempotency.
	online := domain.OnlineSession{TenantID: tenant.ID, InstanceID: refs.InstanceID, UserID: refs.UserID, OnlineCount: 2, ObservedAt: now, UpdatedAt: now}
	reqNoErr(t, acct.UpsertOnlineSession(ctx, scope, online), "upsert online")
	online.OnlineCount = 1
	online.ObservedAt = now.Add(time.Second)
	online.UpdatedAt = now.Add(time.Second)
	reqNoErr(t, acct.UpsertOnlineSession(ctx, scope, online), "update online")
	count, err := acct.SumOnlineCount(ctx, scope, refs.UserID, &refs.InstanceID)
	reqNoErr(t, err, "sum online")
	reqEqual(t, count, int64(1), "online count")
	observed, err := acct.LatestOnlineObservedAt(ctx, scope, refs.UserID, &refs.InstanceID)
	reqNoErr(t, err, "latest online observed")
	reqEqual(t, observed != nil && observed.Equal(now.Add(time.Second)), true, "online observed timestamp")
	overrun := domain.OfflineOverrun{ID: "test-overrun-1", TenantID: tenant.ID, UserID: refs.UserID, InstanceID: &refs.InstanceID, Bytes: 50, RecordedAt: now, ReceivedAt: now}
	inserted, err = acct.InsertOfflineOverrun(ctx, scope, overrun)
	reqNoErr(t, err, "insert overrun")
	reqEqual(t, inserted, true, "overrun inserted")
	inserted, err = acct.InsertOfflineOverrun(ctx, scope, overrun)
	reqNoErr(t, err, "duplicate overrun")
	reqEqual(t, inserted, false, "overrun idempotent")
	overruns, err := acct.ListOfflineOverruns(ctx, scope, refs.UserID, 10)
	reqNoErr(t, err, "list overruns")
	reqEqual(t, len(overruns), 1, "overrun count")
	conflict := domain.OfflineConflict{ID: "test-conflict-1", TenantID: tenant.ID, UserID: refs.UserID, InstanceID: &refs.InstanceID, SnapshotBytes: 10, LocalBytes: 20, RecordedAt: now, ReceivedAt: now}
	inserted, err = acct.InsertOfflineConflict(ctx, scope, conflict)
	reqNoErr(t, err, "insert conflict")
	reqEqual(t, inserted, true, "conflict inserted")
	inserted, err = acct.InsertOfflineConflict(ctx, scope, conflict)
	reqNoErr(t, err, "duplicate conflict")
	reqEqual(t, inserted, false, "conflict idempotent")
}
