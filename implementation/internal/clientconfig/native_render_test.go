package clientconfig

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"h2mp.local/h2mp/internal/domain"
)

func nativeInput(format string) Input {
	in := baseInput(format)
	in.Template = Template{BandwidthUpMbps: 50, BandwidthDownMbps: 200}
	in.Instances[0].ObfsType = "gecko"
	in.Instances[0].ObfsPassword = "obfs-secret-2026"
	in.Instances[0].ObfsMinPacketSize = 512
	in.Instances[0].ObfsMaxPacketSize = 1200
	in.Instances[0].CertificateFingerprint = strings.Repeat("a", 64)
	in.Instances[0].CertificatePublicKeySHA256 = base64.StdEncoding.EncodeToString(make([]byte, 32))
	in.Instances[0].HopPortStart = 20000
	in.Instances[0].HopPortEnd = 20010
	in.Instances[0].HopIntervalSeconds = 30
	return in
}

func TestNativeFixtures(t *testing.T) {
	cases := []struct {
		format string
		file   string
	}{
		{domain.SubscriptionFormatXray, "xray.json"},
		{domain.SubscriptionFormatSingBoxFull, "singbox-full.json"},
		{domain.SubscriptionFormatMihomo, "mihomo.yaml"},
	}
	dir := filepath.Join("testdata", "native")
	if _, err := os.Stat(filepath.Join("internal", "clientconfig", "testdata", "native")); err == nil {
		dir = filepath.Join("internal", "clientconfig", "testdata", "native")
	}
	for _, tc := range cases {
		body, contentType, err := Render(nativeInput(tc.format))
		if err != nil {
			t.Fatalf("render %s: %v", tc.format, err)
		}
		wantType := "application/json; charset=utf-8"
		if tc.format == domain.SubscriptionFormatMihomo {
			wantType = "text/yaml; charset=utf-8"
		}
		if contentType != wantType {
			t.Fatalf("%s content type=%q want %q", tc.format, contentType, wantType)
		}
		fixturePath := filepath.Join(dir, tc.file)
		if os.Getenv("H2MP_UPDATE_NATIVE_FIXTURES") == "1" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fixturePath, body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fixture, err := os.ReadFile(fixturePath)
		if err != nil {
			t.Fatalf("read fixture %s: %v", tc.file, err)
		}
		if !bytes.Equal(bytes.TrimSpace(fixture), bytes.TrimSpace(body)) {
			t.Fatalf("native fixture %s drifted from renderer output:\nfixture:\n%s\nrendered:\n%s", tc.file, fixture, body)
		}
	}
}

func decodeNativeJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("native JSON parse: %v\n%s", err, body)
	}
	return doc
}

func decodeNativeYAML(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal(body, &doc); err != nil {
		t.Fatalf("native YAML parse: %v\n%s", err, body)
	}
	return doc
}

func assertNoInsecureNative(t *testing.T, name string, body []byte) {
	t.Helper()
	lower := strings.ToLower(string(body))
	for _, forbidden := range []string{
		`"insecure": true`, `"insecure":true`, "insecure: true", "insecure: 1",
		"skip-cert-verify: true", `"allowinsecure": true`, `"allowinsecure":true`,
	} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("%s emitted forbidden insecure setting %q:\n%s", name, forbidden, body)
		}
	}
}

func TestNativeRenderCuratedVariantsAndSafety(t *testing.T) {
	xrayBody, _, err := Render(nativeInput(domain.SubscriptionFormatXray))
	if err != nil {
		t.Fatalf("render xray: %v", err)
	}
	assertNoInsecureNative(t, "xray", xrayBody)
	if strings.Contains(string(xrayBody), `"protocol": "hysteria2"`) || strings.Contains(string(xrayBody), `"protocol":"hysteria2"`) {
		t.Fatalf("xray must use protocol hysteria with version 2, not hysteria2:\n%s", xrayBody)
	}
	var xrayDocs []map[string]any
	if err := json.Unmarshal(xrayBody, &xrayDocs); err != nil || len(xrayDocs) < 2 {
		t.Fatalf("xray JSON must be an array of complete configs: %v\n%s", err, xrayBody)
	}
	xray := xrayDocs[len(xrayDocs)-1]
	outbounds := xray["outbounds"].([]any)
	var hysteriaTags []string
	for _, raw := range outbounds {
		ob := raw.(map[string]any)
		if ob["protocol"] != "hysteria" {
			continue
		}
		tag := ob["tag"].(string)
		hysteriaTags = append(hysteriaTags, tag)
		settings := ob["settings"].(map[string]any)
		if settings["version"] != float64(2) || settings["address"] != "203.0.113.10" || settings["port"] != float64(443) {
			t.Fatalf("xray hysteria settings=%+v", settings)
		}
		stream := ob["streamSettings"].(map[string]any)
		if stream["method"] != "hysteria" || stream["security"] != "tls" {
			t.Fatalf("xray stream settings=%+v", stream)
		}
		tlsSettings := stream["tlsSettings"].(map[string]any)
		if tlsSettings["serverName"] != "vpn.example.com" || tlsSettings["pinnedPeerCertSha256"] != strings.Repeat("a", 64) {
			t.Fatalf("xray tlsSettings=%+v", tlsSettings)
		}
		if _, hasInsecure := tlsSettings["allowInsecure"]; hasInsecure {
			t.Fatalf("xray tlsSettings contains allowInsecure: %+v", tlsSettings)
		}
		hy := stream["hysteriaSettings"].(map[string]any)
		if hy["version"] != float64(2) || hy["auth"] != "alice:s3cret-pass" {
			t.Fatalf("xray hysteriaSettings=%+v", hy)
		}
		finalmask := stream["finalmask"].(map[string]any)
		udp := finalmask["udp"].([]any)
		if len(udp) == 0 {
			t.Fatalf("xray variant %s missing obfs finalmask", tag)
		}
		var obfsMask map[string]any
		for _, rawMask := range udp {
			mask := rawMask.(map[string]any)
			if mask["type"] == "salamander" {
				obfsMask = mask
			}
		}
		if obfsMask == nil {
			t.Fatalf("xray gecko must use salamander mask with packetSize: %+v", udp)
		}
		obfsSettings := obfsMask["settings"].(map[string]any)
		if obfsSettings["password"] != "obfs-secret-2026" || obfsSettings["packetSize"] != "512-1200" {
			t.Fatalf("xray obfs settings=%+v", obfsSettings)
		}
		quic := finalmask["quicParams"].(map[string]any)
		if _, ok := quic["congestion"]; !ok {
			t.Fatalf("xray variant %s missing quicParams congestion", tag)
		}
	}
	if len(hysteriaTags) < 6 {
		t.Fatalf("xray expected multiple curated variants, got %v", hysteriaTags)
	}
	// Reno is a real Xray capability variant; Brutal and hopping must be present only with explicit inputs.
	joinedTags := strings.Join(hysteriaTags, "\n")
	for _, want := range []string{"BBR standard", "BBR conservative", "BBR aggressive", "Reno fallback", "Brutal explicit bandwidth", "Port hopping BBR standard"} {
		if !strings.Contains(joinedTags, want) {
			t.Fatalf("xray variants missing %q: %v", want, hysteriaTags)
		}
	}
	routing := xray["routing"].(map[string]any)
	balancers := routing["balancers"].([]any)
	if len(balancers) != 1 {
		t.Fatalf("xray balancers=%+v", balancers)
	}
	balancer := balancers[0].(map[string]any)
	if balancer["fallbackTag"] != hysteriaTags[0] || balancer["strategy"].(map[string]any)["type"] != "leastPing" {
		t.Fatalf("xray balancer=%+v", balancer)
	}
	if _, ok := xray["observatory"]; !ok {
		t.Fatalf("xray missing observatory")
	}
	xrayDNS, ok := xray["dns"].(map[string]any)
	if !ok {
		t.Fatalf("xray missing dns")
	}
	hasSystemBootstrap := false
	for _, rawServer := range xrayDNS["servers"].([]any) {
		srv := rawServer.(map[string]any)
		if srv["address"] == "localhost" {
			domains, _ := srv["domains"].([]any)
			for _, d := range domains {
				if d == "full:203.0.113.10" {
					hasSystemBootstrap = true
				}
			}
		}
	}
	if !hasSystemBootstrap {
		t.Fatalf("xray missing system-DNS bootstrap server for server hostname: %+v", xrayDNS)
	}
	// Hopping variant carries the exact server range and interval. Xray
	// reverses the JSON UDP mask list internally, so udphop must be emitted
	// after salamander to become the dial-handling base mask at runtime.
	hopFound := false
	for _, raw := range outbounds {
		ob := raw.(map[string]any)
		if !strings.Contains(ob["tag"].(string), "Port hopping") {
			continue
		}
		udp := ob["streamSettings"].(map[string]any)["finalmask"].(map[string]any)["udp"].([]any)
		if len(udp) != 2 || udp[0].(map[string]any)["type"] != "salamander" || udp[1].(map[string]any)["type"] != "udphop" {
			t.Fatalf("xray hopping mask order must be salamander,udphop: %+v", udp)
		}
		hopMask := udp[len(udp)-1].(map[string]any)
		if hopMask["type"] != "udphop" {
			t.Fatalf("xray hopping mask=%+v", hopMask)
		}
		settings := hopMask["settings"].(map[string]any)
		if settings["remotePorts"] != "20000-20010" || settings["interval"] != "30" || settings["mode"] != "intervalremote" {
			t.Fatalf("xray hopping settings=%+v", settings)
		}
		hopFound = true
	}
	if !hopFound {
		t.Fatalf("xray hopping variant missing")
	}

	sbBody, _, err := Render(nativeInput(domain.SubscriptionFormatSingBoxFull))
	if err != nil {
		t.Fatalf("render singbox-full: %v", err)
	}
	assertNoInsecureNative(t, "singbox-full", sbBody)
	sb := decodeNativeJSON(t, sbBody)
	sbOutbounds := sb["outbounds"].([]any)
	var sbHysteria []map[string]any
	var sbTags []string
	for _, raw := range sbOutbounds {
		ob := raw.(map[string]any)
		if ob["type"] != "hysteria2" {
			continue
		}
		sbHysteria = append(sbHysteria, ob)
		sbTags = append(sbTags, ob["tag"].(string))
		obfs := ob["obfs"].(map[string]any)
		if obfs["type"] != "gecko" || obfs["password"] != "obfs-secret-2026" || obfs["min_packet_size"] != float64(512) || obfs["max_packet_size"] != float64(1200) {
			t.Fatalf("singbox obfs=%+v", obfs)
		}
		tls := ob["tls"].(map[string]any)
		if tls["enabled"] != true || tls["insecure"] != false || tls["server_name"] != "vpn.example.com" {
			t.Fatalf("singbox tls=%+v", tls)
		}
		if tls["certificate_public_key_sha256"] == nil {
			t.Fatalf("singbox tls missing public key pin: %+v", tls)
		}
	}
	if len(sbHysteria) < 5 {
		t.Fatalf("singbox expected multiple curated variants, got %v", sbTags)
	}
	joinedSB := strings.Join(sbTags, "\n")
	for _, want := range []string{"BBR standard", "BBR conservative", "BBR aggressive", "Brutal explicit bandwidth", "Port hopping BBR standard"} {
		if !strings.Contains(joinedSB, want) {
			t.Fatalf("singbox variants missing %q: %v", want, sbTags)
		}
	}
	if strings.Contains(joinedSB, "Reno") {
		t.Fatalf("singbox must not advertise unsupported Reno variant: %v", sbTags)
	}
	var autoGroup, selectGroup map[string]any
	for _, raw := range sbOutbounds {
		ob := raw.(map[string]any)
		switch ob["type"] {
		case "urltest":
			autoGroup = ob
		case "selector":
			selectGroup = ob
		}
	}
	if autoGroup == nil || autoGroup["tag"] != "auto" || selectGroup == nil || selectGroup["tag"] != "select" {
		t.Fatalf("singbox selector/urltest missing: auto=%+v select=%+v", autoGroup, selectGroup)
	}
	if selectGroup["default"] != "auto" {
		t.Fatalf("singbox selector default=%v want auto", selectGroup["default"])
	}
	route := sb["route"].(map[string]any)
	if route["final"] != "select" {
		t.Fatalf("singbox route final=%v", route["final"])
	}
	if sb["experimental"].(map[string]any)["clash_api"] == nil {
		t.Fatalf("singbox missing clash_api for selector control")
	}
	if _, ok := sb["dns"]; !ok {
		t.Fatalf("singbox missing dns")
	}
	// Hopping variant uses exact range/interval and does not emit conflicting server_port.
	hopSBFound := false
	for _, ob := range sbHysteria {
		if !strings.Contains(ob["tag"].(string), "Port hopping") {
			continue
		}
		if _, hasPort := ob["server_port"]; hasPort {
			t.Fatalf("singbox hopping variant must not include server_port: %+v", ob)
		}
		ports := ob["server_ports"].([]any)
		if len(ports) != 1 || ports[0] != "20000:20010" || ob["hop_interval"] != "30s" {
			t.Fatalf("singbox hopping outbound=%+v", ob)
		}
		hopSBFound = true
	}
	if !hopSBFound {
		t.Fatalf("singbox hopping variant missing")
	}

	mihomoBody, _, err := Render(nativeInput(domain.SubscriptionFormatMihomo))
	if err != nil {
		t.Fatalf("render mihomo: %v", err)
	}
	assertNoInsecureNative(t, "mihomo", mihomoBody)
	mihomo := decodeNativeYAML(t, mihomoBody)
	proxies := mihomo["proxies"].([]any)
	if len(proxies) < 5 {
		t.Fatalf("mihomo expected multiple curated variants, got %d", len(proxies))
	}
	var mihomoNames []string
	for _, raw := range proxies {
		p := raw.(map[string]any)
		name := p["name"].(string)
		mihomoNames = append(mihomoNames, name)
		if p["type"] != "hysteria2" || p["server"] != "203.0.113.10" || p["port"] != 443 {
			t.Fatalf("mihomo proxy=%+v", p)
		}
		if p["skip-cert-verify"] != false || p["fingerprint"] != strings.Repeat("a", 64) {
			t.Fatalf("mihomo tls proxy=%+v", p)
		}
		if p["obfs"] != "gecko" || p["obfs-password"] != "obfs-secret-2026" || p["obfs-min-packet-size"] != 512 || p["obfs-max-packet-size"] != 1200 {
			t.Fatalf("mihomo obfs proxy=%+v", p)
		}
		if p["sni"] != "vpn.example.com" {
			t.Fatalf("mihomo sni proxy=%+v", p)
		}
		if strings.Contains(name, "Port hopping") {
			if p["ports"] != "20000-20010" || p["hop-interval"] != 30 {
				t.Fatalf("mihomo hopping proxy=%+v", p)
			}
		}
	}
	joinedMihomo := strings.Join(mihomoNames, "\n")
	for _, want := range []string{"BBR standard", "BBR conservative", "BBR aggressive", "Brutal explicit bandwidth", "Port hopping BBR standard"} {
		if !strings.Contains(joinedMihomo, want) {
			t.Fatalf("mihomo variants missing %q: %v", want, mihomoNames)
		}
	}
	if strings.Contains(joinedMihomo, "Reno") {
		t.Fatalf("mihomo must not advertise unsupported Reno variant: %v", mihomoNames)
	}
	groups := mihomo["proxy-groups"].([]any)
	groupTypes := map[string]string{}
	for _, raw := range groups {
		g := raw.(map[string]any)
		groupTypes[g["name"].(string)] = g["type"].(string)
	}
	if groupTypes["H2MP"] != "select" || groupTypes["Auto"] != "url-test" || groupTypes["Fallback"] != "fallback" {
		t.Fatalf("mihomo groups=%+v", groupTypes)
	}
	if mihomo["dns"] == nil || mihomo["rules"] == nil {
		t.Fatalf("mihomo missing dns/rules")
	}
	mihomoDNS := mihomo["dns"].(map[string]any)
	proxyNS, _ := mihomoDNS["proxy-server-nameserver"].([]any)
	if len(proxyNS) != 1 || proxyNS[0] != "system://" {
		t.Fatalf("mihomo missing system proxy-server-nameserver bootstrap: %+v", mihomoDNS)
	}
}

func TestNativeRenderObfsBrutalAndHoppingPolicy(t *testing.T) {
	// Server has no obfuscation or active hopping range: no variant may emit either.
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull, domain.SubscriptionFormatMihomo} {
		in := nativeInput(format)
		in.Instances[0].ObfsType = ""
		in.Instances[0].ObfsPassword = ""
		in.Instances[0].HopPortStart, in.Instances[0].HopPortEnd = 0, 0
		in.Instances[0].HopIntervalSeconds = 0
		body, _, err := Render(in)
		if err != nil {
			t.Fatalf("%s no-obfs render: %v", format, err)
		}
		lower := strings.ToLower(string(body))
		if strings.Contains(lower, "obfs-secret") || strings.Contains(lower, `"obfs"`) || strings.Contains(lower, "obfs-password") {
			t.Fatalf("%s emitted obfs when server has none:\n%s", format, body)
		}
		if strings.Contains(lower, "20000-20010") || strings.Contains(lower, "udphop") || strings.Contains(lower, "port hopping") {
			t.Fatalf("%s emitted hopping without active range:\n%s", format, body)
		}
	}

	// Without explicit admin-provided client bandwidth hints there must be no
	// guessed Brutal variant or rates.
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull, domain.SubscriptionFormatMihomo} {
		in := nativeInput(format)
		in.Template = Template{}
		body, _, err := Render(in)
		if err != nil {
			t.Fatalf("%s no-bandwidth render: %v", format, err)
		}
		lower := strings.ToLower(string(body))
		if strings.Contains(lower, "brutal") || strings.Contains(lower, "up_mbps") || strings.Contains(lower, "down mbps") || strings.Contains(lower, "brutalup") || strings.Contains(lower, "brutaldown") {
			t.Fatalf("%s emitted guessed Brutal rates without template hints:\n%s", format, body)
		}
	}

	// Server requires Salamander: every variant must use Salamander.
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull, domain.SubscriptionFormatMihomo} {
		in := nativeInput(format)
		in.Instances[0].ObfsType = "salamander"
		in.Instances[0].ObfsMinPacketSize = 0
		in.Instances[0].ObfsMaxPacketSize = 0
		body, _, err := Render(in)
		if err != nil {
			t.Fatalf("%s salamander render: %v", format, err)
		}
		text := string(body)
		if strings.Contains(text, `"type": "gecko"`) || strings.Contains(text, "obfs: gecko") || strings.Contains(text, "packetSize") || strings.Contains(text, "min_packet_size") || strings.Contains(text, "obfs-min-packet-size") {
			t.Fatalf("%s emitted gecko fields for salamander server:\n%s", format, text)
		}
		if !strings.Contains(text, "obfs-secret-2026") {
			t.Fatalf("%s missing salamander obfs password", format)
		}
	}

	// ignoreClientBandwidth=true suppresses Brutal variants even with template hints.
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull, domain.SubscriptionFormatMihomo} {
		in := nativeInput(format)
		in.Instances[0].IgnoreClientBandwidth = true
		body, _, err := Render(in)
		if err != nil {
			t.Fatalf("%s ignore bandwidth render: %v", format, err)
		}
		if strings.Contains(string(body), "Brutal explicit bandwidth") || strings.Contains(string(body), "brutalUp") || strings.Contains(string(body), `"up_mbps"`) {
			t.Fatalf("%s emitted Brutal variant despite ignore_client_bandwidth:\n%s", format, body)
		}
	}
}

func TestNativeRenderMultipleInstancesUniqueTags(t *testing.T) {
	in := nativeInput(domain.SubscriptionFormatMihomo)
	in.Instances = append(in.Instances, Instance{
		ID: "inst-2", Name: "edge-2", ServerHost: "198.51.100.20", Port: 8443,
		SNI: "vpn2.example.com", ALPN: []string{"h3"}, Enabled: true,
		ObfsType: "gecko", ObfsPassword: "obfs-secret-2026", ObfsMinPacketSize: 512, ObfsMaxPacketSize: 1200,
		CertificateFingerprint: strings.Repeat("b", 64),
	})
	body, _, err := Render(in)
	if err != nil {
		t.Fatalf("multi-instance render: %v", err)
	}
	doc := decodeNativeYAML(t, body)
	seen := map[string]bool{}
	for _, raw := range doc["proxies"].([]any) {
		name := raw.(map[string]any)["name"].(string)
		if seen[name] {
			t.Fatalf("duplicate proxy name %q", name)
		}
		seen[name] = true
	}
	if len(seen) < 9 {
		t.Fatalf("expected variants for both instances, got %d", len(seen))
	}
	// Selector group includes proxies from both instances.
	groups := doc["proxy-groups"].([]any)
	selectGroup := groups[0].(map[string]any)
	selectText := strings.Join(toStrings(selectGroup["proxies"].([]any)), "\n")
	for _, want := range []string{"edge-1", "edge-2"} {
		if !strings.Contains(selectText, want) {
			t.Fatalf("selector missing %q: %s", want, selectText)
		}
	}
}

func toStrings(values []any) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, v.(string))
	}
	return out
}

func TestParseTemplateBandwidthHints(t *testing.T) {
	tmpl, err := ParseTemplate(`{"bandwidth_up_mbps":50,"bandwidth_down_mbps":200}`)
	if err != nil || tmpl.BandwidthUpMbps != 50 || tmpl.BandwidthDownMbps != 200 {
		t.Fatalf("valid bandwidth hints: %+v err=%v", tmpl, err)
	}
	tmpl, err = ParseTemplate(`{"alpn":["h3"]}`)
	if err != nil || tmpl.BandwidthUpMbps != 0 || tmpl.BandwidthDownMbps != 0 {
		t.Fatalf("legacy template: %+v err=%v", tmpl, err)
	}
	for _, raw := range []string{
		`{"bandwidth_up_mbps":50}`,
		`{"bandwidth_down_mbps":200}`,
		`{"bandwidth_up_mbps":50,"bandwidth_down_mbps":0}`,
		`{"bandwidth_up_mbps":-1,"bandwidth_down_mbps":200}`,
		`{"bandwidth_up_mbps":50,"bandwidth_down_mbps":100001}`,
		`{"bandwidth_up_mbps":50.5,"bandwidth_down_mbps":200}`,
		`{"bandwidth_up_mbps":"50","bandwidth_down_mbps":200}`,
	} {
		if _, err := ParseTemplate(raw); err == nil {
			t.Fatalf("invalid bandwidth template accepted: %s", raw)
		}
	}
}

func TestNativeRenderRejectsInvalidGeckoSizes(t *testing.T) {
	in := nativeInput(domain.SubscriptionFormatXray)
	in.Instances[0].ObfsMinPacketSize = 1000
	in.Instances[0].ObfsMaxPacketSize = 500
	if _, _, err := Render(in); err == nil {
		t.Fatal("invalid gecko sizes accepted")
	}
}
