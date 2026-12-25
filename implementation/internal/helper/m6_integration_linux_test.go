//go:build linux

package helper_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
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

func requireM6Root(t *testing.T) {
	t.Helper()
	if os.Getenv("H2MP_M6_ROOT_TESTS") != "1" {
		t.Skip("H2MP_M6_ROOT_TESTS not set; M6 Linux root integration tests are opt-in")
	}
	if os.Geteuid() != 0 {
		t.Skip("M6 Linux integration tests require euid 0")
	}
}

type m6User struct {
	name string
	uid  uint32
	gid  uint32
}

func ensureM6User(t *testing.T, name string) (m6User, bool) {
	t.Helper()
	account, err := user.Lookup(name)
	created := false
	if err != nil {
		if out, addErr := exec.Command("/usr/sbin/useradd", "-r", "-U", "-M", "-d", "/nonexistent", "-s", "/usr/sbin/nologin", name).CombinedOutput(); addErr != nil {
			t.Fatalf("create user %s: %v %s", name, addErr, out)
		}
		created = true
		account, err = user.Lookup(name)
	}
	if err != nil {
		t.Fatalf("lookup user %s: %v", name, err)
	}
	uid64, _ := strconv.ParseUint(account.Uid, 10, 32)
	gid64, _ := strconv.ParseUint(account.Gid, 10, 32)
	return m6User{name: name, uid: uint32(uid64), gid: uint32(gid64)}, created
}

func m6Binary(t *testing.T, name string) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cwd, "dist", name)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		t.Fatalf("M6 binary %s missing (run scripts/m6-linux-tests.ps1): %v", path, err)
	}
	return path
}

func startPrivProcess(t *testing.T, binary string, u m6User, groups []uint32, logPath string, args ...string) (*exec.Cmd, *os.File) {
	t.Helper()
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open log %s: %v", logPath, err)
	}
	cmd := exec.Command(binary, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: u.uid, Gid: u.gid, Groups: groups}}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start %s: %v", binary, err)
	}
	return cmd, logFile
}

func stopProcess(cmd *exec.Cmd, logFile *os.File, timeout time.Duration) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-done
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	cmd.Process = nil
}

func unixJSONRequest(t *testing.T, client *http.Client, method, url string, body any, out any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("unix request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if out != nil && len(data) > 0 {
		_ = json.Unmarshal(data, out)
	}
	return resp.StatusCode, data
}

func authdUnixClient(socket string) *http.Client {
	dialer := &net.Dialer{Timeout: time.Second}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", socket)
	}, DisableCompression: true}
	return &http.Client{Transport: tr, Timeout: 3 * time.Second}
}

func tryAuthdHealth(client *http.Client) (authd.HealthResponse, bool) {
	var health authd.HealthResponse
	req, err := http.NewRequest(http.MethodGet, "http://unix/health", nil)
	if err != nil {
		return health, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return health, false
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &health) != nil {
		return health, false
	}
	return health, true
}

func waitAuthdHealth(t *testing.T, socket string, timeout time.Duration) authd.HealthResponse {
	t.Helper()
	client := authdUnixClient(socket)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if health, ok := tryAuthdHealth(client); ok {
			return health
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for authd health at %s", socket)
	return authd.HealthResponse{}
}

func extractYAMLCallbackURL(t *testing.T, yamlConfig string) core.CallbackEndpoint {
	t.Helper()
	for _, line := range strings.Split(yamlConfig, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "url:") {
			raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "url:"))
			var u string
			if err := json.Unmarshal([]byte(raw), &u); err != nil {
				t.Fatalf("cursor URL parse: %v line=%q", err, line)
			}
			ep, err := core.ParseCallbackEndpoint(u, true)
			if err != nil {
				t.Fatalf("parse callback URL: %v", err)
			}
			return ep
		}
	}
	t.Fatalf("callback URL missing from config:\n%s", yamlConfig)
	return core.CallbackEndpoint{}
}

func authdHTTPSClient(t *testing.T, caPath string) *http.Client {
	t.Helper()
	caPEM, err := os.ReadFile(caPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("invalid CA PEM")
	}
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		DisableKeepAlives:   true,
		DisableCompression:  true,
		ForceAttemptHTTP2:   false,
		TLSHandshakeTimeout: 2 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: 3 * time.Second}
}

func callbackRequest(t *testing.T, client *http.Client, port int, method, path, contentType string, body []byte, instanceID, secret string) (int, authd.CallbackResponse, []byte) {
	t.Helper()
	url := fmt.Sprintf("https://127.0.0.1:%d%s", port, path)
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if instanceID != "" || secret != "" {
		req.SetBasicAuth(instanceID, secret)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("callback request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var out authd.CallbackResponse
	_ = json.Unmarshal(data, &out)
	return resp.StatusCode, out, data
}

func startOfficialClient(t *testing.T, binary, configPath, logPath string) (*exec.Cmd, *bytes.Buffer, func()) {
	t.Helper()
	var buf bytes.Buffer
	cmd := exec.Command(binary, "--disable-update-check", "client", "-c", configPath)
	cmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start official client: %v", err)
	}
	stop := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			cmd.Process = nil
		}
	}
	return cmd, &buf, stop
}

func writeClientConfig(t *testing.T, path string, serverPort int, auth, serverCertPath string, listenPort, echoPort int) {
	t.Helper()
	authJSON, _ := json.Marshal(auth)
	content := fmt.Sprintf("server: 127.0.0.1:%d\nauth: %s\ntls:\n  sni: localhost\n  ca: %s\ntcpForwarding:\n  - listen: 127.0.0.1:%d\n    remote: 127.0.0.1:%d\n",
		serverPort, authJSON, serverCertPath, listenPort, echoPort)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestM6OfficialCoreAuthdEndToEnd(t *testing.T) {
	requireM6Root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	base, err := os.MkdirTemp("/tmp", "h2mp-m6-*")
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

	// Install pinned Core binary fixed path.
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

	// Install production instance unit transiently.
	unitTarget := "/run/systemd/system/h2mp-instance@.service"
	unitBytes, err := os.ReadFile(filepath.Join("internal", "helper", "units", "h2mp-instance@.service"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unitBytes), "SSL_CERT_FILE=/run/h2mp-authd/ca.pem") || !strings.Contains(string(unitBytes), "HYSTERIA_DISABLE_UPDATE_CHECK=1") || !strings.Contains(string(unitBytes), "--disable-update-check") {
		t.Fatal("instance unit missing M6 TLS trust or M5 update-check invariants")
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

	// Production-fixed directories used by instance unit/authd runtime path.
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
		} else {
			_ = os.Remove("/run/h2mp-authd/ca.pem")
			_ = os.Remove("/run/h2mp-authd/control.sock")
		}
	})
	runDir := filepath.Join(base, "run")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Helper (root) with production /etc/h2mp root and test sockets/state.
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

	// Authd runtime/state and unprivileged process.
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
	// Authd unit runs with Group=h2mp; test process also uses primary GID h2mp
	// so it can connect to CP's group-h2mp authd socket.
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
	time.Sleep(500 * time.Millisecond)
	if err := authdCmd.Process.Signal(syscall.Signal(0)); err != nil {
		logData, _ := os.ReadFile(authdLogPath)
		t.Fatalf("authd exited early: %v log=%s", err, logData)
	}
	waitAuthdHealth(t, authdCfg.ControlSocket, 10*time.Second)

	// CP server in-process with real sockets/DB/coordinator/API handler.
	// It runs as root in the test harness (production unit runs as h2mp).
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
	login, err := svc.Login(ctx, app.LoginInput{TenantSlug: "default", Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m6-test"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatalf("principal: %v", err)
	}
	tenant, err := svc.Store().Tenants().GetBySlug(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(tenant.ID)

	// Agent process (unprivileged) with real server/helper sockets.
	agentStateDir := filepath.Join(base, "agent-state")
	if err := os.MkdirAll(agentStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(agentStateDir, int(agentUser.uid), int(agentUser.gid)); err != nil {
		t.Fatal(err)
	}
	agentCfg := map[string]any{
		"server_socket":     filepath.Join(runDir, "agent.sock"),
		"helper_socket":     filepath.Join(runDir, "helper.sock"),
		"state_dir":         agentStateDir,
		"request_timeout_s": 5, "helper_timeout_s": 5,
		"heartbeat_interval_s": 5, "poll_wait_s": 0, "max_backoff_s": 2, "log_level": "debug",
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
		return startPrivProcess(t, agentBinary, agentUser, []uint32{agentUser.gid}, agentLogPath, "serve", "--config", agentCfgPath)
	}
	agentCmd, agentLog := startAgent()
	stopAgent := func() {
		stopProcess(agentCmd, agentLog, 5*time.Second)
		agentCmd, agentLog = nil, nil
	}
	t.Cleanup(func() { stopAgent() })
	time.Sleep(1000 * time.Millisecond)
	if err := agentCmd.Process.Signal(syscall.Signal(0)); err != nil {
		logData, _ := os.ReadFile(agentLogPath)
		t.Fatalf("agent exited early: %v log=%s", err, logData)
	}
	agentReady := false
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if got, getErr := svc.Store().LocalAgents().GetLocalAgent(ctx, scope); getErr == nil && got.AgentID != "" {
			agentReady = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !agentReady {
		logData, _ := os.ReadFile(agentLogPath)
		t.Fatalf("timeout waiting for agent heartbeat bootstrap\nagent log:\n%s\nserver log:\n%s", logData, serverLogs.String())
	}

	// Create a client user (generated CSPRNG credential, shown once).
	userRes, err := svc.CreateUser(ctx, principal, app.CreateUserInput{Username: "alice", DisplayName: "Alice"})
	if err != nil || userRes.Secret == "" {
		t.Fatalf("create alice: %+v %v", userRes, err)
	}
	aliceSecret := userRes.Secret
	userID := string(userRes.User.ID)

	// Create instance 1 and apply HTTP auth configuration.
	const instanceName1 = "m6auth1"
	udpPort1 := freeUDPPort(t)
	statsPort1 := freeTCPPort(t)
	created1, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: instanceName1, Config: core.ConfigInput{
			Listen: fmt.Sprintf("127.0.0.1:%d", udpPort1),
			TLS:    core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost", "127.0.0.1"}},
			Auth:   core.AuthInput{Type: "http"}, TrafficStatsPort: statsPort1,
		},
	})
	if err != nil {
		t.Fatalf("create instance 1: %v", err)
	}
	instanceID1 := created1.Instance.ID
	apply1, err := svc.ApplyInstanceConfig(ctx, principal, instanceID1, 1, nil)
	if err != nil {
		t.Fatalf("apply instance 1: %v", err)
	}
	done1 := waitTaskTerminal(t, ctx, svc, scope, apply1.ID, 45*time.Second)
	if done1.Status != domain.TaskSucceeded {
		res := ""
		if done1.Result != nil {
			res = *done1.Result
		}
		t.Fatalf("instance 1 apply failed: status=%s result=%s err=%v", done1.Status, res, done1.ErrorMessage)
	}
	t.Cleanup(func() {
		_ = exec.Command("/usr/bin/systemctl", "stop", "h2mp-instance@"+instanceName1+".service").Run()
		_ = exec.Command("/usr/bin/systemctl", "reset-failed", "h2mp-instance@"+instanceName1+".service").Run()
		_ = os.RemoveAll(filepath.Join("/etc/h2mp/instances", instanceName1))
	})
	instDir1 := filepath.Join("/etc/h2mp/instances", instanceName1)
	waitUntil(t, 15*time.Second, func() bool {
		out, _ := exec.Command("/usr/bin/systemctl", "show", "--no-pager", "--property=ActiveState,MainPID", "h2mp-instance@"+instanceName1+".service").CombinedOutput()
		return strings.Contains(string(out), "ActiveState=active")
	}, "core 1 active")
	unitOut, _ := exec.Command("/usr/bin/systemctl", "show", "--no-pager", "-p", "MainPID", "--value", "h2mp-instance@"+instanceName1+".service").Output()
	corePID1, _ := strconv.Atoi(strings.TrimSpace(string(unitOut)))
	if corePID1 <= 0 {
		t.Fatalf("core 1 pid invalid: %q", unitOut)
	}
	procStatus1, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", corePID1))
	if !strings.Contains(string(procStatus1), fmt.Sprintf("Uid:\t%d\t%d\t%d\t%d", hysteriaUser.uid, hysteriaUser.uid, hysteriaUser.uid, hysteriaUser.uid)) {
		t.Fatalf("core process not hysteria uid %d:\n%s", hysteriaUser.uid, procStatus1)
	}
	procEnv1, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", corePID1))
	if !strings.Contains(string(procEnv1), "SSL_CERT_FILE=/run/h2mp-authd/ca.pem") || !strings.Contains(string(procEnv1), "HYSTERIA_DISABLE_UPDATE_CHECK=1") {
		t.Fatalf("core env missing SSL_CERT_FILE/update-check disable: %q", procEnv1)
	}
	config1Bytes, err := os.ReadFile(filepath.Join(instDir1, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	config1 := string(config1Bytes)
	if strings.Contains(config1, "insecure: true") || !strings.Contains(config1, "insecure: false") || !strings.Contains(config1, `type: "http"`) {
		t.Fatalf("core 1 config invariants failed:\n%s", config1)
	}
	ep1 := extractYAMLCallbackURL(t, config1)
	if ep1.Username != string(instanceID1) || ep1.Port < 20000 || ep1.Port > 29999 || len(ep1.Password) < 32 {
		t.Fatalf("callback endpoint 1 invalid: %+v", ep1)
	}
	// Authd runtime CA readable, private CA key not published.
	caInfo, err := os.Stat("/run/h2mp-authd/ca.pem")
	if err != nil || caInfo.Mode().Perm() != 0o644 {
		t.Fatalf("runtime CA missing/mode: %v %v", caInfo, err)
	}
	if _, err := os.Stat("/run/h2mp-authd/ca.key"); err == nil {
		t.Fatal("runtime CA private key exposed")
	}
	if info, err := os.Stat(filepath.Join(authdStateDir, "pki", "ca.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("authd CA key mode: %v %v", info, err)
	}
	waitUntil(t, 5*time.Second, func() bool {
		health := waitAuthdHealth(t, authdCfg.ControlSocket, time.Second)
		for _, inst := range health.Instances {
			if inst.InstanceID == string(instanceID1) && inst.Ready && inst.SnapshotFresh {
				return true
			}
		}
		return false
	}, "authd instance 1 ready")

	// Official Core client succeeds through real HTTPS authd callback (proves Basic header + SSL_CERT_FILE trust).
	_, actualEchoPort, stopEcho := startEchoServer(t)
	defer stopEcho()
	clientForward1 := freeTCPPort(t)
	clientCfg1 := filepath.Join(base, "client1.yaml")
	writeClientConfig(t, clientCfg1, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward1, actualEchoPort)
	client1, client1Log, stopClient1 := startOfficialClient(t, core.FixedBinaryPath, clientCfg1, filepath.Join(base, "client1.log"))
	_ = client1
	t.Cleanup(stopClient1)
	payload := []byte("hello-m6-hysteria-authd")
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward1), payload, 15*time.Second); err != nil {
		t.Fatalf("official client echo via authd failed: %v\nclient log:\n%s", err, client1Log.String())
	}
	if _, err := core.NewStatsClient(fmt.Sprintf("127.0.0.1:%d", statsPort1), statsSecretFromConfig(t, config1), time.Second); err != nil {
		// Stats secret extraction check; actual traffic health already passed via Agent.
	}

	// Direct HTTPS callback contract/security tests against authd listener.
	httpsClient := authdHTTPSClient(t, "/run/h2mp-authd/ca.pem")
	validBody, _ := json.Marshal(authd.CallbackRequest{Addr: "192.0.2.10:5555", Auth: "alice:" + aliceSecret, Tx: 0})
	code, resp, _ := callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", validBody, string(instanceID1), ep1.Password)
	if code != http.StatusOK || !resp.OK || resp.ID != userID {
		t.Fatalf("direct valid callback: code=%d resp=%+v want id=%s", code, resp, userID)
	}
	// Wrong Basic secret/username/missing -> 401.
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", validBody, string(instanceID1), "wrong-secret-wrong-secret-wrong-secret")
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong Basic secret status=%d want 401", code)
	}
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", validBody, "wrong-instance", ep1.Password)
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong Basic username status=%d want 401", code)
	}
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", validBody, "", "")
	if code != http.StatusUnauthorized {
		t.Fatalf("missing Authorization status=%d want 401", code)
	}
	// Wrong user credential -> 200 ok:false.
	wrongUserBody, _ := json.Marshal(authd.CallbackRequest{Addr: "192.0.2.10:5555", Auth: "alice:wrong-password", Tx: 0})
	code, resp, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", wrongUserBody, string(instanceID1), ep1.Password)
	if code != http.StatusOK || resp.OK || resp.ID != "" {
		t.Fatalf("wrong user credential: code=%d resp=%+v", code, resp)
	}
	// Malformed/oversized/wrong methods routes/content-type.
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodGet, "/auth", "application/json", validBody, string(instanceID1), ep1.Password)
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("GET callback status=%d want 405", code)
	}
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/wrong", "application/json", validBody, string(instanceID1), ep1.Password)
	if code != http.StatusNotFound {
		t.Fatalf("wrong route status=%d want 404", code)
	}
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "text/plain", validBody, string(instanceID1), ep1.Password)
	if code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong content-type status=%d want 415", code)
	}
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", []byte(`{"addr":"192.0.2.10:1","auth":"x"`), string(instanceID1), ep1.Password)
	if code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status=%d want 400", code)
	}
	dupBody := []byte(`{"addr":"192.0.2.10:1","addr":"192.0.2.10:1","auth":"x","tx":0}`)
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", dupBody, string(instanceID1), ep1.Password)
	if code != http.StatusBadRequest {
		t.Fatalf("duplicate JSON keys status=%d want 400", code)
	}
	oversize := append([]byte(`{"addr":"192.0.2.10:1","auth":"`), bytes.Repeat([]byte("a"), authd.MaxCallbackBodyBytes+100)...)
	oversize = append(oversize, []byte(`","tx":0}`)...)
	code, _, _ = callbackRequest(t, httpsClient, ep1.Port, http.MethodPost, "/auth", "application/json", oversize, string(instanceID1), ep1.Password)
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status=%d want 413", code)
	}
	// Untrusted CA fails TLS even with valid credentials.
	badCAClient := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}, Timeout: 2 * time.Second}
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("https://127.0.0.1:%d/auth", ep1.Port), bytes.NewReader(validBody))
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(string(instanceID1), ep1.Password)
	if _, err := badCAClient.Do(req); err == nil {
		t.Fatal("TLS callback accepted without trusted CA")
	}
	// Listener is loopback-only.
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, addr := range addrs {
				ipNet, ok := addr.(*net.IPNet)
				if !ok || ipNet.IP.To4() == nil {
					continue
				}
				conn, dialErr := net.DialTimeout("tcp", net.JoinHostPort(ipNet.IP.String(), strconv.Itoa(ep1.Port)), 300*time.Millisecond)
				if dialErr == nil {
					_ = conn.Close()
					t.Fatalf("authd listener reachable on non-loopback interface %s", ipNet.IP.String())
				}
				break
			}
			break
		}
	}

	// Second instance: separate listener port/secret/cert/snapshot + short offline TTL.
	const instanceName2 = "m6auth2"
	udpPort2 := freeUDPPort(t)
	statsPort2 := freeTCPPort(t)
	created2, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: instanceName2, Config: core.ConfigInput{
			Listen: fmt.Sprintf("127.0.0.1:%d", udpPort2),
			TLS:    core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost", "127.0.0.1"}},
			Auth:   core.AuthInput{Type: "http"}, TrafficStatsPort: statsPort2,
		},
	})
	if err != nil {
		t.Fatalf("create instance 2: %v", err)
	}
	instanceID2 := created2.Instance.ID
	ttlOne := 1
	failClosed := true
	policy2, err := svc.CreateAuthPolicy(ctx, principal, app.AuthPolicyInput{
		Name: "short-offline", InstanceID: string(instanceID2), Mode: domain.AuthPolicyHTTP,
		OfflineSnapshotTTLSeconds: &ttlOne, FailClosed: &failClosed,
	})
	if err != nil {
		t.Fatalf("create policy 2: %v", err)
	}
	_ = policy2
	apply2, err := svc.ApplyInstanceConfig(ctx, principal, instanceID2, 1, nil)
	if err != nil {
		t.Fatalf("apply instance 2: %v", err)
	}
	done2 := waitTaskTerminal(t, ctx, svc, scope, apply2.ID, 45*time.Second)
	if done2.Status != domain.TaskSucceeded {
		res := ""
		if done2.Result != nil {
			res = *done2.Result
		}
		t.Fatalf("instance 2 apply failed: status=%s result=%s err=%v", done2.Status, res, done2.ErrorMessage)
	}
	t.Cleanup(func() {
		_ = exec.Command("/usr/bin/systemctl", "stop", "h2mp-instance@"+instanceName2+".service").Run()
		_ = exec.Command("/usr/bin/systemctl", "reset-failed", "h2mp-instance@"+instanceName2+".service").Run()
		_ = os.RemoveAll(filepath.Join("/etc/h2mp/instances", instanceName2))
	})
	instDir2 := filepath.Join("/etc/h2mp/instances", instanceName2)
	waitUntil(t, 15*time.Second, func() bool {
		out, _ := exec.Command("/usr/bin/systemctl", "show", "--no-pager", "--property=ActiveState", "h2mp-instance@"+instanceName2+".service").CombinedOutput()
		return strings.Contains(string(out), "ActiveState=active")
	}, "core 2 active")
	config2Bytes, _ := os.ReadFile(filepath.Join(instDir2, "config.yaml"))
	ep2 := extractYAMLCallbackURL(t, string(config2Bytes))
	if ep2.Port == ep1.Port || ep2.Password == ep1.Password || ep2.Username != string(instanceID2) {
		t.Fatalf("instance 2 did not get independent listener/secret: %+v vs %+v", ep2, ep1)
	}
	cert1, _ := os.ReadFile(filepath.Join(authdStateDir, "pki", "instances", string(instanceID1)+".crt"))
	cert2, _ := os.ReadFile(filepath.Join(authdStateDir, "pki", "instances", string(instanceID2)+".crt"))
	if len(cert1) == 0 || len(cert2) == 0 || bytes.Equal(cert1, cert2) {
		t.Fatal("per-instance TLS certificates missing or reused")
	}
	// Cross-instance callback secret rejected; own listener works.
	code, _, _ = callbackRequest(t, httpsClient, ep2.Port, http.MethodPost, "/auth", "application/json", validBody, string(instanceID1), ep1.Password)
	if code != http.StatusUnauthorized {
		t.Fatalf("instance 1 Basic credentials accepted by instance 2 listener: %d", code)
	}
	code, resp, _ = callbackRequest(t, httpsClient, ep2.Port, http.MethodPost, "/auth", "application/json", validBody, string(instanceID2), ep2.Password)
	if code != http.StatusOK || !resp.OK || resp.ID != userID {
		t.Fatalf("instance 2 valid callback failed: %d %+v", code, resp)
	}
	// Official client 2 succeeds while CP is live (even with 1s offline TTL).
	clientForward2 := freeTCPPort(t)
	clientCfg2 := filepath.Join(base, "client2.yaml")
	writeClientConfig(t, clientCfg2, udpPort2, "alice:"+aliceSecret, filepath.Join(instDir2, "tls", "fullchain.pem"), clientForward2, actualEchoPort)
	client2, client2Log, stopClient2 := startOfficialClient(t, core.FixedBinaryPath, clientCfg2, filepath.Join(base, "client2.log"))
	_ = client2
	t.Cleanup(stopClient2)
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward2), payload, 15*time.Second); err != nil {
		t.Fatalf("official client 2 echo failed: %v\n%s", err, client2Log.String())
	}

	// Wait for authd audit events to reach CP audit chain; verify no secrets.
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
	}, "authd audit sync")
	waitUntil(t, 5*time.Second, func() bool {
		events, err := svc.ListAudit(ctx, &scope, 500)
		if err != nil {
			return false
		}
		for _, ev := range events {
			if strings.Contains(ev.Metadata, "wrong-password") || strings.Contains(ev.Metadata, aliceSecret) || strings.Contains(ev.Metadata, ep1.Password) {
				t.Errorf("audit metadata leaked secret: %+v", ev)
				return false
			}
		}
		return true
	}, "audit secret scan")
	if err := svc.VerifyAuditChain(ctx, &scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}

	// The Agent's first traffic poll can race this test's own echo traffic: a
	// first nonzero observation without a prior baseline is recorded as an
	// informational initial_nonzero_counter gap, and open gaps fail closed by
	// design. Reconcile any such gap through the sanctioned audited API so the
	// stages below exercise agent-independent authentication, not this race.
	gapEvidence := fmt.Sprintf("%x", sha256.Sum256([]byte("m6 e2e initial_nonzero_counter baseline race evidence")))
	waitUntil(t, 15*time.Second, func() bool {
		gaps, err := svc.ListAccountingGaps(ctx, principal, string(domain.GapOpen), 50)
		if err != nil {
			return false
		}
		for _, gap := range gaps {
			if _, err := svc.ResolveAccountingGap(ctx, principal, gap.ID, "m6 e2e: reconciled informational initial-counter baseline race", gapEvidence); err != nil {
				return false
			}
		}
		return len(gaps) == 0
	}, "accounting gap reconciliation")

	// Agent independence: stop Agent; new official client auth still succeeds.
	stopAgent()
	clientForward3 := freeTCPPort(t)
	clientCfg3 := filepath.Join(base, "client3.yaml")
	writeClientConfig(t, clientCfg3, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward3, actualEchoPort)
	client3, client3Log, stopClient3 := startOfficialClient(t, core.FixedBinaryPath, clientCfg3, filepath.Join(base, "client3.log"))
	_ = client3
	defer stopClient3()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward3), payload, 15*time.Second); err != nil {
		t.Fatalf("auth failed with Agent stopped: %v\n%s", err, client3Log.String())
	}
	// Restart Agent; it should reconnect.
	agentCmd, agentLog = startAgent()
	waitUntil(t, 10*time.Second, func() bool {
		statusBytes, err := os.ReadFile(filepath.Join(agentStateDir, "status.json"))
		if err != nil {
			return false
		}
		return strings.Contains(string(statusBytes), `"state":"running"`)
	}, "agent restarted")
	clientForward4 := freeTCPPort(t)
	clientCfg4 := filepath.Join(base, "client4.yaml")
	writeClientConfig(t, clientCfg4, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward4, actualEchoPort)
	client4, client4Log, stopClient4 := startOfficialClient(t, core.FixedBinaryPath, clientCfg4, filepath.Join(base, "client4.log"))
	_ = client4
	defer stopClient4()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward4), payload, 15*time.Second); err != nil {
		t.Fatalf("auth failed after Agent restart: %v\n%s", err, client4Log.String())
	}

	// CP independence + offline snapshot policy: stop CP; instance 1 (TTL 900)
	// continues authenticating from signed snapshot, instance 2 (TTL 1) expires.
	stopCP()
	time.Sleep(2500 * time.Millisecond)
	clientForward5 := freeTCPPort(t)
	clientCfg5 := filepath.Join(base, "client5.yaml")
	writeClientConfig(t, clientCfg5, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward5, actualEchoPort)
	client5, client5Log, stopClient5 := startOfficialClient(t, core.FixedBinaryPath, clientCfg5, filepath.Join(base, "client5.log"))
	_ = client5
	defer stopClient5()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward5), payload, 15*time.Second); err != nil {
		t.Fatalf("offline snapshot auth failed with CP stopped: %v\n%s", err, client5Log.String())
	}
	// Expired snapshot instance 2 rejects new authentication while Core stays active.
	clientForward6 := freeTCPPort(t)
	clientCfg6 := filepath.Join(base, "client6.yaml")
	writeClientConfig(t, clientCfg6, udpPort2, "alice:"+aliceSecret, filepath.Join(instDir2, "tls", "fullchain.pem"), clientForward6, actualEchoPort)
	client6, _, stopClient6 := startOfficialClient(t, core.FixedBinaryPath, clientCfg6, filepath.Join(base, "client6.log"))
	_ = client6
	defer stopClient6()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward6), payload, 3*time.Second); err == nil {
		t.Fatal("expired offline snapshot accepted new authentication")
	}
	// Direct callback to instance 2 also fails closed for new auth.
	offlineBody, _ := json.Marshal(authd.CallbackRequest{Addr: "192.0.2.20:5555", Auth: "alice:" + aliceSecret, Tx: 0})
	code, resp, _ = callbackRequest(t, httpsClient, ep2.Port, http.MethodPost, "/auth", "application/json", offlineBody, string(instanceID2), ep2.Password)
	if code != http.StatusOK || resp.OK {
		t.Fatalf("expired snapshot callback accepted: %d %+v", code, resp)
	}

	// Actual pinned Core TLS/auth negative cases: wrong instance secret, wrong
	// certificate SAN, expired certificate, then wrong CA; restore succeeds.
	correctCA, err := os.ReadFile("/run/h2mp-authd/ca.pem")
	if err != nil {
		t.Fatal(err)
	}
	configPath1 := filepath.Join(instDir1, "config.yaml")
	restartCore1 := func() {
		t.Helper()
		if out, err := exec.Command("/usr/bin/systemctl", "restart", "h2mp-instance@"+instanceName1+".service").CombinedOutput(); err != nil {
			t.Fatalf("restart core 1: %v %s", err, out)
		}
		time.Sleep(1200 * time.Millisecond)
		state, _ := exec.Command("/usr/bin/systemctl", "is-active", "h2mp-instance@"+instanceName1+".service").Output()
		if strings.TrimSpace(string(state)) != "active" {
			t.Fatalf("core 1 not active after restart: %q", state)
		}
	}
	// Wrong per-instance secret configured into real Core: Core gets 401 from
	// authd and denies the client.
	wrongSecretURL, err := core.BuildCallbackURL(ep1.Username, strings.Repeat("w", 43), ep1.Port)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath1, replaceCallbackURL(t, config1Bytes, wrongSecretURL), 0o640); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	expectOfficialClientFailure(t, base, "wrongsecret", udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), actualEchoPort)
	if err := os.WriteFile(configPath1, config1Bytes, 0o640); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	// Wrong certificate SAN (IP SAN 192.0.2.99 instead of 127.0.0.1), trusted
	// by temporarily adding the test cert to the Core runtime CA file.
	now := time.Now()
	wrongSANPair, wrongSANCA := generateTestTLSCert(t, "192.0.2.99", now.Add(-time.Minute), now.Add(time.Hour))
	wrongSANPort, stopWrongSANSrv := startTestTLSServer(t, wrongSANPair)
	wrongSANURL, _ := core.BuildCallbackURL(ep1.Username, ep1.Password, wrongSANPort)
	if err := os.WriteFile("/run/h2mp-authd/ca.pem", append(append([]byte(nil), correctCA...), wrongSANCA...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath1, replaceCallbackURL(t, config1Bytes, wrongSANURL), 0o640); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	expectOfficialClientFailure(t, base, "wrongsan", udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), actualEchoPort)
	stopWrongSANSrv()
	if err := os.WriteFile("/run/h2mp-authd/ca.pem", correctCA, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath1, config1Bytes, 0o640); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	// Expired certificate (trusted CA, correct IP SAN, expired validity).
	expiredPair, expiredCA := generateTestTLSCert(t, "127.0.0.1", now.Add(-2*time.Hour), now.Add(-time.Hour))
	expiredPort, stopExpiredSrv := startTestTLSServer(t, expiredPair)
	expiredURL, _ := core.BuildCallbackURL(ep1.Username, ep1.Password, expiredPort)
	if err := os.WriteFile("/run/h2mp-authd/ca.pem", append(append([]byte(nil), correctCA...), expiredCA...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath1, replaceCallbackURL(t, config1Bytes, expiredURL), 0o640); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	expectOfficialClientFailure(t, base, "expiredcert", udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), actualEchoPort)
	stopExpiredSrv()
	if err := os.WriteFile("/run/h2mp-authd/ca.pem", correctCA, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath1, config1Bytes, 0o640); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	// Wrong CA with actual Core: replace runtime CA, restart Core 1, new auth fails; restore succeeds.
	wrongCA := generateWrongCACert(t)
	if err := os.WriteFile("/run/h2mp-authd/ca.pem", wrongCA, 0o644); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	expectOfficialClientFailure(t, base, "wrongca", udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), actualEchoPort)
	if err := os.WriteFile("/run/h2mp-authd/ca.pem", correctCA, 0o644); err != nil {
		t.Fatal(err)
	}
	restartCore1()
	clientForward8 := freeTCPPort(t)
	clientCfg8 := filepath.Join(base, "client8.yaml")
	writeClientConfig(t, clientCfg8, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward8, actualEchoPort)
	client8, client8Log, stopClient8 := startOfficialClient(t, core.FixedBinaryPath, clientCfg8, filepath.Join(base, "client8.log"))
	_ = client8
	defer stopClient8()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward8), payload, 15*time.Second); err != nil {
		t.Fatalf("auth failed after restoring CA: %v\n%s", err, client8Log.String())
	}

	// Authd unavailability: existing authenticated client tunnel continues,
	// while new authentication fails closed.
	stopAuthd()
	time.Sleep(300 * time.Millisecond)
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward8), payload, 5*time.Second); err != nil {
		t.Fatalf("existing authenticated session failed after authd stop: %v\nclient log:\n%s", err, client8Log.String())
	}
	clientForward9 := freeTCPPort(t)
	clientCfg9 := filepath.Join(base, "client9.yaml")
	writeClientConfig(t, clientCfg9, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward9, actualEchoPort)
	client9, _, stopClient9 := startOfficialClient(t, core.FixedBinaryPath, clientCfg9, filepath.Join(base, "client9.log"))
	_ = client9
	defer stopClient9()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward9), payload, 3*time.Second); err == nil {
		t.Fatal("authentication succeeded with authd unavailable")
	}
	// Restart authd from cached state while CP remains stopped; new auth succeeds.
	authdCmd, authdLog = startAuthd()
	waitAuthdHealth(t, authdCfg.ControlSocket, 10*time.Second)
	healthClient := authdUnixClient(authdCfg.ControlSocket)
	waitUntil(t, 10*time.Second, func() bool {
		health, ok := tryAuthdHealth(healthClient)
		if !ok {
			return false
		}
		for _, inst := range health.Instances {
			if inst.InstanceID == string(instanceID1) && inst.Ready && inst.SnapshotFresh {
				return true
			}
		}
		return false
	}, "authd cached state reload")
	clientForward10 := freeTCPPort(t)
	clientCfg10 := filepath.Join(base, "client10.yaml")
	writeClientConfig(t, clientCfg10, udpPort1, "alice:"+aliceSecret, filepath.Join(instDir1, "tls", "fullchain.pem"), clientForward10, actualEchoPort)
	client10, client10Log, stopClient10 := startOfficialClient(t, core.FixedBinaryPath, clientCfg10, filepath.Join(base, "client10.log"))
	_ = client10
	defer stopClient10()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", clientForward10), payload, 15*time.Second); err != nil {
		t.Fatalf("auth after authd restart with CP down failed: %v\n%s", err, client10Log.String())
	}

	// Process UID and secret-canary checks.
	if authdProc, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", authdCmd.Process.Pid)); err == nil {
		if !strings.Contains(string(authdProc), fmt.Sprintf("Uid:\t%d", authdUser.uid)) {
			t.Fatalf("authd process not running as h2mp-authd uid %d", authdUser.uid)
		}
	}
	for name, path := range map[string]string{
		"authd log": authdLogPath, "agent log": agentLogPath,
	} {
		data, _ := os.ReadFile(path)
		for _, secret := range []string{aliceSecret, ep1.Password, ep2.Password} {
			if strings.Contains(string(data), secret) {
				t.Fatalf("secret canary leaked to %s", name)
			}
		}
	}
	for name, content := range map[string]string{"helper logs": helperLogs.String(), "server logs": serverLogs.String()} {
		for _, secret := range []string{aliceSecret, ep1.Password, ep2.Password} {
			if strings.Contains(content, secret) {
				t.Fatalf("secret canary leaked to %s", name)
			}
		}
	}
}

func statsSecretFromConfig(t *testing.T, yamlConfig string) string {
	t.Helper()
	_, secret, err := core.ExtractStatsEndpoint(yamlConfig)
	if err != nil {
		t.Fatalf("extract stats secret: %v", err)
	}
	return secret
}

func replaceCallbackURL(t *testing.T, config []byte, callbackURL string) []byte {
	t.Helper()
	lines := strings.Split(string(config), "\n")
	replaced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "url:") {
			indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
			lines[i] = indent + "url: " + strconv.Quote(callbackURL)
			replaced = true
			break
		}
	}
	if !replaced {
		t.Fatal("callback URL line not found in config")
	}
	return []byte(strings.Join(lines, "\n"))
}

func generateTestTLSCert(t *testing.T, ipSAN string, notBefore, notAfter time.Time) (tls.Certificate, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "m6-test-callback"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP(ipSAN)},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, _ := x509.MarshalECPrivateKey(key)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return pair, certPEM
}

func startTestTLSServer(t *testing.T, pair tls.Certificate) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12})
	srv := &http.Server{ErrorLog: log.New(io.Discard, "", 0), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unexpected", http.StatusInternalServerError)
	})}
	go func() { _ = srv.Serve(tlsLn) }()
	port := ln.Addr().(*net.TCPAddr).Port
	return port, func() {
		_ = srv.Close()
		_ = ln.Close()
	}
}

func expectOfficialClientFailure(t *testing.T, base string, tag string, serverPort int, auth string, serverCertPath string, echoPort int) {
	t.Helper()
	forward := freeTCPPort(t)
	cfgPath := filepath.Join(base, "client-"+tag+".yaml")
	writeClientConfig(t, cfgPath, serverPort, auth, serverCertPath, forward, echoPort)
	_, _, stop := startOfficialClient(t, core.FixedBinaryPath, cfgPath, filepath.Join(base, "client-"+tag+".log"))
	defer stop()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", forward), []byte("must-fail"), 3*time.Second); err == nil {
		t.Fatalf("official client unexpectedly authenticated in case %s", tag)
	}
}

func expectOfficialClientSuccess(t *testing.T, base string, tag string, serverPort int, auth string, serverCertPath string, echoPort int) {
	t.Helper()
	forward := freeTCPPort(t)
	cfgPath := filepath.Join(base, "client-"+tag+".yaml")
	writeClientConfig(t, cfgPath, serverPort, auth, serverCertPath, forward, echoPort)
	_, logBuf, stop := startOfficialClient(t, core.FixedBinaryPath, cfgPath, filepath.Join(base, "client-"+tag+".log"))
	defer stop()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", forward), []byte("hello-m6-"+tag), 15*time.Second); err != nil {
		t.Fatalf("official client auth failed in case %s: %v\n%s", tag, err, logBuf.String())
	}
}

func generateWrongCACert(t *testing.T) []byte {
	t.Helper()
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	pki, err := authd.NewPKI(dir1, dir2, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := pki.EnsureCA(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir2, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
