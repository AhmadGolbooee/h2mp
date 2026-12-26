package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
)

type fakeAccountingCP struct {
	mu       sync.Mutex
	agentID  string
	serverID string
	tenantID string
	targets  []agentproto.AccountingTarget
	events   []agentproto.UsageEvent
	fail     bool
}

func (f *fakeAccountingCP) Heartbeat(context.Context, string, agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
	return agentproto.HeartbeatResponse{ServerTime: time.Now().UTC(), NextHeartbeatSeconds: 15, ProtocolVersion: agentproto.ProtocolVersion,
		AgentID: f.agentID, ServerID: f.serverID, TenantID: f.tenantID}, nil
}
func (f *fakeAccountingCP) Poll(context.Context, string, agentproto.PollRequest) (agentproto.PollResponse, error) {
	return agentproto.PollResponse{Assignments: []agentproto.Assignment{}, ServerTime: time.Now().UTC()}, nil
}
func (f *fakeAccountingCP) Ack(context.Context, string, string, agentproto.AckRequest) (agentproto.AckResponse, error) {
	return agentproto.AckResponse{}, nil
}
func (f *fakeAccountingCP) Result(context.Context, string, string, agentproto.ResultRequest) (agentproto.ResultResponse, error) {
	return agentproto.ResultResponse{}, nil
}
func (f *fakeAccountingCP) Close() error { return nil }
func (f *fakeAccountingCP) AccountingTargets(context.Context, string) (agentproto.AccountingTargetsResponse, error) {
	return agentproto.AccountingTargetsResponse{Targets: f.targets, ServerTime: time.Now().UTC(), GeneratedAt: time.Now().UTC()}, nil
}
func (f *fakeAccountingCP) UploadUsage(_ context.Context, _ string, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return agentproto.UsageUploadResponse{}, errors.New("cp unavailable")
	}
	resp := agentproto.UsageUploadResponse{ServerTime: time.Now().UTC()}
	for _, ev := range req.Events {
		f.events = append(f.events, ev)
		resp.Results = append(resp.Results, agentproto.UsageEventResult{EventID: ev.EventID, Outcome: "applied"})
	}
	for _, gap := range req.Gaps {
		resp.AcceptedGapIDs = append(resp.AcceptedGapIDs, gap.GapID)
	}
	return resp, nil
}

func TestAgentAccountingManagerPollsCoreUploadsAndPreservesOutageWAL(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	agentID := mustTestID(t)
	serverID := mustTestID(t)
	tenantID := mustTestID(t)
	instanceID := mustTestID(t)
	userID := mustTestID(t)
	var mu sync.Mutex
	var tx, rx uint64
	stats := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		curTx, curRx := tx, rx
		mu.Unlock()
		switch r.URL.Path {
		case "/traffic":
			if r.URL.RawQuery != "" {
				t.Errorf("unexpected traffic query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{string(userID): map[string]uint64{"tx": curTx, "rx": curRx}})
		case "/online":
			_ = json.NewEncoder(w).Encode(map[string]int{string(userID): 1})
		default:
			http.NotFound(w, r)
		}
	}))
	defer stats.Close()
	stateDir := filepath.Join(t.TempDir(), "state")
	if err := prepareStateDir(stateDir); err != nil {
		t.Fatal(err)
	}
	if err := saveIdentity(stateDir, identityState{AgentID: string(agentID), ServerID: string(serverID), TenantID: string(tenantID)}); err != nil {
		t.Fatal(err)
	}
	cp := &fakeAccountingCP{agentID: string(agentID), serverID: string(serverID), tenantID: string(tenantID)}
	target := agentproto.AccountingTarget{
		InstanceID: string(instanceID), InstanceName: "m7node", TenantID: string(tenantID), ServerID: string(serverID),
		StatsListen: stats.Listener.Addr().String(), StatsSecret: secret, PollIntervalSeconds: 1,
	}
	cp.targets = []agentproto.AccountingTarget{target}
	cfg := DefaultConfig()
	cfg.ServerSocket = filepath.Join(t.TempDir(), "agent.sock")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "helper.sock")
	cfg.StateDir = stateDir
	cfg.PollWaitSeconds = 0
	cfg.LogLevel = "error"
	rt, err := NewRuntime(Options{Config: cfg, Client: cp})
	if err != nil {
		t.Fatal(err)
	}
	m, err := newAccountingManager(rt)
	if err != nil {
		t.Fatal(err)
	}
	rt.accounting = m
	m.targets = []agentproto.AccountingTarget{target}
	m.targetFetchedAt = time.Now().UTC()
	ctx := context.Background()
	now := time.Now().UTC()
	// First zero poll establishes baseline without event/gap.
	m.pollTarget(ctx, target, now)
	if m.PendingCount() != 0 {
		t.Fatalf("zero baseline created pending=%d gaps=%v", m.PendingCount(), m.wal.PendingGapKinds())
	}
	mu.Lock()
	tx, rx = 100, 50
	mu.Unlock()
	m.pollTarget(ctx, target, now.Add(time.Second))
	if m.wal.PendingEvents() != 1 {
		t.Fatalf("pending events=%d want 1", m.wal.PendingEvents())
	}
	// tick uploads batch and acks WAL.
	m.tick(ctx)
	if m.wal.PendingEvents() != 0 {
		t.Fatalf("pending after upload=%d", m.wal.PendingEvents())
	}
	cp.mu.Lock()
	if len(cp.events) != 1 || cp.events[0].TxBytes != 100 || cp.events[0].RxBytes != 50 || cp.events[0].UserID != string(userID) {
		t.Fatalf("uploaded events=%+v", cp.events)
	}
	cp.mu.Unlock()
	// CP outage: observed delta is durably retained in WAL across restart.
	cp.mu.Lock()
	cp.fail = true
	cp.mu.Unlock()
	mu.Lock()
	tx, rx = 180, 90
	mu.Unlock()
	m.pollTarget(ctx, target, now.Add(2*time.Second))
	m.tick(ctx)
	if m.wal.PendingEvents() != 1 {
		t.Fatalf("outage pending=%d want 1", m.wal.PendingEvents())
	}
	reopened, err := OpenAccountingWAL(stateDir, 0, 0, 0, nil)
	if err != nil || reopened.PendingEvents() != 1 {
		t.Fatalf("reopened pending=%d err=%v", reopened.PendingEvents(), err)
	}
	cp.mu.Lock()
	cp.fail = false
	cp.mu.Unlock()
	m.lastUploadTry = time.Time{}
	m.tick(ctx)
	if m.wal.PendingEvents() != 0 {
		t.Fatalf("pending after CP recovery=%d", m.wal.PendingEvents())
	}
	cp.mu.Lock()
	if len(cp.events) != 2 || cp.events[1].TxBytes != 80 || cp.events[1].RxBytes != 40 {
		t.Fatalf("recovered events=%+v", cp.events)
	}
	cp.mu.Unlock()
	// Invalid Core auth secret produces an explicit stats_unavailable gap
	// after two consecutive failures (never invents bytes). The first 401 must
	// force the next tick to refresh accounting targets immediately.
	badTarget := target
	badTarget.StatsSecret = "ffffffffffffffffffffffffffffffff"
	m.targetFetchedAt = now
	m.pollTarget(ctx, badTarget, now.Add(3*time.Second))
	if !m.targetFetchedAt.IsZero() {
		t.Fatalf("stats_unauthorized did not force accounting target refresh")
	}
	if len(m.wal.PendingGapKinds()) != 0 {
		t.Fatalf("gap recorded before third failure")
	}
	m.pollTarget(ctx, badTarget, now.Add(4*time.Second))
	if len(m.wal.PendingGapKinds()) != 0 {
		t.Fatalf("gap recorded before third failure")
	}
	m.pollTarget(ctx, badTarget, now.Add(5*time.Second))
	kinds := m.wal.PendingGapKinds()
	if len(kinds) != 1 || kinds[0] != "stats_unavailable" {
		t.Fatalf("stats failure gaps=%v", kinds)
	}
}

func TestAccountingUnauthorizedRefreshesTargetsWithoutGap(t *testing.T) {
	const oldSecret = "0123456789abcdef0123456789abcdef"
	const newSecret = "fedcba9876543210fedcba9876543210"
	agentID := mustTestID(t)
	serverID := mustTestID(t)
	tenantID := mustTestID(t)
	instanceID := mustTestID(t)
	stats := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != newSecret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/traffic":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case "/online":
			_ = json.NewEncoder(w).Encode(map[string]int{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer stats.Close()
	stateDir := filepath.Join(t.TempDir(), "state")
	if err := prepareStateDir(stateDir); err != nil {
		t.Fatal(err)
	}
	if err := saveIdentity(stateDir, identityState{AgentID: string(agentID), ServerID: string(serverID), TenantID: string(tenantID)}); err != nil {
		t.Fatal(err)
	}
	oldTarget := agentproto.AccountingTarget{
		InstanceID: string(instanceID), InstanceName: "m7node", TenantID: string(tenantID), ServerID: string(serverID),
		StatsListen: stats.Listener.Addr().String(), StatsSecret: oldSecret, PollIntervalSeconds: 5,
	}
	newTarget := oldTarget
	newTarget.StatsSecret = newSecret
	cp := &fakeAccountingCP{agentID: string(agentID), serverID: string(serverID), tenantID: string(tenantID), targets: []agentproto.AccountingTarget{newTarget}}
	cfg := DefaultConfig()
	cfg.ServerSocket = filepath.Join(t.TempDir(), "agent.sock")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "helper.sock")
	cfg.StateDir = stateDir
	cfg.PollWaitSeconds = 0
	cfg.LogLevel = "error"
	rt, err := NewRuntime(Options{Config: cfg, Client: cp})
	if err != nil {
		t.Fatal(err)
	}
	m, err := newAccountingManager(rt)
	if err != nil {
		t.Fatal(err)
	}
	rt.accounting = m
	now := time.Now().UTC()
	m.targets = []agentproto.AccountingTarget{oldTarget}
	m.targetFetchedAt = now
	m.nextDue[oldTarget.InstanceID] = now.Add(time.Hour)
	ctx := context.Background()
	// A cached old stats secret returns 401; this must not immediately create a gap.
	m.pollTarget(ctx, oldTarget, now)
	if m.targetFetchedAt.IsZero() != true {
		t.Fatalf("unauthorized did not force target refresh")
	}
	if len(m.wal.PendingGapKinds()) != 0 {
		t.Fatalf("unexpected gap after single unauthorized poll: %v", m.wal.PendingGapKinds())
	}
	// Next tick refreshes targets from CP and learns the new secret.
	m.tick(ctx)
	m.mu.Lock()
	gotSecret := m.targets[0].StatsSecret
	m.mu.Unlock()
	if gotSecret != newSecret {
		t.Fatalf("target secret not refreshed: got %q", gotSecret)
	}
	// A successful poll with the refreshed target resets the failure counter.
	m.mu.Lock()
	m.nextDue = map[string]time.Time{}
	m.mu.Unlock()
	m.pollTarget(ctx, newTarget, now.Add(time.Second))
	m.mu.Lock()
	failCount := m.failCount[newTarget.InstanceID]
	m.mu.Unlock()
	if failCount != 0 || len(m.wal.PendingGapKinds()) != 0 {
		t.Fatalf("refreshed poll failed: failCount=%d gaps=%v", failCount, m.wal.PendingGapKinds())
	}
}

func mustTestID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}
