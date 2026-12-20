package core

import (
	"strings"
	"testing"
)

func TestCallbackURLUserinfoValidationAndRedaction(t *testing.T) {
	secret := strings.Repeat("s", 43)
	raw, err := BuildCallbackURL("11111111-2222-3333-4444-555555555555", secret, 23456)
	if err != nil {
		t.Fatalf("build callback URL: %v", err)
	}
	if !strings.HasPrefix(raw, "https://11111111-2222-3333-4444-555555555555:") || !strings.Contains(raw, "@127.0.0.1:23456/auth") {
		t.Fatalf("unexpected callback URL: %s", raw)
	}
	ep, err := ParseCallbackEndpoint(raw, true)
	if err != nil || ep.Username != "11111111-2222-3333-4444-555555555555" || ep.Password != secret || ep.Port != 23456 {
		t.Fatalf("parse callback endpoint: %+v err=%v", ep, err)
	}
	if strings.Contains(RedactCallbackURL(raw), secret) || strings.Contains(RedactCallbackURL(raw), "@") {
		t.Fatalf("redaction leaked userinfo: %s", RedactCallbackURL(raw))
	}
	// Missing credentials accepted only in non-strict legacy mode (Core validation),
	// but rejected when M6 credentials are required.
	legacy := "https://127.0.0.1:23456/auth"
	if _, err := ParseCallbackEndpoint(legacy, false); err != nil {
		t.Fatalf("legacy loopback URL rejected: %v", err)
	}
	if _, err := ParseCallbackEndpoint(legacy, true); err == nil {
		t.Fatal("strict endpoint accepted missing credentials")
	}
	for _, bad := range []string{
		"http://u:" + secret + "@127.0.0.1:23456/auth",
		"https://u:" + secret + "@198.51.100.1:23456/auth",
		"https://u:short@127.0.0.1:23456/auth",
		"https://u:" + secret + "@127.0.0.1:23456/other",
		"https://u:" + secret + "@127.0.0.1:23456/auth?x=1",
		"https://u:" + secret + "@127.0.0.1:23456/auth#frag",
		"https://u:" + secret + "@127.0.0.1/auth",
		"https://u:" + secret + "@localhost:23456/auth",
	} {
		if _, err := ParseCallbackEndpoint(bad, true); err == nil {
			t.Fatalf("unsafe callback URL accepted: %s", bad)
		}
	}
	// Config input accepts userinfo URL and redacts it from API metadata.
	in := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth: AuthInput{Type: "http", HTTP: &AuthHTTPInput{URL: raw, Insecure: false}}, TrafficStatsPort: 19001,
	}
	if err := ValidateConfigInput(&in); err != nil {
		t.Fatalf("userinfo config rejected: %v", err)
	}
	yaml, err := RenderYAML(in, strings.Repeat("a", 64), "node-1")
	if err != nil {
		t.Fatalf("render http userinfo config: %v", err)
	}
	if !strings.Contains(yaml, "insecure: false") || !strings.Contains(yaml, secret) {
		t.Fatalf("rendered YAML missing expected callback URL/insecure false")
	}
	red := RedactedConfig(in)
	if auth := red["auth"].(map[string]any); strings.Contains(auth["http_url"].(string), secret) || strings.Contains(auth["http_url"].(string), "@") || auth["http_credentials_configured"] != true {
		t.Fatalf("redacted config leaked userinfo: %+v", auth)
	}
}
