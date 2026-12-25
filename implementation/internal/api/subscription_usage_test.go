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

func TestM8SubscriptionUserinfoUsageAndCreationQuota(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "usagebase", []string{"uri", "xray"})

	// Create a user with a traffic quota at creation time.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "quotauser", "display_name": "Quota User", "access_profile_id": fx.profileID,
		"quotas": []map[string]any{{
			"period": "total", "limit_bytes": 1000, "reset_anchor": "1970-01-01T00:00:00Z", "action": "block_auth",
		}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user with quota: %d %s", resp.StatusCode, body)
	}
	var created struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Quotas []struct {
			Period     string `json:"period"`
			LimitBytes int64  `json:"limit_bytes"`
			Action     string `json:"action"`
		} `json:"quotas"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.User.ID == "" || len(created.Quotas) != 1 ||
		created.Quotas[0].Period != "total" || created.Quotas[0].LimitBytes != 1000 || created.Quotas[0].Action != "block_auth" {
		t.Fatalf("create user quota response: %s", body)
	}
	userID := created.User.ID

	// Convenience traffic_limit_bytes field creates a total quota too.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "convuser", "display_name": "Convenience User", "access_profile_id": fx.profileID,
		"traffic_limit_bytes": 2048,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"limit_bytes":2048`) || !strings.Contains(string(body), `"period":"total"`) {
		t.Fatalf("create user with traffic_limit_bytes: %d %s", resp.StatusCode, body)
	}

	// Invalid quota rejects the whole creation (no user created).
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "badmin", "display_name": "Bad User", "access_profile_id": fx.profileID,
		"quotas": []map[string]any{{
			"period": "hourly", "limit_bytes": -1, "reset_anchor": "1970-01-01T00:00:00Z", "action": "block_auth",
		}},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "bothlimits", "display_name": "Both", "access_profile_id": fx.profileID,
		"traffic_limit_bytes": 1024, "quotas": []map[string]any{{"period": "total", "limit_bytes": 2048}},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?limit=100", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), `"username":"badmin"`) || strings.Contains(string(body), `"username":"bothlimits"`) {
		t.Fatalf("failed quota creation left a user behind: %d %s", resp.StatusCode, body)
	}

	// Quota endpoint reflects the creation quota.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+userID+"/quota", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"limit_bytes":1000`) || !strings.Contains(string(body), `"period":"total"`) {
		t.Fatalf("get creation quota: %d %s", resp.StatusCode, body)
	}

	// Create subscription for the quota user and ingest accepted traffic.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	env := decodeBody[subscriptionEnvelope](t, body)
	token := env.Token
	subID := env.Subscription.ID

	ctx := context.Background()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := e.st.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	clockNow := e.clock.Now().UTC()
	ev := agentproto.UsageEvent{
		EventID: "userinfo-evt-1", AgentSequence: 1, InstanceID: fx.instanceID, UserID: userID,
		TxBytes: 300, RxBytes: 200, WindowStart: clockNow.Add(-10 * time.Second), WindowEnd: clockNow.Add(-9 * time.Second),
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

	anon := e.newClient()
	wantHeader := "upload=300; download=200; total=1000"
	for _, path := range []string{"/sub/v1/" + token, "/sub/v1/" + token + "/uri", "/sub/v1/" + token + "/xray"} {
		resp, body = e.request(anon, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("public %s: %d %s", path, resp.StatusCode, body)
		}
		if got := resp.Header.Get("Subscription-Userinfo"); got != wantHeader {
			t.Fatalf("%s Subscription-Userinfo=%q want %q", path, got, wantHeader)
		}
		etag := resp.Header.Get("ETag")
		resp, body = e.request(anon, http.MethodGet, path, nil, withHeader("If-None-Match", etag))
		if resp.StatusCode != http.StatusNotModified || resp.Header.Get("Subscription-Userinfo") != wantHeader {
			t.Fatalf("%s 304 status=%d header=%q", path, resp.StatusCode, resp.Header.Get("Subscription-Userinfo"))
		}
	}
	// Authenticated render also carries the userinfo header.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID+"/render?format=uri", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Subscription-Userinfo") != wantHeader {
		t.Fatalf("authenticated render userinfo: %d header=%q body=%s", resp.StatusCode, resp.Header.Get("Subscription-Userinfo"), body)
	}

	// Public usage endpoint returns JSON with the same report and safe headers.
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/usage", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"used_bytes":500`) ||
		!strings.Contains(string(body), `"total_bytes":1000`) || !strings.Contains(string(body), `"remaining_bytes":500`) ||
		!strings.Contains(string(body), `"has_quota":true`) || !strings.Contains(string(body), `"period":"total"`) {
		t.Fatalf("public usage: %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Subscription-Userinfo") != wantHeader || resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("public usage headers: %v", resp.Header)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID+"/usage", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"used_bytes":500`) {
		t.Fatalf("authenticated usage: %d %s", resp.StatusCode, body)
	}
	// Unknown/invalid usage paths fail closed and never echo the token.
	badToken := "h2mp_sub_00000000_" + strings.Repeat("B", 43)
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+badToken+"/usage", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	if strings.Contains(string(body), badToken) {
		t.Fatalf("public usage leaked token: %s", body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/usage?extra=1", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")

	// Exhausting the quota still blocks delivery and usage with the generic 404.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/users/"+userID+"/quota", map[string]any{
		"quotas": []map[string]any{{"period": "total", "limit_bytes": 100, "reset_anchor": "1970-01-01T00:00:00Z", "action": "block_auth"}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tighten quota: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/usage", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	if strings.Contains(string(body), token) {
		t.Fatalf("quota-denied usage leaked token: %s", body)
	}
}
