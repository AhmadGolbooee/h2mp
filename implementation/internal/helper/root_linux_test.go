//go:build linux

package helper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func requireRootTests(t *testing.T) {
	t.Helper()
	if os.Getenv("H2MP_M3_ROOT_TESTS") != "1" {
		t.Skip("H2MP_M3_ROOT_TESTS not set; root integration tests are opt-in")
	}
	if os.Geteuid() != 0 {
		t.Skip("root integration tests require euid 0")
	}
}

func testServerConfig(t *testing.T, base string, allowedUID uint32) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.SocketPath = filepath.Join(base, "run", "helper.sock")
	cfg.SocketDirMode = 0o750
	cfg.SocketMode = 0o600
	cfg.AllowedUID = allowedUID
	cfg.RootDir = filepath.Join(base, "etc")
	cfg.StateDir = filepath.Join(base, "state")
	cfg.MaxFrame = 64 * 1024
	cfg.MaxContent = 32 * 1024
	cfg.MaxConnections = 8
	cfg.MaxRequestsPerConn = 32
	cfg.RequestTimeout = 3 * time.Second
	cfg.CommandTimeout = 5 * time.Second
	return cfg
}

func startTestHelper(t *testing.T, cfg Config) (*Server, *Client) {
	t.Helper()
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("new helper: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		cancel()
		t.Fatalf("start helper: %v", err)
	}
	client, err := Dial(cfg.SocketPath, 3*time.Second)
	if err != nil {
		cancel()
		_ = srv.Close()
		t.Fatalf("dial helper: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		cancel()
		_ = srv.Close()
	})
	return srv, client
}

func testRequestID(op string) string {
	return "t-" + strings.NewReplacer(".", "_", "/", "_").Replace(op)
}

func callOK(t *testing.T, client *Client, op string, params any) any {
	t.Helper()
	resp, err := client.Call(context.Background(), testRequestID(op), op, params)
	if err != nil {
		t.Fatalf("%s transport error: %v", op, err)
	}
	if !resp.OK || resp.Error != nil {
		t.Fatalf("%s failed: %+v", op, resp)
	}
	return resp.Result
}

func callCode(t *testing.T, client *Client, op string, params any, want string) {
	t.Helper()
	resp, err := client.Call(context.Background(), testRequestID(op), op, params)
	if err != nil {
		t.Fatalf("%s transport error: %v", op, err)
	}
	if resp.OK || resp.Error == nil || resp.Error.Code != want {
		t.Fatalf("%s response=%+v want code %s", op, resp, want)
	}
}

func TestRootHelperSocketPeerCredFilesAndLimits(t *testing.T) {
	requireRootTests(t)
	base := t.TempDir()
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := testServerConfig(t, base, 0)
	srv, client := startTestHelper(t, cfg)
	_ = srv
	socketInfo, err := os.Lstat(cfg.SocketPath)
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if socketInfo.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode=%o want 0600", socketInfo.Mode().Perm())
	}
	dirInfo, err := os.Lstat(filepath.Dir(cfg.SocketPath))
	if err != nil || dirInfo.Mode().Perm() != 0o750 {
		t.Fatalf("socket directory mode=%o err=%v want 0750", dirInfo.Mode().Perm(), err)
	}
	callOK(t, client, OpPing, map[string]any{})
	status := callOK(t, client, OpStatusGet, map[string]any{"instance": "node-1"})
	statusMap := status.(map[string]any)
	if int(statusMap["protocol"].(float64)) != ProtocolVersion || statusMap["instance"] != "node-1" {
		t.Fatalf("unexpected status: %+v", status)
	}
	// Fixed config/cert writes and modes.
	content := "listen: 127.0.0.1:443\n"
	digest := sha256.Sum256([]byte(content))
	result := callOK(t, client, OpConfigWrite, map[string]any{
		"path": "instances/node-1.yaml", "content": content, "sha256": hex.EncodeToString(digest[:]),
	})
	_ = result
	configPath := filepath.Join(cfg.RootDir, "instances", "node-1.yaml")
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("config file missing: %v", err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("config mode=%o want 0640", info.Mode().Perm())
	}
	data, _ := os.ReadFile(configPath)
	if string(data) != content {
		t.Fatalf("config content mismatch: %q", data)
	}
	keyContent := "TEST-ONLY-KEY-CONTENT\n"
	keyDigest := sha256.Sum256([]byte(keyContent))
	callOK(t, client, OpCertWrite, map[string]any{
		"path": "certs/node-1.key", "content": keyContent, "sha256": hex.EncodeToString(keyDigest[:]),
	})
	keyInfo, err := os.Stat(filepath.Join(cfg.RootDir, "certs", "node-1.key"))
	if err != nil {
		t.Fatalf("key missing: %v", err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("key mode=%o want 0600", keyInfo.Mode().Perm())
	}
	// Symlink target and symlink directory rejection.
	outside := filepath.Join(base, "outside.txt")
	if err := os.WriteFile(outside, []byte("OUTSIDE-UNTOUCHED\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(cfg.RootDir, "instances", "link.yaml")); err != nil {
		t.Fatal(err)
	}
	callCode(t, client, OpConfigWrite, map[string]any{
		"path": "instances/link.yaml", "content": "pwn", "sha256": hex.EncodeToString(sha256Sum([]byte("pwn"))),
	}, CodeInvalidParams)
	outsideData, _ := os.ReadFile(outside)
	if string(outsideData) != "OUTSIDE-UNTOUCHED\n" {
		t.Fatal("symlink target write escaped allowlist")
	}
	if err := os.Symlink(filepath.Join(base, "outside-dir"), filepath.Join(cfg.RootDir, "certs-link")); err != nil {
		t.Fatal(err)
	}
	// Replace certs dir with a symlink to exercise O_NOFOLLOW dir rejection.
	if err := os.Rename(filepath.Join(cfg.RootDir, "certs"), filepath.Join(base, "certs-real")); err != nil {
		t.Fatal(err)
	}
	outsideDir := filepath.Join(base, "outside-dir")
	if err := os.Mkdir(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(cfg.RootDir, "certs")); err != nil {
		t.Fatal(err)
	}
	callCode(t, client, OpCertWrite, map[string]any{
		"path": "certs/escaped.crt", "content": "pwn", "sha256": hex.EncodeToString(sha256Sum([]byte("pwn"))),
	}, CodeOperationFailed)
	if _, err := os.Stat(filepath.Join(outsideDir, "escaped.crt")); err == nil {
		t.Fatal("symlink directory escaped allowlist")
	}
	_ = os.Remove(filepath.Join(cfg.RootDir, "certs"))
	_ = os.Rename(filepath.Join(base, "certs-real"), filepath.Join(cfg.RootDir, "certs"))
	// Invalid digest/path and oversized content.
	callCode(t, client, OpConfigWrite, map[string]any{"path": "instances/a.yaml", "content": "x", "sha256": "bad"}, CodeInvalidParams)
	callCode(t, client, OpConfigWrite, map[string]any{"path": "instances/../a.yaml", "content": "x", "sha256": hex.EncodeToString(sha256Sum([]byte("x")))}, CodeInvalidParams)
	// Malformed frame over the real socket must not kill the helper.
	badConn, err := netDialUnix(cfg.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = badConn.Write([]byte("not-json\n"))
	_, _ = badConn.Write([]byte(`{"id":"ok","op":"ping","params":{}}` + "\n"))
	_ = badConn.Close()
	callOK(t, client, OpPing, map[string]any{})
	// Denied peer: server configured for another UID, root client can connect
	// (socket owner) but peercred must reject.
	base2 := t.TempDir()
	if err := os.Chmod(base2, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg2 := testServerConfig(t, base2, 65534)
	srv2, err := NewServer(cfg2)
	if err != nil {
		t.Fatalf("new denied helper: %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	if err := srv2.Start(ctx2); err != nil {
		cancel2()
		t.Fatalf("start denied helper: %v", err)
	}
	deniedClient, err := Dial(cfg2.SocketPath, 2*time.Second)
	if err != nil {
		cancel2()
		_ = srv2.Close()
		t.Fatalf("dial denied helper: %v", err)
	}
	resp, err := deniedClient.Call(context.Background(), "deny", OpPing, map[string]any{})
	if err != nil {
		t.Fatalf("denied call transport error: %v", err)
	}
	if resp.Error == nil || resp.Error.Code != CodePermissionDenied {
		t.Fatalf("unauthorized peer not rejected: %+v", resp)
	}
	_ = deniedClient.Close()
	cancel2()
	_ = srv2.Close()
	_ = client.Close()
	_ = srv.Close()
	if _, err := os.Stat(cfg.SocketPath); !os.IsNotExist(err) {
		t.Fatalf("socket not removed after close: %v", err)
	}
	_ = srv
}

func TestRootStaleSocketAndConcurrentRequests(t *testing.T) {
	requireRootTests(t)
	base := t.TempDir()
	cfg := testServerConfig(t, base, 0)
	if err := os.MkdirAll(filepath.Dir(cfg.SocketPath), 0o750); err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: cfg.SocketPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	_ = stale.Close() // leaves a stale socket inode
	srv, client := startTestHelper(t, cfg)
	defer func() { _ = client.Close(); _ = srv.Close() }()
	callOK(t, client, OpPing, map[string]any{})
	// Concurrent short requests on independent connections are bounded and
	// all succeed below the configured connection cap.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := Dial(cfg.SocketPath, 2*time.Second)
			if err != nil {
				errs <- err
				return
			}
			defer c.Close()
			resp, err := c.Call(context.Background(), "concurrent", OpPing, map[string]any{})
			if err != nil || !resp.OK {
				errs <- fmt.Errorf("concurrent ping failed: %v %+v", err, resp)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestRootInstallFixedModes(t *testing.T) {
	requireRootTests(t)
	base, err := os.MkdirTemp("/tmp", "h2mp-m3-install-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	opts := InstallOptions{
		RootDir: filepath.Join(base, "etc-h2mp"), StateDir: filepath.Join(base, "state"),
		RuntimeDir: filepath.Join(base, "run"), SystemdDir: filepath.Join(base, "systemd"),
		BinaryDir: filepath.Join(base, "bin"), Output: os.Stderr,
	}
	if err := Install(opts); err != nil {
		t.Fatalf("install: %v", err)
	}
	expectMode := func(path string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if info.Mode().Perm() != want {
			t.Fatalf("%s mode=%o want %o", path, info.Mode().Perm(), want)
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != 0 {
			t.Fatalf("%s owner uid=%d want root", path, stat.Uid)
		}
	}
	expectMode(opts.RootDir, 0o750)
	expectMode(filepath.Join(opts.RootDir, "instances"), 0o700)
	expectMode(filepath.Join(opts.RootDir, "certs"), 0o700)
	expectMode(filepath.Join(opts.StateDir, "helper", "firewall"), 0o700)
	expectMode(filepath.Join(opts.StateDir, "agent"), 0o700)
	expectMode(opts.RuntimeDir, 0o750)
	for _, unit := range []string{"h2mp-helper.service", "h2mp-server.service", "h2mp-agent.service", "h2mp-authd.service", "h2mp-instance@.service"} {
		expectMode(filepath.Join(opts.SystemdDir, unit), 0o644)
	}
}

func TestRootUnitsSecurityAnalysis(t *testing.T) {
	requireRootTests(t)
	base, err := os.MkdirTemp("/tmp", "h2mp-m3-units-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	units := []string{"h2mp-helper.service", "h2mp-server.service", "h2mp-agent.service", "h2mp-authd.service", "h2mp-instance@.service"}
	for _, name := range units {
		data, err := unitFiles.ReadFile("units/" + name)
		if err != nil {
			t.Fatalf("read embedded %s: %v", name, err)
		}
		path := filepath.Join(base, name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/usr/bin/systemd-analyze", "security", "--offline=yes", path)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("systemd-analyze security %s: %v\n%s", name, err, output)
		}
		if !strings.Contains(string(output), "EXPOSURE") || !strings.Contains(string(output), "Overall exposure level") {
			t.Fatalf("unexpected systemd-analyze output for %s:\n%s", name, output)
		}
	}
}

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}

func netDialUnix(path string) (net.Conn, error) {
	return net.DialTimeout("unix", path, 2*time.Second)
}

func TestRootCrossUIDPeerCredAllowed(t *testing.T) {
	requireRootTests(t)
	account, err := user.Lookup("nobody")
	if err != nil {
		t.Skip("nobody user unavailable")
	}
	var uid, gid uint64
	if _, err := fmt.Sscanf(account.Uid, "%d", &uid); err != nil {
		t.Skip("nobody uid not numeric")
	}
	if _, err := fmt.Sscanf(account.Gid, "%d", &gid); err != nil {
		t.Skip("nobody gid not numeric")
	}
	base, err := os.MkdirTemp("/tmp", "h2mp-m3-cross-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := testServerConfig(t, base, uint32(uid))
	cfg.SocketMode = 0o660
	gidInt := int(gid)
	cfg.SocketGID = &gidInt
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("new cross-uid helper: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		cancel()
		t.Fatalf("start cross-uid helper: %v", err)
	}
	defer func() { cancel(); _ = srv.Close() }()
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperClientSubprocess", "-test.v")
	cmd.Env = append(os.Environ(), "H2MP_M3_CLIENT_SOCKET="+cfg.SocketPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{uint32(gid)}}}
	output, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "CHILD_OK") {
		t.Fatalf("unprivileged allowed client failed: err=%v output=%s", err, output)
	}
	// Root is not the configured peer and must be rejected even though it owns
	// the socket.
	rootClient, err := Dial(cfg.SocketPath, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = rootClient.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	raw := make([]byte, 4096)
	n, readErr := rootClient.conn.Read(raw)
	if readErr != nil {
		_ = rootClient.Close()
		t.Fatalf("root denied response: %v", readErr)
	}
	var denied Response
	if err := json.Unmarshal(raw[:n], &denied); err != nil {
		_ = rootClient.Close()
		t.Fatalf("decode denied response: %v", err)
	}
	if denied.Error == nil || denied.Error.Code != CodePermissionDenied {
		_ = rootClient.Close()
		t.Fatalf("root peer was not rejected: %+v", denied)
	}
	_ = rootClient.Close()
}

func TestHelperClientSubprocess(t *testing.T) {
	socket := os.Getenv("H2MP_M3_CLIENT_SOCKET")
	if socket == "" {
		t.Skip("test-only helper client subprocess")
	}
	client, err := Dial(socket, 3*time.Second)
	if err != nil {
		fmt.Println("CHILD_ERR", err)
		return
	}
	defer client.Close()
	resp, err := client.Call(context.Background(), "child", OpPing, map[string]any{})
	if err != nil || !resp.OK {
		fmt.Println("CHILD_ERR", err, resp)
		return
	}
	fmt.Println("CHILD_OK")
}

func TestRootSystemdLifecycleAndFailure(t *testing.T) {
	requireRootTests(t)
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		t.Skip("systemd not running")
	}
	unitTemplate := "/run/systemd/system/h2mp-instance@.service"
	old, _ := os.ReadFile(unitTemplate)
	t.Cleanup(func() {
		if len(old) == 0 {
			_ = os.Remove(unitTemplate)
		} else {
			_ = os.WriteFile(unitTemplate, old, 0o644)
		}
		_ = exec.Command("/usr/bin/systemctl", "daemon-reload").Run()
		_ = exec.Command("/usr/bin/systemctl", "stop", "h2mp-instance@m3test.service").Run()
	})
	unit := `[Unit]
Description=M3 helper test
[Service]
Type=simple
ExecStart=/bin/sleep 300
ExecReload=/bin/true
[Install]
WantedBy=multi-user.target
`
	if err := os.WriteFile(unitTemplate, []byte(unit), 0o644); err != nil {
		t.Fatalf("write unit: %v", err)
	}
	if out, err := exec.Command("/usr/bin/systemctl", "daemon-reload").CombinedOutput(); err != nil {
		t.Fatalf("daemon-reload: %v %s", err, out)
	}
	base := t.TempDir()
	cfg := testServerConfig(t, base, 0)
	_, client := startTestHelper(t, cfg)
	start := callOK(t, client, OpServiceStart, map[string]any{"instance": "m3test"}).(map[string]any)
	if start["action"] != "start" {
		t.Fatalf("unexpected start result: %+v", start)
	}
	status := callOK(t, client, OpServiceStatus, map[string]any{"instance": "m3test"}).(map[string]any)
	if status["active_state"] != "active" {
		t.Fatalf("service not active: %+v", status)
	}
	callOK(t, client, OpServiceRestart, map[string]any{"instance": "m3test"})
	status = callOK(t, client, OpServiceStatus, map[string]any{"instance": "m3test"}).(map[string]any)
	if status["active_state"] != "active" {
		t.Fatalf("service not active after restart: %+v", status)
	}
	callOK(t, client, OpServiceReload, map[string]any{"instance": "m3test"})
	callCode(t, client, OpServiceStart, map[string]any{"instance": "../bad"}, CodeInvalidParams)
	// Failure: systemctl reload must return operation_failed for false reload.
	badUnit := strings.Replace(unit, "ExecReload=/bin/true", "ExecReload=/bin/false", 1)
	if err := os.WriteFile(unitTemplate, []byte(badUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("/usr/bin/systemctl", "daemon-reload").Run()
	callCode(t, client, OpServiceReload, map[string]any{"instance": "m3test"}, CodeOperationFailed)
	// Timeout: start a fresh instance with a slow ExecStartPre under a short
	// helper command timeout.
	slowUnit := strings.Replace(unit, "Type=simple\n", "Type=simple\nExecStartPre=/bin/sleep 5\n", 1)
	if err := os.WriteFile(unitTemplate, []byte(slowUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("/usr/bin/systemctl", "daemon-reload").Run()
	timeoutCfg := cfg
	timeoutCfg.CommandTimeout = 300 * time.Millisecond
	timeoutCfg.SocketPath = filepath.Join(base, "run", "timeout.sock")
	_, timeoutClient := startTestHelper(t, timeoutCfg)
	callCode(t, timeoutClient, OpServiceStart, map[string]any{"instance": "m3timeout"}, CodeTimeout)
	_ = exec.Command("/usr/bin/systemctl", "stop", "h2mp-instance@m3timeout.service").Run()
	callOK(t, client, OpServiceStop, map[string]any{"instance": "m3test"})
	status = callOK(t, client, OpServiceStatus, map[string]any{"instance": "m3test"}).(map[string]any)
	if status["active_state"] != "inactive" {
		t.Fatalf("service not inactive after stop: %+v", status)
	}
}

func TestRootNftablesSnapshotApplyRollbackPreservesUnrelated(t *testing.T) {
	requireRootTests(t)
	if _, err := os.Stat("/usr/sbin/nft"); err != nil {
		t.Skip("nftables unavailable")
	}
	nft := "/usr/sbin/nft"
	run := func(script string) error {
		t.Helper()
		cmd := exec.Command(nft, "-f", "-")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("nft script failed: %v\n%s\n%s", err, script, out)
		}
		return nil
	}
	cleanupTable := func(family, table string) {
		_ = exec.Command(nft, "delete", "table", family, table).Run()
	}
	cleanupTable("ip", "m3_unrelated")
	cleanupTable("ip6", "m3_unrelated")
	cleanupTable("ip", "m3_nat")
	cleanupTable("ip6", "m3_nat")
	cleanupTable("inet", "h2mp")
	t.Cleanup(func() {
		cleanupTable("ip", "m3_unrelated")
		cleanupTable("ip6", "m3_unrelated")
		cleanupTable("ip", "m3_nat")
		cleanupTable("ip6", "m3_nat")
		cleanupTable("inet", "h2mp")
	})
	run(`table ip m3_unrelated {
  chain input {
    type filter hook input priority 0; policy accept;
    tcp dport 65001 accept
  }
}
table ip6 m3_unrelated {
  chain input {
    type filter hook input priority 0; policy accept;
    tcp dport 65002 accept
  }
}
table ip m3_nat {
  chain prerouting {
    type nat hook prerouting priority -100; policy accept;
    tcp dport 65003 dnat to 127.0.0.1:65004
  }
}
table ip6 m3_nat {
  chain prerouting {
    type nat hook prerouting priority -100; policy accept;
  }
}
`)
	beforeV4 := nftList(t, nft, "ip", "m3_unrelated")
	beforeV6 := nftList(t, nft, "ip6", "m3_unrelated")
	beforeNatV4 := nftList(t, nft, "ip", "m3_nat")
	beforeNatV6 := nftList(t, nft, "ip6", "m3_nat")
	base := t.TempDir()
	cfg := testServerConfig(t, base, 0)
	_, client := startTestHelper(t, cfg)
	firstSnapshot := callOK(t, client, OpFirewallSnapshot, map[string]any{}).(map[string]any)
	initialID, _ := firstSnapshot["snapshot_id"].(string)
	if initialID == "" {
		t.Fatal("missing initial snapshot id")
	}
	rules1 := FirewallRules{Chains: []FirewallChain{{
		Name: "forward", Type: "filter", Hook: "forward", Priority: 0, Policy: "accept",
		Rules: []FirewallRule{{Protocol: "tcp", DestinationPort: 443, Action: "accept"}},
	}}}
	plan := callOK(t, client, OpFirewallPlan, map[string]any{"rules": rules1}).(map[string]any)
	if plan["table"] != "inet h2mp" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	apply1 := callOK(t, client, OpFirewallApply, map[string]any{"rules": rules1}).(map[string]any)
	snap1, _ := apply1["snapshot_id"].(string)
	if snap1 == "" {
		t.Fatal("missing apply snapshot")
	}
	afterApply := nftList(t, nft, "inet", "h2mp")
	if !strings.Contains(afterApply, "tcp dport 443 accept") {
		t.Fatalf("H2MP rule missing after apply: %s", afterApply)
	}
	rules2 := FirewallRules{Chains: []FirewallChain{{
		Name: "forward", Type: "filter", Hook: "forward", Priority: 0, Policy: "accept",
		Rules: []FirewallRule{{Protocol: "udp", DestinationPort: 8443, Action: "drop"}},
	}}}
	apply2 := callOK(t, client, OpFirewallApply, map[string]any{"rules": rules2}).(map[string]any)
	snap2, _ := apply2["snapshot_id"].(string)
	if snap2 == "" {
		t.Fatal("missing second apply snapshot")
	}
	if !strings.Contains(nftList(t, nft, "inet", "h2mp"), "udp dport 8443 drop") {
		t.Fatal("second rules not applied")
	}
	callOK(t, client, OpFirewallRollback, map[string]any{"snapshot_id": snap2})
	if !strings.Contains(nftList(t, nft, "inet", "h2mp"), "tcp dport 443 accept") {
		t.Fatal("rollback did not restore first rules")
	}
	callOK(t, client, OpFirewallRollback, map[string]any{"snapshot_id": initialID})
	if out := nftList(t, nft, "inet", "h2mp"); out != "" {
		t.Fatalf("rollback to absent table left: %s", out)
	}
	if afterV4 := nftList(t, nft, "ip", "m3_unrelated"); afterV4 != beforeV4 {
		t.Fatalf("IPv4 unrelated table changed:\nbefore=%s\nafter=%s", beforeV4, afterV4)
	}
	if afterV6 := nftList(t, nft, "ip6", "m3_unrelated"); afterV6 != beforeV6 {
		t.Fatalf("IPv6 unrelated table changed:\nbefore=%s\nafter=%s", beforeV6, afterV6)
	}
	if afterNatV4 := nftList(t, nft, "ip", "m3_nat"); afterNatV4 != beforeNatV4 {
		t.Fatalf("unrelated IPv4 NAT table changed:\nbefore=%s\nafter=%s", beforeNatV4, afterNatV4)
	}
	if afterNatV6 := nftList(t, nft, "ip6", "m3_nat"); afterNatV6 != beforeNatV6 {
		t.Fatalf("unrelated IPv6 NAT table changed:\nbefore=%s\nafter=%s", beforeNatV6, afterNatV6)
	}
}

func nftList(t *testing.T, nft, family, table string) string {
	t.Helper()
	out, err := exec.Command(nft, "list", "table", family, table).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "No such file or directory") || strings.Contains(string(out), "does not exist") {
			return ""
		}
		t.Fatalf("nft list %s %s: %v %s", family, table, err, out)
	}
	return string(out)
}
