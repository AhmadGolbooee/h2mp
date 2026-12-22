package agent

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
)

type fakeAuthdStateProvider struct{ state authd.AuthdState }

func (f *fakeAuthdStateProvider) AuthdState(context.Context, string) (authd.AuthdState, error) {
	return f.state, nil
}

func (f *fakeAuthdStateProvider) Heartbeat(context.Context, string, agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
	return agentproto.HeartbeatResponse{}, nil
}
func (f *fakeAuthdStateProvider) Poll(context.Context, string, agentproto.PollRequest) (agentproto.PollResponse, error) {
	return agentproto.PollResponse{}, nil
}
func (f *fakeAuthdStateProvider) Ack(context.Context, string, string, agentproto.AckRequest) (agentproto.AckResponse, error) {
	return agentproto.AckResponse{}, nil
}
func (f *fakeAuthdStateProvider) Result(context.Context, string, string, agentproto.ResultRequest) (agentproto.ResultResponse, error) {
	return agentproto.ResultResponse{}, nil
}
func (f *fakeAuthdStateProvider) Close() error { return nil }

func TestRemoteAgentPushesScopedAuthdStateToControlSocket(t *testing.T) {
	dir := t.TempDir()
	agentID, _ := domain.NewID()
	serverID, _ := domain.NewID()
	tenantID, _ := domain.NewID()
	instanceID, _ := domain.NewID()
	if err := prepareStateDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := saveIdentity(dir, identityState{AgentID: string(agentID), ServerID: string(serverID), TenantID: string(tenantID)}); err != nil {
		t.Fatal(err)
	}
	state := authd.AuthdState{
		Revision:  "revision-1",
		PublicKey: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Instances: []authd.AuthdInstanceState{{
			InstanceID: string(instanceID), InstanceName: "edge", TenantID: string(tenantID), Port: 20000,
			SecretHash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			Snapshot:   authd.SignedSnapshot{Payload: json.RawMessage(`{"format":1}`), Signature: "signature"},
		}},
	}
	provider := &fakeAuthdStateProvider{state: state}
	logger, logErr := logging.New(io.Discard, logging.Options{Service: "h2mp-agent"})
	if logErr != nil {
		t.Fatal(logErr)
	}
	rt := &Runtime{cfg: Config{StateDir: dir}, client: provider, logger: logger}

	socket := filepath.Join(dir, "authd-control.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("Unix socket unavailable: %v", err)
	}
	defer ln.Close()
	var mu sync.Mutex
	pushes := 0
	lastRevision := ""
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/state" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(r.Body, authd.MaxControlBodyBytes))
		var pushed authd.AuthdState
		if err := json.Unmarshal(body, &pushed); err != nil || len(pushed.Instances) != 1 {
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		mu.Lock()
		pushes++
		lastRevision = pushed.Revision
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(authd.StateApplyResponse{Revision: pushed.Revision, Ready: true})
	})}
	go srv.Serve(ln)
	defer srv.Close()

	syncer := newAuthdSyncer(rt, socket, time.Hour)
	rt.authdSync = syncer
	if err := syncer.syncNow(context.Background()); err != nil {
		t.Fatalf("first authd sync: %v", err)
	}
	mu.Lock()
	first := pushes
	rev := lastRevision
	mu.Unlock()
	if first != 1 || rev != "revision-1" {
		t.Fatalf("first push count=%d revision=%q", first, rev)
	}
	// Identical revision is not re-pushed.
	if err := syncer.syncNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if pushes != 1 {
		t.Fatalf("same revision re-pushed: %d", pushes)
	}
	mu.Unlock()
	state.Revision = "revision-2"
	provider.state = state
	if err := syncer.syncNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if pushes != 2 || lastRevision != "revision-2" {
		t.Fatalf("second push count=%d revision=%q", pushes, lastRevision)
	}
	mu.Unlock()
	_ = os.Remove(socket)
}
