// Package network contains the platform-neutral typed H2MP firewall model and
// compiler shared by the control plane and the restricted Helper. It can only
// describe the H2MP-owned "inet h2mp" table and never represents raw nftables,
// other tables, includes or global flushes.
package network

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// FirewallRules is the closed typed M3/M10 firewall model.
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

// FirewallRule is one bounded rule expression. DestinationPortEnd extends the
// M3 single-port rule to validated ranges; RedirectToPort supports local
// redirect rules for Hysteria port hopping and managed listeners.
type FirewallRule struct {
	Protocol           string `json:"protocol,omitempty"`
	DestinationPort    int    `json:"destination_port,omitempty"`
	DestinationPortEnd int    `json:"destination_port_end,omitempty"`
	SourcePrefix       string `json:"source_prefix,omitempty"`
	DestinationPrefix  string `json:"destination_prefix,omitempty"`
	Action             string `json:"action"`
	DNATTo             string `json:"dnat_to,omitempty"`
	RedirectToPort     int    `json:"redirect_to_port,omitempty"`
}

var firewallNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// Validate validates the complete typed rule set.
func Validate(rules FirewallRules) error {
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
			if err := validateRule(chain, rule); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRule(chain FirewallChain, rule FirewallRule) error {
	switch rule.Protocol {
	case "tcp", "udp":
	default:
		return fmt.Errorf("invalid rule protocol")
	}
	end := rule.DestinationPortEnd
	if end == 0 {
		end = rule.DestinationPort
	}
	if rule.DestinationPort < 1 || rule.DestinationPort > 65535 || end < rule.DestinationPort || end > 65535 {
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
		if rule.DNATTo != "" || rule.RedirectToPort != 0 {
			return fmt.Errorf("accept/drop rule cannot set redirect target")
		}
	case "redirect":
		if chain.Type != "nat" || chain.Hook != "prerouting" {
			return fmt.Errorf("redirect requires nat prerouting")
		}
		if rule.RedirectToPort < 1 || rule.RedirectToPort > 65535 || rule.DNATTo != "" {
			return fmt.Errorf("invalid redirect target port")
		}
	case "dnat":
		if chain.Type != "nat" || chain.Hook != "prerouting" {
			return fmt.Errorf("dnat requires nat prerouting")
		}
		if rule.RedirectToPort != 0 {
			return fmt.Errorf("dnat cannot set redirect port")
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

// Compile returns the deterministic nftables script for the H2MP-owned table.
func Compile(rules FirewallRules) (string, error) {
	if err := Validate(rules); err != nil {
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
			body.WriteString(compileRule(rule))
			body.WriteString("\n")
		}
		body.WriteString("  }\n")
	}
	body.WriteString("}\n")
	return body.String(), nil
}

func compileRule(rule FirewallRule) string {
	var parts []string
	if rule.Action == "redirect" {
		// Inbound client traffic is redirected; local loopback traffic (for
		// example systemd-resolved on 127.0.0.53:53) must never be hijacked.
		parts = append(parts, `iifname != "lo"`)
	}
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
	end := rule.DestinationPortEnd
	if end == 0 {
		end = rule.DestinationPort
	}
	portExpr := fmt.Sprintf("%d", rule.DestinationPort)
	if end != rule.DestinationPort {
		portExpr = fmt.Sprintf("%d-%d", rule.DestinationPort, end)
	}
	parts = append(parts, rule.Protocol, "dport", portExpr)
	switch rule.Action {
	case "dnat":
		parts = append(parts, "dnat", "to", rule.DNATTo)
	case "redirect":
		parts = append(parts, "redirect", "to", fmt.Sprintf(":%d", rule.RedirectToPort))
	default:
		parts = append(parts, rule.Action)
	}
	return strings.Join(parts, " ")
}

// VerifiedRule is one rule parsed back from the live H2MP-owned nftables
// table. It is evidence of the local firewall layer only; it never proves
// provider/network firewall reachability.
type VerifiedRule struct {
	Protocol       string `json:"protocol"`
	PortStart      int    `json:"port_start"`
	PortEnd        int    `json:"port_end"`
	Action         string `json:"action"`
	RedirectToPort int    `json:"redirect_to_port,omitempty"`
}

var observedRulePattern = regexp.MustCompile(`(?m)\b(tcp|udp)\s+dport\s+([0-9]+)(?:-([0-9]+))?\s+(accept|redirect\s+to\s+:([0-9]+))`)

// ParseObservedRules extracts bounded accept/redirect rules from the live
// `nft list table inet h2mp` output. Anything outside the typed rule shape is
// ignored rather than interpreted.
func ParseObservedRules(tableContent string) []VerifiedRule {
	matches := observedRulePattern.FindAllStringSubmatch(tableContent, 256)
	out := make([]VerifiedRule, 0, len(matches))
	for _, m := range matches {
		start, err1 := strconv.Atoi(m[2])
		end := start
		if m[3] != "" {
			parsed, err := strconv.Atoi(m[3])
			if err != nil {
				continue
			}
			end = parsed
		}
		if err1 != nil || start < 1 || end < start || end > 65535 {
			continue
		}
		rule := VerifiedRule{Protocol: m[1], PortStart: start, PortEnd: end, Action: m[4]}
		if strings.HasPrefix(rule.Action, "redirect") {
			rule.Action = "redirect"
			port, err := strconv.Atoi(m[5])
			if err != nil || port < 1 || port > 65535 {
				continue
			}
			rule.RedirectToPort = port
		} else {
			rule.Action = "accept"
		}
		out = append(out, rule)
	}
	return out
}

// Hash returns the SHA-256 hex digest of compiled rules.
func Hash(rules FirewallRules) (string, error) {
	script, err := Compile(rules)
	if err != nil {
		return "", err
	}
	return HashScript(script), nil
}

// HashScript returns the SHA-256 hex digest of a compiled script.
func HashScript(script string) string {
	sum := sha256.Sum256([]byte(script))
	return hex.EncodeToString(sum[:])
}
