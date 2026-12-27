package domain

import (
	"testing"
	"time"
)

func TestPanelSubdomainValidationAndMappingSeparation(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for _, valid := range []string{"abcde", "panel", "panel-1", "panel.eu", "a.b.c"} {
		if !ValidPanelSubdomain(valid) {
			t.Fatalf("valid panel subdomain rejected: %q", valid)
		}
	}
	for _, invalid := range []string{"", ".panel", "panel.", "panel..eu", "Panel", "bad_label", "panel/eu", "a b", "-panel"} {
		if ValidPanelSubdomain(invalid) {
			t.Fatalf("invalid panel subdomain accepted: %q", invalid)
		}
	}
	// Legacy 5-character helper remains exact for generated labels.
	if !ValidPanelLabel("ab12c") || !ValidPanelLabel("panel") || ValidPanelLabel("12345") || ValidPanelLabel("panel1") {
		t.Fatal("legacy ValidPanelLabel behavior changed unexpectedly")
	}
	mapping := TenantDomainMapping{
		TenantID: "0190f0e0-0000-7000-8000-000000000001", ApexDomain: "example.com",
		PanelLabel: "panel.eu", PanelHostname: "panel.eu.example.com",
		DNSAddresses: []string{"A:203.0.113.10"}, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := mapping.Validate(); err != nil {
		t.Fatalf("explicit multi-label panel subdomain mapping rejected: %v", err)
	}
	mapping.PanelHostname = "example.com"
	if err := mapping.Validate(); err == nil {
		t.Fatal("panel hostname equal to apex accepted")
	}
	mapping.PanelHostname = "panel.eu.example.com"
	mapping.PanelLabel = "Panel.EU"
	if err := mapping.Validate(); err == nil {
		t.Fatal("uppercase panel label accepted")
	}
}
