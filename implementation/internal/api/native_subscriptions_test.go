package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

func TestNativeSubscriptionFormatsPublicDeliveryAndGating(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "nativealice", []string{"uri", "clash", "singbox", "json", "xray", "singbox-full", "mihomo"})

	resp, body := e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Subscription struct {
			ID      string   `json:"id"`
			Formats []string `json:"formats"`
		} `json:"subscription"`
		Token    string            `json:"token"`
		URLPath  string            `json:"url_path"`
		URLPaths map[string]string `json:"url_paths"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode create: %v %s", err, body)
	}
	if len(created.Subscription.Formats) != 7 || created.Token == "" || !strings.HasPrefix(created.URLPath, "/sub/v1/") {
		t.Fatalf("create response=%s", body)
	}
	for _, format := range domain.NativeSubscriptionFormats() {
		path := created.URLPaths[format]
		if path != "/sub/v1/"+created.Token+"/"+format {
			t.Fatalf("native URL path for %s = %q", format, path)
		}
	}
	if strings.Contains(string(body), "token_hash") || strings.Contains(string(body), fx.secret) {
		t.Fatalf("create response leaked secret: %s", body)
	}

	anon := e.newClient()
	expectedType := map[string]string{
		domain.SubscriptionFormatXray:        "application/json",
		domain.SubscriptionFormatSingBoxFull: "application/json",
		domain.SubscriptionFormatMihomo:      "text/yaml",
	}
	expectedExt := map[string]string{
		domain.SubscriptionFormatXray:        "subscription.json",
		domain.SubscriptionFormatSingBoxFull: "subscription.json",
		domain.SubscriptionFormatMihomo:      "subscription.yaml",
	}
	for _, format := range domain.NativeSubscriptionFormats() {
		resp, body = e.request(anon, http.MethodGet, created.URLPaths[format], nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("public native %s: %d %s", format, resp.StatusCode, body)
		}
		if !strings.HasPrefix(resp.Header.Get("Content-Type"), expectedType[format]) {
			t.Fatalf("native %s content type=%q", format, resp.Header.Get("Content-Type"))
		}
		if !strings.Contains(resp.Header.Get("Content-Disposition"), expectedExt[format]) {
			t.Fatalf("native %s disposition=%q", format, resp.Header.Get("Content-Disposition"))
		}
		if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("native %s headers=%v", format, resp.Header)
		}
		lower := strings.ToLower(string(body))
		for _, bad := range []string{"insecure: true", `"insecure": true`, `"insecure":true`, "skip-cert-verify: true", `"allowinsecure":true`} {
			if strings.Contains(lower, bad) {
				t.Fatalf("native %s emitted %q:\n%s", format, bad, body)
			}
		}
		switch format {
		case domain.SubscriptionFormatXray:
			text := string(body)
			for _, want := range []string{`"protocol": "hysteria"`, `"version": 2`, `"hysteriaSettings"`, `"finalmask"`, `"balancers"`, `"burstObservatory"`, `"dns"`} {
				if !strings.Contains(text, want) {
					t.Fatalf("xray config missing %q:\n%s", want, text)
				}
			}
			if strings.Contains(text, `"protocol": "hysteria2"`) {
				t.Fatalf("xray config must not use hysteria2 outbound type")
			}
		case domain.SubscriptionFormatSingBoxFull:
			text := string(body)
			for _, want := range []string{`"type": "hysteria2"`, `"type": "selector"`, `"type": "urltest"`, `"clash_api"`, `"dns"`, `"route"`} {
				if !strings.Contains(text, want) {
					t.Fatalf("sing-box full config missing %q:\n%s", want, text)
				}
			}
		case domain.SubscriptionFormatMihomo:
			text := string(body)
			for _, want := range []string{"proxies:", "proxy-groups:", "type: select", "type: url-test", "type: fallback", "rules:", "dns:"} {
				if !strings.Contains(text, want) {
					t.Fatalf("mihomo config missing %q:\n%s", want, text)
				}
			}
		}
	}

	// Delivery analytics records the new formats (DB check constraint expanded by migration 0013).
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := e.st.Plans().ListDeliveryStats(context.Background(), scope, store.DeliveryStatsFilter{})
	if err != nil {
		t.Fatalf("list delivery stats: %v", err)
	}
	recorded := map[string]bool{}
	for _, stat := range stats {
		recorded[stat.Format] = true
	}
	for _, format := range domain.NativeSubscriptionFormats() {
		if !recorded[format] {
			t.Fatalf("delivery stats missing native format %q: %+v", format, stats)
		}
	}

	// Format gating still applies to native formats.
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/subscriptions/"+created.Subscription.ID, map[string]any{"formats": []string{"uri"}}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch formats: %d %s", resp.StatusCode, body)
	}
	for _, format := range domain.NativeSubscriptionFormats() {
		resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token+"/"+format, nil)
		expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	}

	// Revocation invalidates native URLs too.
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/subscriptions/"+created.Subscription.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token+"/xray", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
}

func TestInstanceConfigGeckoCongestionBandwidthEndToEndRedaction(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	if _, err := e.svc.Ops().EnsureLocalAgent(context.Background(), "default", "local", agentproto.ProtocolVersion, "0.8.0-m8", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	cfg := map[string]any{
		"listen":                  ":24443",
		"tls":                     map[string]any{"sni_guard": "strict", "sans": []string{"vpn.example.com"}},
		"auth":                    map[string]any{"type": "password", "password": "core-password-canary"},
		"obfs":                    map[string]any{"type": "gecko", "password": "gecko-obfs-canary", "min_packet_size": 600, "max_packet_size": 900},
		"congestion":              map[string]any{"type": "bbr", "bbr_profile": "aggressive"},
		"bandwidth":               map[string]any{"up_mbps": 100, "down_mbps": 200, "disable_loss_compensation": true},
		"ignore_client_bandwidth": true,
		"traffic_stats_port":      29041,
	}
	resp, body := e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{"name": "native-node", "config": cfg}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.Instance.ID == "" {
		t.Fatalf("create response: %s", body)
	}
	if strings.Contains(string(body), "core-password-canary") || strings.Contains(string(body), "gecko-obfs-canary") {
		t.Fatalf("create response leaked secret: %s", body)
	}
	instID := created.Instance.ID

	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instID+"/config/revisions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revisions: %d %s", resp.StatusCode, body)
	}
	text := string(body)
	for _, want := range []string{`"type":"gecko"`, `"min_packet_size":600`, `"max_packet_size":900`, `"bbr_profile":"aggressive"`, `"up_mbps":100`, `"down_mbps":200`, `"ignore_client_bandwidth":true`, `"password":"[REDACTED]"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("revisions missing %q: %s", want, text)
		}
	}
	if strings.Contains(text, "core-password-canary") || strings.Contains(text, "gecko-obfs-canary") {
		t.Fatalf("revisions leaked secret: %s", text)
	}

	// Desired state reaches Agent/Helper/Mode B with the new server YAML keys.
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	desired, err := e.svc.DesiredState(context.Background(), scope, domain.ID(instID), 1)
	if err != nil {
		t.Fatalf("desired state: %v", err)
	}
	for _, want := range []string{
		"obfs:\n  type: \"gecko\"\n  gecko:\n    password: \"gecko-obfs-canary\"\n    minPacketSize: 600\n    maxPacketSize: 900\n",
		"congestion:\n  type: \"bbr\"\n  bbrProfile: \"aggressive\"\n",
		"bandwidth:\n  up: \"100 mbps\"\n  down: \"200 mbps\"\n  disableLossCompensation: true\n",
		"ignoreClientBandwidth: true\n",
	} {
		if !strings.Contains(desired.ConfigYAML, want) {
			t.Fatalf("desired YAML missing %q:\n%s", want, desired.ConfigYAML)
		}
	}
	if err := core.VerifyConfigYAML(desired.ConfigYAML, desired.ConfigSHA256); err != nil {
		t.Fatalf("agent desired-state verification rejected new server YAML: %v", err)
	}

	// Redacted placeholder round-trip preserves the stored obfs password while
	// allowing other server settings to change.
	update := map[string]any{
		"listen": ":24443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"vpn.example.com"}},
		"auth":                    map[string]any{"type": "password", "password": "[REDACTED]"},
		"obfs":                    map[string]any{"type": "gecko", "password": "[REDACTED]", "min_packet_size": 600, "max_packet_size": 900},
		"congestion":              map[string]any{"type": "reno"},
		"bandwidth":               map[string]any{"up_mbps": 100, "down_mbps": 200, "disable_loss_compensation": true},
		"ignore_client_bandwidth": true,
		"traffic_stats_port":      29041,
	}
	// Auth password placeholder is not resolved for static password auth; use the real
	// auth password in this API-level revision test while obfs remains redacted.
	update["auth"] = map[string]any{"type": "password", "password": "core-password-canary"}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+instID+"/config", update, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create revision: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "gecko-obfs-canary") || strings.Contains(string(body), "core-password-canary") {
		t.Fatalf("revision response leaked secret: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instID+"/config/validate?against=active", update, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) {
		t.Fatalf("validate against active: %d %s", resp.StatusCode, body)
	}
	// Mark the first revision active in the test store so diagnostics exercises
	// the same active-document path used after Apply.
	revs, err := e.st.Configurations().ListByInstance(context.Background(), scope, domain.ID(instID))
	if err != nil || len(revs) == 0 {
		t.Fatalf("list config revisions: %v", err)
	}
	inst, err := e.st.Instances().Get(context.Background(), scope, domain.ID(instID))
	if err != nil {
		t.Fatal(err)
	}
	activeID := revs[0].ID
	inst.ActiveConfigID = &activeID
	if err := e.st.Instances().Update(context.Background(), scope, inst); err != nil {
		t.Fatal(err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instID+"/diagnostics", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("diagnostics: %d %s", resp.StatusCode, body)
	}
	for _, want := range []string{`"id":"obfs"`, "Gecko obfuscation is enabled", `"id":"congestion"`, "server bandwidth up=100 Mbps down=200 Mbps"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("diagnostics missing %q: %s", want, body)
		}
	}
	if strings.Contains(string(body), "gecko-obfs-canary") || strings.Contains(string(body), "core-password-canary") {
		t.Fatalf("diagnostics leaked secret: %s", body)
	}
}
