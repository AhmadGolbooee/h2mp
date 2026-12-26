//go:build linux

package helper_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

// TestM14RealCoreTelemetryLimitsAndLiveMonitoring runs the pinned official
// Hysteria Core binary on loopback (non-root, opt-in via H2MP_CORE_INTEGRATION=1)
// and verifies:
//   - real Core HTTPS auth callback -> CP atomic per-subscription connection slot
//   - real Core /online + /traffic -> Agent WAL -> CP monitoring/accounting
//   - multi-device denial while limit=1, release on disconnect, reconnect success
//   - Core restart clears stale slots and reconnect works
func TestM14RealCoreTelemetryLimitsAndLiveMonitoring(t *testing.T) {
	if os.Getenv("H2MP_CORE_INTEGRATION") != "1" {
		t.Skip("H2MP_CORE_INTEGRATION not set; real pinned Core integration is opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	coreBin := os.Getenv("H2MP_CORE_INTEGRATION_BIN")
	if coreBin == "" {
		coreBin = os.Getenv("H2MP_M5_CORE_BIN")
	}
	if coreBin == "" {
		coreBin = filepath.Join("..", "..", "dist", "hysteria-linux-amd64")
	}
	if info, err := os.Stat(coreBin); err != nil || info.IsDir() {
		t.Skipf("pinned core binary unavailable at %s: %v", coreBin, err)
	}
	// Only the exact pinned Core build is accepted.
	verified, err := helperVerifyPinnedCore(coreBin)
	if err != nil || !verified {
		t.Fatalf("core binary is not the pinned v2.14.1 build: %v", err)
	}

	base := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(base, "cp.db"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	cfg.AccountingPollInterval = time.Second
	cfg.AccountingOnlineFresh = 15 * time.Second
	cfg.ConnectionReservationTTL = 20 * time.Second
	svc, err := app.New(app.Options{Store: db, MasterKey: master, Config: cfg, Version: "core-int"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "core-int"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, "Core-Integration-Pass-2026!"); err != nil {
		t.Fatal(err)
	}
	login, err = svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: "Core-Integration-Pass-2026!", ClientIP: "127.0.0.1", UserAgent: "core-int"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err = svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	agentRow, err := svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "1.0.0-core-int", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatal(err)
	}
	instView, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: "coreint",
		Config: core.ConfigInput{
			Listen: ":24443", TLS: core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29123,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	instanceID := instView.Instance.ID
	userRes, err := svc.CreateUser(ctx, principal, app.CreateUserInput{Username: "coreuser", DisplayName: "Core User"})
	if err != nil {
		t.Fatal(err)
	}
	limit := 1
	subRes, err := svc.CreateSubscription(ctx, principal, app.CreateSubscriptionInput{
		UserID: string(userRes.User.ID), MaxConcurrentConnections: &limit,
	})
	if err != nil {
		t.Fatal(err)
	}
	subscriptionID := subRes.Subscription.ID

	now := time.Now().UTC()
	// Callback HTTPS server standing in for authd's loopback HTTPS listener;
	// every callback is decided through the real CP transaction/reservation path.
	callbackCert, callbackCA := generateTestTLSCert(t, "127.0.0.1", now.Add(-time.Hour), now.Add(24*time.Hour))
	caPath := filepath.Join(base, "callback-ca.pem")
	if err := os.WriteFile(caPath, callbackCA, 0o600); err != nil {
		t.Fatal(err)
	}
	cbLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	callbackPort := cbLn.Addr().(*net.TCPAddr).Port
	callbackSecret, err := authd.GenerateCallbackSecret()
	if err != nil {
		t.Fatal(err)
	}
	var allowedCalls, deniedCalls, decisionSeq atomic.Int64
	var denyMu sync.Mutex
	denyReasons := map[string]int{}
	cbHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/auth" {
			http.NotFound(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != string(instanceID) || pass != callbackSecret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		data, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		var req authd.CallbackRequest
		if err := json.Unmarshal(data, &req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		decisionID := fmt.Sprintf("core-int-%d", decisionSeq.Add(1))
		resp, err := svc.DecideClientAuthWithDecision(r.Context(), string(instanceID), req.Addr, req.Auth, req.Tx, decisionID)
		if err != nil {
			http.Error(w, "decision error", http.StatusServiceUnavailable)
			return
		}
		out := authd.CallbackResponse{OK: resp.Allow, ID: ""}
		if resp.Allow {
			out.ID = resp.ID
			allowedCalls.Add(1)
		} else {
			deniedCalls.Add(1)
			denyMu.Lock()
			denyReasons[resp.Reason]++
			denyMu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	cbSrv := &http.Server{Handler: cbHandler}
	go func() {
		_ = cbSrv.Serve(tls.NewListener(cbLn, &tls.Config{Certificates: []tls.Certificate{callbackCert}, MinVersion: tls.VersionTLS12}))
	}()
	defer func() { _ = cbSrv.Close(); _ = cbLn.Close() }()

	// Real Core server config rendered by the platform renderer with temp TLS
	// paths substituted (non-root test).
	udpPort := freeUDPPort(t)
	statsPort := freeTCPPort(t)
	serverMaterial, err := core.GenerateSelfSigned([]string{"localhost"}, now)
	if err != nil {
		t.Fatal(err)
	}
	coreCertPath := filepath.Join(base, "core-cert.pem")
	coreKeyPath := filepath.Join(base, "core-key.pem")
	if err := os.WriteFile(coreCertPath, []byte(serverMaterial.CertPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(coreKeyPath, []byte(serverMaterial.KeyPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	callbackURL, err := core.BuildCallbackURL(string(instanceID), callbackSecret, callbackPort)
	if err != nil {
		t.Fatal(err)
	}
	coreInput := core.ConfigInput{
		Listen:           fmt.Sprintf("127.0.0.1:%d", udpPort),
		TLS:              core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost"}},
		Auth:             core.AuthInput{Type: "http", HTTP: &core.AuthHTTPInput{URL: callbackURL, Insecure: false}},
		TrafficStatsPort: statsPort,
	}
	doc, err := core.GenerateConfigDocumentWithOptions(coreInput, "coreint", now, "", &serverMaterial)
	if err != nil {
		t.Fatal(err)
	}
	coreYAML := strings.ReplaceAll(doc.ConfigYAML, "/etc/h2mp/instances/coreint/tls/fullchain.pem", coreCertPath)
	coreYAML = strings.ReplaceAll(coreYAML, "/etc/h2mp/instances/coreint/tls/privkey.pem", coreKeyPath)
	coreConfigPath := filepath.Join(base, "core-config.yaml")
	if err := os.WriteFile(coreConfigPath, []byte(coreYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	statsSecret := statsSecretFromConfig(t, coreYAML)
	statsClient, err := core.NewStatsClient(fmt.Sprintf("127.0.0.1:%d", statsPort), statsSecret, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	var coreMu sync.Mutex
	var coreCmd *exec.Cmd
	var coreLog bytes.Buffer
	startCore := func() {
		t.Helper()
		cmd := exec.Command(coreBin, "--disable-update-check", "server", "--config", coreConfigPath)
		cmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1", "SSL_CERT_FILE="+caPath)
		cmd.Stdout = &coreLog
		cmd.Stderr = &coreLog
		if err := cmd.Start(); err != nil {
			t.Fatalf("start core: %v", err)
		}
		coreMu.Lock()
		coreCmd = cmd
		coreMu.Unlock()
		waitUntil(t, 15*time.Second, func() bool {
			_, err := statsClient.Online(ctx)
			return err == nil
		}, "real Core stats endpoint")
	}
	stopCore := func() {
		coreMu.Lock()
		cmd := coreCmd
		coreCmd = nil
		coreMu.Unlock()
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}
	defer stopCore()
	startCore()

	// Mirror the Agent accounting/WAL pipeline against the real Core stats API.
	wal, err := agent.OpenAccountingWAL(filepath.Join(base, "agent-state"), 0, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Establish the target baseline before any client traffic so the first
	// nonzero real Core counter is charged as a delta (not an initial baseline).
	baselineAt := time.Now().UTC()
	if _, _, err := wal.ApplyObservation(string(instanceID), map[string]core.TrafficEntry{}, map[string]int64{}, baselineAt, baselineAt); err != nil {
		t.Fatal(err)
	}
	obsCtx, stopObs := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-obsCtx.Done():
				return
			case <-ticker.C:
			}
			online, onlineErr := statsClient.Online(obsCtx)
			traffic, trafficErr := statsClient.Traffic(obsCtx)
			if trafficErr != nil {
				continue
			}
			if onlineErr == nil {
				for id := range online {
					if _, ok := traffic[id]; !ok {
						traffic[id] = core.TrafficEntry{}
					}
				}
			} else {
				online = nil
			}
			at := time.Now().UTC()
			if _, _, err := wal.ApplyObservation(string(instanceID), traffic, online, at, at); err != nil {
				continue
			}
			batch := wal.UploadBatch(agentproto.MaxUsageEvents, agentproto.MaxUsageGaps)
			if len(batch.Events) == 0 && len(batch.Gaps) == 0 && len(batch.Online) == 0 {
				continue
			}
			resp, err := svc.IngestUsageBatch(obsCtx, scope, agentRow, batch)
			if err == nil {
				_ = wal.ApplyUploadAck(resp, time.Now().UTC())
			}
		}
	}()
	defer stopObs()

	_, echoPort, stopEcho := startEchoServer(t)
	defer stopEcho()
	startClient := func(tag string) (int, func(), *bytes.Buffer) {
		forward := freeTCPPort(t)
		clientCfg := filepath.Join(base, "client-"+tag+".yaml")
		writeClientConfig(t, clientCfg, udpPort, "coreuser:"+userRes.Secret, coreCertPath, forward, echoPort)
		var logBuf bytes.Buffer
		cmd := exec.Command(coreBin, "--disable-update-check", "client", "-c", clientCfg)
		cmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
		cmd.Stdout = &logBuf
		cmd.Stderr = &logBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start client %s: %v", tag, err)
		}
		stop := func() {
			if cmd.Process == nil {
				return
			}
			_ = cmd.Process.Signal(syscall.SIGTERM)
			done := make(chan struct{})
			go func() { _, _ = cmd.Process.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
			cmd.Process = nil
		}
		return forward, stop, &logBuf
	}
	activeSlots := func() int {
		rows, err := db.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
			SubscriptionID: &subscriptionID, Statuses: []string{domain.ConnectionReservationActive}, Limit: 100,
		})
		if err != nil {
			return -1
		}
		return len(rows)
	}

	// First real Hysteria client authenticates through real Core -> callback ->
	// CP slot reservation, then transfers real traffic.
	forward1, stop1, log1 := startClient("1")
	defer stop1()
	payload := []byte("hello-core-telemetry-limits")
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", forward1), payload, 15*time.Second); err != nil {
		t.Fatalf("client1 echo failed: %v\nclient log:\n%s\ncore log:\n%s", err, log1.String(), tailString(coreLog.String(), 2000))
	}
	waitUntil(t, 10*time.Second, func() bool {
		live, err := svc.GetMonitoringLive(ctx, principal)
		return err == nil && live.ConnectedUsers == 1 && live.ActiveSessions == 1 && activeSlots() == 1
	}, "live monitoring shows real Core connection and active reservation")
	waitUntil(t, 10*time.Second, func() bool {
		live, err := svc.GetMonitoringLive(ctx, principal)
		return err == nil && live.TxBytesWindow+live.RxBytesWindow > 0
	}, "real Core traffic ingested into live monitoring window")

	// Second client (another device) must be denied by the shared limit=1 slot.
	forward2, stop2, _ := startClient("2")
	defer stop2()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", forward2), payload, 3*time.Second); err == nil {
		t.Fatal("second real Core client unexpectedly authenticated past limit=1")
	}
	waitUntil(t, 5*time.Second, func() bool { return deniedCalls.Load() >= 1 }, "limit rejection callback")
	denyMu.Lock()
	reachedReason := denyReasons[authd.ReasonConnectionLimitReached]
	denyMu.Unlock()
	if reachedReason == 0 {
		t.Fatalf("denial was not due to connection limit: %+v", denyReasons)
	}
	if activeSlots() != 1 {
		t.Fatalf("active slots=%d want 1", activeSlots())
	}

	// Disconnect release: stopping client1 drops real Core /online to zero,
	// Agent observation releases the slot, and a reconnect on client3 succeeds.
	stop1()
	waitUntil(t, 15*time.Second, func() bool { return activeSlots() == 0 }, "slot release after disconnect")
	stop2()
	forward3, stop3, log3 := startClient("3")
	defer stop3()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", forward3), payload, 15*time.Second); err != nil {
		t.Fatalf("client3 reconnect failed after release: %v\nclient log:\n%s", err, log3.String())
	}
	waitUntil(t, 10*time.Second, func() bool { return activeSlots() == 1 }, "active slot after reconnect")

	// Real Core restart clears the existing connection; stale slot is released
	// through authoritative /online zero evidence and reconnect succeeds.
	stop3()
	stopCore()
	startCore()
	waitUntil(t, 15*time.Second, func() bool { return activeSlots() == 0 }, "slot release after Core restart")
	forward4, stop4, log4 := startClient("4")
	defer stop4()
	if err := echoOnce(fmt.Sprintf("127.0.0.1:%d", forward4), payload, 15*time.Second); err != nil {
		t.Fatalf("client4 after Core restart failed: %v\nclient log:\n%s\ncore log:\n%s", err, log4.String(), tailString(coreLog.String(), 2000))
	}
	waitUntil(t, 10*time.Second, func() bool {
		live, err := svc.GetMonitoringLive(ctx, principal)
		return err == nil && live.ActiveSessions == 1 && activeSlots() == 1
	}, "active session after Core restart reconnect")

	// Accepted traffic persisted through real WAL -> CP usage events/buckets.
	waitUntil(t, 10*time.Second, func() bool {
		totals, err := db.Usage().Totals(ctx, scope, userRes.User.ID)
		return err == nil && totals.EventTx+totals.EventRx > 0
	}, "real Core traffic accepted into CP usage ledger")
	live, err := svc.GetMonitoringLive(ctx, principal)
	if err != nil || len(live.Interfaces) != 1 || len(live.Interfaces[0].History) == 0 {
		t.Fatalf("live history missing after real Core traffic: %+v err=%v", live, err)
	}
	if allowedCalls.Load() < 3 {
		t.Fatalf("expected at least 3 real Core auth callbacks, got %d", allowedCalls.Load())
	}
}

// helperVerifyPinnedCore reuses helper.InstallCore verification semantics
// without writing to a fixed root path.
func helperVerifyPinnedCore(binPath string) (bool, error) {
	raw, err := os.ReadFile(binPath)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]) == core.ExpectedSHA256LinuxAMD64, nil
}
