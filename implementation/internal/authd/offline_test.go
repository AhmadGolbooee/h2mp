package authd

import (
	"crypto/ed25519"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
)

func TestOfflineLimitedSubscriptionFailsClosedWithoutLiveAuthority(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tenant, instance := "tenant-1", "instance-1"
	pepper := []byte(strings.Repeat("q", 32))
	verifier := CredentialLookupHash(pepper, tenant, "u-limited", "userpass", 1, "limited-secret")
	unlimitedVerifier := CredentialLookupHash(pepper, tenant, "u-unlimited", "userpass", 1, "unlimited-secret")
	users := []SnapshotUser{
		{
			ID: "u-limited", Username: "limited", Status: "active", SubscriptionID: "sub-1",
			MaxConcurrentConnections: 2,
			Credential:               &SnapshotCredential{Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256", Verifier: verifier},
		},
		{
			ID: "u-unlimited", Username: "unlimited", Status: "active",
			Credential: &SnapshotCredential{Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256", Verifier: unlimitedVerifier},
		},
	}
	payload := SnapshotPayload{
		Format: SnapshotFormat, SnapshotID: "snap-limits", TenantID: tenant, InstanceID: instance,
		Version: 1, IssuedAt: now, TTLSeconds: 900,
		Policy:         SnapshotPolicy{Mode: "http", FailClosed: true, OfflineSnapshotTTLSeconds: 900},
		VerifierPepper: CredentialPepperHex(pepper), Users: users,
	}
	envelope, err := SignSnapshot(priv, payload)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewSnapshotCache(CacheOptions{
		InstanceID: instance, TenantID: tenant, PublicKey: pub,
		Now: func() time.Time { return now }, Monotonic: func() time.Duration { return 0 },
		MaxSkew: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Apply(envelope); err != nil {
		t.Fatal(err)
	}
	if d := cache.Decide("limited:limited-secret"); d.Allow || d.Reason != ReasonConnectionLimitUnavailable {
		t.Fatalf("limited subscription offline decision must fail closed: %+v", d)
	}
	if d := cache.Decide("unlimited:unlimited-secret"); !d.Allow || d.Reason != ReasonOK {
		t.Fatalf("unlimited subscription offline decision=%+v", d)
	}
}

func offlineTestPayload(user SnapshotUser, now time.Time, quotas []SnapshotQuota) SnapshotPayload {
	return SnapshotPayload{
		Format: SnapshotFormat, SnapshotID: "snap-1", TenantID: "tenant-1", InstanceID: "instance-1",
		Version: 1, IssuedAt: now, TTLSeconds: 900, Policy: SnapshotPolicy{Mode: "http", FailClosed: true, OfflineSnapshotTTLSeconds: 900},
		VerifierPepper: "0000000000000000000000000000000000000000000000000000000000000000",
		Users:          []SnapshotUser{user},
	}
}

func TestOfflineAccountingQuotaReservationOverrunAndRenewal(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ws, we, _ := domain.QuotaWindow(domain.QuotaDaily, anchor, now)
	policy := ReservationPolicy{AmountBytes: 200, TTL: 10 * time.Minute, Renew: 5 * time.Minute}
	dir := t.TempDir()
	ledger, err := OpenOfflineAccounting(dir, policy)
	if err != nil {
		t.Fatal(err)
	}
	quota := SnapshotQuota{
		ID: "01900000-0000-7000-8000-000000000001", SubjectType: "user", Period: "daily",
		LimitBytes: 1000, ResetAnchor: anchor, Action: "block_auth", BaselineUsedBytes: 0,
		WindowStart: ws, WindowEnd: we,
	}
	user := SnapshotUser{ID: "01900000-0000-7000-8000-000000000002", Username: "alice", Status: "active", Quotas: []SnapshotQuota{quota}}
	payload := offlineTestPayload(user, now, []SnapshotQuota{quota})
	local := OfflineLocalState{Available: true, FetchedAt: now}

	// Unavailable local state fails closed for quota-limited users.
	dec, ok := ledger.DecideOffline(payload, user, OfflineLocalState{}, policy, "d0", now)
	if ok || dec.Reason != ReasonAgentAccountingUnavailable {
		t.Fatalf("unavailable local: %+v ok=%v", dec, ok)
	}
	// Gap-blocked user fails closed.
	gapped := user
	gapped.GapBlocked = true
	dec, ok = ledger.DecideOffline(payload, gapped, local, policy, "d-gap", now)
	if ok || dec.Reason != ReasonAccountingGap {
		t.Fatalf("gap blocked: %+v ok=%v", dec, ok)
	}
	// First reservation allowed; idempotent retry returns same reservation id.
	dec, ok = ledger.DecideOffline(payload, user, local, policy, "d1", now)
	if !ok || dec.ReservationID == "" {
		t.Fatalf("first reservation denied: %+v", dec)
	}
	firstID := dec.ReservationID
	dec, ok = ledger.DecideOffline(payload, user, local, policy, "d1", now)
	if !ok || dec.ReservationID != firstID {
		t.Fatalf("idempotent reservation mismatch: %+v", dec)
	}
	if ledger.LocalReservationCount("active") != 1 {
		t.Fatalf("expected one active reservation, got %d", ledger.LocalReservationCount("active"))
	}
	// Second reservation consumes another 200 (reserved total 400).
	dec, ok = ledger.DecideOffline(payload, user, local, policy, "d2", now)
	if !ok {
		t.Fatalf("second reservation denied: %+v", dec)
	}
	// Local observed delta 700 => used 700 + reserved 400 > 1000 denies and
	// records overrun without inventing or dropping bytes.
	local.Deltas = []agentproto.LocalUsageDelta{{
		UserID: user.ID, InstanceID: "instance-1", WindowStart: ws, TxBytes: 700, RxBytes: 0,
		Pending: true, LastEventAt: now.Add(time.Minute),
	}}
	dec, ok = ledger.DecideOffline(payload, user, local, policy, "d3", now.Add(2*time.Minute))
	if ok || dec.Reason != ReasonQuotaExceeded {
		t.Fatalf("over quota should deny: %+v ok=%v", dec, ok)
	}
	// Renewal before expiry with confirmed Agent activity extends lease.
	renewNow := now.Add(6 * time.Minute)
	if err := ledger.RenewLocalReservations(local, renewNow); err != nil {
		t.Fatal(err)
	}
	if ledger.LocalReservationCount("active") != 2 {
		t.Fatalf("activity-confirmed reservations should renew")
	}
	// No activity + expiry -> Held (counted), never released.
	if err := ledger.RenewLocalReservations(OfflineLocalState{}, now.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ledger.LocalReservationCount("held") != 2 || ledger.LocalReservationCount("active") != 0 {
		t.Fatalf("expired reservations must become held: active=%d held=%d", ledger.LocalReservationCount("active"), ledger.LocalReservationCount("held"))
	}
	// Held still blocks quota even with no new deltas.
	local.Deltas = nil
	dec, ok = ledger.DecideOffline(payload, user, local, policy, "d4", now.Add(31*time.Minute))
	if ok || dec.Reason != ReasonQuotaExceeded {
		t.Fatalf("held reservations must count: %+v ok=%v", dec, ok)
	}
	// Persistence: reopen ledger keeps reservations and overruns/conflicts.
	reopened, err := OpenOfflineAccounting(dir, policy)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.LocalReservationCount("held") != 2 {
		t.Fatalf("held reservations not persisted")
	}
	if !reopened.HasPending() {
		t.Fatalf("offline records should be pending reconcile")
	}
	reports := reopened.PendingReports()
	report, exists := reports["instance-1"]
	if !exists || len(report.Reservations) != 2 || len(report.Overruns) == 0 {
		t.Fatalf("pending report=%+v", reports)
	}
	// Ack removes reconciled records idempotently.
	ack := OfflineAccountingAck{AcceptedReservationIDs: []string{report.Reservations[0].ID}, AcceptedOverrunIDs: []string{}}
	if err := reopened.ApplyAck("instance-1", ack); err != nil {
		t.Fatal(err)
	}
	if reopened.LocalReservationCount("held") != 1 {
		t.Fatalf("ack did not remove accepted reservation")
	}
}

func TestOfflineAccountingLocalMaxConflictAndNotifyOnly(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ws, we, _ := domain.QuotaWindow(domain.QuotaDaily, anchor, now)
	policy := ReservationPolicy{AmountBytes: 100, TTL: 10 * time.Minute, Renew: 5 * time.Minute}
	ledger, err := OpenOfflineAccounting(t.TempDir(), policy)
	if err != nil {
		t.Fatal(err)
	}
	quota := SnapshotQuota{
		ID: "01900000-0000-7000-8000-000000000011", SubjectType: "user", Period: "daily",
		LimitBytes: 1000, ResetAnchor: anchor, Action: "block_auth", BaselineUsedBytes: 100,
		WindowStart: ws, WindowEnd: we,
	}
	user := SnapshotUser{ID: "01900000-0000-7000-8000-000000000012", Username: "bob", Status: "active", Quotas: []SnapshotQuota{quota}}
	payload := offlineTestPayload(user, now, []SnapshotQuota{quota})
	local := OfflineLocalState{Available: true, FetchedAt: now, Deltas: []agentproto.LocalUsageDelta{{
		UserID: user.ID, InstanceID: "instance-1", WindowStart: ws, TxBytes: 400, LastEventAt: now,
	}}}
	// baseline 100 + local 400 = 500 => local max 500.
	dec, ok := ledger.DecideOffline(payload, user, local, policy, "c1", now)
	if !ok {
		t.Fatalf("expected allow: %+v", dec)
	}
	// New signed snapshot has stale lower baseline 150, no new local deltas.
	local.Deltas = nil
	quota.BaselineUsedBytes = 150
	user.Quotas = []SnapshotQuota{quota}
	payload = offlineTestPayload(user, now.Add(time.Minute), []SnapshotQuota{quota})
	// Local max 500 wins, conflict recorded; reservation still allowed (500+100<=1000).
	dec, ok = ledger.DecideOffline(payload, user, local, policy, "c2", now.Add(time.Minute))
	if !ok {
		t.Fatalf("stale snapshot should still allow within quota: %+v", dec)
	}
	reports := ledger.PendingReports()
	if len(reports["instance-1"].Conflicts) == 0 {
		t.Fatalf("expected recorded conflict for stale CP baseline")
	}
	// notify_only never blocks even over limit and still records overrun.
	notifyQuota := quota
	notifyQuota.LimitBytes = 200
	notifyQuota.Action = "notify_only"
	notifyQuota.BaselineUsedBytes = 50
	notifyUser := SnapshotUser{ID: user.ID, Username: user.Username, Status: "active", Quotas: []SnapshotQuota{notifyQuota}}
	notifyPayload := offlineTestPayload(notifyUser, now, []SnapshotQuota{notifyQuota})
	localNotify := OfflineLocalState{Available: true, FetchedAt: now, Deltas: []agentproto.LocalUsageDelta{{
		UserID: user.ID, InstanceID: "instance-1", WindowStart: ws, TxBytes: 500, LastEventAt: now,
	}}}
	dec, ok = ledger.DecideOffline(notifyPayload, notifyUser, localNotify, policy, "n1", now)
	if !ok {
		t.Fatalf("notify_only must not block: %+v", dec)
	}
	// Zero quota blocking always denies.
	zeroQuota := quota
	zeroQuota.LimitBytes = 0
	zeroQuota.BaselineUsedBytes = 0
	zeroUser := SnapshotUser{ID: user.ID, Username: user.Username, Status: "active", Quotas: []SnapshotQuota{zeroQuota}}
	zeroPayload := offlineTestPayload(zeroUser, now, []SnapshotQuota{zeroQuota})
	dec, ok = ledger.DecideOffline(zeroPayload, zeroUser, OfflineLocalState{Available: true, FetchedAt: now}, policy, "z1", now)
	if ok || dec.Reason != ReasonQuotaExceeded {
		t.Fatalf("zero quota must deny: %+v ok=%v", dec, ok)
	}
}
