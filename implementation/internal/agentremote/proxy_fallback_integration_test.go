package agentremote_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
)

// pollAbortProxy is a TLS-terminating reverse proxy that simulates a
// load-balancer/proxy killing in-flight long polls while leaving short
// heartbeats and short polls (wait=0) operational. It re-originates the
// Agent mTLS identity to the Control Plane from the locally enrolled cert.
type pollAbortProxy struct {
	mu         sync.Mutex
	start      time.Time
	blockPolls bool
	waits      []int
	trace      []string
	aborted    int
	forwarded  int
	certFile   string
	keyFile    string
}

func (p *pollAbortProxy) transport(t *testing.T, e *m12Env) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(e.caPEM) {
		t.Fatal("load CP CA for proxy transport")
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			RootCAs:    roots,
			MinVersion: tls.VersionTLS12,
			GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
				cert, err := os.ReadFile(p.certFile)
				key, keyErr := os.ReadFile(p.keyFile)
				if err != nil || keyErr != nil || len(cert) == 0 || len(key) == 0 {
					return &tls.Certificate{}, nil
				}
				pair, loadErr := tls.X509KeyPair(cert, key)
				if loadErr != nil {
					return nil, loadErr
				}
				return &pair, nil
			},
		},
		DisableCompression: true,
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

func (p *pollAbortProxy) handler(t *testing.T, target string, client *http.Client) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 128*1024))
		if err != nil {
			http.Error(w, "proxy body read failed", http.StatusBadGateway)
			return
		}
		abort := false
		if r.URL.Path == "/agent/v1/channel/poll" {
			var req agentproto.PollRequest
			_ = json.Unmarshal(body, &req)
			p.mu.Lock()
			if p.start.IsZero() {
				p.start = time.Now()
			}
			elapsed := time.Since(p.start).Milliseconds()
			p.waits = append(p.waits, req.WaitSeconds)
			if p.blockPolls && req.WaitSeconds > 0 {
				abort = true
				p.aborted++
				p.trace = append(p.trace, "poll wait="+strconv.Itoa(req.WaitSeconds)+" at="+strconv.FormatInt(elapsed, 10)+"ms action=proxy_abort")
			} else {
				p.forwarded++
				p.trace = append(p.trace, "poll wait="+strconv.Itoa(req.WaitSeconds)+" at="+strconv.FormatInt(elapsed, 10)+"ms action=forward")
			}
			p.mu.Unlock()
		}
		if abort {
			// Simulate a proxy timing out/aborting the long-poll connection.
			time.Sleep(100 * time.Millisecond)
			panic(http.ErrAbortHandler)
		}
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, strings.TrimRight(target, "/")+r.URL.RequestURI(), bytes.NewReader(body))
		if err != nil {
			http.Error(w, "proxy request build failed", http.StatusBadGateway)
			return
		}
		for k, vv := range r.Header {
			for _, v := range vv {
				outReq.Header.Add(k, v)
			}
		}
		resp, err := client.Do(outReq)
		if err != nil {
			http.Error(w, "proxy upstream unavailable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

func (p *pollAbortProxy) snapshot() ([]int, []string, int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.waits...), append([]string(nil), p.trace...), p.aborted, p.forwarded
}

func TestRemoteAgentProxyLongPollTimeoutFallsBackToShortPollAndRecovers(t *testing.T) {
	e := newM12Env(t)
	serverID := e.createRemote("proxy-timeout-node")
	dir := t.TempDir()
	cfg := e.remoteConfig(e.token(serverID), dir)
	cfg.PollWaitSeconds = 1
	cfg.RequestTimeoutSeconds = 2
	cfg.HeartbeatIntervalSeconds = 5
	cfg.MaxBackoffSeconds = 10
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	proxy := &pollAbortProxy{blockPolls: true, certFile: cfg.TLSCertFile, keyFile: cfg.TLSKeyFile}
	client := proxy.transport(t, e)
	proxyServer := httptest.NewUnstartedServer(proxy.handler(t, e.server.URL, client))
	if len(e.server.TLS.Certificates) == 0 {
		t.Fatal("CP TLS certificate unavailable for proxy")
	}
	proxyServer.TLS = &tls.Config{Certificates: []tls.Certificate{e.server.TLS.Certificates[0]}, MinVersion: tls.VersionTLS12}
	proxyServer.StartTLS()
	t.Cleanup(proxyServer.Close)
	cfg.ControlPlaneURL = proxyServer.URL
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.EnrollRemote(e.ctx, cfg); err != nil {
		t.Fatalf("enroll via proxy: %v", err)
	}
	// Enrollment is one-way TLS; close that idle upstream connection so the
	// next request performs a fresh handshake carrying the new Agent cert.
	client.CloseIdleConnections()
	var runtimeLogs bytes.Buffer
	logger, err := logging.New(&runtimeLogs, logging.Options{Level: "debug", Service: "h2mp-agent", Version: agent.Version})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := agent.NewRuntime(agent.Options{Config: cfg, Logger: logger, BackoffBase: 10 * time.Millisecond, BackoffMax: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("agent runtime did not stop")
		}
	}()

	// Wait until the long poll is aborted by the proxy and a short-poll
	// fallback has been issued.
	deadline := time.Now().Add(10 * time.Second)
	for {
		waits, trace, aborted, _ := proxy.snapshot()
		if aborted > 0 && containsWait(waits, 0) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("proxy fallback not observed: waits=%v trace=%v aborted=%d logs=%s", waits, trace, aborted, runtimeLogs.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A task enqueued while the long poll is blocked must still be delivered
	// and executed exactly once through the short-poll fallback.
	task := e.enqueue(serverID, "proxy-fallback-once")
	deadline = time.Now().Add(10 * time.Second)
	for {
		stored, getErr := e.svc.Ops().Get(e.ctx, e.scope, task.ID)
		if getErr == nil && stored.Status.IsTerminal() {
			if stored.Status != domain.TaskSucceeded || stored.Result == nil || !strings.Contains(*stored.Result, `"echo":"proxy-fallback-once"`) {
				t.Fatalf("proxy fallback task result: %+v", stored)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task not delivered through short-poll fallback: %+v err=%v", stored, getErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The node must remain online (heartbeat succeeds), not falsely offline
	// due to the aborted long-poll requests.
	items, err := e.svc.ListServers(e.ctx, e.principal)
	if err != nil {
		t.Fatal(err)
	}
	foundOnline := false
	for _, item := range items {
		if item.ServerID == string(serverID) && item.Status == "online" {
			foundOnline = true
		}
	}
	if !foundOnline {
		t.Fatalf("node marked offline after proxy poll timeouts: %+v", items)
	}

	// After a successful short poll the Agent must return to the configured
	// long-poll wait; keep the proxy blocking so the recovery probe is also
	// aborted and then falls back again.
	deadline = time.Now().Add(10 * time.Second)
	for {
		waits, _, _, _ := proxy.snapshot()
		if containsWait(waits, 1) && containsWait(waits, 0) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("long-poll recovery wait not observed: waits=%v", waits)
		}
		time.Sleep(20 * time.Millisecond)
	}
	waits, trace, aborted, forwarded := proxy.snapshot()
	t.Logf("proxy trace: %v", trace)
	if aborted == 0 || forwarded == 0 || !containsWait(waits, 0) || !containsWait(waits, 1) {
		t.Fatalf("unexpected proxy trace waits=%v trace=%v aborted=%d forwarded=%d", waits, trace, aborted, forwarded)
	}
	// Exactly one result record for the fallback task is expected; a duplicate
	// execution would report a second result and fail the task/journal state.
	journal, err := os.ReadFile(cfg.StateDir + string(os.PathSeparator) + "journal.json")
	if err != nil {
		t.Fatalf("read journal: %v", err)
	}
	if strings.Count(string(journal), string(task.ID)) != 1 {
		t.Fatalf("task journal occurrence count=%d want 1: %s", strings.Count(string(journal), string(task.ID)), journal)
	}
}

func containsWait(waits []int, want int) bool {
	for _, w := range waits {
		if w == want {
			return true
		}
	}
	return false
}
