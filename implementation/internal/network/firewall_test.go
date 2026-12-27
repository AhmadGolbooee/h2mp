package network

import (
	"strings"
	"testing"
)

func TestCompileDeterministicH2MPTableOnly(t *testing.T) {
	rules := FirewallRules{Chains: []FirewallChain{
		{
			Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept",
			Rules: []FirewallRule{
				{Protocol: "udp", DestinationPort: 20000, DestinationPortEnd: 20010, Action: "redirect", RedirectToPort: 24443},
				{Protocol: "udp", DestinationPort: 443, Action: "redirect", RedirectToPort: 24443, SourcePrefix: "203.0.113.0/24"},
			},
		},
		{
			Name: "input", Type: "filter", Hook: "input", Priority: 0, Policy: "accept",
			Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 24443, Action: "accept"}},
		},
	}}
	script, err := Compile(rules)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, needle := range []string{
		"table inet h2mp {",
		`iifname != "lo" udp dport 20000-20010 redirect to :24443`,
		`iifname != "lo" ip saddr 203.0.113.0/24 udp dport 443 redirect to :24443`,
		"udp dport 24443 accept",
	} {
		if !strings.Contains(script, needle) {
			t.Fatalf("compiled script missing %q:\n%s", needle, script)
		}
	}
	if strings.Contains(script, `iifname != "lo" udp dport 24443 accept`) {
		t.Fatalf("accept rule must not carry loopback exclusion:\n%s", script)
	}
	if strings.Contains(script, "flush ruleset") || strings.Contains(script, "table ip ") || strings.Contains(script, "table ip6 ") {
		t.Fatalf("compiled script touches global/unrelated tables:\n%s", script)
	}
	// Chain ordering is canonical regardless of input order.
	reversed := FirewallRules{Chains: []FirewallChain{rules.Chains[1], rules.Chains[0]}}
	second, err := Compile(reversed)
	if err != nil || second != script {
		t.Fatalf("compilation not deterministic:\n%s\n---\n%s", script, second)
	}
	empty, err := Compile(FirewallRules{})
	if err != nil || empty != "" {
		t.Fatalf("empty rules compile to %q err=%v", empty, err)
	}
}

func TestCompileRejectsUnsafeRules(t *testing.T) {
	cases := map[string]FirewallRules{
		"raw action":        {Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "accept; flush ruleset"}}}}},
		"bad chain name":    {Chains: []FirewallChain{{Name: "input x", Type: "filter", Hook: "input"}}},
		"duplicate chain":   {Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input"}, {Name: "input", Type: "filter", Hook: "input"}}},
		"bad hook/type":     {Chains: []FirewallChain{{Name: "input", Type: "nat", Hook: "input"}}},
		"redirect filter":   {Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "redirect", RedirectToPort: 2}}}}},
		"redirect zero":     {Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "redirect"}}}}},
		"bad range":         {Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 10, DestinationPortEnd: 5, Action: "accept"}}}}},
		"bad source":        {Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "accept", SourcePrefix: "1.2.3.4"}}}}},
		"dnat non-loopback": {Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "dnat", DNATTo: "203.0.113.1:53"}}}}},
		"dnat redirect":     {Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "dnat", DNATTo: "127.0.0.1:53", RedirectToPort: 53}}}}},
	}
	for name, rules := range cases {
		if _, err := Compile(rules); err == nil {
			t.Fatalf("unsafe rules (%s) compiled: %+v", name, rules)
		}
	}
	// Loopback DNAT remains representable for future managed adapters.
	dnat := FirewallRules{Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 53, Action: "dnat", DNATTo: "127.0.0.1:5353"}}}}}
	if script, err := Compile(dnat); err != nil || !strings.Contains(script, "udp dport 53 dnat to 127.0.0.1:5353") {
		t.Fatalf("loopback dnat: %v\n%s", err, script)
	}
}

func TestParseObservedRulesExtractsTypedLiveRulesOnly(t *testing.T) {
	table := `table inet h2mp {
  chain input {
    type filter hook input priority 0; policy accept;
    tcp dport 80 accept
    tcp dport 443 accept
    udp dport 24443 accept
    drop all
  }
  chain prerouting {
    type nat hook prerouting priority -100; policy accept;
    iifname != "lo" udp dport 20000-20002 redirect to :24443
  }
}`
	rules := ParseObservedRules(table)
	if len(rules) != 4 {
		t.Fatalf("parsed rules=%+v want 4", rules)
	}
	if rules[0].Protocol != "tcp" || rules[0].PortStart != 80 || rules[0].Action != "accept" {
		t.Fatalf("tcp rule mismatch: %+v", rules[0])
	}
	hop := rules[3]
	if hop.Protocol != "udp" || hop.PortStart != 20000 || hop.PortEnd != 20002 || hop.Action != "redirect" || hop.RedirectToPort != 24443 {
		t.Fatalf("redirect range mismatch: %+v", hop)
	}
	// Arbitrary/garbage lines are ignored, not interpreted.
	if got := ParseObservedRules("flush ruleset\ntable ip filter\nbogus tcp dport x accept"); len(got) != 0 {
		t.Fatalf("unexpected parsed garbage: %+v", got)
	}
}

func FuzzCompileNeverEscapesTypedModel(f *testing.F) {
	f.Add("udp", 20000, 20010, 24443, "203.0.113.0/24")
	f.Add("tcp", 443, 443, 8443, "2001:db8::/64")
	f.Add("udp", 1, 65535, 0, "")
	f.Fuzz(func(t *testing.T, protocol string, start, end, redirect int, source string) {
		rules := FirewallRules{Chains: []FirewallChain{{
			Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept",
			Rules: []FirewallRule{{Protocol: protocol, DestinationPort: start, DestinationPortEnd: end, Action: "redirect", RedirectToPort: redirect, SourcePrefix: source}},
		}}}
		script, err := Compile(rules)
		if err != nil {
			return
		}
		if !strings.HasPrefix(script, "table inet h2mp {\n") || !strings.HasSuffix(script, "}\n") {
			t.Fatalf("unexpected compiled output: %q", script)
		}
		for _, forbidden := range []string{"flush ruleset", "include", "table ip ", "table ip6 ", "\x00"} {
			if strings.Contains(script, forbidden) {
				t.Fatalf("compiled output contains forbidden token %q: %q", forbidden, script)
			}
		}
		if strings.Count(script, "{") != strings.Count(script, "}") {
			t.Fatalf("unbalanced braces: %q", script)
		}
	})
}
