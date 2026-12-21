package app_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type accountingEnv struct {
	*testEnv
	principal *app.Principal
	user      app.CreateUserResult
	instance  domain.HysteriaInstance
	agent     domain.LocalAgent
	scope     domain.TenantScope
	secret    string
	seq       int64
}

func newAccountingEnv(t *testing.T) *accountingEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "accounting.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := testAppConfig()
	cfg.QuotaReservationBytes = 200
	cfg.QuotaReservationTTL = 10 * time.Minute
	cfg.QuotaReservationRenew = 5 * time.Minute
	cfg.AccountingOnlineFresh = 30 * time.Second
	cfg.AccountingPollInterval = time.Second
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "test-m7"})
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{t: t, svc: svc, st: st, clock: clock, master: master, cfg: cfg, ctx: ctx}
	res := e.bootstrap()
	e.boot = res
	login, err := e.svc.Login(ctx, app.LoginInput{Username: res.AdminUsername, Password: res.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m7-test"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := e.svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := e.svc.ChangePassword(ctx, principal, res.OneTimePassword, "M7-Strong-Pass-2026!")
	if err != nil {
		t.Fatal(err)
	}
	_ = changed
	login2, err := e.svc.Login(ctx, app.LoginInput{Username: res.AdminUsername, Password: "M7-Strong-Pass-2026!", ClientIP: "127.0.0.1", UserAgent: "m7-test"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err = e.svc.AuthenticateSession(ctx, login2.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(res.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.7.0-m7", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatal(err)
	}
	instView, err := e.svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: "m7node",
		Config: core.ConfigInput{
			Listen: ":24443", TLS: core.TLSInput{SANs: []string{"localhost", "127.0.0.1"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29001,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	inst, err := e.st.Instances().Get(ctx, scope, instView.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	inst.Status = domain.InstanceRunning
	if err := e.st.Instances().Update(ctx, scope, inst); err != nil {
		t.Fatal(err)
	}
	inst, _ = e.st.Instances().Get(ctx, scope, instView.Instance.ID)
	userRes, err := e.svc.CreateUser(ctx, principal, app.CreateUserInput{Username: "alice", DisplayName: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	return &accountingEnv{
		testEnv: e, principal: principal, user: userRes, instance: inst, agent: agent, scope: scope, secret: userRes.Secret,
	}
}

func (e *accountingEnv) usageEvent(tx, rx int64, counterReset bool) agentproto.UsageEvent {
	e.seq++
	now := e.clock.Now().UTC()
	ev := agentproto.UsageEvent{
		EventID:       fmt.Sprintf("evt-%06d-%s", e.seq, e.user.User.ID.String()[:8]),
		AgentSequence: e.seq, InstanceID: string(e.instance.ID), UserID: string(e.user.User.ID),
		TxBytes: tx, RxBytes: rx, WindowStart: now, WindowEnd: now.Add(time.Second),
		CounterReset: counterReset, Source: "core.traffic",
	}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, CounterReset: ev.CounterReset,
		Source: ev.Source, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	return ev
}

func (e *accountingEnv) ingest(events ...agentproto.UsageEvent) agentproto.UsageUploadResponse {
	e.t.Helper()
	resp, err := e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, agentproto.UsageUploadRequest{Events: events})
	if err != nil {
		e.t.Fatalf("ingest: %v", err)
	}
	return resp
}

func (e *accountingEnv) setQuotas(inputs ...app.QuotaInput) []app.QuotaView {
	e.t.Helper()
	views, err := e.svc.ReplaceUserQuotas(e.ctx, e.principal, e.user.User.ID, inputs)
	if err != nil {
		e.t.Fatalf("replace quotas: %v", err)
	}
	return views
}

func (e *accountingEnv) decide(decisionID string) authd.CPDecisionResponse {
	e.t.Helper()
	resp, err := e.svc.DecideClientAuthWithDecision(e.ctx, string(e.instance.ID), "192.0.2.10:1234", "alice:"+e.secret, 0, decisionID)
	if err != nil {
		e.t.Fatalf("decision: %v", err)
	}
	return resp
}

func TestM7QuotaDecisionUsageResetGapAndKick(t *testing.T) {
	e := newAccountingEnv(t)
	daily := app.QuotaInput{Period: "daily", LimitBytes: 1000, ResetAnchor: "2026-01-01T00:00:00Z", Action: "block_auth"}
	monthly := app.QuotaInput{Period: "monthly", LimitBytes: 5000, ResetAnchor: "2026-01-01T00:00:00Z", Action: "disable"}
	views := e.setQuotas(daily, monthly)
	if len(views) != 2 {
		t.Fatalf("quota views=%+v", views)
	}
	// Allowed decision creates reservation 200; idempotent retry returns same id.
	dec := e.decide("dec-1")
	if !dec.Allow || dec.ReservationID == "" {
		t.Fatalf("expected allow with reservation: %+v", dec)
	}
	decAgain := e.decide("dec-1")
	if !decAgain.Allow || decAgain.ReservationID != dec.ReservationID {
		t.Fatalf("idempotent decision mismatch: %+v vs %+v", dec, decAgain)
	}
	reservations, err := e.st.Accounting().ListReservations(e.ctx, e.scope, &e.user.User.ID, nil, 20)
	if err != nil || len(reservations) != 1 {
		t.Fatalf("reservations=%d err=%v", len(reservations), err)
	}
	// Second connection reserves another 200.
	dec2 := e.decide("dec-2")
	if !dec2.Allow || dec2.ReservationID == "" || dec2.ReservationID == dec.ReservationID {
		t.Fatalf("second reservation: %+v", dec2)
	}
	// Ingest 750 bytes (tx 500 + rx 250). Monthly disable not exhausted yet,
	// daily block_auth exhausted at 750+400 > 1000 -> new auth denied, no kick,
	// user remains active.
	resp := e.ingest(e.usageEvent(500, 250, false))
	if len(resp.Results) != 1 || resp.Results[0].Outcome != "applied" {
		t.Fatalf("ingest result=%+v", resp.Results)
	}
	u, _ := e.st.Users().Get(e.ctx, e.scope, e.user.User.ID)
	if u.Status != domain.UserActive {
		t.Fatalf("block_auth must not disable user, status=%s", u.Status)
	}
	decDenied := e.decide("dec-3")
	if decDenied.Allow || decDenied.Reason != authd.ReasonQuotaExceeded || decDenied.QuotaAction != string(domain.QuotaActionBlockAuth) {
		t.Fatalf("block_auth denial=%+v", decDenied)
	}
	tasks, _ := e.st.Tasks().List(e.ctx, e.scope, 50)
	for _, task := range tasks {
		if task.Type == ops.TaskCoreSessionsKick {
			t.Fatalf("block_auth must not enqueue kick task")
		}
	}
	// Duplicate event idempotent; conflicting sequence/payload explicit conflict.
	first := e.usageEvent(1, 1, false)
	resp = e.ingest(first)
	if resp.Results[0].Outcome != "applied" {
		t.Fatalf("first applied=%+v", resp.Results[0])
	}
	if r := e.ingest(first); r.Results[0].Outcome != "duplicate" {
		t.Fatalf("duplicate outcome=%+v", r.Results[0])
	}
	conflict := e.usageEvent(2, 2, false)
	conflict.AgentSequence = first.AgentSequence
	conflict.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: conflict.EventID, AgentSequence: conflict.AgentSequence, InstanceID: domain.ID(conflict.InstanceID),
		UserID: domain.ID(conflict.UserID), TxBytes: conflict.TxBytes, RxBytes: conflict.RxBytes, Source: conflict.Source,
		WindowStart: conflict.WindowStart, WindowEnd: conflict.WindowEnd,
	})
	if r := e.ingest(conflict); r.Results[0].Outcome != "conflict" {
		t.Fatalf("conflict outcome=%+v", r.Results[0])
	}
	// Switch daily action to disable; next usage marks quota_exceeded and
	// enqueues a kick task for the running instance.
	e.setQuotas(app.QuotaInput{Period: "daily", LimitBytes: 1000, ResetAnchor: "2026-01-01T00:00:00Z", Action: "disable"},
		app.QuotaInput{Period: "monthly", LimitBytes: 5000, ResetAnchor: "2026-01-01T00:00:00Z", Action: "disable"})
	e.ingest(e.usageEvent(10, 10, false))
	u, _ = e.st.Users().Get(e.ctx, e.scope, e.user.User.ID)
	if u.Status != domain.UserQuotaExceeded {
		t.Fatalf("disable action must set quota_exceeded, status=%s", u.Status)
	}
	tasks, _ = e.st.Tasks().List(e.ctx, e.scope, 50)
	kickFound := false
	for _, task := range tasks {
		if task.Type == ops.TaskCoreSessionsKick && strings.HasPrefix(task.TargetID, string(e.instance.ID)+":") {
			kickFound = true
		}
	}
	if !kickFound {
		t.Fatalf("disable action must enqueue core.sessions.kick task; tasks=%+v", tasks)
	}
	// Reset usage is audited, preserves raw accepted totals and never releases
	// active/held reservations; status stays quota_exceeded until manual enable.
	beforeResets, _ := e.st.Accounting().ListReservations(e.ctx, e.scope, &e.user.User.ID, []domain.QuotaReservationStatus{domain.ReservationActive}, 20)
	view, err := e.svc.ResetUserUsage(e.ctx, e.principal, e.user.User.ID, "admin reset")
	if err != nil {
		t.Fatal(err)
	}
	if view.AcceptedTotal == 0 {
		t.Fatalf("raw accepted usage must be preserved after reset")
	}
	var dailyState *domain.QuotaUsageState
	for i := range view.Quotas {
		if view.Quotas[i].Quota.Period == domain.QuotaDaily {
			dailyState = &view.Quotas[i]
		}
	}
	if dailyState == nil || dailyState.UsedBytes != 0 || dailyState.ReservedBytes < 400 {
		t.Fatalf("daily state after reset=%+v reserved_total=%d", dailyState, view.ReservedBytes)
	}
	afterResets, _ := e.st.Accounting().ListReservations(e.ctx, e.scope, &e.user.User.ID, []domain.QuotaReservationStatus{domain.ReservationActive}, 20)
	if len(afterResets) != len(beforeResets) || len(afterResets) == 0 {
		t.Fatalf("reset must not release active reservations: before=%d after=%d", len(beforeResets), len(afterResets))
	}
	u, _ = e.st.Users().Get(e.ctx, e.scope, e.user.User.ID)
	if u.Status != domain.UserQuotaExceeded {
		t.Fatalf("reset must not auto re-enable disabled user")
	}
	// Manual enable does not override quota truth: reservations still count.
	if _, err := e.svc.SetUserEnabled(e.ctx, e.principal, e.user.User.ID, true); err != nil {
		t.Fatal(err)
	}
	// Advance beyond reservation TTL with no online evidence -> Held (still counted).
	e.clock.Advance(11 * time.Minute)
	if _, err := e.svc.SweepAccounting(e.ctx); err != nil {
		t.Fatal(err)
	}
	held, _ := e.st.Accounting().ListReservations(e.ctx, e.scope, &e.user.User.ID, []domain.QuotaReservationStatus{domain.ReservationHeld}, 20)
	if len(held) < 2 {
		t.Fatalf("expired unconfirmed reservations must become held, got %d", len(held))
	}
	// Fresh Agent online zero evidence is required to release held reservations.
	obsAt := e.clock.Now().UTC()
	resp, err = e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, agentproto.UsageUploadRequest{
		Online: []agentproto.OnlineObservation{{
			InstanceID: string(e.instance.ID), Counts: map[string]int64{string(e.user.User.ID): 0}, ObservedAt: obsAt,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Held reservations require no open gap affecting the user/instance
	// (evidence-based reconciliation); resolve the earlier conflict gap first.
	openGaps, _ := e.svc.ListAccountingGaps(e.ctx, e.principal, "open", 50)
	for _, gap := range openGaps {
		if _, err := e.svc.ResolveAccountingGap(e.ctx, e.principal, gap.ID, "conflict triaged with evidence", strings.Repeat("b", 64)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.SweepAccounting(e.ctx); err != nil {
		t.Fatal(err)
	}
	remaining, _ := e.st.Accounting().ListReservations(e.ctx, e.scope, &e.user.User.ID, []domain.QuotaReservationStatus{domain.ReservationActive, domain.ReservationHeld}, 20)
	if len(remaining) != 0 {
		t.Fatalf("fresh zero-online evidence should release held reservations, remaining=%d", len(remaining))
	}
	// Evidence-based gap fail-closed and audited resolution.
	// Advance to a new day window so reset/held state does not dominate.
	e.clock.Advance(24 * time.Hour)
	gapResp, err := e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, agentproto.UsageUploadRequest{
		Gaps: []agentproto.UsageGap{{
			GapID: "gap-1", InstanceID: string(e.instance.ID), UserID: string(e.user.User.ID),
			Kind: "wal_overflow", Detail: "unknown usage interval", ObservedAt: e.clock.Now().UTC(),
		}},
	})
	if err != nil || len(gapResp.AcceptedGapIDs) != 1 {
		t.Fatalf("gap ingest=%+v err=%v", gapResp, err)
	}
	gaps, err := e.svc.ListAccountingGaps(e.ctx, e.principal, "open", 50)
	if err != nil || len(gaps) == 0 {
		t.Fatalf("gaps=%+v err=%v", gaps, err)
	}
	gapBlocked := e.decide("dec-gap")
	if gapBlocked.Allow || gapBlocked.Reason != authd.ReasonAccountingGap {
		t.Fatalf("gap must fail closed: %+v", gapBlocked)
	}
	evidence := strings.Repeat("a", 64)
	resolved, err := e.svc.ResolveAccountingGap(e.ctx, e.principal, gaps[0].ID, "verified with Agent WAL evidence", evidence)
	if err != nil || resolved.Status != domain.GapReconciled || resolved.EvidenceSHA256 != evidence {
		t.Fatalf("resolve gap=%+v err=%v", resolved, err)
	}
	// Audited reset/override/gap actions present.
	events, _ := e.st.Audit().List(e.ctx, &e.scope, 1000)
	actions := map[string]bool{}
	for _, ev := range events {
		actions[ev.Action] = true
	}
	for _, want := range []string{"user.usage.reset", "quota.exhausted", "accounting.gap.recorded", "accounting.gap.reconciled", "quota.reservation.created"} {
		if !actions[want] {
			t.Fatalf("missing audit action %q; actions=%v", want, actions)
		}
	}
}

func TestM7OutOfOrderLateSequenceGapEvidenceRetained(t *testing.T) {
	e := newAccountingEnv(t)
	e.seq = 0
	ev1 := e.usageEvent(10, 20, false)
	e.seq = 3
	ev4 := e.usageEvent(40, 50, false) // seq 4 arrives before 2/3
	r1 := e.ingest(ev1)
	r4 := e.ingest(ev4)
	if r1.Results[0].Outcome != "applied" || r4.Results[0].Outcome != "applied" {
		t.Fatalf("out-of-order initial outcomes=%+v / %+v", r1.Results, r4.Results)
	}
	gaps, err := e.svc.ListAccountingGaps(e.ctx, e.principal, "open", 20)
	if err != nil || len(gaps) == 0 {
		t.Fatalf("sequence gap not recorded: %+v err=%v", gaps, err)
	}
	// Late seq 2/3 apply once; gap remains audit evidence (never auto-deleted).
	e.seq = 1
	ev2 := e.usageEvent(11, 12, false)
	ev2.AgentSequence = 2
	// recompute hash for overridden sequence
	ev2.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev2.EventID, AgentSequence: ev2.AgentSequence, InstanceID: domain.ID(ev2.InstanceID),
		UserID: domain.ID(ev2.UserID), TxBytes: ev2.TxBytes, RxBytes: ev2.RxBytes, Source: ev2.Source,
		WindowStart: ev2.WindowStart, WindowEnd: ev2.WindowEnd,
	})
	e.seq = 2
	ev3 := e.usageEvent(13, 14, false)
	ev3.AgentSequence = 3
	ev3.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev3.EventID, AgentSequence: ev3.AgentSequence, InstanceID: domain.ID(ev3.InstanceID),
		UserID: domain.ID(ev3.UserID), TxBytes: ev3.TxBytes, RxBytes: ev3.RxBytes, Source: ev3.Source,
		WindowStart: ev3.WindowStart, WindowEnd: ev3.WindowEnd,
	})
	for _, ev := range []agentproto.UsageEvent{ev2, ev3} {
		resp := e.ingest(ev)
		if resp.Results[0].Outcome != "applied" {
			t.Fatalf("late event outcome=%+v", resp.Results[0])
		}
	}
	totals, _ := e.st.Usage().Totals(e.ctx, e.scope, e.user.User.ID)
	if totals.EventCount != 4 || totals.EventTx != 74 || totals.EventRx != 96 {
		t.Fatalf("totals after late events=%+v", totals)
	}
	openGaps, _ := e.svc.ListAccountingGaps(e.ctx, e.principal, "open", 20)
	if len(openGaps) == 0 {
		t.Fatalf("late events must not silently erase gap evidence")
	}
	// Replaying late event is duplicate/idempotent.
	if r := e.ingest(ev2); r.Results[0].Outcome != "duplicate" {
		t.Fatalf("late replay outcome=%+v", r.Results[0])
	}
}

func TestM7NotifyOnlyZeroQuotaAndOfflineReconcile(t *testing.T) {
	e := newAccountingEnv(t)
	// notify_only never blocks and never kicks.
	e.setQuotas(app.QuotaInput{Period: "total", LimitBytes: 50, ResetAnchor: "1970-01-01T00:00:00Z", Action: "notify_only"})
	e.ingest(e.usageEvent(100, 100, false))
	dec := e.decide("notify-1")
	if !dec.Allow {
		t.Fatalf("notify_only must allow auth: %+v", dec)
	}
	u, _ := e.st.Users().Get(e.ctx, e.scope, e.user.User.ID)
	if u.Status != domain.UserActive {
		t.Fatalf("notify_only must not disable user")
	}
	tasks, _ := e.st.Tasks().List(e.ctx, e.scope, 50)
	for _, task := range tasks {
		if task.Type == ops.TaskCoreSessionsKick {
			t.Fatalf("notify_only must not enqueue kick")
		}
	}
	// Zero quota blocks all new auth and is valid in storage.
	e.setQuotas(app.QuotaInput{Period: "total", LimitBytes: 0, ResetAnchor: "1970-01-01T00:00:00Z", Action: "block_auth"})
	dec = e.decide("zero-1")
	if dec.Allow || dec.Reason != authd.ReasonQuotaExceeded {
		t.Fatalf("zero quota decision=%+v", dec)
	}
	// Offline reconcile is idempotent, records overrun/conflict and held
	// reservation for valid tenant user/instance.
	now := e.clock.Now().UTC()
	report := authd.OfflineAccountingReport{
		InstanceID: string(e.instance.ID), TenantID: string(e.scope.TenantID), GeneratedAt: now,
		Reservations: []authd.OfflineReservation{{
			ID: "offline-res-1", UserID: string(e.user.User.ID), InstanceID: string(e.instance.ID),
			IdempotencyKey: "decision:offline-1", Status: "held", AmountBytes: 200,
			CreatedAt: now.Add(-20 * time.Minute), ExpiresAt: now.Add(-10 * time.Minute), HoldReason: "expired_uncertain",
		}},
		Overruns: []authd.OfflineOverrunReport{{
			ID: "offline-over-1", UserID: string(e.user.User.ID), InstanceID: string(e.instance.ID), Bytes: 77, RecordedAt: now,
		}},
		Conflicts: []authd.OfflineConflictReport{{
			ID: "offline-conf-1", UserID: string(e.user.User.ID), InstanceID: string(e.instance.ID),
			SnapshotBytes: 10, LocalBytes: 90, RecordedAt: now,
		}},
	}
	ack, err := e.svc.ReconcileOfflineAccounting(e.ctx, report)
	if err != nil || len(ack.AcceptedReservationIDs) != 1 || len(ack.AcceptedOverrunIDs) != 1 || len(ack.AcceptedConflictIDs) != 1 {
		t.Fatalf("reconcile ack=%+v err=%v", ack, err)
	}
	ack2, err := e.svc.ReconcileOfflineAccounting(e.ctx, report)
	if err != nil || len(ack2.AcceptedReservationIDs) != 1 {
		t.Fatalf("idempotent reconcile ack=%+v err=%v", ack2, err)
	}
	resList, _ := e.st.Accounting().ListReservations(e.ctx, e.scope, &e.user.User.ID, []domain.QuotaReservationStatus{domain.ReservationHeld}, 20)
	if len(resList) != 1 || resList[0].Source != domain.ReservationSourceOffline {
		t.Fatalf("offline held reservation=%+v", resList)
	}
	overruns, _ := e.st.Accounting().ListOfflineOverruns(e.ctx, e.scope, e.user.User.ID, 20)
	if len(overruns) != 1 || overruns[0].Bytes != 77 {
		t.Fatalf("overruns=%+v", overruns)
	}
}
