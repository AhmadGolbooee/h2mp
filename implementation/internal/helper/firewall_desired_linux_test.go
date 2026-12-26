//go:build linux

package helper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesiredFirewallPersistLoadAndTamperDetection(t *testing.T) {
	s := &Server{cfg: Config{StateDir: t.TempDir()}}
	script := "table inet h2mp {\n  chain input {\n    type filter hook input priority 0; policy accept;\n    tcp dport 443 accept\n  }\n}\n"
	if err := s.storeDesiredFirewall(script); err != nil {
		t.Fatalf("store desired: %v", err)
	}
	got, ok, err := s.loadDesiredFirewall()
	if err != nil || !ok || got != script {
		t.Fatalf("load desired: ok=%v err=%v got=%q", ok, err, got)
	}
	path := filepath.Join(s.cfg.StateDir, "firewall", "desired.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), "tcp dport 443", "tcp dport 22", 1)
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.loadDesiredFirewall(); err == nil {
		t.Fatal("tampered desired firewall accepted")
	}
	if err := s.storeDesiredFirewall(""); err != nil {
		t.Fatalf("clear desired: %v", err)
	}
	if _, ok, err := s.loadDesiredFirewall(); err != nil || ok {
		t.Fatalf("cleared desired still loaded: ok=%v err=%v", ok, err)
	}
	// A script touching unrelated tables is rejected even with a matching digest.
	if err := s.storeDesiredFirewall("table inet h2mp {\n}\ntable inet other {\n}\n"); err != nil {
		t.Fatalf("store malformed desired: %v", err)
	}
	if _, _, err := s.loadDesiredFirewall(); err == nil {
		t.Fatal("desired firewall touching unrelated table accepted")
	}
}
