package app_test

import (
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

func (e *accountingEnv) usageEventFor(userID, instanceID domain.ID, seq int64, tx, rx int64, at time.Time) agentproto.UsageEvent {
	ev := agentproto.UsageEvent{
		EventID:       "mon-" + string(instanceID)[:8] + "-" + string(userID)[:8] + "-" + time.Duration(seq).String(),
		AgentSequence: seq, InstanceID: string(instanceID), UserID: string(userID),
		TxBytes: tx, RxBytes: rx, WindowStart: at, WindowEnd: at.Add(time.Second),
		Source: "core.traffic",
	}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes,
		Source: ev.Source, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	return ev
}

func TestMonitoringLiveDedupPerInterfaceRatesHistoryAndStaleHandling(t *testing.T) {
	e := newAccountingEnv(t)
	inst2 := e.addInstance(t, "m7node2", 29002)
	e.linkProfileInstances(t, e.instance.ID, inst2.ID)
	now := e.clock.Now().UTC()
	bob, err := e.svc.CreateUser(e.ctx, e.principal, app.CreateUserInput{Username: "bobmon", DisplayName: "Bob Monitor"})
	if err != nil {
		t.Fatal(err)
	}

	// Accepted usage deltas for two users across two Interfaces.
	ev1 := e.usageEventFor(e.user.User.ID, e.instance.ID, 1, 600, 300, now.Add(-15*time.Second))
	ev2 := e.usageEventFor(e.user.User.ID, inst2.ID, 2, 1200, 900, now.Add(-15*time.Second))
	ev3 := e.usageEventFor(bob.User.ID, e.instance.ID, 3, 60, 60, now.Add(-15*time.Second))
	upload := agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev1, ev2, ev3}}
	if _, err := e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, upload); err != nil {
		t.Fatalf("ingest usage: %v", err)
	}
	// Duplicate telemetry replay must not double count live rates/totals.
	if _, err := e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, upload); err != nil {
		t.Fatalf("ingest duplicate usage: %v", err)
	}
	// Authoritative online observations: 2 sessions on Interface 1, 3 on
	// Interface 2 for alice; bob has 1 session on Interface 1. Duplicate replay
	// must be idempotent.
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 2, string(bob.User.ID): 1}, now)
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 2, string(bob.User.ID): 1}, now)
	e.observeOnline(inst2.ID, map[string]int64{string(e.user.User.ID): 3}, now)

	live, err := e.svc.GetMonitoringLive(e.ctx, e.principal)
	if err != nil {
		t.Fatalf("live: %v", err)
	}
	if live.OnlineDataStale || live.WindowSeconds != 60 || live.ConnectedUsers != 2 ||
		live.ActiveSessions != 6 {
		t.Fatalf("global summary=%+v", live)
	}
	if live.TxBytesWindow != 1860 || live.RxBytesWindow != 1260 ||
		live.TotalUploadBytesPerSecond != 31 || live.TotalDownloadBytesPerSecond != 21 {
		t.Fatalf("global totals traffic=%+v", live)
	}
	if len(live.Interfaces) != 2 || len(live.Users) != 2 {
		t.Fatalf("live interfaces=%d users=%d", len(live.Interfaces), len(live.Users))
	}
	var u, bobView *app.LiveUserView
	for i := range live.Users {
		item := &live.Users[i]
		if item.UserID == string(e.user.User.ID) {
			u = item
		}
		if item.UserID == string(bob.User.ID) {
			bobView = item
		}
	}
	if u == nil || u.Sessions != 5 || !u.Connected || len(u.Instances) != 2 {
		t.Fatalf("global dedup user=%+v", live.Users)
	}
	if bobView == nil || bobView.Sessions != 1 || !bobView.Connected || len(bobView.Instances) != 1 {
		t.Fatalf("second global user=%+v", live.Users)
	}
	byInstance := map[string]int64{}
	for _, item := range u.Instances {
		byInstance[item.InstanceID] = item.Sessions
	}
	if byInstance[string(e.instance.ID)] != 2 || byInstance[string(inst2.ID)] != 3 {
		t.Fatalf("per-instance sessions=%+v", byInstance)
	}
	for _, iface := range live.Interfaces {
		if iface.OnlineDataStale {
			t.Fatalf("interface unexpectedly stale=%+v", iface)
		}
		if len(iface.History) == 0 {
			t.Fatalf("interface history empty=%+v", iface)
		}
		switch iface.InstanceID {
		case string(e.instance.ID):
			if iface.ConnectedUsers != 2 || len(iface.Users) != 2 || iface.ActiveSessions != 3 ||
				iface.TotalUploadBytesPerSecond != 11 || iface.TotalDownloadBytesPerSecond != 6 {
				t.Fatalf("iface1=%+v", iface)
			}
		case string(inst2.ID):
			if iface.ConnectedUsers != 1 || len(iface.Users) != 1 || iface.ActiveSessions != 3 ||
				iface.TotalUploadBytesPerSecond != 20 || iface.TotalDownloadBytesPerSecond != 15 {
				t.Fatalf("iface2=%+v", iface)
			}
		default:
			t.Fatalf("unexpected interface %+v", iface)
		}
	}
	// Per-Interface service method agrees.
	one, err := e.svc.GetInstanceLive(e.ctx, e.principal, inst2.ID)
	if err != nil || one.InstanceID != string(inst2.ID) || one.ActiveSessions != 3 {
		t.Fatalf("instance live=%+v err=%v", one, err)
	}
	// Rate window excludes older accepted traffic.
	if _, err := e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, agentproto.UsageUploadRequest{
		Events: []agentproto.UsageEvent{e.usageEventFor(e.user.User.ID, e.instance.ID, 4, 999, 999, now.Add(-5*time.Minute))},
	}); err != nil {
		t.Fatal(err)
	}
	live, err = e.svc.GetMonitoringLive(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	if live.TxBytesWindow != 1860 || live.TotalUploadBytesPerSecond != 31 {
		t.Fatalf("old traffic leaked into live window: %+v", live)
	}

	// Core restart/disconnect observation zero clears sessions; existing
	// traffic remains reported with zero sessions.
	e.clock.Advance(5 * time.Second)
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 0, string(bob.User.ID): 0}, e.clock.Now().UTC())
	live, err = e.svc.GetMonitoringLive(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	if live.ActiveSessions != 3 || live.ConnectedUsers != 1 {
		t.Fatalf("after iface1 zero sessions=%+v", live)
	}
	for _, iface := range live.Interfaces {
		if iface.InstanceID == string(e.instance.ID) && iface.ActiveSessions != 0 {
			t.Fatalf("iface1 sessions not cleared: %+v", iface)
		}
	}
	// A new connection on Interface 1 appears after reconnect.
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 1}, e.clock.Now().UTC())
	live, err = e.svc.GetMonitoringLive(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	if live.ActiveSessions != 4 {
		t.Fatalf("after reconnect sessions=%d want 4", live.ActiveSessions)
	}

	// Agent outage/stale evidence: no fresh online observation -> stale flag
	// and zero live counts (no fabricated sessions).
	e.clock.Advance(2 * time.Minute)
	live, err = e.svc.GetMonitoringLive(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	if !live.OnlineDataStale || live.StaleInterfaces != 2 || live.ActiveSessions != 0 || live.ConnectedUsers != 0 {
		t.Fatalf("stale evidence not represented correctly: %+v", live)
	}
}

func TestMonitoringLiveNoTelemetryIsExplicitlyStaleAndZero(t *testing.T) {
	e := newAccountingEnv(t)
	live, err := e.svc.GetMonitoringLive(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	if !live.OnlineDataStale || live.StaleInterfaces != 1 || live.ConnectedUsers != 0 ||
		live.ActiveSessions != 0 || live.TxBytesWindow != 0 || live.RxBytesWindow != 0 ||
		live.TotalUploadBytesPerSecond != 0 || live.TotalDownloadBytesPerSecond != 0 {
		t.Fatalf("empty telemetry view fabricated data: %+v", live)
	}
	if len(live.Users) != 0 || len(live.Interfaces) != 1 || len(live.Interfaces[0].History) != 0 {
		t.Fatalf("empty telemetry shape: %+v", live)
	}
}
