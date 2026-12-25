package agentremote_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/agentremote"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type m12Env struct {
	t         *testing.T
	ctx       context.Context
	svc       *app.Service
	st        *sqlite.Store
	principal *app.Principal
	scope     domain.TenantScope
	clock     *testutil.FixedClock
	gateway   *agentremote.Gateway
	server    *httptest.Server
	caPEM     []byte
}

func newM12Env(t *testing.T) *m12Env {
	t.Helper()
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Now().UTC().Truncate(time.Second))
	dir := t.TempDir()
	st, err := sqlite.Open(ctx, filepath.Join(dir, "m12.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.UpdateDir = filepath.Join(dir, "updates")
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "m12-test"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, "M12-Test-Passphrase-2026!")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = svc.AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := agentremote.LoadOrCreateCA(filepath.Join(dir, "agent-ca"))
	if err != nil {
		t.Fatal(err)
	}
	gw, err := agentremote.NewGateway(agentremote.Config{
		Store: st, Engine: svc.Ops(), Clock: clock, CA: ca, HashToken: svc.HashEnrollmentToken,
		DesiredState: svc, AccountingTargets: svc, Usage: svc, AuthdState: svc,
		BackupKeys: svc, UpdateArtifacts: svc,
		CertificateTTL: 24 * time.Hour, RotationOverlap: time.Hour, HeartbeatInterval: 15,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(gw)
	srv.TLS = &tls.Config{ClientAuth: tls.RequestClientCert, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	cert := srv.Certificate()
	if cert == nil {
		t.Fatal("httptest TLS certificate missing")
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	t.Cleanup(func() { _ = st.Close() })
	return &m12Env{
		t: t, ctx: ctx, svc: svc, st: st, principal: principal, scope: scope, clock: clock,
		gateway: gw, server: srv, caPEM: caPEM,
	}
}

func (e *m12Env) createRemote(name string) domain.ID {
	e.t.Helper()
	view, err := e.svc.CreateRemoteServer(e.ctx, e.principal, app.CreateRemoteServerInput{Name: name})
	if err != nil {
		e.t.Fatal(err)
	}
	id, err := domain.ParseID(view.ServerID)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *m12Env) token(serverID domain.ID) string {
	e.t.Helper()
	tok, err := e.svc.CreateEnrollmentToken(e.ctx, e.principal, serverID, time.Minute)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok.Token
}

func (e *m12Env) remoteConfig(token string, dir string) agent.Config {
	e.t.Helper()
	caPath := filepath.Join(dir, "cp-ca.pem")
	if err := os.WriteFile(caPath, e.caPEM, 0o600); err != nil {
		e.t.Fatal(err)
	}
	tokenPath := filepath.Join(dir, "enroll.token")
	if err := os.WriteFile(tokenPath, []byte(token), 0o600); err != nil {
		e.t.Fatal(err)
	}
	cfg := agent.Config{
		Mode: "remote", ControlPlaneURL: e.server.URL,
		TLSCAFile: caPath, TLSCertFile: filepath.Join(dir, "agent.crt"), TLSKeyFile: filepath.Join(dir, "agent.key"),
		EnrollmentTokenFile: tokenPath, HelperSocket: filepath.Join(dir, "helper.sock"), StateDir: filepath.Join(dir, "state"),
		RequestTimeoutSeconds: 5, HelperTimeoutSeconds: 5, HeartbeatIntervalSeconds: 15,
		PollWaitSeconds: 0, MaxBackoffSeconds: 10, LogLevel: "info",
	}
	if err := cfg.Validate(); err != nil {
		e.t.Fatalf("remote config invalid: %v", err)
	}
	return cfg
}

func (e *m12Env) enroll(cfg agent.Config) (*agent.RemoteHTTPClient, agentproto.HeartbeatResponse) {
	e.t.Helper()
	if _, err := agent.EnrollRemote(e.ctx, cfg); err != nil {
		e.t.Fatalf("enroll: %v", err)
	}
	client, err := agent.NewRemoteHTTPClient(cfg, 5*time.Second, e.clock, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = client.Close() })
	hb, err := client.Heartbeat(e.ctx, "", agentproto.HeartbeatRequest{
		Sequence: 1, AgentVersion: "m12-test", ProtocolVersion: agentproto.ProtocolVersion, Capabilities: ops.Capabilities(),
	})
	if err != nil {
		e.t.Fatalf("heartbeat: %v", err)
	}
	return client, hb
}

func (e *m12Env) enqueue(serverID domain.ID, message string) domain.OperationTask {
	e.t.Helper()
	task, err := e.svc.Ops().Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestEcho, TargetType: "server", TargetID: string(serverID), ServerID: &serverID,
		Parameters: `{"message":"` + message + `"}`,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return task
}

func TestRemoteEnrollmentTwoAgentIsolationRotationRevocationAndDesiredState(t *testing.T) {
	e := newM12Env(t)
	serverA := e.createRemote("node-a")
	serverB := e.createRemote("node-b")
	tokenA := e.token(serverA)
	cfgA := e.remoteConfig(tokenA, t.TempDir())
	cfgB := e.remoteConfig(e.token(serverB), t.TempDir())
	clientA, hbA := e.enroll(cfgA)
	clientB, hbB := e.enroll(cfgB)
	if hbA.AgentID == hbB.AgentID || hbA.ServerID == hbB.ServerID {
		t.Fatalf("agents share identity: A=%+v B=%+v", hbA, hbB)
	}

	// Per-server task routing and cross-agent isolation.
	taskA := e.enqueue(serverA, "for-a")
	pollA, err := clientA.Poll(e.ctx, hbA.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 4})
	if err != nil || len(pollA.Assignments) != 1 || pollA.Assignments[0].TaskID != string(taskA.ID) {
		t.Fatalf("A poll: %+v err=%v want task %s", pollA, err, taskA.ID)
	}
	pollB, err := clientB.Poll(e.ctx, hbB.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 4})
	if err != nil || len(pollB.Assignments) != 0 {
		t.Fatalf("B must not receive A's task: %+v err=%v", pollB, err)
	}
	assignment := pollA.Assignments[0]
	if _, err := clientA.Ack(e.ctx, hbA.AgentID, string(taskA.ID), agentproto.AckRequest{Attempt: assignment.Attempt, LeaseID: assignment.LeaseID}); err != nil {
		t.Fatal(err)
	}
	result := agentproto.ResultRequest{Attempt: assignment.Attempt, LeaseID: assignment.LeaseID, Success: true, Result: []byte(`{"echo":"for-a"}`)}
	if _, err := clientA.Result(e.ctx, hbA.AgentID, string(taskA.ID), result); err != nil {
		t.Fatal(err)
	}
	dup, err := clientA.Result(e.ctx, hbA.AgentID, string(taskA.ID), result)
	if err != nil || !dup.Stored {
		t.Fatalf("duplicate result: %+v err=%v", dup, err)
	}
	stored, err := e.svc.Ops().Get(e.ctx, e.scope, taskA.ID)
	if err != nil || stored.Status != domain.TaskSucceeded {
		t.Fatalf("task A status: %+v err=%v", stored, err)
	}

	// A remote instance remains visible only to its own Agent's desired-state.
	instance, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: "edge", ServerID: stringPtr(string(serverA)),
		Config: core.ConfigInput{Listen: "127.0.0.1:24443", TrafficStatsPort: 29001, Auth: core.AuthInput{Type: "password", Password: "0123456789abcdef0123456789abcdef"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := clientA.DesiredState(e.ctx, hbA.AgentID, string(instance.Instance.ID), 1); err != nil || got.InstanceID != string(instance.Instance.ID) {
		t.Fatalf("A desired state: %+v err=%v", got, err)
	}
	if _, err := clientB.DesiredState(e.ctx, hbB.AgentID, string(instance.Instance.ID), 1); err == nil {
		t.Fatal("cross-server desired-state access was allowed")
	}

	// Agent credential rotation keeps an overlap certificate and the new cert works.
	keyPEM, csrPEM, err := agentremote.GenerateKeyAndCSR()
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := clientA.RotateCredential(e.ctx, hbA.AgentID, agentproto.RotateCredentialRequest{
		CSR: string(csrPEM), Nonce: "m12-rotation-nonce-0123456789", Timestamp: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if rotated.CertificatePEM == "" || rotated.OverlapUntil.IsZero() {
		t.Fatalf("rotation response incomplete: %+v", rotated)
	}
	rotatedKey := filepath.Join(t.TempDir(), "rotated.key")
	rotatedCert := filepath.Join(t.TempDir(), "rotated.crt")
	if err := os.WriteFile(rotatedKey, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rotatedCert, []byte(rotated.CertificatePEM), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgRotated := cfgA
	cfgRotated.TLSKeyFile = rotatedKey
	cfgRotated.TLSCertFile = rotatedCert
	rotatedClient, err := agent.NewRemoteHTTPClient(cfgRotated, 5*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rotatedClient.Close()
	if _, err := rotatedClient.Heartbeat(e.ctx, hbA.AgentID, agentproto.HeartbeatRequest{Sequence: 2, AgentVersion: "m12-test", ProtocolVersion: agentproto.ProtocolVersion}); err != nil {
		t.Fatalf("rotated certificate failed: %v", err)
	}

	// Revocation is immediate for both the current and overlap certificate.
	if _, err := e.svc.RevokeServerAgent(e.ctx, e.principal, serverA, "test_revoke"); err != nil {
		t.Fatal(err)
	}
	_, err = clientA.Heartbeat(e.ctx, hbA.AgentID, agentproto.HeartbeatRequest{Sequence: 3, AgentVersion: "m12-test", ProtocolVersion: agentproto.ProtocolVersion})
	var apiErr *agent.APIError
	if !errors.As(err, &apiErr) || (apiErr.Code != agentproto.ProblemServerRevoked && apiErr.Code != agentproto.ProblemCertRevoked) {
		t.Fatalf("revoked agent heartbeat error=%v", err)
	}

	// Enrollment tokens are single use even if the original token string is replayed.
	replayDir := t.TempDir()
	replayCfg := e.remoteConfig(tokenA, replayDir)
	if _, err := agent.EnrollRemote(e.ctx, replayCfg); err == nil {
		t.Fatal("reused enrollment token was accepted")
	} else if !errors.As(err, &apiErr) || apiErr.Code != agentproto.ProblemInvalidEnrollment {
		t.Fatalf("reused enrollment token error=%v", err)
	}
	// serverB already has an Agent, so token issuance itself is rejected as a
	// duplicate enrollment invariant; no plaintext token is persisted.
	if _, err := e.svc.CreateEnrollmentToken(e.ctx, e.principal, serverB, time.Minute); err == nil {
		t.Fatal("duplicate enrollment token was issued for an enrolled server")
	}
}

func TestRemoteExpiredEnrollmentTokenAndInFlightRevocation(t *testing.T) {
	e := newM12Env(t)
	// Expired one-time token is rejected without consuming/creating state.
	serverExpired := e.createRemote("expired-node")
	token := "expired-token-0123456789abcdef0123456789abcdef"
	hash := e.svc.HashEnrollmentToken(token)
	id, err := e.svc.IDs().NewID()
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	cred := domain.ServerCredential{
		ID: id, TenantID: e.scope.TenantID, ServerID: serverExpired, Kind: domain.ServerCredentialEnrollment,
		TokenHash: &hash, ExpiresAt: &past, CreatedAt: past,
	}
	if err := e.st.AgentCredentials().CreateEnrollmentToken(e.ctx, e.scope, cred); err != nil {
		t.Fatal(err)
	}
	cfgExpired := e.remoteConfig(token, t.TempDir())
	if _, err := agent.EnrollRemote(e.ctx, cfgExpired); err == nil {
		t.Fatal("expired enrollment token was accepted")
	} else {
		var apiErr *agent.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != agentproto.ProblemInvalidEnrollment {
			t.Fatalf("expired token error=%v", err)
		}
	}

	// Revocation wins over an in-flight long poll; the Agent must not receive
	// assignments after the node is revoked.
	serverA := e.createRemote("revoke-inflight")
	clientA, hbA := e.enroll(e.remoteConfig(e.token(serverA), t.TempDir()))
	done := make(chan error, 1)
	go func() {
		_, err := clientA.Poll(e.ctx, hbA.AgentID, agentproto.PollRequest{WaitSeconds: 1, MaxItems: 1})
		done <- err
	}()
	// Deterministic synchronization: wait until the gateway has actually
	// admitted the poll (acquirePoll bumps the per-Agent active count) so the
	// revocation is guaranteed to race the in-flight long-poll, not the
	// request start. A fixed sleep here let the poll finish before revocation
	// under full-suite race load; ActivePollCount is the exported in-flight
	// signal for exactly this purpose. The deadline below is a test liveness
	// bound only; it does not change any production timeout.
	activeDeadline := time.Now().Add(10 * time.Second)
	for e.gateway.ActivePollCount(hbA.AgentID) == 0 {
		if time.Now().After(activeDeadline) {
			t.Fatalf("in-flight poll never became active: active=%d", e.gateway.ActivePollCount(hbA.AgentID))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := e.svc.RevokeServerAgent(e.ctx, e.principal, serverA, "revoke_inflight"); err != nil {
		t.Fatal(err)
	}
	pollErr := <-done
	var apiErr *agent.APIError
	if !errors.As(pollErr, &apiErr) || (apiErr.Code != agentproto.ProblemServerRevoked && apiErr.Code != agentproto.ProblemCertRevoked) {
		t.Fatalf("in-flight poll after revoke error=%v", pollErr)
	}
}

func TestRemoteAgentRuntimeExecutesTypedTaskAndReportsResult(t *testing.T) {
	e := newM12Env(t)
	serverA := e.createRemote("runtime-node")
	cfg := e.remoteConfig(e.token(serverA), t.TempDir())
	if _, err := agent.EnrollRemote(e.ctx, cfg); err != nil {
		t.Fatal(err)
	}
	rt, err := agent.NewRuntime(agent.Options{Config: cfg, BackoffBase: 10 * time.Millisecond, BackoffMax: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()
	task := e.enqueue(serverA, "runtime-echo")
	deadline := time.Now().Add(10 * time.Second)
	var status domain.OperationTaskStatus
	for time.Now().Before(deadline) {
		stored, getErr := e.svc.Ops().Get(e.ctx, e.scope, task.ID)
		if getErr == nil {
			status = stored.Status
			if stored.Status.IsTerminal() {
				if stored.Status != domain.TaskSucceeded || stored.Result == nil || !strings.Contains(*stored.Result, `"echo":"runtime-echo"`) {
					t.Fatalf("unexpected remote runtime result: %+v", stored)
				}
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("agent runtime exit: %v", err)
	}
	if status != domain.TaskSucceeded {
		t.Fatalf("remote runtime task final status=%s want succeeded", status)
	}
}

func rawRemoteClient(t *testing.T, cfg agent.Config, withCert bool) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	data, err := os.ReadFile(cfg.TLSCAFile)
	if err != nil || !roots.AppendCertsFromPEM(data) {
		t.Fatalf("load CA: %v", err)
	}
	tlsCfg := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	if withCert {
		pair, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			t.Fatal(err)
		}
		tlsCfg.Certificates = []tls.Certificate{pair}
	}
	u, err := url.Parse(cfg.ControlPlaneURL)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg.ServerName = u.Hostname()
	tr := &http.Transport{TLSClientConfig: tlsCfg, DisableCompression: true}
	t.Cleanup(func() { tr.CloseIdleConnections() })
	return &http.Client{Transport: tr, Timeout: 5 * time.Second}
}

func rawRemoteRequest(t *testing.T, client *http.Client, baseURL, method, path string, body []byte, reqID, timestamp, agentID string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(agentproto.HeaderRequestID, reqID)
	req.Header.Set(agentproto.HeaderTimestamp, timestamp)
	if agentID != "" {
		req.Header.Set(agentproto.HeaderAgentID, agentID)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("raw request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func TestRemoteGatewayReplayStaleTamperPollLimitsAndWrongCA(t *testing.T) {
	e := newM12Env(t)
	serverA := e.createRemote("security-node")
	cfgA := e.remoteConfig(e.token(serverA), t.TempDir())
	clientA, hbA := e.enroll(cfgA)
	raw := rawRemoteClient(t, cfgA, true)
	ts := time.Now().UTC().Format(time.RFC3339Nano)
	hb := agentproto.HeartbeatRequest{Sequence: 7, AgentVersion: "m12-test", ProtocolVersion: agentproto.ProtocolVersion, Capabilities: ops.Capabilities()}
	body, _ := json.Marshal(hb)
	resp, rawBody := rawRemoteRequest(t, raw, e.server.URL, http.MethodPost, "/agent/v1/heartbeat", body, "m12-req-0001", ts, hbA.AgentID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid raw heartbeat: %d %s", resp.StatusCode, rawBody)
	}
	resp, _ = rawRemoteRequest(t, raw, e.server.URL, http.MethodPost, "/agent/v1/heartbeat", body, "m12-req-0001", ts, hbA.AgentID)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-H2MP-Replayed") != "true" {
		t.Fatalf("replay response: %d replay=%q", resp.StatusCode, resp.Header.Get("X-H2MP-Replayed"))
	}
	different, _ := json.Marshal(agentproto.HeartbeatRequest{Sequence: 8, AgentVersion: "m12-test", ProtocolVersion: agentproto.ProtocolVersion})
	resp, rawBody = rawRemoteRequest(t, raw, e.server.URL, http.MethodPost, "/agent/v1/heartbeat", different, "m12-req-0001", ts, hbA.AgentID)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(rawBody), "replay_conflict") {
		t.Fatalf("replay conflict: %d %s", resp.StatusCode, rawBody)
	}
	stale := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339Nano)
	resp, rawBody = rawRemoteRequest(t, raw, e.server.URL, http.MethodPost, "/agent/v1/heartbeat", body, "m12-req-0002", stale, hbA.AgentID)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(rawBody), "agent_unauthenticated") {
		t.Fatalf("stale timestamp: %d %s", resp.StatusCode, rawBody)
	}
	resp, rawBody = rawRemoteRequest(t, raw, e.server.URL, http.MethodPost, "/agent/v1/heartbeat", []byte(`{"sequence":1,"unknown":true}`), "m12-req-0003", ts, hbA.AgentID)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(rawBody), "schema_invalid") {
		t.Fatalf("tampered/invalid body: %d %s", resp.StatusCode, rawBody)
	}
	noCert := rawRemoteClient(t, cfgA, false)
	resp, rawBody = rawRemoteRequest(t, noCert, e.server.URL, http.MethodPost, "/agent/v1/heartbeat", body, "m12-req-0004", ts, hbA.AgentID)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(rawBody), "agent_unauthenticated") {
		t.Fatalf("missing client cert: %d %s", resp.StatusCode, rawBody)
	}
	// Wrong server trust CA must fail TLS verification; no insecure fallback exists.
	otherCA, err := agentremote.LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wrongCAFile := filepath.Join(t.TempDir(), "wrong-ca.pem")
	if err := os.WriteFile(wrongCAFile, otherCA.CertPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	wrongCfg := cfgA
	wrongCfg.TLSCAFile = wrongCAFile
	wrongClient, err := agent.NewRemoteHTTPClient(wrongCfg, 5*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer wrongClient.Close()
	if _, err := wrongClient.Heartbeat(e.ctx, hbA.AgentID, hb); err == nil {
		t.Fatal("client trusted a different server CA")
	}
	// Concurrent poll bound per Agent.
	longClient, err := agent.NewRemoteHTTPClient(cfgA, 15*time.Second, e.clock, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer longClient.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := longClient.Poll(e.ctx, hbA.AgentID, agentproto.PollRequest{WaitSeconds: 10, MaxItems: 1})
			errs <- err
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for e.gateway.ActivePollCount(hbA.AgentID) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("first two polls did not become active: active=%d", e.gateway.ActivePollCount(hbA.AgentID))
		}
		time.Sleep(5 * time.Millisecond)
	}
	_, thirdErr := clientA.Poll(e.ctx, hbA.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1})
	var apiErr *agent.APIError
	if !errors.As(thirdErr, &apiErr) || apiErr.Status != http.StatusTooManyRequests || apiErr.Code != agentproto.ProblemTooManyPolls {
		t.Fatalf("third concurrent poll error=%v", thirdErr)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("long poll failed: %v", err)
		}
	}
}

func TestRemoteLeaseExpiryReassignsOnlyOwningAgent(t *testing.T) {
	e := newM12Env(t)
	serverA := e.createRemote("lease-a")
	serverB := e.createRemote("lease-b")
	clientA, hbA := e.enroll(e.remoteConfig(e.token(serverA), t.TempDir()))
	clientB, hbB := e.enroll(e.remoteConfig(e.token(serverB), t.TempDir()))
	task := e.enqueue(serverA, "lease-expiry")
	first, err := clientA.Poll(e.ctx, hbA.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1})
	if err != nil || len(first.Assignments) != 1 || first.Assignments[0].TaskID != string(task.ID) {
		t.Fatalf("first poll: %+v err=%v", first, err)
	}
	if got, err := clientB.Poll(e.ctx, hbB.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1}); err != nil || len(got.Assignments) != 0 {
		t.Fatalf("non-owner saw leased task: %+v err=%v", got, err)
	}
	e.clock.Advance(31 * time.Second)
	second, err := clientA.Poll(e.ctx, hbA.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1})
	if err != nil || len(second.Assignments) != 1 || second.Assignments[0].TaskID != string(task.ID) || second.Assignments[0].Attempt <= first.Assignments[0].Attempt {
		t.Fatalf("lease reclaim: %+v err=%v", second, err)
	}
	if got, err := clientB.Poll(e.ctx, hbB.AgentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1}); err != nil || len(got.Assignments) != 0 {
		t.Fatalf("non-owner reclaimed task: %+v err=%v", got, err)
	}
}

func applyRemoteInstance(t *testing.T, e *m12Env, client *agent.RemoteHTTPClient, agentID string, instanceID domain.ID, generation int64) {
	t.Helper()
	task, err := e.svc.ApplyInstanceConfig(e.ctx, e.principal, instanceID, generation, nil)
	if err != nil {
		t.Fatalf("apply enqueue: %v", err)
	}
	poll, err := client.Poll(e.ctx, agentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 4})
	if err != nil {
		t.Fatal(err)
	}
	var assignment *agentproto.Assignment
	for i := range poll.Assignments {
		if poll.Assignments[i].TaskID == string(task.ID) {
			assignment = &poll.Assignments[i]
		}
	}
	if assignment == nil {
		t.Fatalf("apply task %s not delivered: %+v", task.ID, poll)
	}
	if _, err := client.Ack(e.ctx, agentID, string(task.ID), agentproto.AckRequest{Attempt: assignment.Attempt, LeaseID: assignment.LeaseID}); err != nil {
		t.Fatal(err)
	}
	desired, err := client.DesiredState(e.ctx, agentID, string(instanceID), generation)
	if err != nil {
		t.Fatal(err)
	}
	result, _ := json.Marshal(map[string]any{
		"instance_id": string(instanceID), "generation": generation, "config_sha256": desired.ConfigSHA256,
		"certificate_fingerprint": desired.Certificate.FingerprintSHA256, "applied": true, "restarted": true,
		"healthy": true, "stats_ok": true, "unit_state": "active", "main_pid": 4242,
	})
	if _, err := client.Result(e.ctx, agentID, string(task.ID), agentproto.ResultRequest{
		Attempt: assignment.Attempt, LeaseID: assignment.LeaseID, Success: true, Result: result,
	}); err != nil {
		t.Fatalf("apply result: %v", err)
	}
}

func TestRemoteAccountingTargetsUsageDedupeAndAuthdScope(t *testing.T) {
	e := newM12Env(t)
	serverA := e.createRemote("accounting-a")
	serverB := e.createRemote("accounting-b")
	clientA, hbA := e.enroll(e.remoteConfig(e.token(serverA), t.TempDir()))
	clientB, hbB := e.enroll(e.remoteConfig(e.token(serverB), t.TempDir()))
	instA, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: "edge-a", ServerID: stringPtr(string(serverA)),
		Config: core.ConfigInput{Listen: "127.0.0.1:24443", TrafficStatsPort: 29001, Auth: core.AuthInput{Type: "password", Password: "0123456789abcdef0123456789abcdef"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	applyRemoteInstance(t, e, clientA, hbA.AgentID, instA.Instance.ID, 1)
	got, err := e.svc.GetInstance(e.ctx, e.principal, instA.Instance.ID)
	if err != nil || got.Instance.Status != domain.InstanceRunning || got.Instance.ActiveConfigID == nil {
		t.Fatalf("remote instance not active after result: %+v err=%v", got.Instance, err)
	}
	targetsA, err := clientA.AccountingTargets(e.ctx, hbA.AgentID)
	if err != nil || len(targetsA.Targets) != 1 || targetsA.Targets[0].InstanceID != string(instA.Instance.ID) {
		t.Fatalf("A accounting targets: %+v err=%v", targetsA, err)
	}
	targetsB, err := clientB.AccountingTargets(e.ctx, hbB.AgentID)
	if err != nil || len(targetsB.Targets) != 0 {
		t.Fatalf("B received another node's accounting targets: %+v err=%v", targetsB, err)
	}
	userRes, err := e.svc.CreateUser(e.ctx, e.principal, app.CreateUserInput{Username: "m12user", DisplayName: "M12 User"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	evModel := domain.TrafficUsageEvent{
		EventID: "m12-evt-1", AgentSequence: 1, InstanceID: instA.Instance.ID, UserID: userRes.User.ID,
		TxBytes: 100, RxBytes: 50, Source: "core.traffic",
		WindowStart: now.Add(-5 * time.Second), WindowEnd: now,
	}
	ev := agentproto.UsageEvent{
		EventID: evModel.EventID, AgentSequence: 1, InstanceID: string(instA.Instance.ID), UserID: string(userRes.User.ID),
		TxBytes: 100, RxBytes: 50, WindowStart: evModel.WindowStart, WindowEnd: evModel.WindowEnd,
		Source: "core.traffic", PayloadHash: domain.UsagePayloadHash(evModel),
	}
	up, err := clientA.UploadUsage(e.ctx, hbA.AgentID, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}})
	if err != nil || len(up.Results) != 1 || up.Results[0].Outcome != "applied" {
		t.Fatalf("usage upload: %+v err=%v", up, err)
	}
	dup, err := clientA.UploadUsage(e.ctx, hbA.AgentID, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}})
	if err != nil || len(dup.Results) != 1 || dup.Results[0].Outcome != "duplicate" {
		t.Fatalf("duplicate usage upload: %+v err=%v", dup, err)
	}
	usage, err := e.svc.GetUserUsage(e.ctx, e.principal, userRes.User.ID)
	if err != nil || usage.AcceptedTotal != 150 || usage.EventCount != 1 {
		t.Fatalf("usage totals: %+v err=%v", usage, err)
	}
	// A second node's instance cannot be forged into A's usage stream.
	instB, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: "edge-b", ServerID: stringPtr(string(serverB)),
		Config: core.ConfigInput{Listen: "127.0.0.1:24444", TrafficStatsPort: 29002, Auth: core.AuthInput{Type: "password", Password: "0123456789abcdef0123456789abcdef"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	forgedModel := domain.TrafficUsageEvent{
		EventID: "m12-evt-forged", AgentSequence: 2, InstanceID: instB.Instance.ID, UserID: userRes.User.ID,
		TxBytes: 1, RxBytes: 1, Source: "core.traffic", WindowStart: now.Add(-5 * time.Second), WindowEnd: now,
	}
	forged := agentproto.UsageEvent{
		EventID: forgedModel.EventID, AgentSequence: 2, InstanceID: string(instB.Instance.ID), UserID: string(userRes.User.ID),
		TxBytes: 1, RxBytes: 1, WindowStart: forgedModel.WindowStart, WindowEnd: forgedModel.WindowEnd,
		Source: "core.traffic", PayloadHash: domain.UsagePayloadHash(forgedModel),
	}
	if _, err := clientA.UploadUsage(e.ctx, hbA.AgentID, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{forged}}); err == nil {
		t.Fatal("cross-node accounting event was accepted")
	}

	// Signed offline authd state is scoped to the requesting node.
	httpInst, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: "auth-edge", ServerID: stringPtr(string(serverA)),
		Config: core.ConfigInput{Listen: "127.0.0.1:24445", TrafficStatsPort: 29003, Auth: core.AuthInput{Type: "http"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = httpInst
	stateA, err := clientA.AuthdState(e.ctx, hbA.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stateA.Instances) != 1 || stateA.Instances[0].TenantID != string(e.scope.TenantID) || len(stateA.Instances[0].Snapshot.Payload) == 0 || stateA.Instances[0].Snapshot.Signature == "" {
		t.Fatalf("A authd state invalid/leaked: %+v", stateA)
	}
	stateB, err := clientB.AuthdState(e.ctx, hbB.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stateB.Instances) != 0 {
		t.Fatalf("B received another node's authd state: %+v", stateB)
	}
}

func TestRemoteNodeStaleHeartbeatReportedOffline(t *testing.T) {
	e := newM12Env(t)
	serverA := e.createRemote("stale-node")
	_, hb := e.enroll(e.remoteConfig(e.token(serverA), t.TempDir()))
	if hb.ServerID != string(serverA) {
		t.Fatalf("enrolled server binding=%s want %s", hb.ServerID, serverA)
	}
	items, err := e.svc.ListServers(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	foundOnline := false
	for _, item := range items {
		if item.ServerID == string(serverA) && item.Status == "online" {
			foundOnline = true
		}
	}
	if !foundOnline {
		t.Fatalf("fresh node not online: %+v", items)
	}
	e.clock.Advance(91 * time.Second)
	items, err = e.svc.ListServers(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ServerID == string(serverA) && item.Status != "offline" {
			t.Fatalf("stale node reported %q want offline: %+v", item.Status, item)
		}
	}
}

func stringPtr(v string) *string { return &v }

var _ = x509.Certificate{}
