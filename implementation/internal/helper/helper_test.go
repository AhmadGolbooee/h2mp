package helper

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrictFrameValidation(t *testing.T) {
	valid := []byte(`{"id":"r1","op":"ping","params":{}}`)
	req, rpcError := decodeStrictFrame(valid, DefaultMaxDepth)
	if rpcError != nil || req.ID != "r1" || req.Op != OpPing {
		t.Fatalf("valid frame rejected: req=%+v err=%+v", req, rpcError)
	}
	cases := []struct {
		name string
		raw  []byte
		code string
	}{
		{"empty", nil, CodeBadFrame},
		{"invalid utf8", []byte{0xff, 0xfe, '{'}, CodeBadFrame},
		{"garbage", []byte("not json"), CodeBadJSON},
		{"duplicate key", []byte(`{"id":"r1","op":"ping","params":{},"id":"r2"}`), CodeBadJSON},
		{"deep nesting", []byte(`{"id":"r1","op":"ping","params":{"a":{"b":{"c":{"d":{"e":{"f":{"g":{"h":{"i":1}}}}}}}}}}`), CodeBadJSON},
		{"top-level array", []byte(`[{"id":"r1","op":"ping","params":{}}]`), CodeBadRequest},
		{"extra top-level", []byte(`{"id":"r1","op":"ping","params":{},"command":"id"}`), CodeBadRequest},
		{"missing params", []byte(`{"id":"r1","op":"ping"}`), CodeBadRequest},
		{"numeric id", []byte(`{"id":1,"op":"ping","params":{}}`), CodeBadRequest},
		{"unknown op", []byte(`{"id":"r1","op":"exec","params":{"argv":["/bin/sh"]}}`), CodeUnknownOp},
		{"params array", []byte(`{"id":"r1","op":"ping","params":[]}`), CodeInvalidParams},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, rpcError := decodeStrictFrame(tc.raw, DefaultMaxDepth)
			if rpcError == nil || rpcError.Code != tc.code {
				t.Fatalf("got %+v want code %s", rpcError, tc.code)
			}
		})
	}
	// A rejected frame never echoes its input into the error message.
	_, rpcError = decodeStrictFrame([]byte(`{"id":"r1","op":"exec","params":{"secret":"CANARY"}}`), DefaultMaxDepth)
	if rpcError != nil && strings.Contains(rpcError.Message, "CANARY") {
		t.Fatalf("error leaked caller input: %+v", rpcError)
	}
}

func TestDispatchClosedOpsAndDiagnostics(t *testing.T) {
	s := &Server{cfg: DefaultConfig()}
	if _, rpcError := s.dispatch(context.Background(), parsedRequest{Op: OpDiagnosticsRead, Params: map[string]any{"topic": "helper"}}); rpcError != nil {
		t.Fatalf("helper diagnostics rejected: %+v", rpcError)
	}
	if _, rpcError := s.dispatch(context.Background(), parsedRequest{Op: OpDiagnosticsRead, Params: map[string]any{"topic": "/etc/passwd"}}); rpcError == nil || rpcError.Code != CodeInvalidParams {
		t.Fatalf("arbitrary diagnostics topic accepted: %+v", rpcError)
	}
	if _, rpcError := s.dispatch(context.Background(), parsedRequest{Op: "exec", Params: map[string]any{}}); rpcError == nil || rpcError.Code != CodeUnknownOp {
		t.Fatalf("unknown op accepted: %+v", rpcError)
	}
	if _, rpcError := s.dispatch(context.Background(), parsedRequest{Op: OpPing, Params: map[string]any{"command": "id"}}); rpcError == nil || rpcError.Code != CodeInvalidParams {
		t.Fatalf("ping extra params accepted: %+v", rpcError)
	}
}

func TestReadFrameBounds(t *testing.T) {
	reader := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", 80)+"\n"), 128)
	if _, err := readFrame(reader, 64); err != errFrameTooLarge {
		t.Fatalf("oversized frame error=%v want errFrameTooLarge", err)
	}
	reader = bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", 64)+"\n"), 128)
	frame, err := readFrame(reader, 64)
	if err != nil || len(frame) != 64 {
		t.Fatalf("valid frame len=%d err=%v", len(frame), err)
	}
	reader = bufio.NewReaderSize(strings.NewReader("no-newline"), 128)
	if _, err := readFrame(reader, 64); err == nil {
		t.Fatal("partial/unterminated frame accepted")
	}
}

func TestFirewallCompilerAndValidation(t *testing.T) {
	valid := FirewallRules{Chains: []FirewallChain{
		{Name: "input", Type: "filter", Hook: "input", Priority: 0, Policy: "accept", Rules: []FirewallRule{
			{Protocol: "tcp", DestinationPort: 443, Action: "accept"},
			{Protocol: "udp", DestinationPort: 443, SourcePrefix: "203.0.113.0/24", Action: "drop"},
		}},
		{Name: "redirect", Type: "nat", Hook: "prerouting", Priority: -100, Rules: []FirewallRule{
			{Protocol: "tcp", DestinationPort: 8443, Action: "dnat", DNATTo: "127.0.0.1:9443"},
		}},
	}}
	script, err := compileFirewallRules(valid)
	if err != nil {
		t.Fatalf("valid firewall rules rejected: %v", err)
	}
	for _, needle := range []string{"table inet h2mp", "type filter hook input priority 0", "tcp dport 443 accept", "ip saddr 203.0.113.0/24", "dnat to 127.0.0.1:9443"} {
		if !strings.Contains(script, needle) {
			t.Fatalf("compiled script missing %q:\n%s", needle, script)
		}
	}
	if strings.Contains(script, "flush ruleset") || strings.Contains(script, "table ip ") {
		t.Fatalf("compiler emitted forbidden global/table syntax: %s", script)
	}
	bad := []FirewallRules{
		{Chains: []FirewallChain{{Name: "input", Type: "nat", Hook: "input"}}},
		{Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input", Rules: []FirewallRule{{Protocol: "tcp", DestinationPort: 0, Action: "accept"}}}}},
		{Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input", Rules: []FirewallRule{{Protocol: "tcp", DestinationPort: 443, Action: "dnat", DNATTo: "10.0.0.1:443"}}}}},
		{Chains: []FirewallChain{{Name: "input", Type: "filter", Hook: "input"}, {Name: "input", Type: "filter", Hook: "input"}}},
	}
	for _, rules := range bad {
		if _, err := compileFirewallRules(rules); err == nil {
			t.Fatalf("invalid firewall rules accepted: %+v", rules)
		}
	}
	if script, err := compileFirewallRules(FirewallRules{}); err != nil || script != "" {
		t.Fatalf("empty rules should compile to no-op: %q %v", script, err)
	}
}

func TestInstallWritesFixedDirectoriesAndUnits(t *testing.T) {
	base := t.TempDir()
	opts := InstallOptions{
		RootDir: filepath.Join(base, "etc-h2mp"), StateDir: filepath.Join(base, "var-lib"),
		RuntimeDir: filepath.Join(base, "run"), SystemdDir: filepath.Join(base, "systemd"),
		BinaryDir: filepath.Join(base, "bin"), Output: os.Stderr,
	}
	if err := Install(opts); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, rel := range []string{"etc-h2mp/instances", "etc-h2mp/certs", "var-lib/helper/firewall", "var-lib/agent", "run"} {
		if info, err := os.Stat(filepath.Join(base, rel)); err != nil || !info.IsDir() {
			t.Fatalf("install dir %s missing: %v", rel, err)
		}
	}
	for _, unit := range []string{"h2mp-helper.service", "h2mp-server.service", "h2mp-agent.service", "h2mp-authd.service", "h2mp-instance@.service"} {
		data, err := os.ReadFile(filepath.Join(base, "systemd", unit))
		if err != nil || len(data) == 0 {
			t.Fatalf("unit %s missing: %v", unit, err)
		}
	}
	// The unit payload must be valid enough to be deterministic and contain no
	// shell/command interpolation surface.
	helperUnit, _ := os.ReadFile(filepath.Join(base, "systemd", "h2mp-helper.service"))
	if !strings.Contains(string(helperUnit), "ExecStart=/usr/local/lib/h2mp/h2mp-helper serve") || strings.Contains(string(helperUnit), "sh -c") {
		t.Fatalf("unexpected helper unit: %s", helperUnit)
	}
}
