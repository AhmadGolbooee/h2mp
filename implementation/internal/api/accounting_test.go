package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestM7AccountingQuotaUsageGapSessionsAPI(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ctx := context.Background()
	if _, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.7.0-m7", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	// Create instance via API then mark running for kick tasks.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "m7api",
		"config": map[string]any{
			"listen": ":24445", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"localhost", "127.0.0.1"}},
			"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29002,
		},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
	}
	_ = json.Unmarshal(body, &created)
	tenant, _ := e.st.Tenants().GetBySlug(ctx, "default")
	scope, _ := domain.NewTenantScope(tenant.ID)
	instID := domain.ID(created.Instance.ID)
	inst, err := e.st.Instances().Get(ctx, scope, instID)
	if err != nil {
		t.Fatal(err)
	}
	inst.Status = domain.InstanceRunning
	if err := e.st.Instances().Update(ctx, scope, inst); err != nil {
		t.Fatal(err)
	}
	// Create user via API.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{"username": "m7user", "display_name": "M7 User"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user: %d %s", resp.StatusCode, body)
	}
	var userResp struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(body, &userResp)
	userID := userResp.User.ID
	// PUT/GET quota including zero-limit validation path.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/users/"+userID+"/quota", map[string]any{
		"quotas": []map[string]any{{"period": "daily", "limit_bytes": 0, "reset_anchor": "2026-01-01T00:00:00Z", "action": "disable"}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"limit_bytes":0`) || !strings.Contains(string(body), `"period":"daily"`) {
		t.Fatalf("put quota: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/users/"+userID+"/quota", map[string]any{
		"quotas": []map[string]any{{"period": "daily", "limit_bytes": 1000, "reset_anchor": "2026-01-01T00:00:00Z", "action": "block_auth"}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put quota 2: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+userID+"/quota", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"limit_bytes":1000`) {
		t.Fatalf("get quota: %d %s", resp.StatusCode, body)
	}
	// Ingest usage event through service and read user usage + aggregated usage.
	clockNow := e.clock.Now().UTC()
	ev := agentproto.UsageEvent{
		EventID: "api-evt-1", AgentSequence: 1, InstanceID: string(instID), UserID: userID,
		TxBytes: 100, RxBytes: 50, WindowStart: clockNow, WindowEnd: clockNow.Add(time.Second), Source: "core.traffic",
	}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, Source: ev.Source,
		WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	agent, err := e.st.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.IngestUsageBatch(ctx, scope, agent, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}}); err != nil {
		t.Fatal(err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+userID+"/usage", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"accepted_total_bytes":150`) || !strings.Contains(string(body), `"used_bytes":150`) {
		t.Fatalf("user usage: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/usage?granularity=hour&user_id="+userID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_bytes":150`) {
		t.Fatalf("query usage: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/usage/export?format=csv&user_id="+userID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/csv") || !strings.Contains(string(body), "tx_bytes,rx_bytes,total_bytes") {
		t.Fatalf("export usage: %d ct=%s body=%s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	// Reset usage audited; endpoint returns raw accepted totals preserved.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+userID+"/reset-usage", map[string]any{"reason": "api reset"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"accepted_total_bytes":150`) {
		t.Fatalf("reset usage: %d %s", resp.StatusCode, body)
	}
	// Gap query and evidence-based resolve.
	gapID, _ := domain.NewID()
	gap := domain.AccountingGap{
		ID: gapID, TenantID: tenant.ID, AgentID: agent.AgentID, UserID: func() *domain.ID { id := domain.ID(userID); return &id }(),
		InstanceID: &instID, Kind: "wal_overflow", Detail: "api gap", Status: domain.GapOpen, GapKey: "api-gap-1", CreatedAt: clockNow,
	}
	if _, err := e.st.Accounting().RecordGap(ctx, scope, gap); err != nil {
		t.Fatal(err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/accounting/gaps?status=open", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), string(gapID)) {
		t.Fatalf("list gaps: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/accounting/gaps/"+string(gapID)+"/resolve",
		map[string]any{"resolution": "verified", "evidence_sha256": strings.Repeat("c", 64)}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"reconciled"`) {
		t.Fatalf("resolve gap: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/accounting/gaps/"+string(gapID)+"/resolve",
		map[string]any{"resolution": "again", "evidence_sha256": strings.Repeat("d", 64)}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("double resolve status=%d body=%s", resp.StatusCode, body)
	}
	// Sessions list + internal kick enqueue API.
	uid := domain.ID(userID)
	if err := e.st.Accounting().UpsertOnlineSession(ctx, scope, domain.OnlineSession{
		TenantID: tenant.ID, InstanceID: instID, UserID: uid, OnlineCount: 2, ObservedAt: clockNow, UpdatedAt: clockNow,
	}); err != nil {
		t.Fatal(err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+string(instID)+"/sessions", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"online_count":2`) {
		t.Fatalf("list sessions: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+string(instID)+"/sessions/"+userID+"/kick", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), ops.TaskCoreSessionsKick) {
		t.Fatalf("kick session: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+userID+"/kick", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("kick user: %d %s", resp.StatusCode, body)
	}
	// Unauthenticated rejection and safety headers on new routes.
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/api/v1/usage", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("usage cache-control=%q", resp.Header.Get("Cache-Control"))
	}
}
