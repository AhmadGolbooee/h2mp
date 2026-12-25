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
)

func TestM8ServerLiveStatsAPI(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "liveuser", []string{"uri"})
	ctx := context.Background()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := e.st.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	// Create a second user to prove stale online evidence is excluded.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "staleuser", "display_name": "Stale User", "access_profile_id": fx.profileID,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second user: %d %s", resp.StatusCode, body)
	}
	var second struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &second); err != nil || second.User.ID == "" {
		t.Fatalf("second user response: %s", body)
	}
	now := e.clock.Now().UTC()
	ev := agentproto.UsageEvent{
		EventID: "live-evt-1", AgentSequence: 1, InstanceID: fx.instanceID, UserID: fx.userID,
		TxBytes: 600, RxBytes: 300, WindowStart: now.Add(-15 * time.Second), WindowEnd: now.Add(-14 * time.Second),
		Source: "core.traffic",
	}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, Source: ev.Source,
		WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	if _, err := e.svc.IngestUsageBatch(ctx, scope, agent, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}}); err != nil {
		t.Fatalf("ingest usage: %v", err)
	}
	instID := domain.ID(fx.instanceID)
	if err := e.st.Accounting().UpsertOnlineSession(ctx, scope, domain.OnlineSession{
		TenantID: e.boot.TenantID, InstanceID: instID, UserID: domain.ID(fx.userID), OnlineCount: 2,
		ObservedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Accounting().UpsertOnlineSession(ctx, scope, domain.OnlineSession{
		TenantID: e.boot.TenantID, InstanceID: instID, UserID: domain.ID(second.User.ID), OnlineCount: 5,
		ObservedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	// Unauthenticated access is rejected.
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/api/v1/servers/"+string(agent.ServerID)+"/live", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")

	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+string(agent.ServerID)+"/live", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("server live: %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("live cache-control=%q", resp.Header.Get("Cache-Control"))
	}
	var live struct {
		ServerID                    string  `json:"server_id"`
		ServerName                  string  `json:"server_name"`
		WindowSeconds               int     `json:"window_seconds"`
		ConnectedUsers              int     `json:"connected_users"`
		ConnectedConnections        int64   `json:"connected_connections"`
		TotalUploadBytesPerSecond   float64 `json:"total_upload_bytes_per_second"`
		TotalDownloadBytesPerSecond float64 `json:"total_download_bytes_per_second"`
		OnlineDataStale             bool    `json:"online_data_stale"`
		Users                       []struct {
			UserID                 string   `json:"user_id"`
			Username               string   `json:"username"`
			Instances              []string `json:"instances"`
			OnlineConnections      int64    `json:"online_connections"`
			UploadBytesPerSecond   float64  `json:"upload_bytes_per_second"`
			DownloadBytesPerSecond float64  `json:"download_bytes_per_second"`
			TxBytesWindow          int64    `json:"tx_bytes_window"`
			RxBytesWindow          int64    `json:"rx_bytes_window"`
		} `json:"users"`
	}
	if err := json.Unmarshal(body, &live); err != nil {
		t.Fatalf("decode live: %v body=%s", err, body)
	}
	if live.ServerID != string(agent.ServerID) || live.WindowSeconds != 60 || live.ConnectedUsers != 1 ||
		live.ConnectedConnections != 2 || !live.OnlineDataStale {
		t.Fatalf("live summary: %+v body=%s", live, body)
	}
	if live.TotalUploadBytesPerSecond != 10 || live.TotalDownloadBytesPerSecond != 5 {
		t.Fatalf("live totals up=%v down=%v", live.TotalUploadBytesPerSecond, live.TotalDownloadBytesPerSecond)
	}
	if len(live.Users) != 1 {
		t.Fatalf("live users=%+v body=%s", live.Users, body)
	}
	u := live.Users[0]
	if u.UserID != fx.userID || u.Username != "liveuser" || u.OnlineConnections != 2 ||
		u.UploadBytesPerSecond != 10 || u.DownloadBytesPerSecond != 5 || u.TxBytesWindow != 600 || u.RxBytesWindow != 300 {
		t.Fatalf("live user=%+v", u)
	}
	if len(u.Instances) != 1 || u.Instances[0] != "m8-node" {
		t.Fatalf("live user instances=%v", u.Instances)
	}
	// Unknown server id is a generic 404 and never leaks cross-tenant data.
	missing, _ := domain.NewID()
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+string(missing)+"/live", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	if strings.Contains(string(body), fx.userID) {
		t.Fatalf("live not-found leaked data: %s", body)
	}
}
