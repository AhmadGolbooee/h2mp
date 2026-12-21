package domain_test

import (
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

func TestQuotaWindowUTCAnchorsAndMonthEndClamp(t *testing.T) {
	anchor, err := domain.ParseResetAnchor("2026-01-31T06:30:00Z")
	if err != nil {
		t.Fatalf("parse anchor: %v", err)
	}
	// Invalid anchors rejected.
	for _, bad := range []string{"", "2026-01-31T06:30:00+00:00", "2026-01-31T06:30:00.5Z", "2026-01-31 06:30:00Z"} {
		if _, err := domain.ParseResetAnchor(bad); err == nil {
			t.Fatalf("expected anchor %q rejected", bad)
		}
	}
	// Monthly window clamps to month end and advances from clamped date.
	start, end, err := domain.QuotaWindow(domain.QuotaMonthly, anchor, time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !start.Equal(time.Date(2026, 1, 31, 6, 30, 0, 0, time.UTC)) || !end.Equal(time.Date(2026, 2, 28, 6, 30, 0, 0, time.UTC)) {
		t.Fatalf("feb window=(%s,%s)", start, end)
	}
	start, end, _ = domain.QuotaWindow(domain.QuotaMonthly, anchor, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if !start.Equal(time.Date(2026, 2, 28, 6, 30, 0, 0, time.UTC)) || !end.Equal(time.Date(2026, 3, 31, 6, 30, 0, 0, time.UTC)) {
		t.Fatalf("mar window=(%s,%s)", start, end)
	}
	// Daily and weekly UTC boundaries.
	start, end, _ = domain.QuotaWindow(domain.QuotaDaily, anchor, time.Date(2026, 3, 1, 6, 29, 59, 0, time.UTC))
	if !start.Equal(time.Date(2026, 2, 28, 6, 30, 0, 0, time.UTC)) || !end.Equal(time.Date(2026, 3, 1, 6, 30, 0, 0, time.UTC)) {
		t.Fatalf("daily window=(%s,%s)", start, end)
	}
	// Total always zero window.
	start, end, _ = domain.QuotaWindow(domain.QuotaTotal, anchor, time.Now())
	if !start.IsZero() || !end.IsZero() {
		t.Fatalf("total window must be zero (%s,%s)", start, end)
	}
}

func makeQuota(id, period string, limit int64, action domain.QuotaAction, now time.Time) domain.TrafficQuota {
	parsed, _ := domain.ParseID(id)
	return domain.TrafficQuota{
		ID: parsed, TenantID: parsed, SubjectType: domain.QuotaSubjectUser, SubjectID: parsed,
		Period: domain.QuotaPeriod(period), LimitBytes: limit, ResetAnchor: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Action: action, Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
}

func TestEvaluateQuotaSetAtomicBoundaryZeroAndPrecedence(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	id := func(n int) string {
		// deterministic UUIDv7-shaped ids
		base := "01900000-0000-7000-8000-00000000000"
		return base + string(rune('0'+n))
	}
	_ = id
	// Use NewID to satisfy UUIDv7 validation.
	ids := make([]domain.ID, 4)
	for i := range ids {
		g, err := domain.NewID()
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = g
	}
	q := func(i int, period string, limit int64, action domain.QuotaAction) domain.TrafficQuota {
		return domain.TrafficQuota{
			ID: ids[i], TenantID: ids[0], SubjectType: domain.QuotaSubjectUser, SubjectID: ids[0],
			Period: domain.QuotaPeriod(period), LimitBytes: limit, ResetAnchor: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Action: action, Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
		}
	}
	// notify_only never blocks even at/over limit.
	decision, err := domain.EvaluateQuotaSet([]domain.TrafficQuota{q(0, "total", 100, domain.QuotaActionNotifyOnly)}, map[domain.ID]int64{ids[0]: 200}, 0, 0, now)
	if err != nil || !decision.Allowed || !decision.NotifyOnly {
		t.Fatalf("notify_only decision=%+v err=%v", decision, err)
	}
	// block_auth denies at exact boundary and precedence disable wins.
	quotas := []domain.TrafficQuota{
		q(0, "daily", 100, domain.QuotaActionBlockAuth),
		q(1, "total", 1000, domain.QuotaActionDisable),
	}
	decision, err = domain.EvaluateQuotaSet(quotas, map[domain.ID]int64{ids[0]: 100, ids[1]: 1000}, 0, 0, now)
	if err != nil || decision.Allowed || decision.Action != domain.QuotaActionDisable {
		t.Fatalf("precedence decision=%+v err=%v", decision, err)
	}
	// All quotas must pass atomically; notify_only doesn't rescue blocking.
	quotas = []domain.TrafficQuota{
		q(0, "daily", 1000, domain.QuotaActionNotifyOnly),
		q(1, "weekly", 500, domain.QuotaActionBlockAuth),
	}
	decision, _ = domain.EvaluateQuotaSet(quotas, map[domain.ID]int64{ids[0]: 2000, ids[1]: 401}, 0, 100, now)
	if decision.Allowed || decision.Action != domain.QuotaActionBlockAuth {
		t.Fatalf("atomic blocking decision=%+v", decision)
	}
	// Reservation fits exact remaining; one more byte denied.
	decision, _ = domain.EvaluateQuotaSet([]domain.TrafficQuota{q(0, "total", 100, domain.QuotaActionBlockAuth)}, map[domain.ID]int64{ids[0]: 40}, 0, 60, now)
	if !decision.Allowed {
		t.Fatalf("exact reservation should be allowed: %+v", decision)
	}
	decision, _ = domain.EvaluateQuotaSet([]domain.TrafficQuota{q(0, "total", 100, domain.QuotaActionBlockAuth)}, map[domain.ID]int64{ids[0]: 40}, 0, 61, now)
	if decision.Allowed {
		t.Fatalf("over remaining reservation should be denied")
	}
	// Zero quota denies any new auth/reservation and is exhausted at zero usage.
	decision, _ = domain.EvaluateQuotaSet([]domain.TrafficQuota{q(0, "total", 0, domain.QuotaActionBlockAuth)}, map[domain.ID]int64{ids[0]: 0}, 0, 0, now)
	if decision.Allowed {
		t.Fatalf("zero quota must deny")
	}
	decision, _ = domain.EvaluateQuotaSet([]domain.TrafficQuota{q(0, "total", 0, domain.QuotaActionNotifyOnly)}, map[domain.ID]int64{ids[0]: 0}, 0, 0, now)
	if !decision.Allowed || !decision.NotifyOnly {
		t.Fatalf("zero notify_only must not block: %+v", decision)
	}
	// Held reserved counts against quotas.
	decision, _ = domain.EvaluateQuotaSet([]domain.TrafficQuota{q(0, "total", 100, domain.QuotaActionBlockAuth)}, map[domain.ID]int64{ids[0]: 0}, 100, 1, now)
	if decision.Allowed {
		t.Fatalf("held reservation must count against quota")
	}
	// Usage payload hash is deterministic and field-sensitive.
	ev := domain.TrafficUsageEvent{
		EventID: "e1", AgentSequence: 1, InstanceID: ids[0], UserID: ids[1], TxBytes: 10, RxBytes: 20,
		Source: "core.traffic", RestartID: "r1", WindowStart: now, WindowEnd: now.Add(time.Second),
	}
	h1 := domain.UsagePayloadHash(ev)
	ev.TxBytes = 11
	h2 := domain.UsagePayloadHash(ev)
	if h1 == h2 || len(h1) != 64 || len(h2) != 64 {
		t.Fatalf("payload hash not field-sensitive: %s %s", h1, h2)
	}
}
