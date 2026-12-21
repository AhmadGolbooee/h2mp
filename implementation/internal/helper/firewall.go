package helper

import "h2mp.local/h2mp/internal/network"

// FirewallRules is the closed typed Helper firewall model. The shared network
// package owns validation/compilation so the control-plane planner and the
// Helper use exactly the same deterministic rules.
type FirewallRules = network.FirewallRules

// FirewallChain is one base chain in the H2MP-owned table.
type FirewallChain = network.FirewallChain

// FirewallRule is one bounded rule expression.
type FirewallRule = network.FirewallRule

func compileFirewallRules(rules FirewallRules) (string, error) {
	return network.Compile(rules)
}
