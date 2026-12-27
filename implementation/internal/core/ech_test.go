package core

import (
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

func TestSNIGuardDisableECHCertificateSANsAndKeyRotation(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	in := ConfigInput{
		Listen: ":443",
		TLS: TLSInput{
			SNIGuard: "disable", SANs: []string{"vpn.example.com"},
			ECH: &ECHInput{Enabled: true, PublicName: "public.example.com"},
		},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		TrafficStatsPort: 19031,
	}
	if err := ValidateConfigInput(&in); err != nil {
		t.Fatalf("sni_guard=disable + ECH rejected: %v", err)
	}
	yaml, err := RenderYAML(in, strings.Repeat("a", 64), "node-disable")
	if err != nil {
		t.Fatalf("render sni_guard disable: %v", err)
	}
	if !strings.Contains(yaml, `sniGuard: "disable"`) {
		t.Fatalf("rendered YAML missing sniGuard disable:\n%s", yaml)
	}
	doc1, err := GenerateConfigDocument(in, "node-disable", now)
	if err != nil {
		t.Fatalf("generate ECH doc1: %v", err)
	}
	for _, want := range []string{"vpn.example.com", "public.example.com"} {
		found := false
		for _, san := range doc1.Certificate.SANs {
			if san == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("certificate SANs %v missing %s (ECH outer public name must be authenticated)", doc1.Certificate.SANs, want)
		}
	}
	red := RedactedConfig(doc1.Input)
	echMap, _ := red["tls"].(map[string]any)["ech"].(map[string]any)
	list1, _ := echMap["ech_config_list"].(string)
	if list1 == "" {
		t.Fatalf("redacted config missing public ECHConfigList: %+v", red)
	}
	if strings.Contains(list1, "BEGIN ECH KEYS") || echMap["key_pem"] != "[REDACTED]" {
		t.Fatalf("redaction leaked ECH key: %+v", echMap)
	}
	// Rotation: same enabled input without key_pem generates a fresh key and
	// therefore a new public ECHConfigList.
	rotate := in
	rotate.TLS.ECH = &ECHInput{Enabled: true, PublicName: "public.example.com"}
	doc2, err := GenerateConfigDocument(rotate, "node-disable", now)
	if err != nil {
		t.Fatalf("generate rotated ECH doc: %v", err)
	}
	echMap2 := RedactedConfig(doc2.Input)["tls"].(map[string]any)["ech"].(map[string]any)
	list2, _ := echMap2["ech_config_list"].(string)
	if list2 == "" || list2 == list1 {
		t.Fatalf("ECH rotation did not change public ECHConfigList: %s vs %s", list1, list2)
	}
	if err := ValidateECHKeyPEM(doc2.Input.TLS.ECH.KeyPEM); err != nil {
		t.Fatalf("rotated ECH key invalid: %v", err)
	}
}

func TestECHKeyGenerationValidationAndConfigList(t *testing.T) {
	id := 7
	keyPEM, listB64, err := GenerateECHKeyMaterial("public.example.com", &id, 0, []string{"aes-128-gcm", "chacha20-poly1305"})
	if err != nil {
		t.Fatalf("generate ECH key: %v", err)
	}
	if !strings.Contains(keyPEM, "BEGIN ECH KEYS") || !strings.Contains(keyPEM, "BEGIN ECH CONFIGS") {
		t.Fatalf("ECH key PEM missing blocks:\n%s", keyPEM)
	}
	if err := ValidateECHKeyPEM(keyPEM); err != nil {
		t.Fatalf("generated ECH key rejected: %v", err)
	}
	derived, err := ECHConfigListBase64(keyPEM)
	if err != nil || derived != listB64 {
		t.Fatalf("derived ECH config list=%q want %q err=%v", derived, listB64, err)
	}
	raw, err := base64.StdEncoding.DecodeString(listB64)
	if err != nil || len(raw) < 10 {
		t.Fatalf("ECH config list base64 invalid: %v len=%d", err, len(raw))
	}
	if err := validateECHConfigListBytes(raw); err != nil {
		t.Fatalf("ECH config list structurally invalid: %v", err)
	}

	for _, name := range []string{"", "localhost", "1.2.3.4", "public.example.com.", "bad name.example.com", "a.123"} {
		if _, _, err := GenerateECHKeyMaterial(name, &id, 0, nil); err == nil {
			t.Fatalf("invalid ECH public name accepted: %q", name)
		}
	}
	if _, _, err := GenerateECHKeyMaterial("public.example.com", &id, 0, []string{"aes-128-gcm", "aes-128-gcm"}); err == nil {
		t.Fatal("duplicate ECH AEAD accepted")
	}
	badID := 300
	if _, _, err := GenerateECHKeyMaterial("public.example.com", &badID, 0, nil); err == nil {
		t.Fatal("out-of-range ECH config id accepted")
	}
	if err := ValidateECHKeyPEM("not a pem"); err == nil {
		t.Fatal("non-PEM ECH key accepted")
	}
	if err := ValidateECHKeyPEM(strings.Replace(keyPEM, "BEGIN ECH KEYS", "BEGIN OTHER KEYS", 1)); err == nil {
		t.Fatal("ECH key with wrong PEM block type accepted")
	}
	// A mismatched public ECH CONFIGS block must be rejected.
	otherPEM, _, err := GenerateECHKeyMaterial("public.example.com", &id, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	otherConfigs := findECHPEMBlock([]byte(otherPEM), pemBlockECHConfigs)
	if otherConfigs == nil {
		t.Fatal("missing generated ECH CONFIGS block")
	}
	var keysOnly strings.Builder
	rest := []byte(keyPEM)
	for {
		block, next := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = next
		if block.Type == pemBlockECHKeys {
			keysOnly.Write(pem.EncodeToMemory(block))
		}
	}
	mismatched := keysOnly.String() + string(pem.EncodeToMemory(&pem.Block{Type: pemBlockECHConfigs, Bytes: otherConfigs}))
	if err := ValidateECHKeyPEM(mismatched); err == nil {
		t.Fatal("mismatched ECH CONFIGS block accepted")
	}
}

func TestConfigInputECHGenerateRenderRedactAndDesiredState(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	in := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict", ECH: &ECHInput{Enabled: true, PublicName: "public.example.com", MaxNameLength: 10}},
		Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19021,
	}
	if err := ValidateConfigInput(&in); err != nil {
		t.Fatalf("ECH config rejected: %v", err)
	}
	if in.TLS.ECH == nil || in.TLS.ECH.KeyPEM == "" || !strings.Contains(in.TLS.ECH.KeyPEM, "BEGIN ECH KEYS") {
		t.Fatalf("ECH key was not generated: %+v", in.TLS.ECH)
	}
	rendered, err := RenderYAML(in, strings.Repeat("a", 64), "node-ech")
	if err != nil {
		t.Fatalf("render ECH YAML: %v", err)
	}
	want := "ech:\n  keyPath: \"/etc/h2mp/instances/node-ech/tls/ech-keys.pem\"\n"
	if !strings.Contains(rendered, want) {
		t.Fatalf("rendered YAML missing ECH block %q:\n%s", want, rendered)
	}
	red, _ := json.Marshal(RedactedConfig(in))
	if strings.Contains(string(red), "BEGIN ECH KEYS") || !strings.Contains(string(red), `"key_configured":true`) || !strings.Contains(string(red), `"public_name":"public.example.com"`) {
		t.Fatalf("redacted ECH config mismatch: %s", red)
	}
	doc, err := GenerateConfigDocument(in, "node-ech", now)
	if err != nil {
		t.Fatalf("generate ECH document: %v", err)
	}
	if err := ValidateECHKeyPEM(doc.Input.TLS.ECH.KeyPEM); err != nil {
		t.Fatalf("document ECH key invalid: %v", err)
	}
	rawDoc, _ := json.Marshal(doc)
	if _, err := ParseConfigDocument(rawDoc, now); err != nil {
		t.Fatalf("parse ECH document roundtrip: %v", err)
	}
	desired, err := DesiredStateFromDocument("inst-ech", "node-ech", 1, doc, "h2mp-instance@node-ech.service")
	if err != nil {
		t.Fatalf("desired state ECH: %v", err)
	}
	if desired.ECHKeyPEM == "" || !strings.Contains(desired.ConfigYAML, "ech:\n  keyPath:") {
		t.Fatalf("desired state missing ECH material/config: %+v", desired)
	}
	if err := ValidateECHKeyPEM(desired.ECHKeyPEM); err != nil {
		t.Fatalf("desired state ECH key invalid: %v", err)
	}

	placeholder := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict", ECH: &ECHInput{Enabled: true, PublicName: "public.example.com", KeyPEM: "[REDACTED]"}},
		Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19022,
	}
	if err := ValidateConfigInput(&placeholder); err != nil {
		t.Fatalf("redacted ECH placeholder validation: %v", err)
	}
	if _, err := GenerateConfigDocument(placeholder, "node-ech", now); err == nil {
		t.Fatal("unresolved ECH key placeholder generated a config document")
	}
	disabled := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict", ECH: &ECHInput{Enabled: false, PublicName: "x"}},
		Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19023,
	}
	if err := ValidateConfigInput(&disabled); err == nil {
		t.Fatal("ECH options with enabled=false accepted")
	}
	legacy, err := RenderYAML(ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19024,
	}, strings.Repeat("b", 64), "node-legacy-ech")
	if err != nil || strings.Contains(legacy, "ech:") {
		t.Fatalf("legacy config unexpectedly includes ECH: %v\n%s", err, legacy)
	}
}
