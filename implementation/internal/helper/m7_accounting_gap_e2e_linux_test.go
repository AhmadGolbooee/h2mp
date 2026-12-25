//go:build linux

package helper_test

import (
	"bytes"
	"context"
	"crypto/sha256"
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

// TestM7OfficialCoreAccountingGapFailClosedReconcileEndToEnd drives the full
// deterministic accounting-gap story on the real stack (pinned Core under
// systemd, unprivileged authd/agent, in-process CP):
//
//  1. baseline: official client traffic is metered end to end (agent WAL →
//     CP ingest → usage totals match Core counters),
//  2. deterministic gap: agent WAL is corrupted while stopped; on restart the
//     WAL is quarantined and a durable wal_corrupt gap is recorded,
//  3. fail-closed: new client authentication is denied (direct authd callback
//     and official client) and the denial is audited,
//  4. audited resolution: ResolveAccountingGap with sha256 evidence preserves
//     unknown bytes and appends accounting.gap.reconciled,
//  5. recovery: official client authentication succeeds again.
func TestM7OfficialCoreAccountingGapFailClosedReconcileEndToEnd(t *testing.T) {
	requireM7Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	base, err := os.MkdirTemp("/tmp", "h2mp-m7-gap-*")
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
	authdCmd, authdLog := startPrivProcess(t, authdBinary, m6User{name: authdUser.name, uid: authdUser.uid, gid: h2mpUser.gid}, []uint32{h2mpUser.gid}, authdLogPath, "serve", "--config", authdCfgPath, "--control-allowed-uid", "0")
	t.Cleanup(func() { stopProcess(authdCmd, authdLog, 5*time.Second) })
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
	login, err := svc.Login(ctx, app.LoginInput{TenantSlug: "default", Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m7-gap-test"})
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
	startAgent := func() (*exec.Cmd, *os.File) {
		return startPrivProcess(t, agentBinary, m6User{name: agentUser.name, uid: agentUser.uid, gid: agentUser.gid}, []uint32{agentUser.gid, h2mpUser.gid}, agentLogPath, "serve", "--config", agentCfgPath)
	}
	agentCmd, agentLog := startAgent()
	stopAgent := func() {
		stopProcess(agentCmd, agentLog, 5*time.Second)
		agentCmd, agentLog = nil, nil
	}
	t.Cleanup(func() { stopAgent() })
	waitUntil(t, 15*time.Second, func() bool {
		got, err := svc.Store().LocalAgents().GetLocalAgent(ctx, scope)
		return err == nil && got.AgentID != ""
	}, "agent heartbeat bootstrap")

	// Instance on real pinned Core via systemd.
	userRes, err := svc.CreateUser(ctx, principal, app.CreateUserInput{Username: "alice", DisplayName: "Alice"})
	if err != nil || userRes.Secret == "" {
		t.Fatalf("create alice: %+v %v", userRes, err)
	}
	aliceSecret := userRes.Secret
	userID := string(userRes.User.ID)
	const instanceName = "m7gapnode"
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
	targetsPath := filepath.Join(agentStateDir, "accounting-targets.json")
	waitUntil(t, 25*time.Second, func() bool {
		data, err := os.ReadFile(targetsPath)
		return err == nil && strings.Contains(string(data), string(instanceID)) && strings.Contains(string(data), "stats_listen")
	}, "agent accounting targets")
	walPath := filepath.Join(agentStateDir, "accounting", "wal.json")
	waitUntil(t, 15*time.Second, func() bool {
		data, err := os.ReadFile(walPath)
		return err == nil && strings.Contains(string(data), "target_baselines") && strings.Contains(string(data), string(instanceID))
	}, "agent target baseline")
	waitUntil(t, 10*time.Second, func() bool {
		info, err := os.Lstat(accountingSocket)
		return err == nil && info.Mode()&os.ModeSocket != 0 && info.Mode().Perm() == 0o660
	}, "agent accounting ipc socket")

	// Stage 1: baseline — official client traffic is metered end to end.
	_, echoPort, stopEcho := startEchoServer(t)
	defer stopEcho()
	clientForward := freeTCPPort(t)
	clientCfg := filepath.Join(base, "client.yaml")
	writeClientConfig(t, clientCfg, udpPort, "alice:"+aliceSecret, filepath.Join(instDir, "tls", "fullchain.pem"), clientForward, echoPort)
	clientCmd, clientLog, stopClient := startOfficialClient(t, core.FixedBinaryPath, clientCfg, filepath.Join(base, "client.log"))
	_ = clientCmd
	t.Cleanup(stopClient)
	payload := []byte("hello-m7-gap-baseline")
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward), payload, 15*time.Second); err != nil {
		t.Fatalf("official client echo failed: %v\n%s", err, clientLog.String())
	}
	statsClient, err := core.NewStatsClient(fmt.Sprintf("127.0.0.1:%d", statsPort), statsSecret, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 25*time.Second, func() bool {
		traffic, err := statsClient.Traffic(ctx)
		if err != nil {
			return false
		}
		entry := traffic[userID]
		if entry.Tx == 0 && entry.Rx == 0 {
			return false
		}
		totals, tErr := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
		return tErr == nil && totals.EventTx == int64(entry.Tx) && totals.EventRx == int64(entry.Rx)
	}, "baseline usage metering")
	beforeTotals, err := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
	if err != nil || beforeTotals.EventTx+beforeTotals.EventRx <= 0 {
		t.Fatalf("baseline totals=%+v err=%v", beforeTotals, err)
	}

	// Stage 2: deterministic gap — stop the agent, corrupt its durable WAL,
	// restart: the WAL must be quarantined and an explicit wal_corrupt gap
	// uploaded to the CP (unknown interval preserved, never silently reset).
	stopAgent()
	if err := os.WriteFile(walPath, []byte(`{"Version":2,"NextSequence":0,`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chown(walPath, int(agentUser.uid), int(agentUser.gid))
	agentCmd, agentLog = startAgent()
	var walGapID domain.ID
	waitUntil(t, 30*time.Second, func() bool {
		gaps, err := svc.ListAccountingGaps(ctx, principal, string(domain.GapOpen), 50)
		if err != nil {
			return false
		}
		for _, gap := range gaps {
			if gap.Kind == "wal_corrupt" {
				walGapID = gap.ID
				return true
			}
		}
		return false
	}, "wal_corrupt gap recorded at CP")
	quarantined, _ := filepath.Glob(walPath + ".corrupt.*")
	if len(quarantined) == 0 {
		t.Fatalf("corrupt WAL not quarantined; wal dir evidence missing")
	}
	afterTotals, err := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
	if err != nil || afterTotals.EventTx != beforeTotals.EventTx || afterTotals.EventRx != beforeTotals.EventRx {
		t.Fatalf("gap recording must not invent bytes: before=%+v after=%+v err=%v", beforeTotals, afterTotals, err)
	}

	// Stage 3: fail-closed — direct authd callback and a fresh official client
	// are both denied while the gap is open; denial is audited.
	httpsClient := authdHTTPSClient(t, "/run/h2mp-authd/ca.pem")
	validBody, _ := json.Marshal(authd.CallbackRequest{Addr: "192.0.2.10:5555", Auth: "alice:" + aliceSecret, Tx: 0})
	code, resp, _ := callbackRequest(t, httpsClient, ep.Port, http.MethodPost, "/auth", "application/json", validBody, string(instanceID), ep.Password)
	if code != http.StatusOK || resp.OK {
		t.Fatalf("gap must deny auth callback: code=%d resp=%+v", code, resp)
	}
	expectOfficialClientFailure(t, base, "gapdeny", udpPort, "alice:"+aliceSecret, filepath.Join(instDir, "tls", "fullchain.pem"), echoPort)
	waitUntil(t, 10*time.Second, func() bool {
		events, err := svc.ListAudit(ctx, &scope, 500)
		if err != nil {
			return false
		}
		for _, ev := range events {
			if ev.Action == "auth.client.quota_fail_closed" && ev.Outcome == domain.AuditDenied && strings.Contains(ev.Metadata, "accounting_gap") {
				return true
			}
		}
		return false
	}, "gap denial audited")

	// Stage 4: audited resolution — explicit sha256 evidence per gap, unknown
	// bytes preserved. The quarantine also discards target baselines, so the
	// agent's first poll after restart records an additional informational
	// initial_nonzero_counter gap; reconcile every open gap with evidence.
	gapEvidence := func(gapID domain.ID) string {
		return fmt.Sprintf("%x", sha256.Sum256([]byte("m7 e2e gap evidence "+string(gapID))))
	}
	waitUntil(t, 15*time.Second, func() bool {
		gaps, err := svc.ListAccountingGaps(ctx, principal, string(domain.GapOpen), 50)
		if err != nil {
			return false
		}
		if len(gaps) == 0 {
			return true
		}
		for _, gap := range gaps {
			if _, err := svc.ResolveAccountingGap(ctx, principal, gap.ID, "m7 e2e: corrupt WAL quarantined; unknown interval accepted and preserved", gapEvidence(gap.ID)); err != nil {
				return false
			}
		}
		return false
	}, "all open gaps reconciled")
	reconciled, err := svc.ListAccountingGaps(ctx, principal, string(domain.GapReconciled), 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, gap := range reconciled {
		if gap.ID == walGapID {
			found = true
		}
	}
	if !found {
		t.Fatalf("wal_corrupt gap not in reconciled list: %+v", reconciled)
	}
	afterResolve, err := svc.Store().Usage().Totals(ctx, scope, userRes.User.ID)
	if err != nil || afterResolve.EventTx != beforeTotals.EventTx || afterResolve.EventRx != beforeTotals.EventRx {
		t.Fatalf("resolution must not change usage bytes: before=%+v after=%+v err=%v", beforeTotals, afterResolve, err)
	}
	waitUntil(t, 10*time.Second, func() bool {
		events, err := svc.ListAudit(ctx, &scope, 500)
		if err != nil {
			return false
		}
		for _, ev := range events {
			if ev.Action == "accounting.gap.reconciled" && strings.Contains(ev.Metadata, "unknown_bytes_preserved") {
				return true
			}
		}
		return false
	}, "gap reconciliation audited")

	// Stage 5: recovery — official client authenticates and passes traffic.
	expectOfficialClientSuccess(t, base, "gaprecovery", udpPort, "alice:"+aliceSecret, filepath.Join(instDir, "tls", "fullchain.pem"), echoPort)
	waitUntil(t, 10*time.Second, func() bool {
		events, err := svc.ListAudit(ctx, &scope, 500)
		if err != nil {
			return false
		}
		for _, ev := range events {
			if ev.Action == "auth.client.success" {
				return true
			}
		}
		return false
	}, "post-reconciliation auth audited")
	if err := svc.VerifyAuditChain(ctx, &scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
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
	_ = stopCP
}
