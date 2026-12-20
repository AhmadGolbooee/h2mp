//go:build linux

package helper_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentgw"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

func requireM4Root(t *testing.T) {
	t.Helper()
	if os.Getenv("H2MP_M4_ROOT_TESTS") != "1" {
		t.Skip("H2MP_M4_ROOT_TESTS not set; M4 Linux integration tests are opt-in")
	}
	if os.Geteuid() != 0 {
		t.Skip("M4 Linux integration tests require euid 0")
	}
}

func mustDomainID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func makeTenant(t *testing.T, ctx context.Context, st *sqlite.Store) domain.Tenant {
	t.Helper()
	now := time.Now().UTC()
	tenant := domain.Tenant{ID: mustDomainID(t), Slug: "default", Name: "Default", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	if err := st.Tenants().Create(ctx, tenant); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	return tenant
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", msg)
}

func TestM4LocalAgentHelperEndToEnd(t *testing.T) {
	requireM4Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	base := t.TempDir()
	runDir := filepath.Join(base, "run")
	if err := os.MkdirAll(runDir, 0o750); err != nil {
		t.Fatal(err)
	}
	var helperLogs, agentLogs bytes.Buffer
	helperLogger, err := logging.New(&helperLogs, logging.Options{Level: "debug", Service: "h2mp-helper", Version: helper.Version()})
	if err != nil {
		t.Fatal(err)
	}
	helperCfg := helper.DefaultConfig()
	helperCfg.SocketPath = filepath.Join(runDir, "helper.sock")
	helperCfg.SocketDirMode = 0o750
	helperCfg.SocketMode = 0o600
	helperCfg.AllowedUID = 0
	helperCfg.RootDir = filepath.Join(base, "etc")
	helperCfg.StateDir = filepath.Join(base, "helper-state")
	helperCfg.MaxFrame = 64 * 1024
	helperCfg.MaxContent = 32 * 1024
	helperCfg.Logger = helperLogger
	helperSrv, err := helper.NewServer(helperCfg)
	if err != nil {
		t.Fatalf("new helper: %v", err)
	}
	if err := helperSrv.Start(ctx); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() { _ = helperSrv.Close() })

	st, err := sqlite.Open(ctx, filepath.Join(base, "h2mp.db"), store.Options{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	tenant := makeTenant(t, ctx, st)
	scope, err := domain.NewTenantScope(tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := ops.New(ops.Options{Store: st, LeaseDuration: 10 * time.Second, MaxPollWait: 2 * time.Second, MaxPollItems: 4})
	if err != nil {
		t.Fatal(err)
	}
	agentLogger, err := logging.New(&agentLogs, logging.Options{Level: "debug", Service: "h2mp-server", Version: "0.4.0-m4"})
	if err != nil {
		t.Fatal(err)
	}
	gw, err := agentgw.NewServer(agentgw.Config{
		SocketPath: filepath.Join(runDir, "agent.sock"), SocketMode: 0o600, AllowedUID: 0,
		Store: st, Engine: engine, TenantSlug: "default", ServerName: "local",
		Logger: agentLogger,
	})
	if err != nil {
		t.Fatalf("new agentgw: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("start agentgw: %v", err)
	}
	t.Cleanup(func() { _ = gw.Close() })

	stateDir := filepath.Join(base, "agent-state")
	cfg := agent.DefaultConfig()
	cfg.ServerSocket = filepath.Join(runDir, "agent.sock")
	cfg.HelperSocket = filepath.Join(runDir, "helper.sock")
	cfg.StateDir = stateDir
	cfg.RequestTimeoutSeconds = 3
	cfg.HelperTimeoutSeconds = 3
	cfg.HeartbeatIntervalSeconds = 5
	cfg.PollWaitSeconds = 0
	cfg.MaxBackoffSeconds = 1
	cfg.LogLevel = "debug"
	agentRuntimeLogs := &bytes.Buffer{}
	runtimeLogger, err := logging.New(agentRuntimeLogs, logging.Options{Level: "debug", Service: "h2mp-agent", Version: agent.Version})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := agent.NewRuntime(agent.Options{Config: cfg, Logger: runtimeLogger, BackoffBase: 20 * time.Millisecond, BackoffMax: 200 * time.Millisecond})
	if err != nil {
		t.Fatalf("new agent runtime: %v", err)
	}
	runCtx, stopRuntime := context.WithCancel(context.Background())
	runtimeDone := make(chan error, 1)
	go func() { runtimeDone <- runtime.Run(runCtx) }()
	t.Cleanup(func() {
		stopRuntime()
		select {
		case <-runtimeDone:
		case <-time.After(5 * time.Second):
		}
	})

	// Wait for the local Agent identity to be bootstrapped by heartbeat.
	var local domain.LocalAgent
	waitUntil(t, 5*time.Second, func() bool {
		got, err := st.LocalAgents().GetLocalAgent(ctx, scope)
		if err != nil {
			return false
		}
		local = got
		return got.AgentID != ""
	}, "local agent identity")

	const canary = "M4_CANARY_SECRET_PAYLOAD_42"
	enqueue := func(taskType, params, key string) domain.OperationTask {
		task, err := engine.Enqueue(ctx, scope, ops.EnqueueInput{
			Type: taskType, TargetType: "server", TargetID: string(local.ServerID), ServerID: &local.ServerID,
			Parameters: params, IdempotencyKey: &key, MaxAttempts: 2,
		})
		if err != nil {
			t.Fatalf("enqueue %s: %v", taskType, err)
		}
		return task
	}
	waitTask := func(task domain.OperationTask, wantStatus domain.OperationTaskStatus) domain.OperationTask {
		t.Helper()
		var current domain.OperationTask
		waitUntil(t, 8*time.Second, func() bool {
			got, err := engine.Get(ctx, scope, task.ID)
			if err != nil {
				return false
			}
			current = got
			return got.Status == wantStatus
		}, fmt.Sprintf("task %s %s", task.Type, wantStatus))
		return current
	}

	pingTask := enqueue(ops.TaskTestHelperPing, `{}`, "m4-e2e-ping")
	pingDone := waitTask(pingTask, domain.TaskSucceeded)
	if pingDone.Result == nil || !strings.Contains(*pingDone.Result, `"pong":true`) || !strings.Contains(*pingDone.Result, `"helper_version"`) {
		t.Fatalf("unexpected ping result: %+v", pingDone)
	}

	diagTask := enqueue(ops.TaskDiagnosticsCollect, `{"topic":"helper"}`, "m4-e2e-diag")
	diagDone := waitTask(diagTask, domain.TaskSucceeded)
	if diagDone.Result == nil || !strings.Contains(*diagDone.Result, `"max_frame":65536`) {
		t.Fatalf("unexpected diagnostics result: %+v", diagDone)
	}

	echoTask := enqueue(ops.TaskTestEcho, `{"message":"`+canary+`"}`, "m4-e2e-echo")
	echoDone := waitTask(echoTask, domain.TaskSucceeded)
	if echoDone.Result == nil || !strings.Contains(*echoDone.Result, canary) {
		t.Fatalf("unexpected echo result: %+v", echoDone)
	}
	// Allow the final echo result acknowledgement to be persisted before shutdown.
	waitUntil(t, 3*time.Second, func() bool {
		data, err := os.ReadFile(filepath.Join(stateDir, "journal.json"))
		if err != nil {
			return false
		}
		var file struct {
			Entries []struct {
				TaskID   string `json:"task_id"`
				Status   string `json:"status"`
				Reported bool   `json:"reported"`
			} `json:"entries"`
		}
		if json.Unmarshal(data, &file) != nil {
			return false
		}
		for _, entry := range file.Entries {
			if entry.TaskID == string(echoTask.ID) && entry.Status == "completed" && entry.Reported {
				return true
			}
		}
		return false
	}, "journal report persistence")

	stopRuntime()
	select {
	case err := <-runtimeDone:
		if err != nil {
			t.Fatalf("agent runtime exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agent runtime did not stop")
	}

	events, err := st.Audit().List(ctx, &scope, 200)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]int{}
	for _, ev := range events {
		actions[ev.Action]++
	}
	for _, want := range []string{"operation.enqueued", "operation.dispatched", "operation.acked", "operation.completed"} {
		if actions[want] == 0 {
			t.Fatalf("audit action %s missing (%v)", want, actions)
		}
	}
	if err := st.Audit().VerifyChain(ctx, &scope); err != nil {
		t.Fatalf("audit chain: %v", err)
	}
	// Canary must never leak to logs or audit/status files.
	for name, content := range map[string]string{
		"helper logs": helperLogs.String(),
		"server logs": agentLogs.String(),
		"agent logs":  agentRuntimeLogs.String(),
	} {
		if strings.Contains(content, canary) {
			t.Fatalf("canary leaked to %s", name)
		}
	}
	for _, file := range []string{"audit-buffer.json", "status.json"} {
		raw, err := os.ReadFile(filepath.Join(stateDir, file))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), canary) {
			t.Fatalf("canary leaked to %s", file)
		}
	}
	if !strings.Contains(helperLogs.String(), "helper_request") || !strings.Contains(agentRuntimeLogs.String(), "agent_task_completed") {
		t.Fatalf("expected structured logs missing")
	}
}

func TestM4AgentGatewayPeerCredCrossUID(t *testing.T) {
	requireM4Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	base, err := os.MkdirTemp("", "h2mp-m4-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	// Allow the unprivileged child UID to traverse the socket directory.
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(base, "run")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "cross.db"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	makeTenant(t, ctx, st)
	engine, err := ops.New(ops.Options{Store: st, LeaseDuration: 10 * time.Second, MaxPollWait: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	const allowedUID, allowedGID uint32 = 65534, 65534
	gid := allowedGID
	gw, err := agentgw.NewServer(agentgw.Config{
		SocketPath: filepath.Join(runDir, "agent.sock"), SocketMode: 0o660,
		AllowedUID: allowedUID, AllowedGID: &gid, Store: st, Engine: engine,
		TenantSlug: "default", ServerName: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("start agentgw: %v", err)
	}
	t.Cleanup(func() { _ = gw.Close() })

	// Unprivileged allowed UID connects and bootstraps through real SO_PEERCRED.
	cmd := exec.Command(os.Args[0], "-test.run=TestM4GWChild", "-test.v")
	cmd.Env = append(os.Environ(), "H2MP_M4_GW_SOCKET="+gw.SocketPath())
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: allowedUID, Gid: allowedGID, Groups: []uint32{allowedGID}}}
	output, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "M4_CHILD_OK") {
		t.Fatalf("allowed unprivileged child failed: err=%v output=%s", err, output)
	}
	// Root is not in the allowed peer policy and must be denied even though it owns the socket.
	client, err := agent.NewHTTPClient(gw.SocketPath(), 2*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.Heartbeat(ctx, "", agentproto.HeartbeatRequest{
		Sequence: 1, AgentVersion: "0.4.0", ProtocolVersion: agentproto.ProtocolVersion,
		Capabilities: ops.Capabilities(),
	})
	if err == nil {
		t.Fatal("root peer was not denied by SO_PEERCRED policy")
	}
	if !strings.Contains(err.Error(), "permission_denied") && !strings.Contains(err.Error(), "status=403") {
		t.Fatalf("unexpected root denial error: %v", err)
	}
	// The child's allowed heartbeat must have persisted the local identity.
	tenant, err := st.Tenants().GetBySlug(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(tenant.ID)
	if _, err := st.LocalAgents().GetLocalAgent(ctx, scope); err != nil {
		t.Fatalf("local identity after child heartbeat: %v", err)
	}
}

func TestM4GWChild(t *testing.T) {
	socket := os.Getenv("H2MP_M4_GW_SOCKET")
	if socket == "" {
		t.Skip("test-only M4 agentgw child subprocess")
	}
	client, err := agent.NewHTTPClient(socket, 3*time.Second, nil, nil)
	if err != nil {
		fmt.Println("M4_CHILD_ERR", err)
		return
	}
	defer client.Close()
	resp, err := client.Heartbeat(context.Background(), "", agentproto.HeartbeatRequest{
		Sequence: 1, AgentVersion: "0.4.0", ProtocolVersion: agentproto.ProtocolVersion,
		Capabilities: ops.Capabilities(), Host: &agentproto.HostInfo{OS: "linux", Arch: "amd64"},
	})
	if err != nil {
		fmt.Println("M4_CHILD_ERR", err)
		return
	}
	if resp.AgentID == "" || resp.ServerID == "" || resp.TenantID == "" {
		fmt.Println("M4_CHILD_ERR missing identity")
		return
	}
	pollResp, err := client.Poll(context.Background(), resp.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1})
	if err != nil {
		fmt.Println("M4_CHILD_ERR", err)
		return
	}
	if len(pollResp.Assignments) != 0 {
		raw, _ := json.Marshal(pollResp)
		fmt.Println("M4_CHILD_ERR unexpected assignments", string(raw))
		return
	}
	fmt.Println("M4_CHILD_OK")
}
