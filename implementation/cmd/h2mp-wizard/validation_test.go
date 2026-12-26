package main

import "testing"

func TestValidatePanelPortRejectsInjectionAndOutOfRange(t *testing.T) {
	for _, valid := range []string{"443", "8443", " 443 "} {
		if err := validatePanelPort(valid); err != nil {
			t.Fatalf("valid port %q rejected: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "0", "65536", "443\nH2MP_SERVE_AGENT_LISTEN=evil", "n", "-1"} {
		if err := validatePanelPort(invalid); err == nil {
			t.Fatalf("invalid port %q accepted", invalid)
		}
	}
}

func TestValidateTrustedProxyList(t *testing.T) {
	if err := validateTrustedProxyList(""); err != nil {
		t.Fatalf("empty trusted proxy rejected: %v", err)
	}
	if err := validateTrustedProxyList("10.0.0.0/8, 192.168.0.0/16, fd00::/8"); err != nil {
		t.Fatalf("valid trusted proxies rejected: %v", err)
	}
	for _, invalid := range []string{"10.0.0.1", "not-a-cidr", "10.0.0.0/8\nH2MP_SERVE_LISTEN=evil"} {
		if err := validateTrustedProxyList(invalid); err == nil {
			t.Fatalf("invalid trusted proxy %q accepted", invalid)
		}
	}
}
