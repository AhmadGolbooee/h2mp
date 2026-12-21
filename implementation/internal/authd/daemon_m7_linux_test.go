//go:build linux

package authd

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
)

func startFakeAgentAccountingIPC(t *testing.T, socketPath string, response agentproto.LocalAccountingStateResponse) func() {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(socketPath), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(socketPath)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/accounting/local-state" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})}
	go func() { _ = srv.Serve(ln) }()
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		_ = ln.Close()
		_ = os.Remove(socketPath)
	}
}

func TestDaemonOfflineQuotaIPCReservationAndRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root := t.TempDir()
	cfg := testDaemonConfig(t, root)
	cfg.ReservationBytes = 100
	cfg.ReservationTTLSeconds = 600
	cfg.ReservationRenewSeconds = 300
	ipcSocket := filepath.Join(root, "agent-accounting.sock")
	cfg.AgentAccountingSocket = ipcSocket
	clock := &fakeClock{wall: time.Now().UTC().Truncate(time.Second)}
	_, priv, _ := ed25519.GenerateKey(nil)
	tenant, instance := "tenant-1", "inst-q"
	pepper := []byte(strings.Repeat("q", 32))
	pepperHex := CredentialPepperHex(pepper)
	anchor := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ws, we, _ := domain.QuotaWindow(domain.QuotaDaily, anchor, clock.wall)
	quota := SnapshotQuota{
		ID: "01900000-0000-7000-8000-000000000101", SubjectType: "user", Period: "daily",
		LimitBytes: 600, ResetAnchor: anchor, Action: "block_auth", BaselineUsedBytes: 0, WindowStart: ws, WindowEnd: we,
	}
	users := []SnapshotUser{{
		ID: "01900000-0000-7000-8000-000000000102", Username: "alice", Status: "active",
		Credential: &SnapshotCredential{Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenant, "01900000-0000-7000-8000-000000000102", "userpass", 1, "alice-secret")},
		Quotas: []SnapshotQuota{quota},
	}}
	localResp := agentproto.LocalAccountingStateResponse{
		InstanceID: instance, GeneratedAt: clock.wall, Pending: 1,
		Deltas: []agentproto.LocalUsageDelta{{
			UserID: users[0].ID, InstanceID: instance, WindowStart: ws, TxBytes: 450, Pending: true, LastEventAt: clock.wall,
		}},
	}
	stopIPC := startFakeAgentAccountingIPC(t, ipcSocket, localResp)
	defer stopIPC()
	port := freeLoopbackPort(t)
	secret, _ := GenerateCallbackSecret()
	state := AuthdState{Revision: "rev-q1", PublicKey: SnapshotPublicKeyHex(priv), Instances: []AuthdInstanceState{{
		InstanceID: instance, InstanceName: instance, TenantID: tenant, Port: port,
		SecretHash: HashCallbackSecret(secret),
		Snapshot:   daemonTestSnapshot(t, priv, tenant, instance, clock.wall.UnixNano(), clock.wall, 900, users, pepper),
	}}}
	startDaemon := func() *Daemon {
		d, err := New(cfg, Options{ClockNow: clock.Now, Monotonic: clock.Monotonic})
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := d.applyState(state, true); err != nil {
			t.Fatalf("apply state: %v", err)
		}
		return d
	}
	d := startDaemon()
	httpsClient := daemonHTTPSClient(t, filepath.Join(cfg.RuntimeDir, "ca.pem"))
	code, resp := doDaemonCallback(t, httpsClient, port, instance, secret, "alice:alice-secret")
	if code != http.StatusOK || !resp.OK {
		t.Fatalf("offline quota first decision code=%d resp=%+v", code, resp)
	}
	// Local 450 + reservation 100 leaves 50; a second 100-byte reservation is denied.
	code, resp = doDaemonCallback(t, httpsClient, port, instance, secret, "alice:alice-secret")
	if code != http.StatusOK || resp.OK {
		t.Fatalf("offline quota second decision should deny: code=%d resp=%+v", code, resp)
	}
	ledgerPath := filepath.Join(cfg.StateDir, "offline-accounting.json")
	info, err := os.Stat(ledgerPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("offline accounting ledger mode=%v err=%v", info, err)
	}
	ledgerData, _ := os.ReadFile(ledgerPath)
	if !strings.Contains(string(ledgerData), `"status":"active"`) {
		t.Fatalf("offline reservation not persisted: %s", ledgerData)
	}
	// Restart daemon from cached state/ledger with CP still unavailable; local
	// reservation remains counted and quota stays denied.
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d2 := startDaemon()
	defer d2.Close()
	httpsClient2 := daemonHTTPSClient(t, filepath.Join(cfg.RuntimeDir, "ca.pem"))
	code, resp = doDaemonCallback(t, httpsClient2, port, instance, secret, "alice:alice-secret")
	if code != http.StatusOK || resp.OK {
		t.Fatalf("offline quota after restart should deny: code=%d resp=%+v", code, resp)
	}
	// If Agent IPC is unavailable, quota-limited offline auth fails closed.
	stopIPC()
	// Remove persisted reservation state so the denial is attributable to IPC
	// unavailability rather than existing reservation; use a fresh snapshot
	// user/quota with no reservations on a second instance in the same daemon.
	instance2 := "inst-q2"
	port2 := freeLoopbackPort(t)
	for port2 == port {
		port2 = freeLoopbackPort(t)
	}
	bobID := "01900000-0000-7000-8000-000000000103"
	users2 := []SnapshotUser{{
		ID: bobID, Username: "bob", Status: "active",
		Credential: &SnapshotCredential{Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenant, bobID, "userpass", 1, "bob-secret")},
		Quotas: []SnapshotQuota{quota},
	}}
	state2 := AuthdState{Revision: "rev-q2", PublicKey: SnapshotPublicKeyHex(priv), Instances: []AuthdInstanceState{{
		InstanceID: instance2, InstanceName: instance2, TenantID: tenant, Port: port2,
		SecretHash: HashCallbackSecret(secret),
		Snapshot:   daemonTestSnapshot(t, priv, tenant, instance2, clock.wall.UnixNano()+1, clock.wall, 900, users2, pepper),
	}}}
	if _, err := d2.applyState(state2, false); err != nil {
		t.Fatalf("apply state2: %v", err)
	}
	httpsClient3 := daemonHTTPSClient(t, filepath.Join(cfg.RuntimeDir, "ca.pem"))
	code, resp = doDaemonCallback(t, httpsClient3, port2, instance2, secret, "bob:bob-secret")
	if code != http.StatusOK || resp.OK {
		t.Fatalf("offline quota without Agent IPC must fail closed: code=%d resp=%+v", code, resp)
	}
	_ = pepperHex
}
