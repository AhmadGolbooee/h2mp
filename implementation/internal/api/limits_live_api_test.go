package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
)

func TestMonitoringLiveAPIAndSubscriptionConnectionLimitsAPI(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "limituser", []string{"uri"})
	ctx := context.Background()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := e.st.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now().UTC()
	// Seed accepted usage and authoritative online sessions.
	ev := agentproto.UsageEvent{
		EventID: "live-api-evt-1", AgentSequence: 1, InstanceID: fx.instanceID, UserID: fx.userID,
		TxBytes: 600, RxBytes: 300, WindowStart: now.Add(-10 * time.Second), WindowEnd: now.Add(-9 * time.Second),
		Source: "core.traffic",
	}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes,
		Source: ev.Source, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	if _, err := e.svc.IngestUsageBatch(ctx, scope, agent, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Accounting().UpsertOnlineSession(ctx, scope, domain.OnlineSession{
		TenantID: e.boot.TenantID, InstanceID: domain.ID(fx.instanceID), UserID: domain.ID(fx.userID),
		OnlineCount: 2, ObservedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	anon := e.newClient()
	resp, body := e.request(anon, http.MethodGet, "/api/v1/monitoring/live", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")

	resp, body = e.request(owner, http.MethodGet, "/api/v1/monitoring/live", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("monitoring live: %d %s", resp.StatusCode, body)
	}
	var live struct {
		ConnectedUsers              int     `json:"connected_users"`
		ActiveSessions              int64   `json:"active_sessions"`
		TotalUploadBytesPerSecond   float64 `json:"total_upload_bytes_per_second"`
		TotalDownloadBytesPerSecond float64 `json:"total_download_bytes_per_second"`
		OnlineDataStale             bool    `json:"online_data_stale"`
		Interfaces                  []struct {
			InstanceID      string `json:"instance_id"`
			ConnectedUsers  int    `json:"connected_users"`
			ActiveSessions  int64  `json:"active_sessions"`
			OnlineDataStale bool   `json:"online_data_stale"`
			History         []any  `json:"history"`
		} `json:"interfaces"`
		Users []struct {
			UserID   string `json:"user_id"`
			Sessions int64  `json:"sessions"`
		} `json:"users"`
	}
	if err := json.Unmarshal(body, &live); err != nil {
		t.Fatalf("decode live: %v body=%s", err, body)
	}
	if live.ConnectedUsers != 1 || live.ActiveSessions != 2 || live.OnlineDataStale ||
		live.TotalUploadBytesPerSecond != 10 || live.TotalDownloadBytesPerSecond != 5 ||
		len(live.Interfaces) != 1 || len(live.Users) != 1 || live.Users[0].Sessions != 2 {
		t.Fatalf("live response=%+v body=%s", live, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("live cache-control=%q", resp.Header.Get("Cache-Control"))
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+fx.instanceID+"/live", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"active_sessions":2`) {
		t.Fatalf("instance live: %d %s", resp.StatusCode, body)
	}

	// Create a subscription with an explicit limit through the API.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{
		"user_id": fx.userID, "formats": []string{"uri"}, "max_concurrent_connections": 2,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create limited subscription: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Subscription struct {
			ID                       string `json:"id"`
			Version                  uint64 `json:"version"`
			MaxConcurrentConnections int    `json:"max_concurrent_connections"`
		} `json:"subscription"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.Subscription.ID == "" {
		t.Fatalf("create subscription response: %s", body)
	}
	if created.Subscription.MaxConcurrentConnections != 2 {
		t.Fatalf("created limit=%d", created.Subscription.MaxConcurrentConnections)
	}
	subID := created.Subscription.ID
	// Two auth slots allowed, third rejected by live CP decision.
	for i := 0; i < 2; i++ {
		dec, err := e.svc.DecideClientAuthWithDecision(ctx, fx.instanceID, "192.0.2.10:1234", fx.username+":"+fx.secret, 0, "api-dec-"+string(rune('a'+i)))
		if err != nil || !dec.Allow {
			t.Fatalf("auth %d: %+v err=%v", i, dec, err)
		}
	}
	dec, err := e.svc.DecideClientAuthWithDecision(ctx, fx.instanceID, "192.0.2.10:1234", fx.username+":"+fx.secret, 0, "api-dec-c")
	if err != nil || dec.Allow || dec.Reason != authd.ReasonConnectionLimitReached {
		t.Fatalf("over-limit auth: %+v err=%v", dec, err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID+"/connections", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("connections endpoint: %d %s", resp.StatusCode, body)
	}
	var conns struct {
		ActiveConnections        int64 `json:"active_connections"`
		MaxConcurrentConnections int   `json:"max_concurrent_connections"`
		Reservations             []struct {
			Source string `json:"source"`
			Status string `json:"status"`
		} `json:"reservations"`
	}
	if err := json.Unmarshal(body, &conns); err != nil {
		t.Fatalf("decode connections: %v body=%s", err, body)
	}
	if conns.ActiveConnections != 2 || conns.MaxConcurrentConnections != 2 || len(conns.Reservations) != 2 {
		t.Fatalf("connections view=%+v", conns)
	}
	if strings.Contains(string(body), fx.secret) || strings.Contains(string(body), "api-dec-") {
		t.Fatalf("connections endpoint leaked secret/decision id: %s", body)
	}
	// PATCH limit to 0 unlimited; version updates.
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/subscriptions/"+subID, map[string]any{
		"max_concurrent_connections": 0,
	}, withCSRF(e, owner), withHeader("If-Match", `"`+strconvFormatUint(created.Subscription.Version)+`"`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch subscription limit: %d %s", resp.StatusCode, body)
	}
	var patched struct {
		MaxConcurrentConnections int    `json:"max_concurrent_connections"`
		Version                  uint64 `json:"version"`
	}
	if err := json.Unmarshal(body, &patched); err != nil || patched.MaxConcurrentConnections != 0 {
		t.Fatalf("patched subscription=%s err=%v", body, err)
	}
	// Negative limit rejected.
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/subscriptions/"+subID, map[string]any{
		"max_concurrent_connections": -1,
	}, withCSRF(e, owner), withHeader("If-Match", `"`+strconvFormatUint(patched.Version)+`"`))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("negative limit status=%d body=%s", resp.StatusCode, body)
	}
	// After setting unlimited, additional auths are allowed.
	for i := 0; i < 3; i++ {
		dec, err := e.svc.DecideClientAuthWithDecision(ctx, fx.instanceID, "192.0.2.10:1234", fx.username+":"+fx.secret, 0, "unlimited-"+string(rune('a'+i)))
		if err != nil || !dec.Allow {
			t.Fatalf("unlimited auth %d: %+v err=%v", i, dec, err)
		}
	}
}

func strconvFormatUint(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

var _ = time.Second
