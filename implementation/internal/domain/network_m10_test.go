package domain

import (
	"strings"
	"testing"
)

func intPtr(v int) *int { return &v }

func TestM10ValidateFirewallRuleRestrictions(t *testing.T) {
	base := FirewallRule{
		RuleGroup: "m10", Description: "listener", Priority: 100, Family: "ipv4", Protocol: "udp",
		PortStart: 20000, PortEnd: 20010, Action: "accept", Enabled: true,
	}
	valid := base
	if err := ValidateFirewallRule(&valid); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
	if valid.OwnerTag != "h2mp" || valid.RuleGroup != "m10" {
		t.Fatalf("rule normalization: %+v", valid)
	}
	redirect := base
	redirect.Action = "redirect"
	redirect.RedirectToPort = intPtr(24443)
	if err := ValidateFirewallRule(&redirect); err != nil {
		t.Fatalf("redirect rule rejected: %v", err)
	}
	redirectBad := base
	redirectBad.Action = "redirect"
	if err := ValidateFirewallRule(&redirectBad); err == nil {
		t.Fatal("redirect without target port accepted")
	}
	acceptWithRedirect := base
	acceptWithRedirect.RedirectToPort = intPtr(24443)
	if err := ValidateFirewallRule(&acceptWithRedirect); err == nil {
		t.Fatal("accept rule with redirect target accepted")
	}
	for name, mutate := range map[string]func(*FirewallRule){
		"drop":           func(r *FirewallRule) { r.Action = "drop" },
		"raw nft":        func(r *FirewallRule) { r.Action = "accept; flush ruleset" },
		"bad group":      func(r *FirewallRule) { r.RuleGroup = "Bad Group" },
		"bad priority":   func(r *FirewallRule) { r.Priority = 1001 },
		"bad family":     func(r *FirewallRule) { r.Family = "dual" },
		"bad protocol":   func(r *FirewallRule) { r.Protocol = "sctp" },
		"port range":     func(r *FirewallRule) { r.PortStart, r.PortEnd = 20010, 20000 },
		"port zero":      func(r *FirewallRule) { r.PortStart, r.PortEnd = 0, 0 },
		"bad cidr":       func(r *FirewallRule) { r.SourceCIDRs = []string{"not-a-cidr"} },
		"foreign owner":  func(r *FirewallRule) { r.OwnerTag = "other" },
		"description nl": func(r *FirewallRule) { r.Description = "bad\nline" },
	} {
		rule := base
		mutate(&rule)
		if err := ValidateFirewallRule(&rule); err == nil {
			t.Fatalf("invalid rule (%s) accepted: %+v", name, rule)
		}
	}
	normalized := base
	normalized.SourceCIDRs = []string{"203.0.113.7/24", "2001:db8::1/64"}
	if err := ValidateFirewallRule(&normalized); err != nil {
		t.Fatalf("cidr normalization: %v", err)
	}
	if normalized.SourceCIDRs[0] != "203.0.113.0/24" || normalized.SourceCIDRs[1] != "2001:db8::/64" {
		t.Fatalf("cidrs not masked: %+v", normalized.SourceCIDRs)
	}
}

func TestM10ValidateHoppingProfileSemantics(t *testing.T) {
	fixed := HoppingProfile{
		Name: "edge hop", Protocol: "udp", PortStart: 20000, PortEnd: 20010,
		IntervalMode: "fixed", IntervalSeconds: intPtr(30),
	}
	if err := ValidateHoppingProfile(&fixed); err != nil {
		t.Fatalf("valid fixed profile rejected: %v", err)
	}
	if fixed.Status != "pending" {
		t.Fatalf("default status=%q", fixed.Status)
	}
	random := HoppingProfile{
		Name: "edge random", PortStart: 20000, PortEnd: 20010, IntervalMode: "random",
		MinIntervalSeconds: intPtr(15), MaxIntervalSeconds: intPtr(45),
	}
	if err := ValidateHoppingProfile(&random); err != nil {
		t.Fatalf("valid random profile rejected: %v", err)
	}
	portSet := HoppingProfile{
		Name: "edge set", PortSet: "443,8443,2053-2096", IntervalMode: "fixed", IntervalSeconds: intPtr(30),
	}
	if err := ValidateHoppingProfile(&portSet); err != nil {
		t.Fatalf("valid port set profile rejected: %v", err)
	}
	if portSet.PortSet != "443,2053-2096,8443" {
		t.Fatalf("port set not normalized: %q", portSet.PortSet)
	}
	cases := map[string]HoppingProfile{
		"tcp":                {Name: "x", Protocol: "tcp", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed", IntervalSeconds: intPtr(30)},
		"reversed range":     {Name: "x", PortStart: 20010, PortEnd: 20000, IntervalMode: "fixed", IntervalSeconds: intPtr(30)},
		"range too large":    {Name: "x", PortStart: 1, PortEnd: 5000, IntervalMode: "fixed", IntervalSeconds: intPtr(30)},
		"short fixed":        {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed", IntervalSeconds: intPtr(4)},
		"missing interval":   {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed"},
		"random with fixed":  {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "random", IntervalSeconds: intPtr(30), MinIntervalSeconds: intPtr(15), MaxIntervalSeconds: intPtr(45)},
		"random missing max": {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "random", MinIntervalSeconds: intPtr(15)},
		"random min gt max":  {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "random", MinIntervalSeconds: intPtr(60), MaxIntervalSeconds: intPtr(45)},
		"fixed with min":     {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed", IntervalSeconds: intPtr(30), MinIntervalSeconds: intPtr(15)},
		"unknown mode":       {Name: "x", PortStart: 20000, PortEnd: 20010, IntervalMode: "random-ish", IntervalSeconds: intPtr(30)},
		"empty name":         {Name: " ", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed", IntervalSeconds: intPtr(30)},
	}
	for name, profile := range cases {
		p := profile
		if err := ValidateHoppingProfile(&p); err == nil {
			t.Fatalf("invalid hopping profile (%s) accepted: %+v", name, p)
		}
	}
}

func TestM10ValidateDomainEmailAndSANs(t *testing.T) {
	for _, good := range []string{"vpn.example.com", "a-b.example.co.uk"} {
		if err := ValidateDomainName("domain", good); err != nil {
			t.Fatalf("valid domain %q rejected: %v", good, err)
		}
	}
	for _, bad := range []string{"", "localhost", "*.example.com", "vpn.example.com:443", "https://vpn.example.com", "127.0.0.1", "bad_label.example.com"} {
		if err := ValidateDomainName("domain", bad); err == nil {
			t.Fatalf("invalid domain %q accepted", bad)
		}
	}
	if err := ValidateEmail("email", "ops@example.com"); err != nil {
		t.Fatalf("valid email rejected: %v", err)
	}
	for _, bad := range []string{"no-at", "a@b", "a b@example.com", "a@example.com\r\nBcc: x", "a@127.0.0.1"} {
		if err := ValidateEmail("email", bad); err == nil {
			t.Fatalf("invalid email %q accepted", bad)
		}
	}
	sans, err := ValidateCertificateSANs([]string{"VPN.Example.com", "vpn.example.com", "203.0.113.7"})
	if err != nil {
		t.Fatalf("valid SANs rejected: %v", err)
	}
	if len(sans) != 2 || sans[0] != "vpn.example.com" || sans[1] != "203.0.113.7" {
		t.Fatalf("normalized SANs: %+v", sans)
	}
	if _, err := ValidateCertificateSANs(nil); err == nil {
		t.Fatal("empty SAN list accepted")
	}
	if _, err := ValidateCertificateSANs([]string{"*.example.com"}); err == nil {
		t.Fatal("wildcard SAN accepted")
	}
}

func FuzzM10DomainAndEmailValidators(f *testing.F) {
	f.Add("vpn.example.com")
	f.Add("ops@example.com")
	f.Add("*.example.com")
	f.Add("bad\ninput\x00")
	f.Fuzz(func(t *testing.T, value string) {
		trimmed := strings.TrimSpace(value)
		if ValidateDomainName("domain", value) == nil {
			if strings.ContainsAny(trimmed, " \t\r\n/\\:@?#[]*") {
				t.Fatalf("domain validator accepted forbidden character in %q", value)
			}
			if len(trimmed) > 253 || strings.Contains(trimmed, "..") {
				t.Fatalf("domain validator accepted malformed name %q", value)
			}
		}
		if ValidateEmail("email", value) == nil {
			if !strings.Contains(trimmed, "@") || strings.ContainsAny(trimmed, " \t\r\n<>\"'\\") {
				t.Fatalf("email validator accepted malformed value: %q", value)
			}
		}
	})
}

func FuzzM10HoppingValidatorNeverPanics(f *testing.F) {
	f.Add("fixed", 20000, 20010, 30, 0, 0)
	f.Add("random", 20000, 20010, 0, 15, 45)
	f.Fuzz(func(t *testing.T, mode string, start, end, fixed, minI, maxI int) {
		profile := HoppingProfile{
			Name: "fuzz", Protocol: "udp", PortStart: start, PortEnd: end, IntervalMode: mode,
		}
		if fixed != 0 {
			profile.IntervalSeconds = &fixed
		}
		if minI != 0 {
			profile.MinIntervalSeconds = &minI
		}
		if maxI != 0 {
			profile.MaxIntervalSeconds = &maxI
		}
		_ = ValidateHoppingProfile(&profile)
	})
}
