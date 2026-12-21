package helper

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
)

func TestM10FirewallPortRangeRedirectCompiler(t *testing.T) {
	rules := FirewallRules{Chains: []FirewallChain{{
		Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept",
		Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 20000, DestinationPortEnd: 20010, Action: "redirect", RedirectToPort: 443}},
	}}}
	script, err := compileFirewallRules(rules)
	if err != nil {
		t.Fatalf("compile redirect range: %v", err)
	}
	for _, needle := range []string{"table inet h2mp", "udp dport 20000-20010 redirect to :443"} {
		if !strings.Contains(script, needle) {
			t.Fatalf("compiled script missing %q:\n%s", needle, script)
		}
	}
	if strings.Contains(script, "flush ruleset") || strings.Contains(script, "table ip ") {
		t.Fatalf("forbidden global/table syntax: %s", script)
	}
	bad := []FirewallRules{
		{Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 20000, DestinationPortEnd: 19999, Action: "redirect", RedirectToPort: 443}}}}},
		{Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "redirect", RedirectToPort: 443}}}}},
		{Chains: []FirewallChain{{Name: "prerouting", Type: "nat", Hook: "prerouting", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 1, Action: "redirect", RedirectToPort: 0}}}}},
	}
	for _, r := range bad {
		if _, err := compileFirewallRules(r); err == nil {
			t.Fatalf("invalid range/redirect accepted: %+v", r)
		}
	}
}

func TestM10NetworkPortCheckBounded(t *testing.T) {
	s := &Server{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	result, rpcErr := s.networkPortCheck(context.Background(), map[string]any{"protocol": "tcp", "ports": []int{port}})
	if rpcErr != nil {
		t.Fatalf("port check: %v", rpcErr)
	}
	m := result.(map[string]any)
	results := m["results"].([]networkPortResult)
	if len(results) != 1 || results[0].State != "available" {
		t.Fatalf("unexpected free port result: %+v", results)
	}
	held, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	result, rpcErr = s.networkPortCheck(context.Background(), map[string]any{"protocol": "tcp", "ports": []int{port}})
	if rpcErr != nil {
		t.Fatalf("held port check: %v", rpcErr)
	}
	results = result.(map[string]any)["results"].([]networkPortResult)
	if results[0].State != "unavailable" {
		t.Fatalf("held port reported available: %+v", results)
	}
	for _, params := range []map[string]any{
		{"protocol": "sctp", "ports": []int{1}},
		{"protocol": "tcp", "ports": []int{}},
		{"protocol": "tcp", "ports": []int{1, 1}},
		{"protocol": "tcp", "ports": []int{0}},
	} {
		if _, e := s.networkPortCheck(context.Background(), params); e == nil {
			t.Fatalf("invalid port check accepted: %+v", params)
		}
	}
}
