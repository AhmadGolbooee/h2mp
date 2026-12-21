//go:build linux

package helper

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/core"
)

// TestM10CoreHoppingE2E runs the unmodified pinned Core server on one veth
// namespace and the official pinned Core client on another. The server listens
// only on the base UDP port; the Helper-owned inet h2mp redirect forwards the
// hopping range to that base port. Traffic succeeds only if official client
// hopping semantics and the Helper redirect agree. Run via
// research/m10-evidence/run_m10_core_hopping_e2e.sh (isolated netns).
func TestM10CoreHoppingE2E(t *testing.T) {
	if os.Getenv("H2MP_M10_ROOT_TESTS") != "1" {
		t.Skip("H2MP_M10_ROOT_TESTS not set; M10 core hopping E2E is opt-in")
	}
	if os.Geteuid() != 0 {
		t.Skip("M10 core hopping E2E requires euid 0")
	}
	clientNS := os.Getenv("H2MP_M10_CLIENT_NETNS")
	serverIP := os.Getenv("H2MP_M10_SERVER_IP")
	clientIP := os.Getenv("H2MP_M10_CLIENT_IP")
	if clientNS == "" || serverIP == "" || clientIP == "" {
		t.Fatal("H2MP_M10_CLIENT_NETNS, H2MP_M10_SERVER_IP and H2MP_M10_CLIENT_IP are required")
	}
	coreBin := os.Getenv("H2MP_M5_CORE_BIN")
	if coreBin == "" {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		coreBin = filepath.Join(cwd, "dist", "hysteria-linux-amd64")
	}
	if _, err := os.Stat(coreBin); err != nil {
		t.Fatalf("pinned core binary missing at %s: %v", coreBin, err)
	}

	base := t.TempDir()
	now := time.Now().UTC()
	material, err := core.GenerateSelfSigned([]string{"localhost", serverIP}, now)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(base, "server.crt")
	keyPath := filepath.Join(base, "server.key")
	if err := os.WriteFile(certPath, []byte(material.CertPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte(material.KeyPEM), 0o600); err != nil {
		t.Fatal(err)
	}

	// Echo server reachable from the Core server side.
	echoLn, err := net.Listen("tcp", net.JoinHostPort(serverIP, "0"))
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer echoLn.Close()
	go func() {
		for {
			conn, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()
	echoPort := echoLn.Addr().(*net.TCPAddr).Port

	// Pick a free TCP port number for the client forwarder on the client side.
	probeLn, err := net.Listen("tcp", net.JoinHostPort(serverIP, "0"))
	if err != nil {
		t.Fatal(err)
	}
	forwardPort := probeLn.Addr().(*net.TCPAddr).Port
	_ = probeLn.Close()

	const (
		basePort    = 24443
		hopStart    = 20000
		hopEnd      = 20010
		authSecret  = "m10-hop-e2e-secret"
		hopInterval = 5 * time.Second
	)

	serverCfg := fmt.Sprintf("listen: %s:%d\ntls:\n  cert: %s\n  key: %s\nauth:\n  type: password\n  password: %s\n",
		serverIP, basePort, certPath, keyPath, authSecret)
	serverCfgPath := filepath.Join(base, "server.yaml")
	if err := os.WriteFile(serverCfgPath, []byte(serverCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var serverLog bytes.Buffer
	serverCmd := exec.Command(coreBin, "--disable-update-check", "server", "-c", serverCfgPath)
	serverCmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
	serverCmd.Stdout = &serverLog
	serverCmd.Stderr = &serverLog
	if err := serverCmd.Start(); err != nil {
		t.Fatalf("start pinned core server: %v", err)
	}
	var serverExitErr error
	serverExited := make(chan struct{})
	go func() { serverExitErr = serverCmd.Wait(); close(serverExited) }()
	defer func() {
		if serverCmd.Process != nil {
			select {
			case <-serverExited:
			default:
				_ = serverCmd.Process.Kill()
				<-serverExited
			}
		}
	}()
	waitServer := func() {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-serverExited:
				t.Fatalf("core server exited early: %v\n%s", serverExitErr, serverLog.String())
			default:
			}
			data, err := os.ReadFile("/proc/net/udp")
			if err == nil && strings.Contains(string(data), fmt.Sprintf(":%04X", basePort)) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("core server did not bind UDP port %d\n%s", basePort, serverLog.String())
	}
	waitServer()

	// Helper applies the typed H2MP-owned redirect inside the server namespace.
	helperBase := filepath.Join(base, "helper")
	if err := os.MkdirAll(helperBase, 0o700); err != nil {
		t.Fatal(err)
	}
	helperCfg := testServerConfig(t, helperBase, 0)
	// The test intentionally sleeps past one hop interval, so keep the test
	// helper's idle request timeout above the hop wait.
	helperCfg.RequestTimeout = 30 * time.Second
	_, clientRPC := startTestHelper(t, helperCfg)
	rules := FirewallRules{Chains: []FirewallChain{
		{Name: "input", Type: "filter", Hook: "input", Priority: 0, Policy: "accept", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: basePort, Action: "accept"}}},
		{Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept", Rules: []FirewallRule{{Protocol: "udp", DestinationPort: hopStart, DestinationPortEnd: hopEnd, Action: "redirect", RedirectToPort: basePort}}},
	}}
	apply := callOK(t, clientRPC, OpFirewallApply, map[string]any{"rules": rules}).(map[string]any)
	if apply["applied"] != true || apply["after_sha256"] == "" {
		t.Fatalf("helper firewall apply: %+v", apply)
	}

	// Official client on the peer namespace uses the hopping range and interval.
	clientCfg := fmt.Sprintf(`server: %s:%d-%d
auth: %s
tls:
  sni: localhost
  ca: %s
transport:
  udp:
    hopInterval: %s
tcpForwarding:
  - listen: %s:%d
    remote: %s:%d
`, serverIP, hopStart, hopEnd, authSecret, certPath, hopInterval.String(), clientIP, forwardPort, serverIP, echoPort)
	clientCfgPath := filepath.Join(base, "client.yaml")
	if err := os.WriteFile(clientCfgPath, []byte(clientCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var clientLog bytes.Buffer
	clientCmd := exec.Command("ip", "netns", "exec", clientNS, coreBin, "--disable-update-check", "client", "-c", clientCfgPath)
	clientCmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
	clientCmd.Stdout = &clientLog
	clientCmd.Stderr = &clientLog
	if err := clientCmd.Start(); err != nil {
		t.Fatalf("start pinned core client in netns %s: %v", clientNS, err)
	}
	var clientExitErr error
	clientExited := make(chan struct{})
	go func() { clientExitErr = clientCmd.Wait(); close(clientExited) }()
	defer func() {
		if clientCmd.Process != nil {
			select {
			case <-clientExited:
			default:
				_ = clientCmd.Process.Kill()
				<-clientExited
			}
		}
	}()

	// Wait for the client forwarder listener, then verify payload round-trip.
	forwardAddr := net.JoinHostPort(clientIP, strconv.Itoa(forwardPort))
	waitListener := func(timeout time.Duration) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			select {
			case <-clientExited:
				t.Fatalf("core client exited early: %v\n%s", clientExitErr, clientLog.String())
			default:
			}
			conn, err := net.DialTimeout("tcp", forwardAddr, 300*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("core client forwarder not ready: %v\nclient log:\n%s\nserver log:\n%s", err, clientLog.String(), serverLog.String())
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	waitListener(12 * time.Second)
	echo := func(payload string) error {
		conn, err := net.DialTimeout("tcp", forwardAddr, 2*time.Second)
		if err != nil {
			return err
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(6 * time.Second))
		if _, err := conn.Write([]byte(payload)); err != nil {
			return err
		}
		buf := make([]byte, len(payload))
		if _, err := io.ReadFull(conn, buf); err != nil {
			return err
		}
		if string(buf) != payload {
			return fmt.Errorf("echo mismatch: got %q want %q", buf, payload)
		}
		return nil
	}
	if err := echo("hello-m10-core-hop-1"); err != nil {
		t.Fatalf("initial echo through helper redirect failed: %v\nclient log:\n%s\nserver log:\n%s", err, clientLog.String(), serverLog.String())
	}
	// Wait past one hop interval and verify the client recovered on a new
	// random hopping port redirected by the same Helper table.
	time.Sleep(hopInterval + time.Second)
	var hopErr error
	for i := 0; i < 20; i++ {
		hopErr = echo(fmt.Sprintf("hello-m10-core-hop-after-%d", i))
		if hopErr == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if hopErr != nil {
		t.Fatalf("post-hop echo failed: %v\nclient log:\n%s\nserver log:\n%s", hopErr, clientLog.String(), serverLog.String())
	}

	// Confirm the firewall table still contains only the typed redirection.
	table := nftList(t, "/usr/sbin/nft", "inet", "h2mp")
	if !strings.Contains(table, "udp dport 20000-20010 redirect to :24443") || strings.Contains(table, "flush ruleset") {
		t.Fatalf("unexpected inet h2mp table:\n%s", table)
	}
	obs := callOK(t, clientRPC, OpFirewallRollback, map[string]any{"snapshot_id": apply["snapshot_id"]}).(map[string]any)
	if obs["restored"] != true || len(fmt.Sprint(obs["sha256"])) != 64 {
		t.Fatalf("rollback result: %+v", obs)
	}
}
