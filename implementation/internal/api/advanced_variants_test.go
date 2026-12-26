package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestAdvancedVariantDiagnosticsAndNativeECHGeckoHoppingEndToEnd(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	allFormats := []string{"uri", "clash", "singbox", "json", "xray", "singbox-full", "mihomo"}
	fx := setupM8Fixture(t, e, owner, "advancedalice", allFormats)

	// Server-side ECH + Gecko + bandwidth-capable config revision.
	cfg := map[string]any{
		"listen": ":24443",
		"tls": map[string]any{
			"sni_guard": "strict", "sans": []string{"vpn.example.com"},
			"ech": map[string]any{"enabled": true, "public_name": "public.example.com", "max_name_length": 8},
		},
		"auth":                    map[string]any{"type": "password", "password": "core-password-canary"},
		"obfs":                    map[string]any{"type": "gecko", "password": "gecko-obfs-canary", "min_packet_size": 600, "max_packet_size": 900},
		"ignore_client_bandwidth": false,
		"traffic_stats_port":      29001,
	}
	resp, body := e.request(owner, http.MethodPut, "/api/v1/instances/"+fx.instanceID+"/config", cfg, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create advanced config revision: %d %s", resp.StatusCode, body)
	}
	text := string(body)
	for _, leaked := range []string{"BEGIN ECH KEYS", "core-password-canary", "gecko-obfs-canary"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("config revision response leaked %q: %s", leaked, text)
		}
	}
	for _, want := range []string{`"ech"`, `"key_pem":"[REDACTED]"`, `"public_name":"public.example.com"`, `"key_configured":true`} {
		if !strings.Contains(text, want) {
			t.Fatalf("redacted config revision missing %q: %s", want, text)
		}
	}
	// Desired state delivers write-only ECH key material and server YAML ech.keyPath.
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	revs, err := e.st.Configurations().ListByInstance(context.Background(), scope, domain.ID(fx.instanceID))
	if err != nil || len(revs) == 0 {
		t.Fatalf("list config revisions: %v", err)
	}
	desired, err := e.svc.DesiredState(context.Background(), scope, domain.ID(fx.instanceID), revs[0].Generation)
	if err != nil {
		t.Fatalf("desired state: %v", err)
	}
	if !strings.Contains(desired.ConfigYAML, "ech:\n  keyPath: \"/etc/h2mp/instances/m8-node/tls/ech-keys.pem\"\n") {
		t.Fatalf("desired YAML missing ECH keyPath:\n%s", desired.ConfigYAML)
	}
	if desired.ECHKeyPEM == "" || !strings.Contains(desired.ECHKeyPEM, "BEGIN ECH KEYS") {
		t.Fatalf("desired state missing ECH key material")
	}

	// Profile template with explicit Brutal hints.
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/access-profiles/"+fx.profileID, map[string]any{
		"name": "M8 Profile", "description": "M8",
		"client_template": map[string]any{
			"name": "edge", "server": "vpn.example.com", "alpn": []string{"h3"},
			"bandwidth_up_mbps": 50, "bandwidth_down_mbps": 200,
		},
		"subscription_formats": allFormats, "instance_ids": []string{fx.instanceID}, "is_default": true,
	}, withCSRF(e, owner), withHeader("If-Match", `"`+itoa(fx.profileVer)+`"`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update profile template: %d %s", resp.StatusCode, body)
	}

	// Active applied hopping profile.
	ctx := context.Background()
	identity, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.13.8", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "advanced hop", "instance_id": fx.instanceID, "port_start": 20000, "port_end": 20010,
		"interval_mode": "fixed", "interval_seconds": 30, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	hopID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+hopID+"/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply hopping: %d %s", resp.StatusCode, body)
	}
	opID := decodeBody[struct {
		OperationID string `json:"operation_id"`
	}](t, body).OperationID
	completeM10Operation(t, e, ctx, scope, identity, opID, true, map[string]any{
		"table": "inet h2mp", "plan_sha256": strings.Repeat("2", 64), "chains": 2, "applied": true,
	})

	// Create subscription and inspect diagnostics.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[subscriptionEnvelope](t, body)
	subID, token := created.Subscription.ID, created.Token

	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID+"/diagnostics", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subscription diagnostics: %d %s", resp.StatusCode, body)
	}
	diagText := string(body)
	for _, leaked := range []string{fx.secret, "core-password-canary", "gecko-obfs-canary", "BEGIN ECH KEYS"} {
		if strings.Contains(diagText, leaked) {
			t.Fatalf("diagnostics leaked secret %q: %s", leaked, diagText)
		}
	}
	var diag struct {
		SubscriptionID string   `json:"subscription_id"`
		Formats        []string `json:"formats"`
		Diagnostics    struct {
			Cores []struct {
				Core     string `json:"core"`
				Variants []struct {
					ID         string `json:"id"`
					VariantKey string `json:"variant_key"`
					Effective  struct {
						Congestion string `json:"congestion"`
						Hopping    struct {
							Enabled   bool   `json:"enabled"`
							PortRange string `json:"port_range"`
							Mode      string `json:"mode"`
						} `json:"hopping"`
						Obfs struct {
							Type          string `json:"type"`
							MinPacketSize int    `json:"min_packet_size"`
							MaxPacketSize int    `json:"max_packet_size"`
							Experimental  bool   `json:"experimental"`
						} `json:"obfs"`
						TLS struct {
							Verification  string `json:"verification"`
							PinConfigured bool   `json:"pin_configured"`
							Insecure      bool   `json:"insecure"`
						} `json:"tls"`
						ECH struct {
							Enabled bool   `json:"enabled"`
							Source  string `json:"source"`
						} `json:"ech"`
					} `json:"effective"`
					Compatibility struct {
						Status       string `json:"status"`
						Experimental bool   `json:"experimental"`
					} `json:"compatibility"`
				} `json:"variants"`
				Excluded []struct {
					Key    string `json:"key"`
					Reason struct {
						Code string `json:"code"`
					} `json:"reason"`
				} `json:"excluded"`
			} `json:"cores"`
			Formats []struct {
				Format              string `json:"format"`
				ExactRepresentation bool   `json:"exact_representation"`
				Deprecated          bool   `json:"deprecated"`
				InertForHysteria2   bool   `json:"inert_for_hysteria2"`
			} `json:"formats"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(body, &diag); err != nil {
		t.Fatalf("decode diagnostics: %v", err)
	}
	if diag.SubscriptionID != subID || len(diag.Diagnostics.Cores) != 3 {
		t.Fatalf("diagnostics metadata: %+v", diag)
	}
	expectedCounts := map[string]int{"xray": 10, "singbox": 8, "mihomo": 8}
	excludedByCore := map[string]map[string]bool{}
	for _, c := range diag.Diagnostics.Cores {
		if len(c.Variants) != expectedCounts[c.Core] {
			t.Fatalf("%s variants=%d want %d", c.Core, len(c.Variants), expectedCounts[c.Core])
		}
		excludedByCore[c.Core] = map[string]bool{}
		for _, ex := range c.Excluded {
			excludedByCore[c.Core][ex.Reason.Code] = true
		}
		hopVariants := 0
		for _, v := range c.Variants {
			if v.Effective.Obfs.Type != "gecko" || v.Effective.Obfs.MinPacketSize != 600 || v.Effective.Obfs.MaxPacketSize != 900 || !v.Effective.Obfs.Experimental {
				t.Fatalf("%s gecko effective mismatch: %+v", c.Core, v)
			}
			if strings.HasSuffix(v.VariantKey, "-hop") {
				hopVariants++
				if !v.Effective.Hopping.Enabled || v.Effective.Hopping.PortRange != "20000-20010" || v.Effective.Hopping.Mode != "fixed" {
					t.Fatalf("%s hopping effective mismatch: %+v", c.Core, v)
				}
			} else if v.Effective.Hopping.Enabled {
				t.Fatalf("%s base variant unexpectedly has hopping: %+v", c.Core, v)
			}
			if !v.Effective.ECH.Enabled || v.Effective.ECH.Source != "server" {
				t.Fatalf("%s ECH effective mismatch: %+v", c.Core, v)
			}
			if !v.Effective.TLS.PinConfigured || v.Effective.TLS.Insecure || v.Effective.TLS.Verification == "system_ca" {
				t.Fatalf("%s TLS effective mismatch: %+v", c.Core, v)
			}
			if v.Compatibility.Status != "experimental" || !v.Compatibility.Experimental {
				t.Fatalf("%s gecko compatibility mismatch: %+v", c.Core, v)
			}
		}
		if hopVariants != expectedCounts[c.Core]/2 {
			t.Fatalf("%s hop variants=%d want %d", c.Core, hopVariants, expectedCounts[c.Core]/2)
		}
		if excludedByCore[c.Core]["ech_not_configured_on_server"] || excludedByCore[c.Core]["port_hopping_not_active"] || excludedByCore[c.Core]["brutal_bandwidth_not_configured"] || excludedByCore[c.Core]["brutal_ignored_by_server"] {
			t.Fatalf("%s has unexpected exclusions: %+v", c.Core, c.Excluded)
		}
		if c.Core == "xray" || c.Core == "singbox" {
			if !excludedByCore[c.Core]["tls_fragment_inert_for_quic"] {
				t.Fatalf("%s missing tls_fragment_inert_for_quic exclusion", c.Core)
			}
		} else if !excludedByCore[c.Core]["tls_fragment_unsupported_by_core"] {
			t.Fatalf("%s missing tls_fragment_unsupported_by_core exclusion", c.Core)
		}
		if c.Core != "xray" && !excludedByCore[c.Core]["reno_unsupported_by_core"] {
			t.Fatalf("%s missing reno_unsupported_by_core exclusion", c.Core)
		}
	}
	foundXrayFrag, foundSBFrag := false, false
	for _, f := range diag.Diagnostics.Formats {
		if f.Format == "xray-fragment" {
			foundXrayFrag = f.Deprecated && f.InertForHysteria2 && !f.ExactRepresentation
		}
		if f.Format == "singbox-full-fragment" {
			foundSBFrag = f.Deprecated && f.InertForHysteria2 && !f.ExactRepresentation
		}
	}
	if !foundXrayFrag || !foundSBFrag {
		t.Fatalf("fragment alias diagnostics missing: %+v", diag.Diagnostics.Formats)
	}

	// Public native delivery includes ECH, Gecko bounds, hopping and all Cartesian variants.
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/xray", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public xray: %d %s", resp.StatusCode, body)
	}
	xrayText := string(body)
	for _, want := range []string{`"echConfigList"`, `"packetSize": "600-900"`, `"brutalUp": "50 mbps"`, `"remotePorts": "20000-20010"`, `"bbrProfile": "conservative"`, `"bbrProfile": "aggressive"`, `"congestion": "reno"`} {
		if !strings.Contains(xrayText, want) {
			t.Fatalf("public xray missing %q", want)
		}
	}
	if strings.Contains(xrayText, "BEGIN ECH KEYS") || strings.Contains(strings.ToLower(xrayText), `"allowinsecure"`) {
		t.Fatalf("public xray leaked ECH private key or emitted allowInsecure")
	}

	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/singbox-full", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public singbox-full: %d %s", resp.StatusCode, body)
	}
	sbText := string(body)
	for _, want := range []string{`"min_packet_size": 600`, `"max_packet_size": 900`, `"server_ports": [`, `"hop_interval": "30s"`, `"certificate_public_key_sha256"`, `"up_mbps": 50`, `"down_mbps": 200`, `"type": "gecko"`, `"ech"`, `BEGIN ECH CONFIGS`} {
		if !strings.Contains(sbText, want) {
			t.Fatalf("public singbox-full missing %q", want)
		}
	}
	if strings.Contains(sbText, "BEGIN ECH KEYS") || strings.Contains(strings.ToLower(sbText), `"insecure": true`) || strings.Contains(sbText, `"record_fragment": true`) {
		t.Fatalf("public singbox-full leaked key or emitted insecure/inert fragment in normal format")
	}

	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/mihomo", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public mihomo: %d %s", resp.StatusCode, body)
	}
	mihomoText := string(body)
	for _, want := range []string{"obfs: \"gecko\"", "obfs-min-packet-size: 600", "obfs-max-packet-size: 900", "ports: \"20000-20010\"", "hop-interval: 30", "ech-opts:", "fingerprint:", "up: \"50 Mbps\"", "down: \"200 Mbps\""} {
		if !strings.Contains(mihomoText, want) {
			t.Fatalf("public mihomo missing %q", want)
		}
	}
	if strings.Contains(mihomoText, "BEGIN ECH KEYS") || strings.Contains(mihomoText, "skip-cert-verify: true") {
		t.Fatalf("public mihomo leaked key or disabled TLS verification")
	}

	// Deprecated fragment aliases remain importable for backward compatibility but are never recommended.
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/xray-fragment", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"type": "fragment"`) {
		t.Fatalf("xray-fragment compatibility alias: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/singbox-full-fragment", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"record_fragment": true`) {
		t.Fatalf("singbox-full-fragment compatibility alias: %d %s", resp.StatusCode, body)
	}
}

func itoa(v uint64) string {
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
