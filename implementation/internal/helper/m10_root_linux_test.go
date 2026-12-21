//go:build linux

package helper

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestM10RootFirewallPortRangePreservesUnrelated(t *testing.T) {
	requireRootTests(t)
	if _, err := os.Stat("/usr/sbin/nft"); err != nil {
		t.Skip("nftables unavailable")
	}
	nft := "/usr/sbin/nft"
	run := func(script string) {
		t.Helper()
		cmd := exec.Command(nft, "-f", "-")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nft script failed: %v\n%s\n%s", err, script, out)
		}
	}
	cleanup := func(family, table string) { _ = exec.Command(nft, "delete", "table", family, table).Run() }
	for _, tname := range [][2]string{{"ip", "m10_unrelated"}, {"ip6", "m10_unrelated"}, {"ip", "m10_nat"}, {"ip6", "m10_nat"}, {"inet", "h2mp"}} {
		cleanup(tname[0], tname[1])
	}
	t.Cleanup(func() {
		for _, tname := range [][2]string{{"ip", "m10_unrelated"}, {"ip6", "m10_unrelated"}, {"ip", "m10_nat"}, {"ip6", "m10_nat"}, {"inet", "h2mp"}} {
			cleanup(tname[0], tname[1])
		}
	})
	run(`table ip m10_unrelated {
  chain input {
    type filter hook input priority 0; policy accept;
    tcp dport 65001 accept
  }
}
table ip6 m10_unrelated {
  chain input {
    type filter hook input priority 0; policy accept;
    tcp dport 65002 accept
  }
}
table ip m10_nat {
  chain prerouting {
    type nat hook prerouting priority -100; policy accept;
    tcp dport 65003 dnat to 127.0.0.1:65004
  }
}
table ip6 m10_nat {
  chain prerouting {
    type nat hook prerouting priority -100; policy accept;
  }
}`)
	before := map[string]string{
		"ip/m10_unrelated":  nftList(t, nft, "ip", "m10_unrelated"),
		"ip6/m10_unrelated": nftList(t, nft, "ip6", "m10_unrelated"),
		"ip/m10_nat":        nftList(t, nft, "ip", "m10_nat"),
		"ip6/m10_nat":       nftList(t, nft, "ip6", "m10_nat"),
	}
	base := t.TempDir()
	cfg := testServerConfig(t, base, 0)
	_, client := startTestHelper(t, cfg)
	rules := FirewallRules{Chains: []FirewallChain{
		{Name: "input", Type: "filter", Hook: "input", Priority: 0, Policy: "accept", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 443, Action: "accept"}}},
		{Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 20000, DestinationPortEnd: 20010, Action: "redirect", RedirectToPort: 443}}},
	}}
	apply := callOK(t, client, OpFirewallApply, map[string]any{"rules": rules}).(map[string]any)
	snapshot, _ := apply["snapshot_id"].(string)
	if snapshot == "" || apply["applied"] != true || apply["after_sha256"] == "" {
		t.Fatalf("apply result: %+v", apply)
	}
	// Snapshot custody: root-only 0700 dir and 0600 file, no extra files.
	fwDir := filepath.Join(cfg.StateDir, "firewall")
	if info, err := os.Stat(fwDir); err != nil || info.Mode().Perm() != 0o700 || !info.IsDir() {
		t.Fatalf("firewall snapshot dir mode: %v %v", info, err)
	}
	snapPath := filepath.Join(fwDir, "snap-"+snapshot+".json")
	if info, err := os.Stat(snapPath); err != nil || info.Mode().Perm() != 0o600 || info.IsDir() {
		t.Fatalf("firewall snapshot file mode: %v %v", info, err)
	}
	obs := callOK(t, client, OpFirewallObserve, map[string]any{}).(map[string]any)
	if obs["present"] != true || obs["sha256"] != apply["after_sha256"] {
		t.Fatalf("observe result: %+v apply=%+v", obs, apply)
	}
	table := nftList(t, nft, "inet", "h2mp")
	if !strings.Contains(table, "udp dport 20000-20010 redirect to :443") || !strings.Contains(table, "udp dport 443 accept") {
		t.Fatalf("H2MP range redirect missing: %s", table)
	}
	callOK(t, client, OpFirewallRollback, map[string]any{"snapshot_id": snapshot})
	if out := nftList(t, nft, "inet", "h2mp"); out != "" {
		t.Fatalf("rollback left H2MP table: %s", out)
	}
	for name, want := range before {
		family, tableName, _ := strings.Cut(name, "/")
		if got := nftList(t, nft, family, tableName); got != want {
			t.Fatalf("unrelated table %s changed:\nbefore=%s\nafter=%s", name, want, got)
		}
	}
}
