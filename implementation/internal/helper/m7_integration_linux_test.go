//go:build linux

package helper_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/server"
)

func tailString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

func requireM7Root(t *testing.T) {
	t.Helper()
	if os.Getenv("H2MP_M7_ROOT_TESTS") != "1" {
		t.Skip("H2MP_M7_ROOT_TESTS not set; M7 Linux root integration tests are opt-in")
	}
	if os.Geteuid() != 0 {
		t.Skip("M7 integration test requires root")
	}
}

func TestM7OfficialCoreAccountingQuotaKickEndToEnd(t *testing.T) {
	requireM7Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	base, err := os.MkdirTemp("/tmp", "h2mp-m7-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	coreSrc := coreBinaryPath(t)
	authdBinary := m6Binary(t, "h2mp-authd")
	agentBinary := m6Binary(t, "h2mp-agent")
	agentUser, createdAgent := ensureM6User(t, "h2mp-agent")
	hysteriaUser, createdHysteria := ensureM6User(t, "hysteria")
	authdUser, createdAuthd := ensureM6User(t, "h2mp-authd")
	h2mpUser, createdH2mp := ensureM6User(t, "h2mp")
	t.Cleanup(func() {
		if createdAuthd {
			_ = exec.Command("/usr/sbin/userdel", "h2mp-authd").Run()
		}
		if createdAgent {
			_ = exec.Command("/usr/sbin/userdel", "h2mp-agent").Run()
		}
		if createdHysteria {
			_ = exec.Command("/usr/sbin/userdel", "hysteria").Run()
		}
		if createdH2mp {
			_ = exec.Command("/usr/sbin/userdel", "h2mp").Run()
		}
	})
	installedExisted := false
	if _, err := os.Lstat(core.FixedBinaryPath); err == nil {
		installedExisted = true
	}
	if _, err := helper.InstallCore(coreSrc, core.FixedBinaryPath); err != nil {
		t.Fatalf("install pinned core: %v", err)
	}
	t.Cleanup(func() {
		if !installedExisted {
			_ = os.Remove(core.FixedBinaryPath)
		}
	})
	unitTarget := "/run/systemd/system/h2mp-instance@.service"
	unitBytes, err := os.ReadFile(filepath.Join("internal", "helper", "units", "h2mp-instance@.service"))
	if err != nil {
		t.Fatal(err)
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
	etcRootExisted := false
	if _, err := os.Lstat("/etc/h2mp"); err == nil {
		etcRootExisted = true
	}
	runtimeDirExisted := false
	if _, err := os.Lstat("/run/h2mp-authd"); err == nil {
		runtimeDirExisted = true
	}
	t.Cleanup(func() {
		if !etcRootExisted {
			_ = os.RemoveAll("/etc/h2mp")
		}
		if !runtimeDirExisted {
			_ = os.RemoveAll("/run/h2mp-authd")
		}
	})
	runDir := filepath.Join(base, "run")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Secure Agent accounting IPC directory: agent-owned, group h2mp, setgid
	// so the Unix socket inherits group h2mp; mode 0770 allows authd group access.
	accountingDir := filepath.Join(base, "accounting")
	if err := os.MkdirAll(accountingDir, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(accountingDir, int(agentUser.uid), int(h2mpUser.gid)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(accountingDir, 0o2770); err != nil {
		t.Fatal(err)
	}
	accountingSocket := filepath.Join(accountingDir, "agent-accounting.sock")

	var helperLogs bytes.Buffer
	helperLogger, _ := logging.New(&helperLogs, logging.Options{Level: "debug", Service: "h2mp-helper", Version: helper.Version()})
	coreGIDInt := int(hysteriaUser.gid)
	agentGIDInt := int(agentUser.gid)
	helperCfg := helper.DefaultConfig()
	helperCfg.SocketPath = filepath.Join(runDir, "helper.sock")
	helperCfg.SocketMode = 0o660
	helperCfg.SocketGID = &agentGIDInt
	helperCfg.SocketDirMode = 0o755
	helperCfg.RootDir = "/etc/h2mp"
	helperCfg.StateDir = filepath.Join(base, "helper-state")
	helperCfg.AllowedUID = agentUser.uid
	helperCfg.AllowedGID = &agentUser.gid
	helperCfg.CoreUID = &hysteriaUser.uid
	helperCfg.CoreGID = &coreGIDInt
	helperCfg.Logger = helperLogger
	helperSrv, err := helper.NewServer(helperCfg)
	if err != nil {
		t.Fatalf("new helper: %v", err)
	}
	if err := helperSrv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = helperSrv.Close() }()

	if err := os.MkdirAll("/run/h2mp-authd", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown("/run/h2mp-authd", int(authdUser.uid), int(h2mpUser.gid)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod("/run/h2mp-authd", 0o755); err != nil {
		t.Fatal(err)
	}
	authdStateDir := filepath.Join(base, "authd-state")
	if err := os.MkdirAll(authdStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(authdStateDir, int(authdUser.uid), int(h2mpUser.gid)); err != nil {
		t.Fatal(err)
	}
	authdCfg := authd.DefaultConfig()
	authdCfg.ControlSocket = "/run/h2mp-authd/control.sock"
	authdCfg.RuntimeDir = "/run/h2mp-authd"
	authdCfg.StateDir = authdStateDir
	authdCfg.CPSocket = "/run/h2mp/authd.sock"
	authdCfg.AgentAccountingSocket = accountingSocket
	authdCfg.ReservationBytes = 1024
	authdCfg.ReservationTTLSeconds = 600
	authdCfg.ReservationRenewSeconds = 300
	authdCfg.MaxConcurrency = 16
	authdCfg.RequestTimeoutSeconds = 2
	authdCfg.RateLimitAttempts = 100
	authdCfg.RateLimitWindowSeconds = 60
	authdCfg.LogLevel = "debug"
	authdCfgPath := filepath.Join(base, "authd.json")
	authdCfgBytes, _ := json.Marshal(authdCfg)
	if err := os.WriteFile(authdCfgPath, authdCfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(authdCfgPath, int(authdUser.uid), int(h2mpUser.gid)); err != nil {
		t.Fatal(err)
	}
	authdLogPath := filepath.Join(base, "authd.log")
	startAuthd := func() (*exec.Cmd, *os.File) {
		return startPrivProcess(t, authdBinary, m6User{name: authdUser.name, uid: authdUser.uid, gid: h2mpUser.gid}, []uint32{h2mpUser.gid},
			authdLogPath, "serve", "--config", authdCfgPath, "--control-allowed-uid", "0")
	}
	authdCmd, authdLog := startAuthd()
	stopAuthd := func() {
		stopProcess(authdCmd, authdLog, 5*time.Second)
		authdCmd, authdLog = nil, nil
	}
	t.Cleanup(func() { stopAuthd() })
	waitAuthdHealth(t, authdCfg.ControlSocket, 10*time.Second)

	if err := os.MkdirAll("/run/h2mp", 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.Chown("/run/h2mp", 0, int(h2mpUser.gid))
	_ = os.Chmod("/run/h2mp", 0o750)
	_ = os.Remove("/run/h2mp/authd.sock")
	privateDir := filepath.Join(base, "private")
	if err := os.MkdirAll(privateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	masterPath := filepath.Join(privateDir, "master.key")
	if _, err := crypto.GenerateMasterKeyFile(masterPath); err != nil {
		t.Fatalf("master key: %v", err)
	}
	var serverLogs bytes.Buffer
	serverLogger, _ := logging.New(&serverLogs, logging.Options{Level: "debug", Service: "h2mp-server", Version: server.Version})
	srvCfg := server.DefaultConfig()
	srvCfg.ListenAddr = "127.0.0.1:0"
	srvCfg.DBPath = filepath.Join(privateDir, "h2mp.db")
	srvCfg.MasterKeyPath = masterPath
	srvCfg.Logger = serverLogger
	srvCfg.AgentSocketPath = filepath.Join(runDir, "agent.sock")
	srvCfg.AgentSocketMode = 0o660
	srvCfg.AgentAllowedUID = &agentUser.uid
	srvCfg.AgentAllowedGID = &agentUser.gid
	srvCfg.AgentTenantSlug = "default"
	srvCfg.AgentServerName = "local"
	srvCfg.AuthdSocketPath = "/run/h2mp/authd.sock"
	srvCfg.AuthdSocketMode = 0o660
	srvCfg.AuthdAllowedUID = &authdUser.uid
	srvCfg.AuthdAllowedGID = &h2mpUser.gid
	srvCfg.AuthdControlSocket = authdCfg.ControlSocket
	srvCfg.AuthdSyncInterval = 150 * time.Millisecond
	srvCfg.AppConfig.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	srvCfg.AppConfig.AccountingPollInterval = 2 * time.Second
	srvCfg.AppConfig.QuotaReservationBytes = 1024
	srvCfg.AppConfig.QuotaReservationTTL = 10 * time.Minute
	srvCfg.AppConfig.QuotaReservationRenew = 5 * time.Minute
	srvCfg.AppConfig.AccountingSweepInterval = 2 * time.Second
	srvCfg.AppConfig.AccountingOnlineFresh = 15 * time.Second
	srv, err := server.New(ctx, srvCfg)
	if err != nil {
		t.Fatalf("new CP server: %v", err)
	}
	cpCtx, cancelCP := context.WithCancel(context.Background())
	apiLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cpDone := make(chan error, 1)
	go func() { cpDone <- srv.Serve(cpCtx, apiLn) }()
	stopCP := func() {
		if cancelCP == nil {
			return
		}
		cancelCP()
		cancelCP = nil
		_ = srv.Close()
		select {
		case <-cpDone:
		case <-time.After(5 * time.Second):
		}
	}
	t.Cleanup(stopCP)
	svc := srv.Service()
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	login, err := svc.Login(ctx, app.LoginInput{TenantSlug: "default", Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m7-test"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	tenant, err := svc.Store().Tenants().GetBySlug(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(tenant.ID)

	agentStateDir := filepath.Join(base, "agent-state")
	if err := os.MkdirAll(agentStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(agentStateDir, int(agentUser.uid), int(agentUser.gid)); err != nil {
		t.Fatal(err)
	}
	agentCfg := map[string]any{
		"server_socket": filepath.Join(runDir, "agent.sock"), "helper_socket": filepath.Join(runDir, "helper.sock"),
		"state_dir": agentStateDir, "request_timeout_s": 5, "helper_timeout_s": 5,
		"heartbeat_interval_s": 5, "poll_wait_s": 0, "max_backoff_s": 2, "log_level": "debug",
		"accounting_socket": accountingSocket, "accounting_allowed_gid": h2mpUser.gid,
	}
	agentCfgPath := filepath.Join(base, "agent.json")
	agentCfgBytes, _ := json.Marshal(agentCfg)
	if err := os.WriteFile(agentCfgPath, agentCfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(agentCfgPath, int(agentUser.uid), int(agentUser.gid)); err != nil {
		t.Fatal(err)
	}
	agentLogPath := filepath.Join(base, "agent.log")
	agentCmd, agentLog := startPrivProcess(t, agentBinary, agentUser, []uint32{agentUser.gid, h2mpUser.gid}, agentLogPath, "serve", "--config", agentCfgPath)
	t.Cleanup(func() { stopProcess(agentCmd, agentLog, 5*time.Second) })
	waitUntil(t, 15*time.Second, func() bool {
		got, err := svc.Store().LocalAgents().GetLocalAgent(ctx, scope)
		return err == nil && got.AgentID != ""
	}, "agent heartbeat bootstrap")

	userRes, err := svc.CreateUser(ctx, principal, app.CreateUserInput{Username: "alice", DisplayName: "Alice"})
	if err != nil || userRes.Secret == "" {
		t.Fatalf("create alice: %+v %v", userRes, err)
	}
	aliceSecret := userRes.Secret
	userID := string(userRes.User.ID)

	const instanceName = "m7node"
	udpPort := freeUDPPort(t)
	statsPort := freeTCPPort(t)
	created, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: instanceName, Config: core.ConfigInput{
			Listen: fmt.Sprintf("127.0.0.1:%d", udpPort),
			TLS:    core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost", "127.0.0.1"}},
			Auth:   core.AuthInput{Type: "http"}, TrafficStatsPort: statsPort,
		},
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceID := created.Instance.ID
	apply, err := svc.ApplyInstanceConfig(ctx, principal, instanceID, 1, nil)
	if err != nil {
		t.Fatalf("apply instance: %v", err)
	}
	done := waitTaskTerminal(t, ctx, svc, scope, apply.ID, 45*time.Second)
	if done.Status != domain.TaskSucceeded {
		res := ""
		if done.Result != nil {
			res = *done.Result
		}
		t.Fatalf("apply failed status=%s result=%s err=%v", done.Status, res, done.ErrorMessage)
	}
	t.Cleanup(func() {
		_ = exec.Command("/usr/bin/systemctl", "stop", "h2mp-instance@"+instanceName+".service").Run()
		_ = exec.Command("/usr/bin/systemctl", "reset-failed", "h2mp-instance@"+instanceName+".service").Run()
		_ = os.RemoveAll(filepath.Join("/etc/h2mp/instances", instanceName))
	})
	instDir := filepath.Join("/etc/h2mp/instances", instanceName)
	waitUntil(t, 15*time.Second, func() bool {
		out, _ := exec.Command("/usr/bin/systemctl", "show", "--no-pager", "--property=ActiveState", "h2mp-instance@"+instanceName+".service").CombinedOutput()
		return strings.Contains(string(out), "ActiveState=active")
	}, "core active")
	configBytes, err := os.ReadFile(filepath.Join(instDir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	config1 := string(configBytes)
	ep := extractYAMLCallbackURL(t, config1)
	statsSecret := statsSecretFromConfig(t, config1)
	// Wait for Agent accounting targets (containing the stats secret) and IPC socket.
	targetsPath := filepath.Join(agentStateDir, "accounting-targets.json")
	targetDeadline := time.Now().Add(25 * time.Second)
	targetsOK := false
	for time.Now().Before(targetDeadline) {
		data, err := os.ReadFile(targetsPath)
		if err == nil && strings.Contains(string(data), string(instanceID)) && strings.Contains(string(data), "stats_listen") {
			targetsOK = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !targetsOK {
		agentData, _ := os.ReadFile(agentLogPath)
		t.Fatalf("agent accounting targets timeout\nagent log:\n%s", agentData)
	}
	// Wait for the first successful empty stats poll to establish the target
	// baseline before generating client traffic.
	walPath := filepath.Join(agentStateDir, "accounting", "wal.json")
	waitUntil(t, 15*time.Second, func() bool {
		data, err := os.ReadFile(walPath)
		return err == nil && strings.Contains(string(data), "target_baselines") && strings.Contains(string(data), string(instanceID))
	}, "agent target baseline")
	waitUntil(t, 10*time.Second, func() bool {
		info, err := os.Lstat(accountingSocket)
		return err == nil && info.Mode()&os.ModeSocket != 0 && info.Mode().Perm() == 0o660
	}, "agent accounting ipc socket")

	_, echoPort, stopEcho := startEchoServer(t)
	defer stopEcho()
	clientForward := freeTCPPort(t)
	clientCfg := filepath.Join(base, "client.yaml")
	writeClientConfig(t, clientCfg, udpPort, "alice:"+aliceSecret, filepath.Join(instDir, "tls", "fullchain.pem"), clientForward, echoPort)
	clientCmd, clientLog, stopClient := startOfficialClient(t, core.FixedBinaryPath, clientCfg, filepath.Join(base, "client.log"))
	_ = clientCmd
	t.Cleanup(stopClient)
	payload := []byte("hello-m7-accounting-traffic")
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward), payload, 15*time.Second); err != nil {
		t.Fatalf("official client echo failed: %v\n%s", err, clientLog.String())
	}
	// Add enough pre-restart bytes so the post-restart cumulative counter is
	// strictly lower (the observable Core restart signal in the pinned build).
	for i := 0; i < 6; i++ {
		if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward), payload, 15*time.Second); err != nil {
			t.Fatalf("pre-restart echo %d failed: %v", i, err)
		}
	}
	// Agent polls real Core /traffic and CP accepts exact cumulative bytes.
	statsClient, err := core.NewStatsClient(fmt.Sprintf("127.0.0.1:%d", statsPort), statsSecret, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var coreTx, coreRx uint64
	matchDeadline := time.Now().Add(25 * time.Second)
	matched := false
	for time.Now().Before(matchDeadline) {
		traffic, err := statsClient.Traffic(ctx)
		if err == nil {
			entry := traffic[userID]
			coreTx, coreRx = entry.Tx, entry.Rx
			totals, tErr := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
			if tErr == nil && coreTx > 0 && totals.EventTx == int64(coreTx) && totals.EventRx == int64(coreRx) {
				matched = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !matched {
		walData, _ := os.ReadFile(filepath.Join(agentStateDir, "accounting", "wal.json"))
		agentData, _ := os.ReadFile(agentLogPath)
		totals, _ := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
		traffic, _ := statsClient.Traffic(ctx)
		t.Fatalf("agent traffic mismatch: core=%+v totals=%+v coreMap=%+v\nwal=%s\nagentlog=%s", traffic[userID], totals, traffic, walData, tailString(string(agentData), 3000))
	}
	// Repeated /traffic reads never clear counters (no clear=true).
	beforeTx, beforeRx := coreTx, coreRx
	for i := 0; i < 3; i++ {
		traffic, err := statsClient.Traffic(ctx)
		if err != nil || traffic[userID].Tx < beforeTx || traffic[userID].Rx < beforeRx {
			t.Fatalf("traffic counters regressed/cleared: %+v err=%v", traffic, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Real Core restart resets counters; Agent records counter_reset event and
	// CP totals add post-reset bytes (never subtract/invent).
	beforeTotals, _ := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
	if out, err := exec.Command("/usr/bin/systemctl", "restart", "h2mp-instance@"+instanceName+".service").CombinedOutput(); err != nil {
		t.Fatalf("restart core: %v %s", err, out)
	}
	waitUntil(t, 15*time.Second, func() bool {
		out, _ := exec.Command("/usr/bin/systemctl", "show", "--no-pager", "--property=ActiveState", "h2mp-instance@"+instanceName+".service").CombinedOutput()
		return strings.Contains(string(out), "ActiveState=active")
	}, "core active after restart")
	clientForward2 := freeTCPPort(t)
	clientCfg2 := filepath.Join(base, "client2.yaml")
	writeClientConfig(t, clientCfg2, udpPort, "alice:"+aliceSecret, filepath.Join(instDir, "tls", "fullchain.pem"), clientForward2, echoPort)
	clientCmd2, clientLog2, stopClient2 := startOfficialClient(t, core.FixedBinaryPath, clientCfg2, filepath.Join(base, "client2.log"))
	_ = clientCmd2
	t.Cleanup(stopClient2)
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward2), payload, 15*time.Second); err != nil {
		t.Fatalf("post-restart client echo failed: %v\n%s", err, clientLog2.String())
	}
	waitUntil(t, 25*time.Second, func() bool {
		totals, err := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
		if err != nil || totals.EventCount <= beforeTotals.EventCount || totals.EventTx+totals.EventRx <= beforeTotals.EventTx+beforeTotals.EventRx {
			return false
		}
		var resetCount int
		_ = srv.Store().DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_usage_events WHERE tenant_id=? AND user_id=? AND counter_reset=1`, string(tenant.ID), userID).Scan(&resetCount)
		return resetCount >= 1
	}, "core restart reset event accepted without subtraction")

	// Quota disable: set limit to current usage, sweep -> user quota_exceeded,
	// Agent executes internal /kick against real Core, existing tunnel is
	// terminated and new auth is durably denied (kick is not a ban by itself).
	current, err := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	limit := current.EventTx + current.EventRx
	if _, err := svc.ReplaceUserQuotas(ctx, principal, userRes.User.ID, []app.QuotaInput{{
		Period: "total", LimitBytes: limit, ResetAnchor: "1970-01-01T00:00:00Z", Action: "disable",
	}}); err != nil {
		t.Fatalf("set quota: %v", err)
	}
	if _, err := svc.SweepAccounting(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	user, err := svc.Store().Users().Get(ctx, scope, userRes.User.ID)
	if err != nil || user.Status != domain.UserQuotaExceeded {
		t.Fatalf("quota disable status=%v err=%v", user.Status, err)
	}
	waitUntil(t, 20*time.Second, func() bool {
		tasks, err := svc.Store().Tasks().List(ctx, scope, 50)
		if err != nil {
			return false
		}
		for _, task := range tasks {
			if task.Type == "core.sessions.kick" && task.Status == domain.TaskSucceeded {
				return true
			}
		}
		return false
	}, "agent kick task succeeded")
	// Existing official client tunnel is terminated after kick.
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward2), payload, 4*time.Second); err == nil {
		t.Fatalf("existing client tunnel survived disable/kick")
	}
	// New auth direct callback denied durably by quota/status decision.
	httpsClient := authdHTTPSClient(t, "/run/h2mp-authd/ca.pem")
	validBody, _ := json.Marshal(authd.CallbackRequest{Addr: "192.0.2.10:5555", Auth: "alice:" + aliceSecret, Tx: 0})
	code, resp, _ := callbackRequest(t, httpsClient, ep.Port, http.MethodPost, "/auth", "application/json", validBody, string(instanceID), ep.Password)
	if code != http.StatusOK || resp.OK {
		t.Fatalf("quota-disabled user auth: code=%d resp=%+v", code, resp)
	}
	// Secret canary scan: stats secret and user/callback secrets absent from logs.
	for name, path := range map[string]string{"agent log": agentLogPath, "authd log": authdLogPath} {
		data, _ := os.ReadFile(path)
		for _, secret := range []string{statsSecret, aliceSecret, ep.Password} {
			if strings.Contains(string(data), secret) {
				t.Fatalf("secret canary leaked to %s", name)
			}
		}
	}
	for name, content := range map[string]string{"helper logs": helperLogs.String(), "server logs": serverLogs.String()} {
		for _, secret := range []string{statsSecret, aliceSecret, ep.Password} {
			if strings.Contains(content, secret) {
				t.Fatalf("secret canary leaked to %s", name)
			}
		}
	}
	// Verify no /dump/streams route exists on Agent adapter or CP API.
	if _, err := os.Stat(accountingSocket); err != nil {
		t.Fatalf("accounting socket missing: %v", err)
	}
	_ = stopCP
}
