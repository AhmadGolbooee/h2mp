//go:build linux

package helper

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestRootFirewallApplyObserveVerifiedRulesAndRestoreAfterReboot exercises the
// real nftables path: apply returns per-rule verification evidence, a simulated
// reboot (runtime table deleted) is repaired automatically on Helper startup
// from the persisted desired table, unrelated tables are untouched, and
// observation again reports verified rules.
func TestRootFirewallApplyObserveVerifiedRulesAndRestoreAfterReboot(t *testing.T) {
	requireRootTests(t)
	nft := "/usr/sbin/nft"
	if _, err := os.Stat(nft); err != nil {
		t.Skip("nftables unavailable")
	}
	run := func(script string) {
		t.Helper()
		cmd := exec.Command(nft, "-f", "-")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("nft script failed: %v\n%s\n%s", err, script, out)
		}
	}
	cleanup := func(family, table string) { _ = exec.Command(nft, "delete", "table", family, table).Run() }
	cleanup("inet", "h2mp")
	cleanup("ip", "m10_restore_unrelated")
	t.Cleanup(func() {
		cleanup("inet", "h2mp")
		cleanup("ip", "m10_restore_unrelated")
	})
	run(`table ip m10_restore_unrelated {
  chain input {
    type filter hook input priority 0; policy accept;
    tcp dport 65101 accept
  }
}
`)
	beforeUnrelated := nftList(t, nft, "ip", "m10_restore_unrelated")

	base := t.TempDir()
	cfg := testServerConfig(t, base, 0)
	ctx1, cancel1 := context.WithCancel(context.Background())
	srv1, err := NewServer(cfg)
	if err != nil {
		cancel1()
		t.Fatalf("new helper: %v", err)
	}
	if err := srv1.Start(ctx1); err != nil {
		cancel1()
		t.Fatalf("start helper: %v", err)
	}
	client1, err := Dial(cfg.SocketPath, 3*time.Second)
	if err != nil {
		cancel1()
		_ = srv1.Close()
		t.Fatalf("dial helper: %v", err)
	}
	rules := FirewallRules{Chains: []FirewallChain{
		{Name: "input", Type: "filter", Hook: "input", Priority: 0, Policy: "accept", Rules: []FirewallRule{
			{Protocol: "tcp", DestinationPort: 80, Action: "accept"},
			{Protocol: "tcp", DestinationPort: 443, Action: "accept"},
			{Protocol: "udp", DestinationPort: 24443, Action: "accept"},
		}},
		{Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept", Rules: []FirewallRule{
			{Protocol: "udp", DestinationPort: 20000, DestinationPortEnd: 20002, Action: "redirect", RedirectToPort: 24443},
		}},
	}}
	apply := callOK(t, client1, OpFirewallApply, map[string]any{"rules": rules}).(map[string]any)
	if apply["applied"] != true {
		t.Fatalf("apply failed: %+v", apply)
	}
	verified, ok := apply["verified_rules"].([]any)
	if !ok || len(verified) != 4 {
		t.Fatalf("apply verified_rules=%#v want 4 typed rules", apply["verified_rules"])
	}
	assertObservedRule := func(list []any, protocol string, start, end int, action string, redirect int) {
		t.Helper()
		for _, raw := range list {
			item, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if item["protocol"] == protocol && int(item["port_start"].(float64)) == start &&
				int(item["port_end"].(float64)) == end && item["action"] == action &&
				(redirect == 0 || int(item["redirect_to_port"].(float64)) == redirect) {
				return
			}
		}
		t.Fatalf("verified rules %#v missing %s %d-%d %s -> %d", list, protocol, start, end, action, redirect)
	}
	assertObservedRule(verified, "tcp", 80, 80, "accept", 0)
	assertObservedRule(verified, "tcp", 443, 443, "accept", 0)
	assertObservedRule(verified, "udp", 24443, 24443, "accept", 0)
	assertObservedRule(verified, "udp", 20000, 20002, "redirect", 24443)

	obs := callOK(t, client1, OpFirewallObserve, map[string]any{}).(map[string]any)
	if obs["present"] != true || obs["sha256"] != apply["after_sha256"] {
		t.Fatalf("observe mismatch: obs=%+v apply=%+v", obs, apply)
	}
	obsRules, _ := obs["verified_rules"].([]any)
	if len(obsRules) != 4 {
		t.Fatalf("observe verified_rules=%#v want 4", obs["verified_rules"])
	}

	// Simulate reboot: runtime table gone, desired state persists.
	_ = client1.Close()
	_ = srv1.Close()
	cancel1()
	if err := exec.Command(nft, "delete", "table", "inet", "h2mp").Run(); err != nil {
		t.Fatalf("delete h2mp table: %v", err)
	}
	if out := nftList(t, nft, "inet", "h2mp"); out != "" {
		t.Fatalf("table not deleted: %s", out)
	}

	// Start a fresh Helper against the same state; startup restore must
	// reapply the persisted table and verification must report each rule.
	ctx2, cancel2 := context.WithCancel(context.Background())
	srv2, err := NewServer(cfg)
	if err != nil {
		cancel2()
		t.Fatalf("new helper 2: %v", err)
	}
	if err := srv2.Start(ctx2); err != nil {
		cancel2()
		t.Fatalf("start helper 2: %v", err)
	}
	client2, err := Dial(cfg.SocketPath, 3*time.Second)
	if err != nil {
		cancel2()
		_ = srv2.Close()
		t.Fatalf("dial helper 2: %v", err)
	}
	t.Cleanup(func() {
		_ = client2.Close()
		cancel2()
		_ = srv2.Close()
	})
	obs2 := callOK(t, client2, OpFirewallObserve, map[string]any{}).(map[string]any)
	if obs2["present"] != true {
		t.Fatalf("helper did not restore desired firewall after simulated reboot: %+v", obs2)
	}
	verified2, _ := obs2["verified_rules"].([]any)
	if len(verified2) != 4 {
		t.Fatalf("restored verified_rules=%#v want 4", obs2["verified_rules"])
	}
	assertObservedRule(verified2, "udp", 20000, 20002, "redirect", 24443)
	table := nftList(t, nft, "inet", "h2mp")
	if !strings.Contains(table, "udp dport 20000-20002 redirect to :24443") {
		t.Fatalf("restored table missing redirect:\n%s", table)
	}
	if got := nftList(t, nft, "ip", "m10_restore_unrelated"); got != beforeUnrelated {
		t.Fatalf("unrelated table changed after restore:\nbefore=%s\nafter=%s", beforeUnrelated, got)
	}
	// Idempotent re-apply of identical rules succeeds and keeps verification.
	apply2 := callOK(t, client2, OpFirewallApply, map[string]any{"rules": rules}).(map[string]any)
	if apply2["applied"] != true {
		t.Fatalf("idempotent reapply failed: %+v", apply2)
	}
}
