//go:build linux

package authd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func testDaemonConfig(t *testing.T, root string) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.ControlSocket = filepath.Join(root, "run", "control.sock")
	cfg.RuntimeDir = filepath.Join(root, "run")
	cfg.StateDir = filepath.Join(root, "state")
	cfg.CPSocket = filepath.Join(root, "cp.sock")
	cfg.MaxConcurrency = 8
	cfg.RequestTimeoutSeconds = 2
	cfg.RateLimitAttempts = 100
	cfg.RateLimitWindowSeconds = 60
	cfg.LogLevel = "error"
	return cfg
}

// daemonUsersAt shifts the fixture users' expiry windows relative to the real
// wall clock so daemon tests remain deterministic regardless of when they run.
func daemonUsersAt(t *testing.T, tenant, pepperHex string, now time.Time) []SnapshotUser {
	t.Helper()
	users := testUsers(t, tenant, pepperHex)
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	delta := now.Sub(base)
	for i := range users {
		if users[i].ExpiresAt != nil {
			shifted := users[i].ExpiresAt.Add(delta)
			users[i].ExpiresAt = &shifted
		}
		if users[i].Credential != nil && users[i].Credential.ExpiresAt != nil {
			shifted := users[i].Credential.ExpiresAt.Add(delta)
			users[i].Credential.ExpiresAt = &shifted
		}
	}
	return users
}

func daemonTestSnapshot(t *testing.T, priv ed25519.PrivateKey, tenant, instance string, version int64, now time.Time, ttl int, users []SnapshotUser, pepper []byte) SignedSnapshot {
	t.Helper()
	env, err := SignSnapshot(priv, testPayload(t, tenant, instance, version, now, ttl, users, pepper))
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func daemonHTTPSClient(t *testing.T, caPath string) *http.Client {
	t.Helper()
	caPEM, err := os.ReadFile(caPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("invalid CA")
	}
	return &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}}
}

func doDaemonCallback(t *testing.T, client *http.Client, port int, instanceID, secret, auth string) (int, CallbackResponse) {
	t.Helper()
	body, _ := json.Marshal(CallbackRequest{Addr: "192.0.2.50:5555", Auth: auth, Tx: 0})
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("https://127.0.0.1:%d/auth", port), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(instanceID, secret)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("callback request: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var out CallbackResponse
	_ = json.Unmarshal(data, &out)
	return resp.StatusCode, out
}

func TestDaemonListenerIsolationPortCollisionAndInvalidSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root := t.TempDir()
	cfg := testDaemonConfig(t, root)
	d, err := New(cfg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, priv, _ := ed25519.GenerateKey(nil)
	pepper := []byte(strings.Repeat("d", 32))
	now := time.Now().UTC()
	users := daemonUsersAt(t, "tenant-1", CredentialPepperHex(pepper), time.Now().UTC())
	portA, portB := freeLoopbackPort(t), freeLoopbackPort(t)
	for portB == portA {
		portB = freeLoopbackPort(t)
	}
	secretA, _ := GenerateCallbackSecret()
	secretB, _ := GenerateCallbackSecret()
	instA := AuthdInstanceState{
		InstanceID: "inst-a", InstanceName: "inst-a", TenantID: "tenant-1", Port: portA,
		SecretHash: HashCallbackSecret(secretA),
		Snapshot:   daemonTestSnapshot(t, priv, "tenant-1", "inst-a", now.UnixNano(), now, 900, users, pepper),
	}
	instB := AuthdInstanceState{
		InstanceID: "inst-b", InstanceName: "inst-b", TenantID: "tenant-1", Port: portB,
		SecretHash: HashCallbackSecret(secretB),
		Snapshot:   daemonTestSnapshot(t, priv, "tenant-1", "inst-b", now.UnixNano()+1, now, 900, users, pepper),
	}
	state := AuthdState{Revision: "rev-1", PublicKey: SnapshotPublicKeyHex(priv), Instances: []AuthdInstanceState{instA, instB}}
	resp, err := d.applyState(state, true)
	if err != nil {
		t.Fatalf("apply state: %v", err)
	}
	if !resp.Ready || len(resp.Instances) != 2 {
		t.Fatalf("state response: %+v", resp)
	}
	for _, h := range resp.Instances {
		if !h.Ready || !h.SnapshotFresh {
			t.Fatalf("instance not ready: %+v", h)
		}
	}
	client := daemonHTTPSClient(t, filepath.Join(cfg.RuntimeDir, "ca.pem"))
	// Both listeners work with their own credentials; cross-credentials fail.
	if code, out := doDaemonCallback(t, client, portA, "inst-a", secretA, "alice:alice-secret"); code != 200 || !out.OK || out.ID != "u-alice" {
		t.Fatalf("instance A callback: %d %+v", code, out)
	}
	if code, out := doDaemonCallback(t, client, portB, "inst-b", secretB, "alice:alice-secret"); code != 200 || !out.OK {
		t.Fatalf("instance B callback: %d %+v", code, out)
	}
	if code, _ := doDaemonCallback(t, client, portA, "inst-a", secretB, "alice:alice-secret"); code != 401 {
		t.Fatalf("cross-instance secret status=%d want 401", code)
	}
	// Duplicate ports rejected structurally.
	dup := state
	dup.Instances = []AuthdInstanceState{instA, instB}
	dup.Instances[1].Port = portA
	if _, err := d.applyState(dup, false); err == nil {
		t.Fatal("duplicate listener ports accepted")
	}
	// Listener bind failure for one instance leaves the other operational.
	occupiedPort := freeLoopbackPort(t)
	blocker, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", occupiedPort))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	instC := AuthdInstanceState{
		InstanceID: "inst-c", InstanceName: "inst-c", TenantID: "tenant-1", Port: occupiedPort,
		SecretHash: HashCallbackSecret(secretA),
		Snapshot:   daemonTestSnapshot(t, priv, "tenant-1", "inst-c", now.UnixNano()+2, now, 900, users, pepper),
	}
	resp, err = d.applyState(AuthdState{
		Revision: "rev-2", PublicKey: SnapshotPublicKeyHex(priv), Instances: []AuthdInstanceState{instA, instC},
	}, true)
	if err != nil {
		t.Fatalf("apply partial state: %v", err)
	}
	if resp.Ready {
		t.Fatal("state with failed listener reported fully ready")
	}
	byID := map[string]InstanceHealth{}
	for _, h := range resp.Instances {
		byID[h.InstanceID] = h
	}
	if !byID["inst-a"].Ready {
		t.Fatalf("instance A lost readiness after instance C bind failure: %+v", byID["inst-a"])
	}
	if byID["inst-c"].Ready || byID["inst-c"].Error == "" {
		t.Fatalf("instance C should report bind failure: %+v", byID["inst-c"])
	}
	if code, out := doDaemonCallback(t, client, portA, "inst-a", secretA, "alice:alice-secret"); code != 200 || !out.OK {
		t.Fatalf("instance A stopped working after C failure: %d %+v", code, out)
	}
	// Invalid snapshot for one instance does not invalidate another.
	badSnap := daemonTestSnapshot(t, priv, "tenant-1", "inst-b", now.UnixNano()+3, now, 900, users, pepper)
	badSnap.Payload[len(badSnap.Payload)-1] ^= 0x01
	instBad := instB
	instBad.Snapshot = badSnap
	resp, err = d.applyState(AuthdState{
		Revision: "rev-3", PublicKey: SnapshotPublicKeyHex(priv), Instances: []AuthdInstanceState{instA, instBad},
	}, true)
	if err != nil {
		t.Fatalf("apply invalid snapshot state: %v", err)
	}
	byID = map[string]InstanceHealth{}
	for _, h := range resp.Instances {
		byID[h.InstanceID] = h
	}
	if !byID["inst-a"].Ready || !byID["inst-a"].SnapshotFresh {
		t.Fatalf("instance A affected by B invalid snapshot: %+v", byID["inst-a"])
	}
	if byID["inst-b"].Ready && byID["inst-b"].SnapshotFresh {
		// inst-b had no prior snapshot, so invalid snapshot leaves it fail-closed.
		t.Fatalf("instance B invalid snapshot reported ready/fresh: %+v", byID["inst-b"])
	}
}

func TestDaemonRateLimitConcurrencyAndCPUnavailable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root := t.TempDir()
	cfg := testDaemonConfig(t, root)
	cfg.RateLimitAttempts = 2
	cfg.MaxConcurrency = 1
	cfg.CPSocket = filepath.Join(root, "cp.sock")
	// Fake CP decision server that sleeps so concurrency limit is observable.
	cpLn, err := net.Listen("unix", cfg.CPSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer cpLn.Close()
	var cpMu sync.Mutex
	cpConcurrent := 0
	cpMax := 0
	cpSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/internal/authd/v1/audit" {
			var req AuditIngestRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(AuditIngestResponse{Accepted: len(req.Events)})
			return
		}
		if r.URL.Path != "/internal/authd/v1/decision" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		cpMu.Lock()
		cpConcurrent++
		if cpConcurrent > cpMax {
			cpMax = cpConcurrent
		}
		cpMu.Unlock()
		time.Sleep(400 * time.Millisecond)
		cpMu.Lock()
		cpConcurrent--
		cpMu.Unlock()
		body := map[string]any{"allow": true, "id": "u-alice", "reason": "ok", "username": "alice", "credential_kind": "userpass", "credential_version": 1}
		_ = json.NewEncoder(w).Encode(body)
	})}
	go func() { _ = cpSrv.Serve(cpLn) }()
	defer cpSrv.Close()

	d, err := New(cfg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, priv, _ := ed25519.GenerateKey(nil)
	pepper := []byte(strings.Repeat("e", 32))
	now := time.Now().UTC()
	users := daemonUsersAt(t, "tenant-1", CredentialPepperHex(pepper), time.Now().UTC())
	port := freeLoopbackPort(t)
	secret, _ := GenerateCallbackSecret()
	state := AuthdState{
		Revision: "rev-1", PublicKey: SnapshotPublicKeyHex(priv),
		Instances: []AuthdInstanceState{{
			InstanceID: "inst-1", InstanceName: "inst-1", TenantID: "tenant-1", Port: port,
			SecretHash: HashCallbackSecret(secret),
			Snapshot:   daemonTestSnapshot(t, priv, "tenant-1", "inst-1", now.UnixNano(), now, 900, users, pepper),
		}},
	}
	if _, err := d.applyState(state, true); err != nil {
		t.Fatal(err)
	}
	client := daemonHTTPSClient(t, filepath.Join(cfg.RuntimeDir, "ca.pem"))
	// Concurrency limit: one request blocks in CP; a concurrent second request
	// is rejected with 503 (fail closed) and never reaches CP.
	firstDone := make(chan int, 1)
	go func() {
		code, _ := doDaemonCallback(t, client, port, "inst-1", secret, "alice:alice-secret")
		firstDone <- code
	}()
	time.Sleep(80 * time.Millisecond)
	start := time.Now()
	code, out := doDaemonCallback(t, client, port, "inst-1", secret, "alice:alice-secret")
	elapsed := time.Since(start)
	if code != http.StatusServiceUnavailable || out.OK {
		t.Fatalf("concurrent request not bounded: code=%d out=%+v", code, out)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("concurrency rejection stalled: %v", elapsed)
	}
	if firstCode := <-firstDone; firstCode != http.StatusOK {
		t.Fatalf("first request code=%d", firstCode)
	}
	cpMu.Lock()
	if cpMax != 1 {
		t.Fatalf("CP saw %d concurrent decisions, want 1", cpMax)
	}
	cpMu.Unlock()
	// Rate limit: 2 attempts consumed already for addr/user; a third fails
	// closed with 200 ok:false and increments RateLimitedCount.
	code, out = doDaemonCallback(t, client, port, "inst-1", secret, "alice:wrong")
	if code != http.StatusOK || out.OK {
		t.Fatalf("rate-limited callback: code=%d out=%+v", code, out)
	}
	health := d.health()
	if len(health.Instances) != 1 || health.Instances[0].RateLimitedCount == 0 {
		t.Fatalf("rate limit counter missing: %+v", health.Instances)
	}
	// CP unavailable fallback: stop fake CP; a fresh limiter/daemon? We use a
	// second instance with a new address bucket and verify snapshot fallback.
	_ = cpSrv.Close()
	_ = cpLn.Close()
	port2 := freeLoopbackPort(t)
	secret2, _ := GenerateCallbackSecret()
	state2 := AuthdState{
		Revision: "rev-2", PublicKey: SnapshotPublicKeyHex(priv),
		Instances: []AuthdInstanceState{{
			InstanceID: "inst-2", InstanceName: "inst-2", TenantID: "tenant-1", Port: port2,
			SecretHash: HashCallbackSecret(secret2),
			Snapshot:   daemonTestSnapshot(t, priv, "tenant-1", "inst-2", now.UnixNano()+1, now, 900, users, pepper),
		}},
	}
	if _, err := d.applyState(state2, true); err != nil {
		t.Fatal(err)
	}
	code, out = doDaemonCallback(t, client, port2, "inst-2", secret2, "alice:alice-secret")
	if code != http.StatusOK || !out.OK || out.ID != "u-alice" {
		t.Fatalf("offline snapshot fallback failed: code=%d out=%+v", code, out)
	}
}
