package authd

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"h2mp.local/h2mp/internal/logging"
	buildversion "h2mp.local/h2mp/internal/version"
)

var (
	daemonInstanceIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)
	daemonInstanceNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	secretHashPattern         = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// Options configures the auth daemon. Zero values select secure defaults.
type Options struct {
	Logger             logging.Logger
	ClockNow           func() time.Time
	Monotonic          func() time.Duration
	ControlAllowedUID  *uint32
	ControlAllowedUIDs []uint32
	PeerCred           func(net.Conn) (uint32, uint32, error)
}

// Daemon is the independent unprivileged h2mp-authd service.
type Daemon struct {
	cfg                Config
	logger             logging.Logger
	nowFn              func() time.Time
	monoFn             func() time.Duration
	controlAllowedUIDs map[uint32]struct{}
	peerCred           func(net.Conn) (uint32, uint32, error)
	pki                *PKI
	audit              *auditQueue
	cp                 *cpClient
	offline            *OfflineAccounting
	agentAccounting    *agentAccountingClient

	mu              sync.RWMutex
	instances       map[string]*instanceRuntime
	controlListener *net.UnixListener
	controlInfo     os.FileInfo
	controlServer   *http.Server
	stopAudit       chan struct{}
	auditDone       chan struct{}

	startMu sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
}

type instanceRuntime struct {
	d          *Daemon
	instanceID string
	tenantID   string
	name       string
	port       int
	secretHash string
	publicKey  ed25519.PublicKey

	mu            sync.RWMutex
	cache         *SnapshotCache
	envelope      SignedSnapshot
	limiter       *RateLimiter
	sem           chan struct{}
	listener      net.Listener
	server        *http.Server
	cert          tls.Certificate
	listenerReady bool
	lastErr       string

	successCount     atomic.Uint64
	failureCount     atomic.Uint64
	rateLimitedCount atomic.Uint64
}

type connContextKey struct{}

// New validates config and constructs a daemon (directories/PKI initialized).
func New(cfg Config, opts Options) (*Daemon, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("authd: %w", err)
	}
	if opts.ClockNow == nil {
		opts.ClockNow = time.Now
	}
	if opts.Monotonic == nil {
		start := time.Now()
		opts.Monotonic = func() time.Duration { return time.Since(start) }
	}
	logger := opts.Logger
	if logger == nil {
		var err error
		logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-authd", Version: Version})
		if err != nil {
			return nil, err
		}
	}
	allowedUIDs := make(map[uint32]struct{})
	for _, uid := range opts.ControlAllowedUIDs {
		allowedUIDs[uid] = struct{}{}
	}
	if len(allowedUIDs) == 0 {
		allowedUID := currentEUID()
		if opts.ControlAllowedUID != nil {
			allowedUID = *opts.ControlAllowedUID
		}
		allowedUIDs[allowedUID] = struct{}{}
	}
	peerCred := opts.PeerCred
	if peerCred == nil {
		peerCred = peerCredential
	}
	pki, err := NewPKI(cfg.StateDir, cfg.RuntimeDir, opts.ClockNow)
	if err != nil {
		return nil, err
	}
	audit, err := openAuditQueue(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	offline, err := OpenOfflineAccounting(cfg.StateDir, cfg.reservationPolicy())
	if err != nil {
		return nil, err
	}
	var agentAccounting *agentAccountingClient
	if strings.TrimSpace(cfg.AgentAccountingSocket) != "" {
		agentAccounting = newAgentAccountingClient(cfg.AgentAccountingSocket, time.Second)
	}
	cpTimeout := time.Second
	if cfg.RequestTimeoutSeconds <= 1 {
		cpTimeout = 500 * time.Millisecond
	}
	var cp *cpClient
	if strings.TrimSpace(cfg.CPSocket) != "" {
		cp = newCPClient(cfg.CPSocket, cpTimeout)
	}
	return &Daemon{
		cfg: cfg, logger: logger, nowFn: opts.ClockNow, monoFn: opts.Monotonic,
		controlAllowedUIDs: allowedUIDs, peerCred: peerCred, pki: pki, audit: audit, cp: cp,
		offline: offline, agentAccounting: agentAccounting,
		instances: make(map[string]*instanceRuntime),
		stopAudit: make(chan struct{}), auditDone: make(chan struct{}),
	}, nil
}

// Version is the release build version string (ldflags-overridable).
var Version = buildversion.Build().Version

// Start initializes the control socket, loads cached state, starts cached
// listeners and background audit flushing. It does not block.
func (d *Daemon) Start(ctx context.Context) error {
	d.startMu.Lock()
	defer d.startMu.Unlock()
	if d.started {
		return errors.New("authd: already started")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	d.ctx, d.cancel = context.WithCancel(ctx)
	if _, _, err := d.pki.EnsureCA(); err != nil {
		d.cancel()
		return err
	}
	if err := d.startControl(); err != nil {
		d.cancel()
		return err
	}
	if state, err := d.loadPersistedState(); err == nil && state != nil {
		if _, applyErr := d.applyState(*state, false); applyErr != nil {
			d.logger.Error("authd_cached_state_rejected", "reason", "invalid_state")
		}
	} else if err != nil {
		d.logger.Error("authd_cached_state_unavailable")
	}
	d.wg.Add(1)
	go d.auditLoop()
	d.started = true
	d.logger.Info("authd_started", "state_dir", d.cfg.StateDir, "runtime_dir", d.cfg.RuntimeDir)
	return nil
}

// Close gracefully stops listeners, the control socket and background loops.
func (d *Daemon) Close() error {
	d.startMu.Lock()
	if !d.started {
		d.startMu.Unlock()
		return nil
	}
	d.started = false
	cancel := d.cancel
	d.startMu.Unlock()
	if cancel != nil {
		cancel()
	}
	select {
	case <-d.stopAudit:
	default:
		close(d.stopAudit)
	}
	if d.cp != nil {
		auditCtx, auditCancel := context.WithTimeout(context.Background(), 2*time.Second)
		d.audit.flushAll(auditCtx, d.cp, 2*time.Second)
		auditCancel()
	}
	if d.controlServer != nil {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = d.controlServer.Shutdown(shutdownCtx)
		shutdownCancel()
	}
	if d.controlListener != nil {
		_ = d.controlListener.Close()
	}
	d.mu.Lock()
	for _, rt := range d.instances {
		rt.close()
	}
	d.instances = make(map[string]*instanceRuntime)
	d.mu.Unlock()
	if d.controlInfo != nil {
		if current, err := os.Lstat(d.cfg.ControlSocket); err == nil && os.SameFile(current, d.controlInfo) {
			_ = os.Remove(d.cfg.ControlSocket)
		}
	}
	if d.cp != nil {
		d.cp.Close()
	}
	if d.agentAccounting != nil {
		d.agentAccounting.Close()
	}
	d.wg.Wait()
	d.logger.Info("authd_stopped")
	return nil
}

// Run starts and blocks until ctx is canceled.
func (d *Daemon) Run(ctx context.Context) error {
	if err := d.Start(ctx); err != nil {
		return err
	}
	<-d.ctx.Done()
	return d.Close()
}

func (d *Daemon) auditLoop() {
	defer d.wg.Done()
	defer close(d.auditDone)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	tick := 0
	for {
		select {
		case <-d.stopAudit:
			return
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			tick++
			if err := d.pki.EnsureRuntimeCA(); err != nil {
				d.logger.Error("authd_runtime_ca_failed")
			}
			if d.cp != nil && d.audit.pending() > 0 {
				callCtx, cancel := context.WithTimeout(d.ctx, time.Second)
				err := d.audit.flushOnce(callCtx, d.cp)
				cancel()
				if err != nil && !errors.Is(err, errCPUnavailable) {
					d.logger.Error("authd_audit_flush_failed")
				}
			}
			if tick%4 == 0 {
				d.renewOfflineAccounting()
				if d.cp != nil && d.offline != nil && d.offline.HasPending() {
					d.reconcileOfflineAccounting()
				}
			}
		}
	}
}

func (d *Daemon) renewOfflineAccounting() {
	if d.offline == nil || d.agentAccounting == nil {
		return
	}
	now := d.nowFn().UTC()
	d.mu.RLock()
	ids := make([]string, 0, len(d.instances))
	for id := range d.instances {
		ids = append(ids, id)
	}
	d.mu.RUnlock()
	for _, instanceID := range ids {
		ctx, cancel := context.WithTimeout(d.ctx, time.Second)
		local, err := d.agentAccounting.fetch(ctx, instanceID, now.Add(-d.cfg.reservationPolicy().TTL))
		cancel()
		if err != nil {
			continue
		}
		if err := d.offline.RenewLocalReservations(local, now); err != nil {
			d.logger.Error("authd_offline_reservation_persist_failed")
		}
	}
}

func (d *Daemon) reconcileOfflineAccounting() {
	if d.cp == nil || d.offline == nil {
		return
	}
	reports := d.offline.PendingReports()
	for instanceID, report := range reports {
		if report.TenantID == "" {
			d.mu.RLock()
			if rt := d.instances[instanceID]; rt != nil {
				report.TenantID = rt.tenantID
			}
			d.mu.RUnlock()
		}
		ctx, cancel := context.WithTimeout(d.ctx, time.Second)
		ack, err := d.cp.reconcileOffline(ctx, report)
		cancel()
		if err != nil {
			continue
		}
		if err := d.offline.ApplyAck(instanceID, ack); err != nil {
			d.logger.Error("authd_offline_reconcile_persist_failed")
		}
	}
}

// --- control server ---

func (d *Daemon) startControl() error {
	if err := ensureDir(filepath.Dir(d.cfg.ControlSocket), 0o750); err != nil {
		return err
	}
	if err := d.prepareUnixSocket(d.cfg.ControlSocket); err != nil {
		return err
	}
	addr := &net.UnixAddr{Name: d.cfg.ControlSocket, Net: "unix"}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		return fmt.Errorf("authd: listen control socket: %w", err)
	}
	ln.SetUnlinkOnClose(false)
	if err := os.Chmod(d.cfg.ControlSocket, 0o660); err != nil {
		_ = ln.Close()
		_ = os.Remove(d.cfg.ControlSocket)
		return errors.New("authd: set control socket mode")
	}
	info, err := os.Lstat(d.cfg.ControlSocket)
	if err != nil {
		_ = ln.Close()
		return errors.New("authd: stat control socket")
	}
	d.controlListener = ln
	d.controlInfo = info
	d.controlServer = &http.Server{
		Handler: d, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 * 1024,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, connContextKey{}, c)
		},
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		if err := d.controlServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			d.logger.Error("authd_control_serve_failed")
		}
	}()
	return nil
}

func (d *Daemon) prepareUnixSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("authd: stat control socket")
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return errors.New("authd: control socket path is not a socket")
	}
	conn, dialErr := net.DialTimeout("unix", path, 200*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return errors.New("authd: another authd is already listening")
	}
	if err := os.Remove(path); err != nil {
		return errors.New("authd: remove stale control socket")
	}
	return nil
}

func (d *Daemon) controlPeerAllowed(conn net.Conn) bool {
	uid, _, err := d.peerCred(conn)
	if err != nil {
		return false
	}
	_, ok := d.controlAllowedUIDs[uid]
	return ok
}

// ServeHTTP serves the local CP control endpoints over the protected Unix socket.
func (d *Daemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, _ := r.Context().Value(connContextKey{}).(net.Conn)
	if conn == nil || !d.controlPeerAllowed(conn) {
		writeControlJSON(w, http.StatusForbidden, map[string]string{"error": "peer denied"})
		return
	}
	switch {
	case r.URL.Path == "/health" && r.Method == http.MethodGet:
		writeControlJSON(w, http.StatusOK, d.health())
	case r.URL.Path == "/v1/state" && r.Method == http.MethodPut:
		if !isJSONContentType(r.Header.Get("Content-Type")) {
			writeControlJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "application/json required"})
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, int64(d.cfg.MaxStateBytes)+1))
		if err != nil || len(data) > d.cfg.MaxStateBytes {
			writeControlJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "state body too large"})
			return
		}
		var state AuthdState
		if err := decodeStrictJSON(data, &state, d.cfg.MaxStateBytes, 16); err != nil {
			writeControlJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid state"})
			return
		}
		resp, err := d.applyState(state, true)
		if err != nil {
			d.logger.Error("authd_state_rejected")
			writeControlJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid state"})
			return
		}
		writeControlJSON(w, http.StatusOK, resp)
	default:
		writeControlJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func writeControlJSON(w http.ResponseWriter, status int, value any) {
	data, _ := json.Marshal(value)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func isJSONContentType(value string) bool {
	value = strings.TrimSpace(strings.ToLower(value))
	return value == "application/json" || strings.HasPrefix(value, "application/json;")
}

func (d *Daemon) health() HealthResponse {
	d.mu.RLock()
	runtimes := make([]*instanceRuntime, 0, len(d.instances))
	for _, rt := range d.instances {
		runtimes = append(runtimes, rt)
	}
	d.mu.RUnlock()
	resp := HealthResponse{Ready: true, Instances: make([]InstanceHealth, 0, len(runtimes))}
	for _, rt := range runtimes {
		h := rt.health()
		resp.Instances = append(resp.Instances, h)
	}
	return resp
}

func (d *Daemon) allInstancesReady(instances []InstanceHealth) bool {
	for _, h := range instances {
		if !h.Ready {
			return false
		}
	}
	return true
}

// --- state persistence and listener reconciliation ---

func (d *Daemon) statePath() string { return filepath.Join(d.cfg.StateDir, "state.json") }

func (d *Daemon) loadPersistedState() (*AuthdState, error) {
	info, err := os.Lstat(d.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("authd: cached state not a regular file")
	}
	f, err := os.Open(d.statePath())
	if err != nil {
		return nil, errors.New("authd: open cached state")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(d.cfg.MaxStateBytes)+1))
	if err != nil || len(data) > d.cfg.MaxStateBytes {
		return nil, errors.New("authd: cached state exceeds limit")
	}
	var state AuthdState
	if err := decodeStrictJSON(data, &state, d.cfg.MaxStateBytes, 16); err != nil {
		return nil, errors.New("authd: cached state invalid")
	}
	return &state, nil
}

func (d *Daemon) persistState(revision, publicKey string, instances []AuthdInstanceState) error {
	state := AuthdState{Revision: revision, PublicKey: publicKey, Instances: instances}
	data, err := json.Marshal(state)
	if err != nil {
		return errors.New("authd: encode cached state")
	}
	if len(data) > d.cfg.MaxStateBytes {
		return errors.New("authd: cached state exceeds limit")
	}
	return writeFileAtomic(d.statePath(), data, 0o600)
}

func (d *Daemon) applyState(state AuthdState, persist bool) (StateApplyResponse, error) {
	var resp StateApplyResponse
	if strings.TrimSpace(state.Revision) == "" || len(state.Revision) > 128 || strings.ContainsAny(state.Revision, "\x00\r\n") {
		return resp, errors.New("authd: invalid state revision")
	}
	pub, err := ParseSnapshotPublicKey(state.PublicKey)
	if err != nil {
		return resp, err
	}
	if len(state.Instances) > 256 {
		return resp, errors.New("authd: too many instances")
	}
	desired := make(map[string]AuthdInstanceState, len(state.Instances))
	ports := make(map[int]bool, len(state.Instances))
	for _, inst := range state.Instances {
		if !daemonInstanceIDPattern.MatchString(inst.InstanceID) {
			return resp, errors.New("authd: invalid instance id")
		}
		if !daemonInstanceNamePattern.MatchString(inst.InstanceName) {
			return resp, errors.New("authd: invalid instance name")
		}
		if strings.TrimSpace(inst.TenantID) == "" || len(inst.TenantID) > 64 || strings.ContainsAny(inst.TenantID, "\x00\r\n") {
			return resp, errors.New("authd: invalid tenant id")
		}
		if inst.Port < 1024 || inst.Port > 65535 {
			return resp, errors.New("authd: invalid loopback port")
		}
		if !secretHashPattern.MatchString(inst.SecretHash) {
			return resp, errors.New("authd: invalid callback secret verifier")
		}
		if _, exists := desired[inst.InstanceID]; exists {
			return resp, errors.New("authd: duplicate instance id")
		}
		if ports[inst.Port] {
			return resp, errors.New("authd: duplicate listener port")
		}
		ports[inst.Port] = true
		desired[inst.InstanceID] = inst
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	// Remove instances that are no longer desired.
	for id, rt := range d.instances {
		if _, ok := desired[id]; !ok {
			rt.close()
			delete(d.instances, id)
			d.logger.Info("authd_listener_removed", "instance_id", id)
		}
	}
	var persisted []AuthdInstanceState
	for id, inst := range desired {
		rt := d.instances[id]
		created := false
		if rt == nil {
			rt = &instanceRuntime{
				d: d, instanceID: id, tenantID: inst.TenantID, name: inst.InstanceName, port: inst.Port,
				secretHash: inst.SecretHash, publicKey: pub,
				limiter: NewRateLimiter(d.cfg.RateLimitAttempts, time.Duration(d.cfg.RateLimitWindowSeconds)*time.Second, 4096),
				sem:     make(chan struct{}, d.cfg.MaxConcurrency),
			}
			cache, err := NewSnapshotCache(CacheOptions{
				InstanceID: id, TenantID: inst.TenantID, PublicKey: pub,
				Now: d.nowFn, Monotonic: d.monoFn, MaxSkew: MaxFutureSkewSeconds * time.Second,
			})
			if err != nil {
				return resp, err
			}
			rt.cache = cache
			d.instances[id] = rt
			created = true
		}
		if rt.tenantID != inst.TenantID {
			rt.setError("tenant mismatch")
			d.logger.Error("authd_instance_rejected", "instance_id", id, "reason", "tenant_mismatch")
			continue
		}
		// Public key rotation (rare) rebuilds the cache; otherwise version
		// monotonicity is preserved across updates.
		if !bytesEqual(rt.publicKey, pub) {
			cache, cErr := NewSnapshotCache(CacheOptions{
				InstanceID: id, TenantID: inst.TenantID, PublicKey: pub,
				Now: d.nowFn, Monotonic: d.monoFn, MaxSkew: MaxFutureSkewSeconds * time.Second,
			})
			if cErr != nil {
				rt.setError("cache init failed")
				continue
			}
			rt.mu.Lock()
			rt.cache = cache
			rt.publicKey = append(ed25519.PublicKey(nil), pub...)
			rt.envelope = SignedSnapshot{}
			rt.mu.Unlock()
		}
		rt.mu.Lock()
		rt.name = inst.InstanceName
		rt.secretHash = inst.SecretHash
		prevEnv := rt.envelope
		rt.mu.Unlock()

		sameSnapshot := len(prevEnv.Payload) > 0 && len(inst.Snapshot.Payload) > 0 &&
			prevEnv.Signature == inst.Snapshot.Signature && string(prevEnv.Payload) == string(inst.Snapshot.Payload)
		if !sameSnapshot {
			if err := rt.cache.Apply(inst.Snapshot); err != nil {
				rt.setError(safeSnapshotError(err))
				d.logger.Error("authd_snapshot_rejected", "instance_id", id, "reason", "snapshot_invalid")
			} else {
				rt.mu.Lock()
				rt.envelope = inst.Snapshot
				rt.lastErr = ""
				rt.mu.Unlock()
			}
		} else if created {
			// Cache was fresh only on creation; Apply is required.
			if err := rt.cache.Apply(inst.Snapshot); err != nil {
				rt.setError(safeSnapshotError(err))
			} else {
				rt.mu.Lock()
				rt.envelope = inst.Snapshot
				rt.lastErr = ""
				rt.mu.Unlock()
			}
		}

		cert, err := d.pki.EnsureInstanceCert(id)
		if err != nil {
			rt.setError("tls certificate unavailable")
			d.logger.Error("authd_cert_failed", "instance_id", id)
		} else {
			rt.mu.Lock()
			rt.cert = cert
			rt.mu.Unlock()
		}
		if err := rt.ensureListener(inst.Port); err != nil {
			rt.setError("listener bind failed")
			d.logger.Error("authd_listener_failed", "instance_id", id, "port", inst.Port)
		}
		rt.mu.RLock()
		env := rt.envelope
		port := rt.port
		rt.mu.RUnlock()
		if len(env.Payload) > 0 {
			persisted = append(persisted, AuthdInstanceState{
				InstanceID: id, InstanceName: inst.InstanceName, TenantID: inst.TenantID,
				Port: port, SecretHash: inst.SecretHash, Snapshot: env,
			})
		}
	}
	health := d.healthLocked()
	resp = StateApplyResponse{Revision: state.Revision, Ready: d.allInstancesReady(health), Instances: health}
	if persist {
		if err := d.persistState(state.Revision, state.PublicKey, persisted); err != nil {
			d.logger.Error("authd_state_persist_failed")
		}
	}
	return resp, nil
}

func bytesEqual(a, b []byte) bool { return string(a) == string(b) }

func safeSnapshotError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "signature"):
		return "snapshot signature invalid"
	case strings.Contains(msg, "instance"):
		return "snapshot instance mismatch"
	case strings.Contains(msg, "tenant"):
		return "snapshot tenant mismatch"
	case strings.Contains(msg, "future"):
		return "snapshot issued in future"
	case strings.Contains(msg, "expired"):
		return "snapshot expired"
	case strings.Contains(msg, "monotonic"), strings.Contains(msg, "replay"):
		return "snapshot version not monotonic"
	default:
		return "snapshot invalid"
	}
}

func (d *Daemon) healthLocked() []InstanceHealth {
	out := make([]InstanceHealth, 0, len(d.instances))
	for _, rt := range d.instances {
		out = append(out, rt.health())
	}
	return out
}

func (rt *instanceRuntime) setError(msg string) {
	rt.mu.Lock()
	rt.lastErr = msg
	rt.mu.Unlock()
}

func (rt *instanceRuntime) health() InstanceHealth {
	rt.mu.RLock()
	id, name, port := rt.instanceID, rt.name, rt.port
	ready, lastErr := rt.listenerReady, rt.lastErr
	cache := rt.cache
	rt.mu.RUnlock()
	fresh, _, version, expiresAt := cache.Status()
	if lastErr != "" {
		ready = false
	}
	return InstanceHealth{
		InstanceID: id, InstanceName: name, Port: port, Ready: ready, Error: lastErr,
		SnapshotFresh: fresh, SnapshotVersion: version, SnapshotExpiresAt: expiresAt,
		SuccessCount: rt.successCount.Load(), FailureCount: rt.failureCount.Load(),
		RateLimitedCount: rt.rateLimitedCount.Load(),
	}
}

func (rt *instanceRuntime) ensureListener(port int) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.listener != nil && rt.port == port && rt.listenerReady {
		return nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		// Keep an existing independent listener (if any) operational; report error.
		rt.lastErr = "listener bind failed"
		return err
	}
	oldServer, oldListener := rt.server, rt.listener
	server := &http.Server{
		Handler:           rt,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       2 * time.Second,
		WriteTimeout:      2 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    8 * 1024,
	}
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			rt.mu.RLock()
			cert := rt.cert
			rt.mu.RUnlock()
			if len(cert.Certificate) == 0 {
				return nil, errors.New("authd: certificate unavailable")
			}
			cp := cert
			return &cp, nil
		},
	}
	tlsListener := tls.NewListener(ln, tlsCfg)
	rt.listener = ln
	rt.server = server
	rt.port = port
	rt.listenerReady = true
	rt.lastErr = ""
	rt.d.wg.Add(1)
	go func(s *http.Server, l net.Listener) {
		defer rt.d.wg.Done()
		if err := s.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			rt.d.logger.Error("authd_listener_stopped", "instance_id", rt.instanceID)
		}
	}(server, tlsListener)
	if oldServer != nil || oldListener != nil {
		go func(s *http.Server, l net.Listener) {
			if s != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = s.Shutdown(ctx)
				cancel()
			}
			if l != nil {
				_ = l.Close()
			}
		}(oldServer, oldListener)
	}
	rt.d.logger.Info("authd_listener_started", "instance_id", rt.instanceID, "port", port)
	return nil
}

func (rt *instanceRuntime) close() {
	rt.mu.Lock()
	server, listener := rt.server, rt.listener
	rt.server, rt.listener = nil, nil
	rt.listenerReady = false
	rt.mu.Unlock()
	if server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(ctx)
		cancel()
	}
	if listener != nil {
		_ = listener.Close()
	}
}

// --- callback HTTP handler ---

// ServeHTTP implements the exact pinned Core callback contract for one instance.
func (rt *instanceRuntime) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d := rt.d
	if r.Method != http.MethodPost {
		rt.recordAudit(Decision{Reason: ReasonUnsupportedMethod}, "", "")
		writeCallbackError(w, http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path != "/auth" || r.URL.RawQuery != "" {
		rt.recordAudit(Decision{Reason: ReasonWrongRoute}, "", "")
		writeCallbackError(w, http.StatusNotFound)
		return
	}
	rt.mu.RLock()
	instanceID, tenantID, secretHash := rt.instanceID, rt.tenantID, rt.secretHash
	rt.mu.RUnlock()
	username, password, ok := parseBasicAuthorization(r.Header)
	if !ok || username != instanceID || !VerifyCallbackSecret(password, secretHash) ||
		subtle.ConstantTimeCompare([]byte(username), []byte(instanceID)) != 1 {
		rt.failureCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonUnauthorizedInstance}, "", "")
		writeCallbackError(w, http.StatusUnauthorized)
		return
	}
	if !isJSONContentType(r.Header.Get("Content-Type")) {
		rt.failureCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonUnsupportedMediaType}, "", "")
		writeCallbackError(w, http.StatusUnsupportedMediaType)
		return
	}
	timeout := time.Duration(d.cfg.RequestTimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	r.Body = http.MaxBytesReader(w, r.Body, MaxCallbackBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) > MaxCallbackBodyBytes {
		rt.failureCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonPayloadTooLarge}, "", "")
		writeCallbackError(w, http.StatusRequestEntityTooLarge)
		return
	}
	var wire callbackRequestWire
	if err := decodeStrictJSON(body, &wire, MaxCallbackBodyBytes, 4); err != nil || wire.Addr == nil || wire.Auth == nil || wire.Tx == nil {
		rt.failureCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonMalformedRequest}, "", "")
		writeCallbackError(w, http.StatusBadRequest)
		return
	}
	addr, host, validAddr := validateCallbackAddr(*wire.Addr)
	if !validAddr || len(*wire.Auth) > MaxCallbackAuthBytes || strings.ContainsRune(*wire.Auth, 0) {
		rt.failureCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonMalformedRequest}, "", "")
		writeCallbackError(w, http.StatusBadRequest)
		return
	}
	auth := *wire.Auth
	now := d.nowFn().UTC()
	if !rt.limiter.Check(addr, auth, now) {
		rt.rateLimitedCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonRateLimited}, "", host)
		writeCallbackDecision(w, Decision{Reason: ReasonRateLimited})
		return
	}
	select {
	case rt.sem <- struct{}{}:
		defer func() { <-rt.sem }()
	default:
		rt.failureCount.Add(1)
		rt.recordAudit(Decision{Reason: ReasonInternalError}, "", host)
		writeCallbackError(w, http.StatusServiceUnavailable)
		return
	}
	decision := Decision{Reason: ReasonInternalError}
	decisionID := newEventID()
	if d.cp != nil {
		resp, cpErr := d.cp.decide(ctx, CPDecisionRequest{InstanceID: instanceID, Addr: addr, Auth: auth, Tx: *wire.Tx, DecisionID: decisionID})
		switch {
		case cpErr == nil:
			decision = Decision{
				Allow: resp.Allow, UserID: resp.ID, Username: resp.Username,
				CredentialKind: resp.CredentialKind, CredentialVersion: resp.CredentialVersion, Reason: resp.Reason,
				ReservationID: resp.ReservationID, QuotaAction: resp.QuotaAction,
				ConnectionReservationID: resp.ConnectionReservationID,
			}
			if decision.Allow && decision.UserID == "" {
				decision = Decision{Reason: ReasonInternalError}
			}
		case errors.Is(cpErr, errCPUnavailable):
			// Approved offline fallback: verify signed snapshot until TTL,
			// then enforce signed quotas with Agent-local deltas and durable
			// offline reservations via secure IPC.
			decision = rt.decideOffline(ctx, auth, decisionID)
		default:
			decision = Decision{Reason: ReasonInternalError}
		}
	} else {
		decision = rt.decideOffline(ctx, auth, decisionID)
	}
	if decision.Reason == "" {
		decision.Reason = ReasonInternalError
		decision.Allow = false
	}
	if decision.Allow {
		rt.successCount.Add(1)
	} else {
		rt.failureCount.Add(1)
	}
	_ = tenantID
	rt.recordAudit(decision, auth, host)
	writeCallbackDecision(w, decision)
}

func (rt *instanceRuntime) decideOffline(ctx context.Context, auth, decisionID string) Decision {
	d := rt.d
	rt.mu.RLock()
	cache := rt.cache
	rt.mu.RUnlock()
	issuedAt := cache.IssuedAt()
	local := OfflineLocalState{}
	if d.agentAccounting != nil {
		state, err := d.agentAccounting.fetch(ctx, rt.instanceID, issuedAt)
		if err == nil {
			local = state
		}
	}
	return cache.DecideWithLocal(auth, local, d.cfg.reservationPolicy(), d.offline, decisionID)
}

func (rt *instanceRuntime) recordAudit(decision Decision, auth, host string) {
	// Never store the submitted auth string; auth is accepted only to derive a
	// bounded username hint for internal investigation.
	username := decision.Username
	if username == "" && auth != "" {
		if u, _, ok := strings.Cut(auth, ":"); ok {
			u = strings.ToLower(strings.TrimSpace(u))
			if len(u) > 0 && len(u) <= 64 {
				username = u
			}
		}
	}
	outcome := "failure"
	if decision.Allow {
		outcome = "success"
	} else if decision.Reason == ReasonRateLimited || decision.Reason == ReasonMalformedRequest ||
		decision.Reason == ReasonUnauthorizedInstance || decision.Reason == ReasonUnsupportedMethod ||
		decision.Reason == ReasonWrongRoute || decision.Reason == ReasonUnsupportedMediaType ||
		decision.Reason == ReasonPayloadTooLarge || decision.Reason == ReasonQuotaExceeded ||
		decision.Reason == ReasonAccountingGap || decision.Reason == ReasonAgentAccountingUnavailable ||
		decision.Reason == ReasonConnectionLimitReached || decision.Reason == ReasonConnectionLimitUnavailable ||
		decision.Reason == ReasonUserQuotaExceededStatus {
		outcome = "denied"
	}
	ev := DecisionEvent{
		EventID: newEventID(), InstanceID: rt.instanceID, TenantID: rt.tenantID,
		UserID: decision.UserID, Username: username, Outcome: outcome, Reason: decision.Reason,
		ClientAddr: host, CredentialKind: decision.CredentialKind,
		CredentialVersion: decision.CredentialVersion, ReservationID: decision.ReservationID,
		QuotaAction: decision.QuotaAction, ConnectionReservationID: decision.ConnectionReservationID,
		Timestamp: rt.d.nowFn().UTC(),
	}
	rt.d.audit.enqueue(ev)
}

func newEventID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("authd-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func parseBasicAuthorization(h http.Header) (string, string, bool) {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return "", "", false
	}
	raw := strings.TrimSpace(values[0])
	const prefix = "Basic "
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw[len(prefix):]))
	if err != nil || len(decoded) > 512 {
		return "", "", false
	}
	username, password, ok := strings.Cut(string(decoded), ":")
	if !ok || username == "" || strings.ContainsAny(username, "\x00\r\n") {
		return "", "", false
	}
	return username, password, true
}

func validateCallbackAddr(addr string) (string, string, bool) {
	if addr == "" || len(addr) > MaxCallbackAddrBytes || strings.ContainsAny(addr, "\x00\r\n") {
		return "", "", false
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" {
		return "", "", false
	}
	if net.ParseIP(host) == nil {
		return "", "", false
	}
	p, err := strconvPort(port)
	if err != nil || p < 1 || p > 65535 {
		return "", "", false
	}
	return net.JoinHostPort(host, port), host, true
}

func strconvPort(value string) (int, error) {
	n := 0
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return 0, errors.New("invalid port")
		}
		n = n*10 + int(ch-'0')
		if n > 65535 {
			return 0, errors.New("invalid port")
		}
	}
	if len(value) == 0 {
		return 0, errors.New("invalid port")
	}
	return n, nil
}

func writeCallbackError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"title":"callback request rejected","status":` + fmt.Sprintf("%d", status) + `}`))
}

func writeCallbackDecision(w http.ResponseWriter, decision Decision) {
	allow := decision.Allow && decision.UserID != ""
	id := ""
	if allow {
		id = decision.UserID
	}
	data, _ := json.Marshal(CallbackResponse{OK: allow, ID: id})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
