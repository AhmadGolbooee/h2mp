//go:build linux

package helper_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentgw"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

func requireM5Root(t *testing.T) {
	t.Helper()
	if os.Getenv("H2MP_M5_ROOT_TESTS") != "1" {
		t.Skip("H2MP_M5_ROOT_TESTS not set; M5 Linux root integration tests are opt-in")
	}
	if os.Geteuid() != 0 {
		t.Skip("M5 Linux integration tests require euid 0")
	}
}

func coreBinaryPath(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("H2MP_M5_CORE_BIN"); p != "" {
		return p
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(cwd, "dist", "hysteria-linux-amd64")
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("pinned core binary not built at %s (run scripts/build-core.ps1): %v", p, err)
	}
	return p
}

func TestM5CoreHelperFileModesAndBinaryVerify(t *testing.T) {
	requireM5Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	base := t.TempDir()
	coreSrc := coreBinaryPath(t)
	target := filepath.Join(base, "bin", "hysteria")
	srcInfo, err := os.Stat(coreSrc)
	if err != nil {
		t.Fatal(err)
	}
	// InstallCore verifies pinned hash/size/version; tampered source rejected.
	tampered := filepath.Join(base, "tampered")
	if err := os.MkdirAll(tampered, 0o755); err != nil {
		t.Fatal(err)
	}
	tamperedPath := filepath.Join(tampered, "hysteria")
	raw, err := os.ReadFile(coreSrc)
	if err != nil {
		t.Fatal(err)
	}
	bad := append([]byte(nil), raw...)
	bad[len(bad)-1] ^= 0xff
	if err := os.WriteFile(tamperedPath, bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := helper.InstallCore(tamperedPath, target); err == nil {
		t.Fatal("tampered core binary accepted by InstallCore")
	}
	identity, err := helper.InstallCore(coreSrc, target)
	if err != nil {
		t.Fatalf("InstallCore valid binary: %v", err)
	}
	if identity.SHA256 != core.ExpectedSHA256LinuxAMD64 || identity.Size != srcInfo.Size() || identity.Version.Version != "v2.14.1" {
		t.Fatalf("unexpected installed identity: %+v", identity)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("installed binary mode: %v %v", info, err)
	}
	coreUID := uint32(65534)
	coreGID := 65534
	helperCfg := helper.DefaultConfig()
	helperCfg.SocketPath = filepath.Join(base, "run", "helper.sock")
	helperCfg.RootDir = filepath.Join(base, "etc")
	helperCfg.StateDir = filepath.Join(base, "state")
	helperCfg.AllowedUID = 0
	helperCfg.CoreUID = &coreUID
	helperCfg.CoreGID = &coreGID
	helperCfg.CoreBinaryPath = target
	helperSrv, err := helper.NewServer(helperCfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := helperSrv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer helperSrv.Close()
	client, err := helper.Dial(helperCfg.SocketPath, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	digest := func(s string) string { return core.SHA256Hex([]byte(s)) }
	configContent := "listen: \":443\"\n"
	callOK := func(op string, params any) map[string]any {
		t.Helper()
		resp, err := client.Call(ctx, "m5-"+strings.ReplaceAll(op, ".", "_"), op, params)
		if err != nil || !resp.OK {
			t.Fatalf("%s failed: err=%v resp=%+v", op, err, resp)
		}
		data, _ := json.Marshal(resp.Result)
		var out map[string]any
		_ = json.Unmarshal(data, &out)
		return out
	}
	callErr := func(op string, params any, code string) {
		t.Helper()
		resp, err := client.Call(ctx, "m5e-"+strings.ReplaceAll(op, ".", "_"), op, params)
		if err != nil || resp.Error == nil || resp.Error.Code != code {
			t.Fatalf("%s: want error %s got err=%v resp=%+v", op, code, err, resp)
		}
	}
	callOK(helper.OpCoreConfigWrite, map[string]any{"instance": "node-1", "content": configContent, "sha256": digest(configContent)})
	callOK(helper.OpCoreCertWrite, map[string]any{"instance": "node-1", "name": "fullchain.pem", "content": "CERT\n", "sha256": digest("CERT\n")})
	callOK(helper.OpCoreCertWrite, map[string]any{"instance": "node-1", "name": "client-ca.pem", "content": "CA\n", "sha256": digest("CA\n")})
	callOK(helper.OpCoreCertWrite, map[string]any{"instance": "node-1", "name": "privkey.pem", "content": "KEY\n", "sha256": digest("KEY\n")})
	callOK(helper.OpCoreCertWrite, map[string]any{"instance": "node-1", "name": "ech-keys.pem", "content": "ECHKEYS\n", "sha256": digest("ECHKEYS\n")})
	expectStat := func(rel string, mode os.FileMode, uid, gid uint32) {
		t.Helper()
		info, err := os.Lstat(filepath.Join(helperCfg.RootDir, rel))
		if err != nil {
			t.Fatalf("stat %s: %v", rel, err)
		}
		st, _ := info.Sys().(*syscall.Stat_t)
		if info.Mode().Perm() != mode || st.Uid != uid || st.Gid != gid {
			t.Fatalf("%s mode=%o uid=%d gid=%d want mode=%o uid=%d gid=%d", rel, info.Mode().Perm(), st.Uid, st.Gid, mode, uid, gid)
		}
	}
	expectStat("instances/node-1", 0o750, 0, coreUID)
	expectStat("instances/node-1/config.yaml", 0o640, 0, coreUID)
	expectStat("instances/node-1/tls", 0o700, coreUID, coreUID)
	expectStat("instances/node-1/tls/fullchain.pem", 0o640, 0, coreUID)
	expectStat("instances/node-1/tls/client-ca.pem", 0o640, 0, coreUID)
	expectStat("instances/node-1/tls/privkey.pem", 0o600, coreUID, coreUID)
	expectStat("instances/node-1/tls/ech-keys.pem", 0o600, coreUID, coreUID)
	callErr(helper.OpCoreConfigWrite, map[string]any{"instance": "node-1", "content": "x", "sha256": digest("y")}, helper.CodeInvalidParams)
	callErr(helper.OpCoreCertWrite, map[string]any{"instance": "node-1", "name": "../escape", "content": "x", "sha256": digest("x")}, helper.CodeInvalidParams)
	callErr(helper.OpCoreConfigWrite, map[string]any{"instance": "../bad", "content": "x", "sha256": digest("x")}, helper.CodeInvalidParams)
	// Symlinked instance directory is rejected without touching outside.
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(helperCfg.RootDir, "instances", "link-1")); err != nil {
		t.Fatal(err)
	}
	callErr(helper.OpCoreConfigWrite, map[string]any{"instance": "link-1", "content": "pwn", "sha256": digest("pwn")}, helper.CodeOperationFailed)
	if _, err := os.Stat(filepath.Join(outside, "config.yaml")); err == nil {
		t.Fatal("symlink instance directory escaped")
	}
	verify := callOK(helper.OpCoreBinaryVerify, map[string]any{})
	if verify["pinned"] != true || verify["version"] != "v2.14.1" || verify["sha256"] != core.ExpectedSHA256LinuxAMD64 {
		t.Fatalf("unexpected core verify result: %+v", verify)
	}
	// Tamper installed binary: verify detects hash mismatch.
	f, err := os.OpenFile(target, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteAt([]byte{0xff}, 100)
	_ = f.Close()
	callErr(helper.OpCoreBinaryVerify, map[string]any{}, helper.CodeDigestMismatch)
}

func statOwner(t *testing.T, path string, wantMode os.FileMode, wantUID, wantGID uint32) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	st, _ := info.Sys().(*syscall.Stat_t)
	if info.Mode().Perm() != wantMode || st.Uid != wantUID || st.Gid != wantGID {
		t.Fatalf("%s mode=%o uid=%d gid=%d want mode=%o uid=%d gid=%d", path, info.Mode().Perm(), st.Uid, st.Gid, wantMode, wantUID, wantGID)
	}
}

func startEchoServer(t *testing.T) (string, int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	done := make(chan struct{})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						_, _ = c.Write(buf[:n])
					}
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), port, func() { close(done); _ = ln.Close() }
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	_ = conn.Close()
	return port
}

func waitTaskTerminal(t *testing.T, ctx context.Context, svc *app.Service, scope domain.TenantScope, id domain.ID, timeout time.Duration) domain.OperationTask {
	t.Helper()
	var task domain.OperationTask
	waitUntil(t, timeout, func() bool {
		got, err := svc.Ops().Get(ctx, scope, id)
		if err != nil {
			return false
		}
		if got.Status.IsTerminal() {
			task = got
			return true
		}
		return false
	}, "operation terminal "+string(id))
	return task
}

func echoOnce(addr string, payload []byte, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
		if err == nil {
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			if _, err := conn.Write(payload); err == nil {
				buf := make([]byte, len(payload))
				if _, err := ioReadFull(conn, buf); err == nil {
					_ = conn.Close()
					if bytes.Equal(buf, payload) {
						return nil
					}
					return fmt.Errorf("echo mismatch")
				}
			}
			_ = conn.Close()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("echo timeout: %v", err)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func ioReadFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func TestM5OfficialCoreEndToEnd(t *testing.T) {
	requireM5Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	base := t.TempDir()
	coreSrc := coreBinaryPath(t)

	// Ensure dedicated hysteria service user exists (production install creates it).
	hysteriaAccount, userErr := user.Lookup("hysteria")
	createdUser := false
	if userErr != nil {
		if out, err := exec.Command("/usr/sbin/useradd", "-r", "-U", "-M", "-d", "/nonexistent", "-s", "/usr/sbin/nologin", "hysteria").CombinedOutput(); err != nil {
			t.Fatalf("create hysteria user: %v %s", err, out)
		}
		createdUser = true
		hysteriaAccount, userErr = user.Lookup("hysteria")
	}
	if userErr != nil {
		t.Fatal(userErr)
	}
	uid64, _ := strconv.ParseUint(hysteriaAccount.Uid, 10, 32)
	gid64, _ := strconv.ParseUint(hysteriaAccount.Gid, 10, 32)
	hysteriaUID, hysteriaGID := uint32(uid64), uint32(gid64)
	t.Cleanup(func() {
		if createdUser {
			_ = exec.Command("/usr/sbin/userdel", "hysteria").Run()
		}
	})

	// Install pinned core binary at fixed path (remove only if we created it).
	installedExisted := false
	if _, err := os.Lstat(core.FixedBinaryPath); err == nil {
		installedExisted = true
	}
	installIdentity, err := helper.InstallCore(coreSrc, core.FixedBinaryPath)
	if err != nil {
		t.Fatalf("install pinned core: %v", err)
	}
	if installIdentity.SHA256 != core.ExpectedSHA256LinuxAMD64 {
		t.Fatalf("installed hash mismatch: %+v", installIdentity)
	}
	t.Cleanup(func() {
		if !installedExisted {
			_ = os.Remove(core.FixedBinaryPath)
		}
	})

	// Install production instance unit template transiently and reload systemd.
	unitTarget := "/run/systemd/system/h2mp-instance@.service"
	unitBytes, err := os.ReadFile(filepath.Join("internal", "helper", "units", "h2mp-instance@.service"))
	if err != nil {
		t.Fatalf("read instance unit template: %v", err)
	}
	if !strings.Contains(string(unitBytes), "--disable-update-check") || !strings.Contains(string(unitBytes), "HYSTERIA_DISABLE_UPDATE_CHECK=1") {
		t.Fatal("instance unit missing update-check disable")
	}
	oldUnit, _ := os.ReadFile(unitTarget)
	if err := os.WriteFile(unitTarget, unitBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	reloadSystemd := func() { _ = exec.Command("/usr/bin/systemctl", "daemon-reload").Run() }
	reloadSystemd()
	t.Cleanup(func() {
		if len(oldUnit) == 0 {
			_ = os.Remove(unitTarget)
		} else {
			_ = os.WriteFile(unitTarget, oldUnit, 0o644)
		}
		reloadSystemd()
	})

	// Helper (root) with production root dir /etc/h2mp and temp sockets/state.
	rootExisted := false
	if _, err := os.Lstat("/etc/h2mp"); err == nil {
		rootExisted = true
	}
	t.Cleanup(func() {
		if !rootExisted {
			_ = os.RemoveAll("/etc/h2mp")
		}
	})
	runDir := filepath.Join(base, "run")
	if err := os.MkdirAll(runDir, 0o750); err != nil {
		t.Fatal(err)
	}
	var helperLogs bytes.Buffer
	helperLogger, _ := logging.New(&helperLogs, logging.Options{Level: "debug", Service: "h2mp-helper", Version: helper.Version()})
	coreGIDInt := int(hysteriaGID)
	helperCfg := helper.DefaultConfig()
	helperCfg.SocketPath = filepath.Join(runDir, "helper.sock")
	helperCfg.SocketMode = 0o600
	helperCfg.RootDir = "/etc/h2mp"
	helperCfg.StateDir = filepath.Join(base, "helper-state")
	helperCfg.AllowedUID = 0
	helperCfg.CoreUID = &hysteriaUID
	helperCfg.CoreGID = &coreGIDInt
	helperCfg.Logger = helperLogger
	helperSrv, err := helper.NewServer(helperCfg)
	if err != nil {
		t.Fatalf("new helper: %v", err)
	}
	if err := helperSrv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stopHelper := func() { _ = helperSrv.Close() }
	defer stopHelper()

	// CP store/service with real ops engine + terminal hook.
	st, err := sqlite.Open(ctx, filepath.Join(base, "h2mp.db"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	appCfg := app.DefaultConfig()
	appCfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	svc, err := app.New(app.Options{Store: st, MasterKey: master, Config: appCfg, Version: "0.5.0-m5"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	login, err := svc.Login(ctx, app.LoginInput{TenantSlug: "default", Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m5-test"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatalf("principal: %v", err)
	}
	tenant, err := st.Tenants().GetBySlug(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(tenant.ID)

	var serverLogs, agentLogs bytes.Buffer
	serverLogger, _ := logging.New(&serverLogs, logging.Options{Level: "debug", Service: "h2mp-server", Version: "0.5.0-m5"})
	gw, err := agentgw.NewServer(agentgw.Config{
		SocketPath: filepath.Join(runDir, "agent.sock"), SocketMode: 0o600, AllowedUID: 0,
		Store: st, Engine: svc.Ops(), TenantSlug: "default", ServerName: "local",
		DesiredState: svc, Logger: serverLogger,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stopGW := func() { _ = gw.Close() }
	defer stopGW()

	agentCfg := agent.DefaultConfig()
	agentCfg.ServerSocket = filepath.Join(runDir, "agent.sock")
	agentCfg.HelperSocket = filepath.Join(runDir, "helper.sock")
	agentCfg.StateDir = filepath.Join(base, "agent-state")
	agentCfg.RequestTimeoutSeconds = 5
	agentCfg.HelperTimeoutSeconds = 5
	agentCfg.HeartbeatIntervalSeconds = 5
	agentCfg.PollWaitSeconds = 0
	agentCfg.MaxBackoffSeconds = 1
	agentCfg.LogLevel = "debug"
	agentLogger, _ := logging.New(&agentLogs, logging.Options{Level: "debug", Service: "h2mp-agent", Version: agent.Version})
	agentRuntime, err := agent.NewRuntime(agent.Options{Config: agentCfg, Logger: agentLogger, BackoffBase: 20 * time.Millisecond, BackoffMax: 200 * time.Millisecond, CoreHealthTimeout: 8 * time.Second, CoreHealthPoll: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	agentCtx, stopAgent := context.WithCancel(context.Background())
	agentDone := make(chan error, 1)
	go func() { agentDone <- agentRuntime.Run(agentCtx) }()
	agentStopped := false
	stopAgentRuntime := func() {
		if agentStopped {
			return
		}
		agentStopped = true
		stopAgent()
		select {
		case err := <-agentDone:
			if err != nil {
				t.Errorf("agent runtime exit: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("agent runtime did not stop")
		}
	}
	defer stopAgentRuntime()

	// Wait for local identity bootstrap through heartbeat.
	var local domain.LocalAgent
	waitUntil(t, 5*time.Second, func() bool {
		got, err := st.LocalAgents().GetLocalAgent(ctx, scope)
		if err == nil && got.AgentID != "" {
			local = got
			return true
		}
		return false
	}, "local agent bootstrap")
	_ = local

	const instanceName = "m5node"
	udpPort := freeUDPPort(t)
	statsPort := freeTCPPort(t)
	const authPassword = "M5_CORE_AUTH_CANARY_123"
	configInput := core.ConfigInput{
		Listen:           fmt.Sprintf("127.0.0.1:%d", udpPort),
		TLS:              core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost", "127.0.0.1"}},
		Auth:             core.AuthInput{Type: "password", Password: authPassword},
		TrafficStatsPort: statsPort,
	}
	created, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{Name: instanceName, Config: configInput})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceID := created.Instance.ID
	t.Cleanup(func() {
		_ = exec.Command("/usr/bin/systemctl", "stop", "h2mp-instance@"+instanceName+".service").Run()
		_ = exec.Command("/usr/bin/systemctl", "reset-failed", "h2mp-instance@"+instanceName+".service").Run()
		_ = os.RemoveAll(filepath.Join("/etc/h2mp/instances", instanceName))
		_ = os.Remove("/etc/h2mp/instances/m5fail")
	})

	// Apply revision 1 via CP -> Agent -> helper -> real systemd/core.
	applyTask, err := svc.ApplyInstanceConfig(ctx, principal, instanceID, 1, nil)
	if err != nil {
		t.Fatalf("apply config: %v", err)
	}
	done := waitTaskTerminal(t, ctx, svc, scope, applyTask.ID, 35*time.Second)
	if done.Status != domain.TaskSucceeded {
		res := ""
		if done.Result != nil {
			res = *done.Result
		}
		errStr := ""
		if done.ErrorMessage != nil {
			errStr = *done.ErrorMessage
		}
		t.Fatalf("config apply task failed: status=%s code=%v msg=%s result=%s", done.Status, done.ErrorCode, errStr, res)
	}
	statusView, err := svc.GetInstanceStatus(ctx, principal, instanceID)
	if err != nil || statusView.Instance.Status != domain.InstanceRunning || statusView.ActiveConfig == nil || statusView.ActiveConfig.Generation != 1 || statusView.Drift {
		t.Fatalf("unexpected instance status after apply: %+v err=%v", statusView, err)
	}

	// File ownership/modes and managed invariants.
	instDir := filepath.Join("/etc/h2mp/instances", instanceName)
	statOwner(t, instDir, 0o750, 0, hysteriaGID)
	statOwner(t, filepath.Join(instDir, "config.yaml"), 0o640, 0, hysteriaGID)
	statOwner(t, filepath.Join(instDir, "tls"), 0o700, hysteriaUID, hysteriaGID)
	statOwner(t, filepath.Join(instDir, "tls", "fullchain.pem"), 0o640, 0, hysteriaGID)
	statOwner(t, filepath.Join(instDir, "tls", "privkey.pem"), 0o600, hysteriaUID, hysteriaGID)
	configBytes, err := os.ReadFile(filepath.Join(instDir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(configBytes), `listen: "127.0.0.1:`+strconv.Itoa(statsPort)+`"`) || strings.Contains(string(configBytes), "insecure: true") || !strings.Contains(string(configBytes), `sniGuard: "strict"`) {
		t.Fatalf("rendered config invariants failed:\n%s", configBytes)
	}
	statsListen, statsSecret, err := core.ExtractStatsEndpoint(string(configBytes))
	if err != nil {
		t.Fatal(err)
	}

	// Helper status gives MainPID; core process must be unprivileged and update-check disabled.
	helperClient, err := helper.Dial(helperCfg.SocketPath, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer helperClient.Close()
	statusResult := func() map[string]any {
		t.Helper()
		resp, err := helperClient.Call(ctx, "m5-status", helper.OpServiceStatus, map[string]any{"instance": instanceName})
		if err != nil || !resp.OK {
			t.Fatalf("helper status: err=%v resp=%+v", err, resp)
		}
		data, _ := json.Marshal(resp.Result)
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		return m
	}
	waitCoreActive := func(timeout time.Duration, differentFrom int) map[string]any {
		t.Helper()
		var last map[string]any
		waitUntil(t, timeout, func() bool {
			last = statusResult()
			pid, _ := last["main_pid"].(float64)
			return last["active_state"] == "active" && int(pid) > 0 && int(pid) != differentFrom
		}, "core active")
		return last
	}
	state := waitCoreActive(10*time.Second, 0)
	mainPID := int(state["main_pid"].(float64))
	procStatus, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", mainPID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(procStatus), fmt.Sprintf("Uid:\t%d\t%d\t%d\t%d", hysteriaUID, hysteriaUID, hysteriaUID, hysteriaUID)) {
		t.Fatalf("core process is not running as hysteria uid %d:\n%s", hysteriaUID, procStatus)
	}
	procEnv, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", mainPID))
	if !strings.Contains(string(procEnv), "HYSTERIA_DISABLE_UPDATE_CHECK=1") {
		t.Fatalf("core process env missing update check disable: %q", string(procEnv))
	}
	procCmd, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", mainPID))
	cmdline := strings.ReplaceAll(string(procCmd), "\x00", " ")
	if !strings.Contains(cmdline, "--disable-update-check") || !strings.Contains(cmdline, filepath.Join(instDir, "config.yaml")) {
		t.Fatalf("unexpected core command line: %q", cmdline)
	}

	// Official client payload echo through the official core.
	_, echoPort, stopEcho := startEchoServer(t)
	defer stopEcho()
	clientForwardPort := freeTCPPort(t)
	clientCfgPath := filepath.Join(base, "client.yaml")
	clientCfg := fmt.Sprintf("server: 127.0.0.1:%d\nauth: %s\ntls:\n  sni: localhost\n  ca: %s\ntcpForwarding:\n  - listen: 127.0.0.1:%d\n    remote: 127.0.0.1:%d\n",
		udpPort, authPassword, filepath.Join(instDir, "tls", "fullchain.pem"), clientForwardPort, echoPort)
	if err := os.WriteFile(clientCfgPath, []byte(clientCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	startClient := func() (*exec.Cmd, *bytes.Buffer) {
		var logBuf bytes.Buffer
		cmd := exec.Command(core.FixedBinaryPath, "--disable-update-check", "client", "-c", clientCfgPath)
		cmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
		cmd.Stdout = &logBuf
		cmd.Stderr = &logBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start official client: %v", err)
		}
		return cmd, &logBuf
	}
	clientCmd, clientLog := startClient()
	t.Cleanup(func() {
		if clientCmd.Process != nil {
			_ = clientCmd.Process.Kill()
			_, _ = clientCmd.Process.Wait()
		}
	})
	payload := []byte("hello-m5-hysteria-echo")
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForwardPort), payload, 12*time.Second); err != nil {
		t.Fatalf("official client echo failed: %v\nclient log:\n%s", err, clientLog.String())
	}

	// Stats API loopback-only, exact auth, read-only /traffic observation.
	statsClient, err := core.NewStatsClient(statsListen, statsSecret, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var traffic map[string]core.TrafficEntry
	waitUntil(t, 5*time.Second, func() bool {
		got, err := statsClient.Traffic(ctx)
		if err != nil {
			return false
		}
		if e, ok := got["user"]; ok && e.Tx >= uint64(len(payload)) && e.Rx >= uint64(len(payload)) {
			traffic = got
			return true
		}
		return false
	}, "loopback traffic observation")
	if traffic["user"].Tx == 0 {
		t.Fatalf("unexpected traffic map: %+v", traffic)
	}
	wrongStats, _ := core.NewStatsClient(statsListen, strings.Repeat("00", 32), 2*time.Second)
	if _, err := wrongStats.Traffic(ctx); err == nil || !strings.Contains(err.Error(), core.StatsCodeUnauthorized) {
		t.Fatalf("wrong stats secret not rejected: %v", err)
	}
	rawConn, err := net.DialTimeout("tcp", statsListen, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = rawConn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = rawConn.Write([]byte("GET /traffic HTTP/1.1\r\nHost: loopback\r\nConnection: close\r\n\r\n"))
	statusLine, _ := bufio.NewReader(rawConn).ReadString('\n')
	_ = rawConn.Close()
	if !strings.Contains(statusLine, "401") {
		t.Fatalf("stats without auth status line=%q want 401", statusLine)
	}
	// Non-loopback interface must not reach the loopback-bound stats socket.
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			checked := false
			for _, addr := range addrs {
				ipNet, ok := addr.(*net.IPNet)
				if !ok || ipNet.IP.To4() == nil {
					continue
				}
				conn, dialErr := net.DialTimeout("tcp", net.JoinHostPort(ipNet.IP.String(), strconv.Itoa(statsPort)), 300*time.Millisecond)
				checked = true
				if dialErr == nil {
					_ = conn.Close()
					t.Fatalf("stats port reachable on non-loopback interface %s", ipNet.IP.String())
				}
				break
			}
			if checked {
				break
			}
		}
	}

	// Real startup failure rollback: revision 2 occupies its UDP port, Core fails, Agent rolls back to rev 1.
	badUDPPort := freeUDPPort(t)
	badStatsPort := freeTCPPort(t)
	rev2Input := configInput
	rev2Input.Listen = fmt.Sprintf("127.0.0.1:%d", badUDPPort)
	rev2Input.TrafficStatsPort = badStatsPort
	rev2Meta, err := svc.CreateConfigRevision(ctx, principal, instanceID, rev2Input)
	if err != nil {
		t.Fatalf("create rev2: %v", err)
	}
	blocker, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: badUDPPort})
	if err != nil {
		t.Fatalf("occupy rev2 udp port: %v", err)
	}
	defer blocker.Close()
	apply2, err := svc.ApplyInstanceConfig(ctx, principal, instanceID, rev2Meta.Generation, nil)
	if err != nil {
		t.Fatalf("apply rev2: %v", err)
	}
	done2 := waitTaskTerminal(t, ctx, svc, scope, apply2.ID, 40*time.Second)
	if done2.Status != domain.TaskFailed {
		t.Fatalf("rev2 startup failure unexpectedly status=%s result=%v", done2.Status, done2.Result)
	}
	rbResult := ""
	if done2.Result != nil {
		rbResult = *done2.Result
	}
	if !strings.Contains(rbResult, `"rolled_back":true`) {
		t.Fatalf("rev2 failure did not report rollback: %s", rbResult)
	}
	_ = blocker.Close()
	statusAfterRB, err := svc.GetInstanceStatus(ctx, principal, instanceID)
	if err != nil || statusAfterRB.Instance.Status != domain.InstanceRunning || statusAfterRB.ActiveConfig == nil || statusAfterRB.ActiveConfig.Generation != 1 {
		t.Fatalf("rollback did not preserve revision 1: %+v err=%v", statusAfterRB, err)
	}
	configAfterRB, _ := os.ReadFile(filepath.Join(instDir, "config.yaml"))
	if !strings.Contains(string(configAfterRB), fmt.Sprintf("127.0.0.1:%d", udpPort)) {
		t.Fatalf("config file not rolled back:\n%s", configAfterRB)
	}
	// Old data plane remains healthy after rollback.
	if _, err := statsClient.Traffic(ctx); err != nil {
		t.Fatalf("stats after rollback: %v", err)
	}
	waitCoreActive(8*time.Second, 0)

	// First-apply failure must stop unit and leave no orphan process.
	blocked2, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	blockedPort := blocked2.LocalAddr().(*net.UDPAddr).Port
	defer blocked2.Close()
	badInstance, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: "m5fail", Config: core.ConfigInput{
			Listen:           fmt.Sprintf("127.0.0.1:%d", blockedPort),
			TLS:              core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost"}},
			Auth:             core.AuthInput{Type: "password", Password: authPassword},
			TrafficStatsPort: freeTCPPort(t),
		},
	})
	if err != nil {
		t.Fatalf("create failing instance: %v", err)
	}
	failApply, err := svc.ApplyInstanceConfig(ctx, principal, badInstance.Instance.ID, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	failDone := waitTaskTerminal(t, ctx, svc, scope, failApply.ID, 35*time.Second)
	if failDone.Status != domain.TaskFailed {
		t.Fatalf("first apply blocked port unexpectedly succeeded")
	}
	if failDone.Result == nil || !strings.Contains(*failDone.Result, `"rolled_back":false`) {
		t.Fatalf("first apply failure result: %v", failDone.Result)
	}
	helperResp, err := helperClient.Call(ctx, "m5fail-status", helper.OpServiceStatus, map[string]any{"instance": "m5fail"})
	if err != nil || !helperResp.OK {
		t.Fatalf("helper status m5fail: %v %+v", err, helperResp)
	}
	data, _ := json.Marshal(helperResp.Result)
	var failState map[string]any
	_ = json.Unmarshal(data, &failState)
	if failState["active_state"] == "active" {
		t.Fatalf("failed first apply left unit active: %+v", failState)
	}
	_ = failState

	// Lifecycle restart/stop/start/status and unexpected exit recovery.
	runAction := func(action string) domain.OperationTask {
		t.Helper()
		actionTask, err := svc.InstanceAction(ctx, principal, instanceID, action, nil)
		if err != nil {
			t.Fatalf("action %s enqueue: %v", action, err)
		}
		return waitTaskTerminal(t, ctx, svc, scope, actionTask.ID, 35*time.Second)
	}
	beforeRestart := waitCoreActive(5*time.Second, 0)
	restartTask := runAction("restart")
	if restartTask.Status != domain.TaskSucceeded {
		t.Fatalf("restart failed: %+v", restartTask)
	}
	afterRestart := waitCoreActive(10*time.Second, int(beforeRestart["main_pid"].(float64)))
	if int(afterRestart["main_pid"].(float64)) == int(beforeRestart["main_pid"].(float64)) {
		t.Fatal("restart did not change core pid")
	}
	if _, err := statsClient.Traffic(ctx); err != nil {
		t.Fatalf("stats after restart: %v", err)
	}
	stopTask := runAction("stop")
	if stopTask.Status != domain.TaskSucceeded {
		t.Fatalf("stop failed: %+v", stopTask)
	}
	stView, _ := svc.GetInstanceStatus(ctx, principal, instanceID)
	if stView.Instance.Status != domain.InstanceStopped {
		t.Fatalf("status after stop: %+v", stView.Instance)
	}
	startTask := runAction("start")
	if startTask.Status != domain.TaskSucceeded {
		t.Fatalf("start failed: %+v", startTask)
	}
	stView, _ = svc.GetInstanceStatus(ctx, principal, instanceID)
	if stView.Instance.Status != domain.InstanceRunning {
		t.Fatalf("status after start: %+v", stView.Instance)
	}
	statusTask := runAction("status")
	if statusTask.Status != domain.TaskSucceeded {
		t.Fatalf("status action failed: %+v", statusTask)
	}
	if _, err := statsClient.Traffic(ctx); err != nil {
		t.Fatalf("stats after start: %v", err)
	}
	// Unexpected exit: SIGKILL process; systemd Restart=on-failure recovers with new PID.
	live := waitCoreActive(5*time.Second, 0)
	oldPID := int(live["main_pid"].(float64))
	if err := syscall.Kill(oldPID, syscall.SIGKILL); err != nil {
		t.Fatalf("kill core: %v", err)
	}
	recovered := waitCoreActive(12*time.Second, oldPID)
	if int(recovered["main_pid"].(float64)) == oldPID {
		t.Fatal("unexpected exit did not recover")
	}
	statusTask2 := runAction("status")
	if statusTask2.Status != domain.TaskSucceeded {
		t.Fatalf("status after recovery failed: %+v", statusTask2)
	}
	waitUntil(t, 5*time.Second, func() bool {
		got, err := statsClient.Traffic(ctx)
		return err == nil && got != nil
	}, "stats after crash recovery")

	// Core survives CP/Agent/helper stop: stop client, agent, adapter and helper, then reconnect via official client.
	if clientCmd.Process != nil {
		_ = clientCmd.Process.Kill()
		_, _ = clientCmd.Process.Wait()
		clientCmd.Process = nil
	}
	stopAgentRuntime()
	stopGW()
	stopHelper()
	unitStateOut, unitStateErr := exec.Command("/usr/bin/systemctl", "show", "--no-pager", "--property=ActiveState", "h2mp-instance@"+instanceName+".service").CombinedOutput()
	if unitStateErr != nil || !strings.Contains(string(unitStateOut), "ActiveState=active") {
		t.Fatalf("core did not stay active with CP/Agent/helper stopped: err=%v out=%s", unitStateErr, unitStateOut)
	}
	time.Sleep(500 * time.Millisecond)
	clientCmd2, clientLog2 := startClient()
	t.Cleanup(func() {
		if clientCmd2.Process != nil {
			_ = clientCmd2.Process.Kill()
			_, _ = clientCmd2.Process.Wait()
		}
	})
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForwardPort), payload, 12*time.Second); err != nil {
		t.Fatalf("echo failed with CP/Agent/helper stopped: %v\nclient log:\n%s", err, clientLog2.String())
	}
	if _, err := statsClient.Traffic(ctx); err != nil {
		t.Fatalf("stats failed with CP/Agent/helper stopped: %v", err)
	}

	// No secret canary in logs/status/API surface/audit.
	for name, content := range map[string]string{
		"helper logs": helperLogs.String(), "server logs": serverLogs.String(), "agent logs": agentLogs.String(),
	} {
		if strings.Contains(content, authPassword) || strings.Contains(content, statsSecret) {
			t.Fatalf("secret canary leaked to %s", name)
		}
	}
	statusFile, _ := os.ReadFile(filepath.Join(agentCfg.StateDir, "status.json"))
	if strings.Contains(string(statusFile), authPassword) || strings.Contains(string(statusFile), statsSecret) {
		t.Fatal("secret canary leaked to agent status")
	}
	auditEvents, err := st.Audit().List(ctx, &scope, 500)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, ev := range auditEvents {
		actions[ev.Action] = true
		if strings.Contains(ev.Metadata, authPassword) || strings.Contains(ev.Metadata, statsSecret) {
			t.Fatalf("secret canary leaked to audit: %+v", ev)
		}
	}
	for _, want := range []string{"instance.created", "instance.config.applied", "instance.config.rolled_back", "instance.started", "instance.stopped", "instance.restarted"} {
		if !actions[want] {
			t.Fatalf("missing M5 audit action %s (%v)", want, actions)
		}
	}
	if err := st.Audit().VerifyChain(ctx, &scope); err != nil {
		t.Fatalf("audit chain: %v", err)
	}
}
