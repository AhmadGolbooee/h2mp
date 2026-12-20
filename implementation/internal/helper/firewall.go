package helper

import (
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// FirewallRules is the closed typed M3 firewall foundation. It only describes
// the dedicated "inet h2mp" table; callers cannot submit raw nft syntax,
// global flushes, includes, or other table names.
type FirewallRules struct {
	Chains []FirewallChain `json:"chains"`
}

// FirewallChain is one base chain in the H2MP-owned table.
type FirewallChain struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Hook     string         `json:"hook"`
	Priority int            `json:"priority"`
	Policy   string         `json:"policy,omitempty"`
	Rules    []FirewallRule `json:"rules,omitempty"`
}

// FirewallRule is one bounded rule expression.
type FirewallRule struct {
	Protocol          string `json:"protocol,omitempty"`
	DestinationPort   int    `json:"destination_port,omitempty"`
	SourcePrefix      string `json:"source_prefix,omitempty"`
	DestinationPrefix string `json:"destination_prefix,omitempty"`
	Action            string `json:"action"`
	DNATTo            string `json:"dnat_to,omitempty"`
}

var firewallNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func validateFirewallRules(rules FirewallRules) error {
	if len(rules.Chains) > 16 {
		return fmt.Errorf("too many chains")
	}
	seenChains := map[string]bool{}
	for _, chain := range rules.Chains {
		if !firewallNamePattern.MatchString(chain.Name) || seenChains[chain.Name] {
			return fmt.Errorf("invalid or duplicate chain")
		}
		seenChains[chain.Name] = true
		switch chain.Type {
		case "filter", "nat":
		default:
			return fmt.Errorf("invalid chain type")
		}
		switch chain.Hook {
		case "input", "forward", "output":
			if chain.Type != "filter" {
				return fmt.Errorf("chain type/hook mismatch")
			}
		case "prerouting", "postrouting":
			if chain.Type != "nat" {
				return fmt.Errorf("chain type/hook mismatch")
			}
		default:
			return fmt.Errorf("invalid chain hook")
		}
		if chain.Priority < -400 || chain.Priority > 400 {
			return fmt.Errorf("invalid chain priority")
		}
		switch chain.Policy {
		case "", "accept", "drop":
		default:
			return fmt.Errorf("invalid chain policy")
		}
		if len(chain.Rules) > 128 {
			return fmt.Errorf("too many rules")
		}
		for _, rule := range chain.Rules {
			if err := validateFirewallRule(chain, rule); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateFirewallRule(chain FirewallChain, rule FirewallRule) error {
	switch rule.Protocol {
	case "tcp", "udp":
	default:
		return fmt.Errorf("invalid rule protocol")
	}
	if rule.DestinationPort < 1 || rule.DestinationPort > 65535 {
		return fmt.Errorf("invalid destination port")
	}
	if rule.SourcePrefix != "" {
		if _, err := netip.ParsePrefix(rule.SourcePrefix); err != nil {
			return fmt.Errorf("invalid source prefix")
		}
	}
	if rule.DestinationPrefix != "" {
		if _, err := netip.ParsePrefix(rule.DestinationPrefix); err != nil {
			return fmt.Errorf("invalid destination prefix")
		}
	}
	switch rule.Action {
	case "accept", "drop":
		if rule.DNATTo != "" {
			return fmt.Errorf("dnat_to requires dnat action")
		}
	case "dnat":
		if chain.Type != "nat" || chain.Hook != "prerouting" {
			return fmt.Errorf("dnat requires nat prerouting")
		}
		target, err := netip.ParseAddrPort(rule.DNATTo)
		if err != nil {
			return fmt.Errorf("invalid dnat target")
		}
		if !target.Addr().IsLoopback() {
			return fmt.Errorf("dnat target must be loopback")
		}
	default:
		return fmt.Errorf("invalid rule action")
	}
	return nil
}

func compileFirewallRules(rules FirewallRules) (string, error) {
	if err := validateFirewallRules(rules); err != nil {
		return "", err
	}
	if len(rules.Chains) == 0 {
		return "", nil
	}
	var body strings.Builder
	body.WriteString("table inet h2mp {\n")
	chains := append([]FirewallChain(nil), rules.Chains...)
	sort.SliceStable(chains, func(i, j int) bool { return chains[i].Name < chains[j].Name })
	for _, chain := range chains {
		body.WriteString("  chain ")
		body.WriteString(chain.Name)
		body.WriteString(" {\n")
		body.WriteString(fmt.Sprintf("    type %s hook %s priority %d;", chain.Type, chain.Hook, chain.Priority))
		if chain.Policy != "" {
			body.WriteString(" policy ")
			body.WriteString(chain.Policy)
			body.WriteString(";")
		}
		body.WriteString("\n")
		for _, rule := range chain.Rules {
			body.WriteString("    ")
			body.WriteString(compileFirewallRule(rule))
			body.WriteString("\n")
		}
		body.WriteString("  }\n")
	}
	body.WriteString("}\n")
	return body.String(), nil
}

func compileFirewallRule(rule FirewallRule) string {
	var parts []string
	if rule.SourcePrefix != "" {
		prefix, _ := netip.ParsePrefix(rule.SourcePrefix)
		if prefix.Addr().Is4() {
			parts = append(parts, "ip saddr", prefix.String())
		} else {
			parts = append(parts, "ip6 saddr", prefix.String())
		}
	}
	if rule.DestinationPrefix != "" {
		prefix, _ := netip.ParsePrefix(rule.DestinationPrefix)
		if prefix.Addr().Is4() {
			parts = append(parts, "ip daddr", prefix.String())
		} else {
			parts = append(parts, "ip6 daddr", prefix.String())
		}
	}
	parts = append(parts, rule.Protocol, "dport", fmt.Sprintf("%d", rule.DestinationPort))
	if rule.Action == "dnat" {
		parts = append(parts, "dnat", "to", rule.DNATTo)
	} else {
		parts = append(parts, rule.Action)
	}
	return strings.Join(parts, " ")
}
