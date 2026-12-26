package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigInputGeckoRenderRedactionAndPlaceholder(t *testing.T) {
	in := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		Obfs:             &ObfsInput{Type: "GECKO", Password: "gecko-secret-2026"},
		TrafficStatsPort: 19011,
	}
	if err := ValidateConfigInput(&in); err != nil {
		t.Fatalf("gecko defaults rejected: %v", err)
	}
	if in.Obfs == nil || in.Obfs.Type != "gecko" || in.Obfs.MinPacketSize != 512 || in.Obfs.MaxPacketSize != 1200 {
		t.Fatalf("gecko normalization: %+v", in.Obfs)
	}
	rendered, err := RenderYAML(in, strings.Repeat("e", 64), "node-gecko")
	if err != nil {
		t.Fatalf("render gecko: %v", err)
	}
	want := "obfs:\n  type: \"gecko\"\n  gecko:\n    password: \"gecko-secret-2026\"\n    minPacketSize: 512\n    maxPacketSize: 1200\n"
	if !strings.Contains(rendered, want) {
		t.Fatalf("rendered YAML missing gecko block:\n%s", rendered)
	}
	red := RedactedConfig(in)
	raw, _ := json.Marshal(red)
	if strings.Contains(string(raw), "gecko-secret-2026") || !strings.Contains(string(raw), `"min_packet_size":512`) || !strings.Contains(string(raw), `"max_packet_size":1200`) {
		t.Fatalf("gecko redaction mismatch: %s", raw)
	}
	placeholder := in
	placeholder.Obfs = &ObfsInput{Type: "gecko", Password: "[REDACTED]", MinPacketSize: 512, MaxPacketSize: 1200}
	if err := ValidateConfigInput(&placeholder); err != nil {
		t.Fatalf("redacted gecko placeholder must pass validation: %v", err)
	}

	custom := in
	custom.Obfs = &ObfsInput{Type: "gecko", Password: "gecko-secret-2026", MinPacketSize: 600, MaxPacketSize: 900}
	customYAML, err := RenderYAML(custom, strings.Repeat("f", 64), "node-gecko")
	if err != nil {
		t.Fatalf("custom gecko render: %v", err)
	}
	if !strings.Contains(customYAML, "minPacketSize: 600\n    maxPacketSize: 900\n") {
		t.Fatalf("custom gecko sizes missing:\n%s", customYAML)
	}

	for _, bad := range []*ObfsInput{
		{Type: "other", Password: "gecko-secret-2026"},
		{Type: "gecko", Password: "short"},
		{Type: "gecko", Password: "gecko-secret-2026", MinPacketSize: 1000, MaxPacketSize: 500},
		{Type: "gecko", Password: "gecko-secret-2026", MinPacketSize: 1, MaxPacketSize: 2049},
		{Type: "salamander", Password: "salamander-secret", MinPacketSize: 512},
		{Password: "gecko-secret-2026"},
		{MinPacketSize: 512},
	} {
		invalid := in
		invalid.Obfs = bad
		if err := ValidateConfigInput(&invalid); err == nil {
			t.Fatalf("invalid obfs accepted: %+v", bad)
		}
	}
}

func TestConfigInputCongestionBandwidthRenderRedaction(t *testing.T) {
	in := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:                  AuthInput{Type: "password", Password: "strong-password-1"},
		Congestion:            &CongestionInput{Type: "BBR", BBRProfile: "AGGRESSIVE"},
		Bandwidth:             &BandwidthInput{UpMbps: 100, DownMbps: 200, DisableLossCompensation: true},
		IgnoreClientBandwidth: true,
		TrafficStatsPort:      19012,
	}
	if err := ValidateConfigInput(&in); err != nil {
		t.Fatalf("congestion/bandwidth rejected: %v", err)
	}
	if in.Congestion.Type != "bbr" || in.Congestion.BBRProfile != "aggressive" {
		t.Fatalf("congestion normalization: %+v", in.Congestion)
	}
	rendered, err := RenderYAML(in, strings.Repeat("a", 64), "node-bw")
	if err != nil {
		t.Fatalf("render congestion/bandwidth: %v", err)
	}
	for _, want := range []string{
		"congestion:\n  type: \"bbr\"\n  bbrProfile: \"aggressive\"\n",
		"bandwidth:\n  up: \"100 mbps\"\n  down: \"200 mbps\"\n  disableLossCompensation: true\n",
		"ignoreClientBandwidth: true\n",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered YAML missing %q:\n%s", want, rendered)
		}
	}
	red := RedactedConfig(in)
	raw, _ := json.Marshal(red)
	for _, want := range []string{`"congestion":{"bbr_profile":"aggressive","type":"bbr"}`, `"up_mbps":100`, `"down_mbps":200`, `"disable_loss_compensation":true`, `"ignore_client_bandwidth":true`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("redacted config missing %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "strong-password-1") {
		t.Fatalf("redacted config leaked password: %s", raw)
	}

	brutal := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		Congestion:       &CongestionInput{Type: "bbr", BBRProfile: "standard"},
		Bandwidth:        &BandwidthInput{UpMbps: 100, DownMbps: 200},
		TrafficStatsPort: 19013,
	}
	if err := ValidateConfigInput(&brutal); err != nil {
		t.Fatalf("brutal config rejected: %v", err)
	}
	brutalYAML, err := RenderYAML(brutal, strings.Repeat("d", 64), "node-brutal")
	if err != nil || !strings.Contains(brutalYAML, "ignoreClientBandwidth: false\n") || !strings.Contains(brutalYAML, "bandwidth:\n  up: \"100 mbps\"\n  down: \"200 mbps\"\n") {
		t.Fatalf("brutal render mismatch: %v\n%s", err, brutalYAML)
	}

	reno := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		Congestion:       &CongestionInput{Type: "reno"},
		TrafficStatsPort: 19013,
	}
	if err := ValidateConfigInput(&reno); err != nil {
		t.Fatalf("reno rejected: %v", err)
	}
	renoYAML, err := RenderYAML(reno, strings.Repeat("b", 64), "node-reno")
	if err != nil || !strings.Contains(renoYAML, "congestion:\n  type: \"reno\"\n") || strings.Contains(renoYAML, "bbrProfile") {
		t.Fatalf("reno render mismatch: %v\n%s", err, renoYAML)
	}

	for _, bad := range []ConfigInput{
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, Congestion: &CongestionInput{Type: "cubic"}, TrafficStatsPort: 19014},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, Congestion: &CongestionInput{Type: "bbr", BBRProfile: "turbo"}, TrafficStatsPort: 19014},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, Congestion: &CongestionInput{Type: "reno", BBRProfile: "standard"}, TrafficStatsPort: 19014},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, Bandwidth: &BandwidthInput{UpMbps: -1}, TrafficStatsPort: 19014},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, Bandwidth: &BandwidthInput{UpMbps: 100001}, TrafficStatsPort: 19014},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, Bandwidth: &BandwidthInput{DisableLossCompensation: true}, TrafficStatsPort: 19014},
	} {
		invalid := bad
		if err := ValidateConfigInput(&invalid); err == nil {
			t.Fatalf("invalid congestion/bandwidth accepted: %+v", bad)
		}
	}
}

func TestConfigInputLegacyYAMLStableWithoutNewCapabilities(t *testing.T) {
	in := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		TrafficStatsPort: 19015,
	}
	rendered, err := RenderYAML(in, strings.Repeat("c", 64), "node-legacy")
	if err != nil {
		t.Fatalf("render legacy: %v", err)
	}
	for _, forbidden := range []string{"obfs:", "congestion:", "bandwidth:", "ignoreClientBandwidth:"} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("legacy config unexpectedly rendered %q:\n%s", forbidden, rendered)
		}
	}
}
