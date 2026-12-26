package clientconfig

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

func variantTestInput(format string) Input {
	in := baseInput(format)
	in.Template = Template{BandwidthUpMbps: 50, BandwidthDownMbps: 200}
	in.Instances[0].ObfsType = "gecko"
	in.Instances[0].ObfsPassword = "obfs-secret-2026"
	in.Instances[0].ObfsMinPacketSize = 600
	in.Instances[0].ObfsMaxPacketSize = 900
	in.Instances[0].CertificateFingerprint = strings.Repeat("a", 64)
	in.Instances[0].CertificatePublicKeySHA256 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	in.Instances[0].HopPortStart = 20000
	in.Instances[0].HopPortEnd = 20010
	in.Instances[0].HopIntervalSeconds = 30
	return in
}

func parseDiagnostics(t *testing.T, in Input) VariantDiagnostics {
	t.Helper()
	diag, err := Diagnose(in)
	if err != nil {
		t.Fatalf("diagnose: %v", err)
	}
	return diag
}

func coreDiag(diag VariantDiagnostics, coreName string) CoreVariantDiagnostics {
	for _, c := range diag.Cores {
		if c.Core == coreName {
			return c
		}
	}
	return CoreVariantDiagnostics{}
}

func hasExclusionReason(c CoreVariantDiagnostics, code string) bool {
	for _, ex := range c.Excluded {
		if ex.Reason.Code == code {
			return true
		}
	}
	return false
}

func TestCartesianCompletenessAndUniqueness(t *testing.T) {
	cases := []struct {
		core     string
		format   string
		expected int
	}{
		{"xray", domain.SubscriptionFormatXray, 10},
		{"singbox", domain.SubscriptionFormatSingBoxFull, 8},
		{"mihomo", domain.SubscriptionFormatMihomo, 8},
	}
	for _, tc := range cases {
		in := variantTestInput(tc.format)
		diag := parseDiagnostics(t, in)
		cd := coreDiag(diag, tc.core)
		if len(cd.Variants) != tc.expected {
			t.Fatalf("%s variants=%d want %d: %+v", tc.core, len(cd.Variants), tc.expected, cd.Variants)
		}
		seenIDs := map[string]bool{}
		seenTurns := map[string]bool{}
		for _, v := range cd.Variants {
			if seenIDs[v.ID] {
				t.Fatalf("%s duplicate variant id %q", tc.core, v.ID)
			}
			seenIDs[v.ID] = true
			key := v.Effective.Congestion + "/" + v.Effective.BBRProfile + "/" + v.Effective.Hopping.Mode + "/" + boolString(v.Effective.Hopping.Enabled)
			if seenTurns[key] {
				t.Fatalf("%s duplicate effective combination %q", tc.core, key)
			}
			seenTurns[key] = true
			if v.Core != tc.core || v.Format != tc.format || v.Name != v.Tag || v.ID == "" {
				t.Fatalf("%s metadata incomplete: %+v", tc.core, v)
			}
			if v.Effective.TLS.Insecure {
				t.Fatalf("%s variant emitted insecure TLS: %+v", tc.core, v)
			}
		}
		// Every congestion option x hop state must be present.
		combos := map[string]bool{}
		for _, v := range cd.Variants {
			combos[v.VariantKey] = true
		}
		for _, base := range []string{"bbr-standard", "bbr-conservative", "bbr-aggressive", "brutal"} {
			if !combos[base] || !combos[base+"-hop"] {
				t.Fatalf("%s missing Cartesian combo %s/base or hop: %v", tc.core, base, combos)
			}
		}
		if tc.core == "xray" {
			if !combos["reno"] || !combos["reno-hop"] {
				t.Fatalf("xray missing Reno Cartesian combos: %v", combos)
			}
		} else if combos["reno"] || combos["reno-hop"] {
			t.Fatalf("%s must not generate Reno: %v", tc.core, combos)
		}
	}
}

func TestCartesianConditionalDimensions(t *testing.T) {
	// No bandwidth hints, no hop, no obfs -> only BBR variants (plus Xray Reno).
	for _, tc := range []struct {
		format string
		core   string
		want   int
	}{
		{domain.SubscriptionFormatXray, "xray", 4},
		{domain.SubscriptionFormatSingBoxFull, "singbox", 3},
		{domain.SubscriptionFormatMihomo, "mihomo", 3},
	} {
		in := baseInput(tc.format)
		cd := coreDiag(parseDiagnostics(t, in), tc.core)
		if len(cd.Variants) != tc.want {
			t.Fatalf("%s base variants=%d want %d", tc.core, len(cd.Variants), tc.want)
		}
		for _, v := range cd.Variants {
			if v.Effective.Hopping.Enabled || v.Effective.Congestion == "brutal" {
				t.Fatalf("%s generated unavailable dimension: %+v", tc.core, v)
			}
		}
		if !hasExclusionReason(cd, "brutal_bandwidth_not_configured") {
			t.Fatalf("%s missing brutal_bandwidth_not_configured exclusion", tc.core)
		}
		if !hasExclusionReason(cd, "port_hopping_not_active") {
			t.Fatalf("%s missing port_hopping_not_active exclusion", tc.core)
		}
		// Xray has supported hop combos excluded only; sing-box/mihomo also Reno.
		hopExcluded := 0
		for _, ex := range cd.Excluded {
			if ex.Reason.Code == "port_hopping_not_active" {
				hopExcluded++
			}
		}
		if hopExcluded != len(cd.Variants) {
			t.Fatalf("%s hop exclusions=%d want %d", tc.core, hopExcluded, len(cd.Variants))
		}
		if tc.core == "xray" {
			if hasExclusionReason(cd, "reno_unsupported_by_core") {
				t.Fatal("xray must not exclude Reno")
			}
		} else if !hasExclusionReason(cd, "reno_unsupported_by_core") {
			t.Fatalf("%s missing reno_unsupported_by_core exclusion", tc.core)
		}
	}

	// ignoreClientBandwidth=true suppresses Brutal even when hints exist.
	for _, tc := range []struct {
		format string
		core   string
		want   int
	}{
		{domain.SubscriptionFormatXray, "xray", 8},
		{domain.SubscriptionFormatSingBoxFull, "singbox", 6},
		{domain.SubscriptionFormatMihomo, "mihomo", 6},
	} {
		in := variantTestInput(tc.format)
		in.Instances[0].IgnoreClientBandwidth = true
		cd := coreDiag(parseDiagnostics(t, in), tc.core)
		if len(cd.Variants) != tc.want {
			t.Fatalf("%s ignoreClientBandwidth variants=%d want %d", tc.core, len(cd.Variants), tc.want)
		}
		if !hasExclusionReason(cd, "brutal_ignored_by_server") {
			t.Fatalf("%s missing brutal_ignored_by_server exclusion", tc.core)
		}
		for _, v := range cd.Variants {
			if v.Effective.Congestion == "brutal" {
				t.Fatalf("%s emitted Brutal despite ignoreClientBandwidth", tc.core)
			}
		}
	}

	// Random hopping interval propagates exactly per core effective metadata and render.
	in := variantTestInput(domain.SubscriptionFormatSingBoxFull)
	in.Instances[0].HopIntervalSeconds = 0
	in.Instances[0].HopMinInterval = 15
	in.Instances[0].HopMaxInterval = 45
	cd := coreDiag(parseDiagnostics(t, in), "singbox")
	hop := cd.Variants[0]
	// First variant is base; find hop variant.
	for _, v := range cd.Variants {
		if v.Effective.Hopping.Enabled {
			hop = v
			break
		}
	}
	if hop.Effective.Hopping.Mode != "random" || hop.Effective.Hopping.MinIntervalSeconds != 15 || hop.Effective.Hopping.MaxIntervalSeconds != 45 || hop.Effective.Hopping.PortRange != "20000-20010" || hop.Effective.Hopping.PortSet != "20000-20010" || len(hop.Effective.Hopping.PortRanges) != 1 || hop.Effective.Hopping.PortRanges[0] != "20000-20010" {
		t.Fatalf("random hopping effective=%+v", hop.Effective.Hopping)
	}
	body, _, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"hop_interval": "15s"`) || !strings.Contains(string(body), `"hop_interval_max": "45s"`) {
		t.Fatalf("random hopping sing-box render missing exact interval:\n%s", body)
	}
}

func TestCartesianObfsGeckoBoundsPropagationAllCores(t *testing.T) {
	for _, tc := range []struct {
		format string
		core   string
	}{
		{domain.SubscriptionFormatXray, "xray"},
		{domain.SubscriptionFormatSingBoxFull, "singbox"},
		{domain.SubscriptionFormatMihomo, "mihomo"},
	} {
		in := variantTestInput(tc.format)
		body, _, err := Render(in)
		if err != nil {
			t.Fatalf("%s gecko render: %v", tc.format, err)
		}
		text := string(body)
		if !strings.Contains(text, "obfs-secret-2026") {
			t.Fatalf("%s gecko render missing obfs password", tc.format)
		}
		switch tc.format {
		case domain.SubscriptionFormatXray:
			for _, want := range []string{`"packetSize": "600-900"`, `"password": "obfs-secret-2026"`} {
				if !strings.Contains(text, want) {
					t.Fatalf("xray gecko render missing %q", want)
				}
			}
		case domain.SubscriptionFormatSingBoxFull:
			for _, want := range []string{`"min_packet_size": 600`, `"max_packet_size": 900`, `"type": "gecko"`} {
				if !strings.Contains(text, want) {
					t.Fatalf("singbox gecko render missing %q", want)
				}
			}
		case domain.SubscriptionFormatMihomo:
			for _, want := range []string{"obfs-min-packet-size: 600", "obfs-max-packet-size: 900", "obfs: \"gecko\""} {
				if !strings.Contains(text, want) {
					t.Fatalf("mihomo gecko render missing %q", want)
				}
			}
		}
		if strings.Contains(text, `"tcp"`) && tc.format == domain.SubscriptionFormatXray {
			t.Fatalf("normal xray config must not contain tcp fragment mask:\n%s", body)
		}
		if strings.Contains(text, `"record_fragment": true`) {
			t.Fatalf("normal singbox config must not enable record_fragment:\n%s", body)
		}
		cd := coreDiag(parseDiagnostics(t, in), tc.core)
		if !hasExclusionReason(cd, "obfs_required_by_server") {
			t.Fatalf("%s missing obfs_required_by_server exclusion", tc.core)
		}
		experimental := false
		for _, w := range cd.Warnings {
			if w.Code == "gecko_experimental" {
				experimental = true
			}
		}
		if !experimental {
			t.Fatalf("%s missing gecko_experimental warning", tc.core)
		}
		for _, v := range cd.Variants {
			if v.Effective.Obfs.Type != "gecko" || v.Effective.Obfs.MinPacketSize != 600 || v.Effective.Obfs.MaxPacketSize != 900 || !v.Compatibility.Experimental {
				t.Fatalf("%s variant gecko metadata mismatch: %+v", tc.core, v)
			}
		}
	}

	// Salamander must not emit Gecko bounds anywhere.
	in := variantTestInput(domain.SubscriptionFormatSingBoxFull)
	in.Instances[0].ObfsType = "salamander"
	in.Instances[0].ObfsMinPacketSize = 0
	in.Instances[0].ObfsMaxPacketSize = 0
	body, _, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "min_packet_size") || strings.Contains(string(body), "gecko") {
		t.Fatalf("salamander render emitted gecko fields:\n%s", body)
	}
}

func TestECHPropagationAndFailClosed(t *testing.T) {
	keyPEM, listB64, err := core.GenerateECHKeyMaterial("public.example.com", nil, 0, []string{"aes-128-gcm"})
	if err != nil || keyPEM == "" {
		t.Fatalf("generate ECH key: %v", err)
	}
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull, domain.SubscriptionFormatMihomo} {
		in := variantTestInput(format)
		if strings.Contains(string(mustRender(t, in)), `"echConfigList"`) {
			t.Fatal("unexpected ECH before configuration")
		}
		in.Instances[0].ECHConfigList = listB64
		body := mustRender(t, in)
		text := string(body)
		switch format {
		case domain.SubscriptionFormatXray:
			if !strings.Contains(text, `"echConfigList": "`+listB64+`"`) {
				t.Fatalf("xray ECH config list missing:\n%s", text)
			}
		case domain.SubscriptionFormatSingBoxFull:
			if !strings.Contains(text, `"ech": {`) || !strings.Contains(text, `"enabled": true`) || !strings.Contains(text, "BEGIN ECH CONFIGS") {
				t.Fatalf("singbox ECH config missing:\n%s", text)
			}
		case domain.SubscriptionFormatMihomo:
			if !strings.Contains(text, "ech-opts:") || !strings.Contains(text, "enable: true") || !strings.Contains(text, "config: \""+listB64+"\"") {
				t.Fatalf("mihomo ECH config missing:\n%s", text)
			}
		}
		if strings.Contains(text, "BEGIN ECH KEYS") {
			t.Fatalf("%s leaked server ECH private key into client config", format)
		}
		in.Instances[0].ECHConfigList = "not-base64!"
		if _, _, err := Render(in); err == nil {
			t.Fatalf("%s rendered invalid ECH config list", format)
		}
	}
	// Diagnostics: ECH disabled gives exclusion; enabled removes it and exposes effective metadata only.
	diagDisabled := parseDiagnostics(t, variantTestInput(domain.SubscriptionFormatXray))
	if !hasExclusionReason(coreDiag(diagDisabled, "xray"), "ech_not_configured_on_server") {
		t.Fatal("missing ech_not_configured_on_server exclusion")
	}
	in := variantTestInput(domain.SubscriptionFormatMihomo)
	in.Instances[0].ECHConfigList = listB64
	diagEnabled := parseDiagnostics(t, in)
	cd := coreDiag(diagEnabled, "mihomo")
	if hasExclusionReason(cd, "ech_not_configured_on_server") {
		t.Fatal("ECH enabled but still excluded")
	}
	for _, v := range cd.Variants {
		if !v.Effective.ECH.Enabled || v.Effective.ECH.Source != "server" || !v.Effective.ECH.ConfigListConfigured {
			t.Fatalf("ECH effective metadata mismatch: %+v", v.Effective.ECH)
		}
	}
	raw, _ := json.Marshal(diagEnabled)
	if strings.Contains(string(raw), listB64) || strings.Contains(string(raw), "BEGIN ECH KEYS") {
		t.Fatalf("diagnostics leaked ECH config/key material: %s", raw)
	}
}

func mustRender(t *testing.T, in Input) []byte {
	t.Helper()
	body, _, err := Render(in)
	if err != nil {
		t.Fatalf("render %s: %v", in.Format, err)
	}
	return body
}

func TestTLSPinMappingPerCoreAndFailClosed(t *testing.T) {
	certFP := strings.Repeat("ab", 32)
	spki := "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatSingBoxFull, domain.SubscriptionFormatMihomo} {
		in := variantTestInput(format)
		in.Instances[0].CertificateFingerprint = certFP
		in.Instances[0].CertificatePublicKeySHA256 = spki
		in.Template.PinSHA256 = ""
		body := mustRender(t, in)
		text := string(body)
		if strings.Contains(strings.ToLower(text), `"insecure": true`) || strings.Contains(strings.ToLower(text), "skip-cert-verify: true") {
			t.Fatalf("%s emitted insecure TLS", format)
		}
		switch format {
		case domain.SubscriptionFormatXray:
			if !strings.Contains(text, `"pinnedPeerCertSha256": "`+certFP+`"`) {
				t.Fatalf("xray pin mapping missing:\n%s", text)
			}
		case domain.SubscriptionFormatMihomo:
			if !strings.Contains(text, "fingerprint: \""+certFP+"\"") || !strings.Contains(text, "skip-cert-verify: false") {
				t.Fatalf("mihomo pin mapping missing:\n%s", text)
			}
		case domain.SubscriptionFormatSingBoxFull:
			if !strings.Contains(text, `"certificate_public_key_sha256"`) || !strings.Contains(text, spki) {
				t.Fatalf("singbox SPKI pin mapping missing:\n%s", text)
			}
			if strings.Contains(text, certFP) {
				t.Fatalf("singbox must not use whole-certificate hash as SPKI pin:\n%s", text)
			}
			if strings.Contains(text, `"insecure": true`) {
				t.Fatal("singbox emitted insecure TLS")
			}
		}
		diag := parseDiagnostics(t, in)
		for _, v := range coreDiag(diag, formatCore(format)).Variants {
			if !v.Effective.TLS.PinConfigured || v.Effective.TLS.Insecure {
				t.Fatalf("%s TLS effective metadata mismatch: %+v", format, v.Effective.TLS)
			}
			wantPinKind := "whole_cert_sha256_hex"
			if format == domain.SubscriptionFormatSingBoxFull {
				wantPinKind = "spki_sha256_base64"
			}
			if v.Effective.TLS.PinKind != wantPinKind {
				t.Fatalf("%s pin_kind=%q want %q", format, v.Effective.TLS.PinKind, wantPinKind)
			}
		}
		// Trusted certificate drops pin and verifies with system CA.
		in.Instances[0].CertificateTrusted = true
		body = mustRender(t, in)
		text = string(body)
		if strings.Contains(text, certFP) || strings.Contains(text, spki) {
			t.Fatalf("%s trusted cert must not emit stale pin:\n%s", format, text)
		}
		if strings.Contains(strings.ToLower(text), `"insecure": true`) || strings.Contains(strings.ToLower(text), "skip-cert-verify: true") {
			t.Fatalf("%s trusted cert emitted insecure TLS", format)
		}
	}

	// Template pin with no instance certificate fingerprint: Xray/Mihomo can use
	// whole-cert hex, sing-box cannot map it to SPKI and must fail closed.
	for _, format := range []string{domain.SubscriptionFormatXray, domain.SubscriptionFormatMihomo, domain.SubscriptionFormatSingBoxFull} {
		in := variantTestInput(format)
		in.Instances[0].CertificateFingerprint = ""
		in.Instances[0].CertificatePublicKeySHA256 = ""
		in.Instances[0].CertificateTrusted = false
		in.Template.PinSHA256 = certFP
		if format == domain.SubscriptionFormatSingBoxFull {
			if _, _, err := Render(in); err == nil {
				t.Fatal("sing-box accepted unmappable whole-certificate pin instead of failing closed")
			}
			cd := coreDiag(parseDiagnostics(t, in), "singbox")
			if len(cd.Variants) != 0 || !hasExclusionReason(cd, "tls_pin_unmappable_for_singbox") {
				t.Fatalf("singbox diagnostics missing pin exclusion: %+v", cd)
			}
		} else {
			body := mustRender(t, in)
			if !strings.Contains(string(body), certFP) {
				t.Fatalf("%s did not map template whole-cert pin", format)
			}
		}
	}
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func TestMTLSClientCertificateFailsClosedAndIsDiagnosed(t *testing.T) {
	in := variantTestInput(domain.SubscriptionFormatXray)
	in.Instances[0].RequiresClientCert = true
	if _, _, err := Render(in); err == nil {
		t.Fatal("mTLS-required instance rendered without client certificate")
	}
	diag := parseDiagnostics(t, in)
	for _, core := range diag.Cores {
		if len(core.Variants) != 0 {
			t.Fatalf("%s rendered variants despite mTLS requirement: %+v", core.Core, core.Variants)
		}
		if !hasExclusionReason(core, "mtls_client_certificate_required") {
			t.Fatalf("%s missing mtls_client_certificate_required exclusion", core.Core)
		}
	}
	raw, _ := json.Marshal(diag)
	if !strings.Contains(string(raw), "mtls_client_certificate_required") {
		t.Fatalf("mTLS diagnostic reason missing: %s", raw)
	}
}

func formatCore(format string) string {
	switch format {
	case domain.SubscriptionFormatXray:
		return "xray"
	case domain.SubscriptionFormatSingBoxFull:
		return "singbox"
	case domain.SubscriptionFormatMihomo:
		return "mihomo"
	}
	return format
}

func TestFragmentationAliasesDeprecatedInertAndBackwardCompatible(t *testing.T) {
	normalXray := string(mustRender(t, variantTestInput(domain.SubscriptionFormatXray)))
	if strings.Contains(normalXray, `"tcp": [`) || strings.Contains(normalXray, `"type": "fragment"`) {
		t.Fatalf("normal xray config must not contain tcp fragment mask:\n%s", normalXray)
	}
	fragInput := variantTestInput(domain.SubscriptionFormatXrayFragment)
	fragXray := mustRender(t, fragInput)
	if !strings.Contains(string(fragXray), `"type": "fragment"`) || !strings.Contains(string(fragXray), `"packets": "1-3"`) {
		t.Fatalf("xray-fragment compatibility alias did not emit legacy fragment field:\n%s", fragXray)
	}
	normalSB := string(mustRender(t, variantTestInput(domain.SubscriptionFormatSingBoxFull)))
	if strings.Contains(normalSB, `"record_fragment": true`) {
		t.Fatalf("normal singbox config must not enable record_fragment:\n%s", normalSB)
	}
	fragSB := mustRender(t, variantTestInput(domain.SubscriptionFormatSingBoxFullFragment))
	if !strings.Contains(string(fragSB), `"record_fragment": true`) {
		t.Fatalf("singbox-full-fragment compatibility alias did not emit legacy record_fragment:\n%s", fragSB)
	}

	diag := parseDiagnostics(t, variantTestInput(domain.SubscriptionFormatXray))
	foundXrayFrag, foundSBFrag := false, false
	for _, fd := range diag.Formats {
		switch fd.Format {
		case domain.SubscriptionFormatXrayFragment:
			foundXrayFrag = fd.Deprecated && fd.InertForHysteria2 && !fd.ExactRepresentation
		case domain.SubscriptionFormatSingBoxFullFragment:
			foundSBFrag = fd.Deprecated && fd.InertForHysteria2 && !fd.ExactRepresentation
		}
	}
	if !foundXrayFrag || !foundSBFrag {
		t.Fatalf("fragment alias format diagnostics missing deprecated/inert flags: %+v", diag.Formats)
	}
	for _, core := range diag.Cores {
		found := false
		for _, ex := range core.Excluded {
			if ex.Kind == "tls_fragment" {
				found = true
				if core.Core == "xray" || core.Core == "singbox" {
					if ex.Reason.Code != "tls_fragment_inert_for_quic" {
						t.Fatalf("%s fragment exclusion code=%q", core.Core, ex.Reason.Code)
					}
				}
			}
		}
		if !found {
			t.Fatalf("%s missing tls_fragment exclusion", core.Core)
		}
		for _, v := range core.Variants {
			if strings.Contains(v.VariantKey, "fragment") || strings.Contains(v.Name, "fragment") {
				t.Fatalf("%s generated effective fragment variant: %+v", core.Core, v)
			}
		}
	}
	// Legacy formats carry exact-representation warnings.
	legacyChecked := 0
	for _, fd := range diag.Formats {
		if fd.Format == "uri" || fd.Format == "clash" || fd.Format == "singbox" || fd.Format == "json" {
			legacyChecked++
			if fd.ExactRepresentation {
				t.Fatalf("legacy format %s marked exact representation", fd.Format)
			}
			if len(fd.Warnings) == 0 {
				t.Fatalf("legacy format %s missing warnings", fd.Format)
			}
		}
	}
	if legacyChecked != 4 {
		t.Fatalf("legacy format diagnostics count=%d", legacyChecked)
	}
}

func TestVariantDiagnosticsNoSecretsAndRenderedTopology(t *testing.T) {
	in := variantTestInput(domain.SubscriptionFormatXray)
	// Add a second instance with the same display name to exercise stable IDs/tags.
	second := in.Instances[0]
	second.ID = "inst-2"
	second.ServerHost = "198.51.100.20"
	second.CertificateFingerprint = strings.Repeat("b", 64)
	in.Instances = append(in.Instances, second)
	diag := parseDiagnostics(t, in)
	raw, _ := json.Marshal(diag)
	for _, secret := range []string{"s3cret-pass", "obfs-secret-2026", strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("diagnostics leaked secret/pin %q: %s", secret, raw)
		}
	}
	seen := map[string]bool{}
	for _, core := range diag.Cores {
		for _, v := range core.Variants {
			if seen[v.ID] {
				t.Fatalf("duplicate variant id across instances: %q", v.ID)
			}
			seen[v.ID] = true
		}
	}
	// Render Xray and check individual docs plus aggregate doc topology.
	var docs []map[string]any
	if err := json.Unmarshal(mustRender(t, in), &docs); err != nil {
		t.Fatalf("xray render parse: %v", err)
	}
	cd := coreDiag(diag, "xray")
	if len(docs) != len(cd.Variants)+1 {
		t.Fatalf("xray docs=%d want %d (variants + aggregate)", len(docs), len(cd.Variants)+1)
	}
	for _, doc := range docs[:len(docs)-1] {
		outbounds := doc["outbounds"].([]any)
		hysteria := 0
		for _, o := range outbounds {
			ob := o.(map[string]any)
			if ob["protocol"] == "hysteria" {
				hysteria++
				if ob["tag"] != "proxy" {
					t.Fatalf("individual xray doc proxy tag=%q want proxy", ob["tag"])
				}
			}
		}
		if hysteria != 1 {
			t.Fatalf("individual xray doc hysteria outbounds=%d", hysteria)
		}
	}
	aggregateTags := map[string]bool{}
	aggregate := docs[len(docs)-1]
	for _, o := range aggregate["outbounds"].([]any) {
		ob := o.(map[string]any)
		if ob["protocol"] != "hysteria" {
			continue
		}
		tag := ob["tag"].(string)
		if aggregateTags[tag] {
			t.Fatalf("duplicate aggregate xray proxy tag %q", tag)
		}
		aggregateTags[tag] = true
	}
	if len(aggregateTags) != len(cd.Variants) {
		t.Fatalf("aggregate xray tags=%d want %d", len(aggregateTags), len(cd.Variants))
	}
	// Mihomo tags are unique across same-named instances.
	mihomoBody := mustRender(t, func() Input { x := in; x.Format = domain.SubscriptionFormatMihomo; return x }())
	var mihomo struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(mihomoBody, &mihomo); err != nil {
		t.Fatalf("mihomo parse: %v", err)
	}
	names := map[string]bool{}
	for _, p := range mihomo.Proxies {
		name := p["name"].(string)
		if names[name] {
			t.Fatalf("duplicate mihomo proxy name %q", name)
		}
		names[name] = true
	}
	if len(names) != 16 {
		t.Fatalf("mihomo proxies for two instances with brutal+hop=%d want 16", len(names))
	}
}
