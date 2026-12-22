package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
)

const authdInternalMaxBody = 256 * 1024

// authdInternalServer is the CP-side protected Unix socket that authd uses
// for live decisions and authentication audit event ingestion.
type authdInternalServer struct {
	socketPath string
	socketMode os.FileMode
	allowedUID uint32
	allowedGID *uint32
	peerCred   func(net.Conn) (uint32, uint32, error)
	svc        *app.Service
	logger     logging.Logger
	clock      domain.Clock
	listener   *net.UnixListener
	socketInfo os.FileInfo
	httpServer *http.Server
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
}

type authdConnContextKey struct{}

func newAuthdInternalServer(cfg Config, svc *app.Service, logger logging.Logger) (*authdInternalServer, error) {
	if svc == nil {
		return nil, errors.New("server: authd internal socket requires service")
	}
	if cfg.AuthdSocketPath == "" || !filepath.IsAbs(cfg.AuthdSocketPath) {
		return nil, errors.New("server: authd socket path must be absolute")
	}
	if cfg.AuthdAllowedUID == nil {
		return nil, errors.New("server: authd socket requires an allowed peer UID")
	}
	mode := cfg.AuthdSocketMode
	if mode == 0 {
		mode = 0o660
	}
	if mode != 0o600 && mode != 0o660 {
		return nil, errors.New("server: authd socket mode must be 0600 or 0660")
	}
	peer := cfg.AuthdPeerCred
	if peer == nil {
		peer = peerCredential
	}
	clock := cfg.Clock
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &authdInternalServer{
		socketPath: cfg.AuthdSocketPath, socketMode: mode, allowedUID: *cfg.AuthdAllowedUID,
		allowedGID: cfg.AuthdAllowedGID, peerCred: peer, svc: svc, logger: logger, clock: clock,
	}, nil
}

func (s *authdInternalServer) Start(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(s.socketPath), 0o750); err != nil {
		return fmt.Errorf("server: authd socket directory: %w", err)
	}
	if err := prepareAuthdSocketPath(s.socketPath); err != nil {
		return err
	}
	addr := &net.UnixAddr{Name: s.socketPath, Net: "unix"}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		return fmt.Errorf("server: listen authd socket: %w", err)
	}
	ln.SetUnlinkOnClose(false)
	if err := os.Chmod(s.socketPath, s.socketMode); err != nil {
		_ = ln.Close()
		_ = os.Remove(s.socketPath)
		return errors.New("server: set authd socket mode")
	}
	if s.allowedGID != nil {
		if err := os.Chown(s.socketPath, -1, int(*s.allowedGID)); err != nil {
			_ = ln.Close()
			_ = os.Remove(s.socketPath)
			return errors.New("server: set authd socket group")
		}
	}
	info, err := os.Lstat(s.socketPath)
	if err != nil {
		_ = ln.Close()
		return errors.New("server: stat authd socket")
	}
	s.listener = ln
	s.socketInfo = info
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.httpServer = &http.Server{
		Handler: s, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 * 1024,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, authdConnContextKey{}, c)
		},
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := s.httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			s.logger.Error("authd_internal_serve_failed")
		}
	}()
	return nil
}

func prepareAuthdSocketPath(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("server: stat authd socket")
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return errors.New("server: authd socket path is not a socket")
	}
	conn, dialErr := net.DialTimeout("unix", path, 200*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return errors.New("server: another authd socket server is already listening")
	}
	if err := os.Remove(path); err != nil {
		return errors.New("server: remove stale authd socket")
	}
	return nil
}

func (s *authdInternalServer) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = s.httpServer.Shutdown(ctx)
		cancel()
	}
	if s.listener != nil {
		_ = s.listener.Close()
	}
	s.wg.Wait()
	if s.socketInfo != nil {
		if current, err := os.Lstat(s.socketPath); err == nil && os.SameFile(current, s.socketInfo) {
			_ = os.Remove(s.socketPath)
		}
	}
	return nil
}

func (s *authdInternalServer) peerAllowed(conn net.Conn) bool {
	uid, gid, err := s.peerCred(conn)
	if err != nil || uid != s.allowedUID {
		return false
	}
	if s.allowedGID != nil && gid != *s.allowedGID {
		return false
	}
	return true
}

func authdWriteJSON(w http.ResponseWriter, status int, value any) {
	data, _ := json.Marshal(value)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func (s *authdInternalServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, _ := r.Context().Value(authdConnContextKey{}).(net.Conn)
	if conn == nil || !s.peerAllowed(conn) {
		authdWriteJSON(w, http.StatusForbidden, map[string]string{"error": "peer denied"})
		return
	}
	if r.Method != http.MethodPost {
		authdWriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		authdWriteJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "application/json required"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, authdInternalMaxBody+1))
	if err != nil || len(body) > authdInternalMaxBody {
		authdWriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
		return
	}
	switch r.URL.Path {
	case "/internal/authd/v1/decision":
		var req authd.CPDecisionRequest
		if err := agentproto.DecodeStrict(body, &req, 8); err != nil {
			authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		if err := validateDecisionRequest(req); err != nil {
			authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		resp, err := s.svc.DecideClientAuthWithDecision(r.Context(), req.InstanceID, req.Addr, req.Auth, req.Tx, req.DecisionID)
		if err != nil {
			if domain.IsCode(err, domain.ProblemNotFound) || domain.IsCode(err, domain.ProblemValidationFailed) {
				authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
				return
			}
			authdWriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "decision unavailable"})
			return
		}
		authdWriteJSON(w, http.StatusOK, resp)
	case "/internal/authd/v1/audit":
		var req authd.AuditIngestRequest
		if err := agentproto.DecodeStrict(body, &req, 8); err != nil || len(req.Events) == 0 || len(req.Events) > 100 {
			authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		accepted, err := s.svc.IngestAuthdAuditEvents(r.Context(), req.Events)
		if err != nil {
			if domain.IsCode(err, domain.ProblemValidationFailed) {
				authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
				return
			}
			authdWriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "audit unavailable"})
			return
		}
		authdWriteJSON(w, http.StatusOK, authd.AuditIngestResponse{Accepted: accepted})
	case "/internal/authd/v1/reconcile":
		var req authd.OfflineAccountingReport
		if err := agentproto.DecodeStrict(body, &req, 8); err != nil {
			authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
			return
		}
		ack, err := s.svc.ReconcileOfflineAccounting(r.Context(), req)
		if err != nil {
			if domain.IsCode(err, domain.ProblemValidationFailed) || domain.IsCode(err, domain.ProblemNotFound) {
				authdWriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
				return
			}
			authdWriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "reconcile unavailable"})
			return
		}
		authdWriteJSON(w, http.StatusOK, ack)
	default:
		authdWriteJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func validateDecisionRequest(req authd.CPDecisionRequest) error {
	if _, err := domain.ParseID(req.InstanceID); err != nil {
		return errors.New("invalid instance")
	}
	if req.Addr == "" || len(req.Addr) > authd.MaxCallbackAddrBytes {
		return errors.New("invalid addr")
	}
	if req.Auth == "" || len(req.Auth) > authd.MaxCallbackAuthBytes {
		return errors.New("invalid auth")
	}
	if len(req.DecisionID) > 128 || strings.ContainsAny(req.DecisionID, "\x00\r\n") {
		return errors.New("invalid decision id")
	}
	return nil
}

// authdCoordinator pushes signed state to authd and answers per-instance
// readiness for Core config apply.
type authdCoordinator struct {
	svc       *app.Service
	socket    string
	logger    logging.Logger
	client    *http.Client
	requestCh chan struct{}
	mu        sync.Mutex
	lastResp  *authd.StateApplyResponse
	lastErr   string
}

func newAuthdCoordinator(controlSocket string, svc *app.Service, logger logging.Logger, timeout time.Duration) *authdCoordinator {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", controlSocket)
		},
		DisableCompression: true, MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second,
	}
	return &authdCoordinator{
		svc: svc, socket: controlSocket, logger: logger,
		client: &http.Client{Transport: tr, Timeout: timeout}, requestCh: make(chan struct{}, 1),
	}
}

// Status reports the last authd control-socket synchronization health without
// exposing internal error details.
func (c *authdCoordinator) Status() string {
	if c == nil {
		return "not_configured"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastErr != "" {
		return "unavailable"
	}
	if c.lastResp == nil {
		return "pending"
	}
	return "ok"
}

func (c *authdCoordinator) RequestSync() {
	if c == nil {
		return
	}
	select {
	case c.requestCh <- struct{}{}:
	default:
	}
}

func (c *authdCoordinator) pushState(ctx context.Context, state authd.AuthdState) (authd.StateApplyResponse, error) {
	var out authd.StateApplyResponse
	body, err := json.Marshal(state)
	if err != nil {
		return out, errors.New("encode authd state")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://unix/v1/state", bytes.NewReader(body))
	if err != nil {
		return out, errors.New("build authd state request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return out, errors.New("authd unavailable")
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, authd.MaxControlBodyBytes))
	if readErr != nil {
		return out, errors.New("authd response unreadable")
	}
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("authd rejected state (status %d)", resp.StatusCode)
	}
	if err := agentproto.DecodeStrict(data, &out, 8); err != nil {
		return out, errors.New("authd response invalid")
	}
	return out, nil
}

func (c *authdCoordinator) syncNow(ctx context.Context) (authd.StateApplyResponse, error) {
	var resp authd.StateApplyResponse
	state, err := c.svc.BuildAuthdState(ctx)
	if err != nil {
		return resp, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resp, err = c.pushState(callCtx, state)
	c.mu.Lock()
	if err != nil {
		c.lastErr = err.Error()
	} else {
		c.lastErr = ""
		c.lastResp = &resp
	}
	c.mu.Unlock()
	if err != nil {
		return resp, err
	}
	return resp, nil
}

// EnsureInstance pushes current state and waits for the specific instance
// listener/snapshot readiness reported by authd.
func (c *authdCoordinator) EnsureInstance(ctx context.Context, instanceID string) error {
	resp, err := c.syncNow(ctx)
	if err != nil {
		return err
	}
	for _, inst := range resp.Instances {
		if inst.InstanceID == instanceID {
			if !inst.Ready {
				if inst.Error != "" {
					return fmt.Errorf("authd instance not ready: %s", inst.Error)
				}
				return errors.New("authd instance not ready")
			}
			return nil
		}
	}
	return errors.New("authd instance not configured")
}

func (c *authdCoordinator) run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
		state, err := c.svc.BuildAuthdState(ctx2)
		if err == nil {
			pushCtx, pushCancel := context.WithTimeout(ctx2, 3*time.Second)
			resp, pushErr := c.pushState(pushCtx, state)
			pushCancel()
			c.mu.Lock()
			if pushErr != nil {
				if c.lastErr != pushErr.Error() {
					c.logger.Error("authd_state_sync_failed")
				}
				c.lastErr = pushErr.Error()
			} else {
				c.lastErr = ""
				c.lastResp = &resp
			}
			c.mu.Unlock()
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-c.requestCh:
			continue
		case <-ticker.C:
		}
	}
}
