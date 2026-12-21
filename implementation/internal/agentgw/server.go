// Package agentgw implements the Mode A local Control Plane Agent adapter:
// canonical /agent/v1/* JSON endpoints served over a protected Unix socket
// with SO_PEERCRED identity, bounded strict requests and replay protection.
// Remote mTLS enrollment/rotation remains M12.
package agentgw

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

const (
	DefaultSocketPath     = "/run/h2mp/agent.sock"
	DefaultSocketMode     = os.FileMode(0o660)
	DefaultMaxPolls       = 2
	DefaultMaxPollSeconds = 25
)

// DesiredStateProvider serves bounded desired-state config/cert envelopes to
// the authenticated local Agent (M5). Implemented by the application service.
type DesiredStateProvider interface {
	DesiredState(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, generation int64) (agentproto.DesiredStateResponse, error)
}

// UsageIngest applies authenticated Agent usage batches (M7).
type UsageIngest interface {
	IngestUsageBatch(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error)
}

// AccountingTargetsProvider serves per-instance loopback Core stats targets
// (including write-only stats secrets) over the authenticated local socket.
type AccountingTargetsProvider interface {
	BuildAccountingTargets(ctx context.Context, scope domain.TenantScope) (agentproto.AccountingTargetsResponse, error)
}

// Config configures the local Agent adapter. All privileged or network-facing
// behavior is intentionally absent; only the local Unix socket is served.
type Config struct {
	SocketPath        string
	SocketMode        os.FileMode
	AllowedUID        uint32
	AllowedGID        *uint32
	PeerCred          func(net.Conn) (uint32, uint32, error)
	Store             store.Store
	Engine            *ops.Engine
	Clock             domain.Clock
	IDs               domain.IDGenerator
	TenantSlug        string
	ServerName        string
	MaxPollsPerAgent  int
	DesiredState      DesiredStateProvider
	AccountingTargets AccountingTargetsProvider
	Usage             UsageIngest
	Logger            logging.Logger
}

// Server is the local Agent adapter HTTP server.
type Server struct {
	cfg        Config
	logger     logging.Logger
	listener   *net.UnixListener
	socketInfo os.FileInfo
	httpServer *http.Server
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup

	pollMu     sync.Mutex
	activePoll map[string]int
}

type connContextKey struct{}

// NewServer validates config and constructs the adapter. Socket binding is
// deferred to Start/Serve so the caller can manage lifecycle.
func NewServer(cfg Config) (*Server, error) {
	if cfg.SocketPath == "" {
		cfg.SocketPath = DefaultSocketPath
	}
	if !filepath.IsAbs(cfg.SocketPath) {
		return nil, errors.New("agentgw: socket path must be absolute")
	}
	if cfg.SocketMode == 0 {
		cfg.SocketMode = DefaultSocketMode
	}
	if cfg.SocketMode != 0o600 && cfg.SocketMode != 0o660 {
		return nil, errors.New("agentgw: socket mode must be 0600 or 0660")
	}
	if cfg.Store == nil {
		return nil, errors.New("agentgw: store is required")
	}
	if cfg.Engine == nil {
		return nil, errors.New("agentgw: operations engine is required")
	}
	if cfg.Clock == nil {
		cfg.Clock = domain.SystemClock{}
	}
	if cfg.IDs == nil {
		cfg.IDs = domain.NewIDGenerator(cfg.Clock)
	}
	if cfg.TenantSlug == "" {
		cfg.TenantSlug = "default"
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "local"
	}
	if cfg.MaxPollsPerAgent <= 0 || cfg.MaxPollsPerAgent > 8 {
		cfg.MaxPollsPerAgent = DefaultMaxPolls
	}
	logger := cfg.Logger
	if logger == nil {
		var err error
		logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-server"})
		if err != nil {
			return nil, err
		}
	}
	return &Server{cfg: cfg, logger: logger, activePoll: make(map[string]int)}, nil
}

// SocketPath returns the configured socket path.
func (s *Server) SocketPath() string { return s.cfg.SocketPath }

// Start binds the local Unix socket and starts serving.
func (s *Server) Start(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(s.cfg.SocketPath), 0o750); err != nil {
		return fmt.Errorf("agentgw: create socket directory: %w", err)
	}
	if err := verifySocketDirectory(filepath.Dir(s.cfg.SocketPath)); err != nil {
		return fmt.Errorf("agentgw: %w", err)
	}
	if err := s.prepareSocket(); err != nil {
		return err
	}
	addr := &net.UnixAddr{Name: s.cfg.SocketPath, Net: "unix"}
	listener, err := net.ListenUnix("unix", addr)
	if err != nil {
		return fmt.Errorf("agentgw: listen: %w", err)
	}
	listener.SetUnlinkOnClose(false)
	if err := os.Chmod(s.cfg.SocketPath, s.cfg.SocketMode); err != nil {
		_ = listener.Close()
		_ = os.Remove(s.cfg.SocketPath)
		return fmt.Errorf("agentgw: set socket mode: %w", err)
	}
	if s.cfg.AllowedGID != nil {
		// Best-effort on non-Linux; Linux enforces ownership here.
		if err := os.Chown(s.cfg.SocketPath, -1, int(*s.cfg.AllowedGID)); err != nil {
			_ = listener.Close()
			_ = os.Remove(s.cfg.SocketPath)
			return fmt.Errorf("agentgw: set socket group: %w", err)
		}
	}
	info, err := os.Lstat(s.cfg.SocketPath)
	if err != nil {
		_ = listener.Close()
		return fmt.Errorf("agentgw: stat socket: %w", err)
	}
	s.listener = listener
	s.socketInfo = info
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.httpServer = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, connContextKey{}, c)
		},
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := s.httpServer.Serve(listener)
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			s.logger.Error("agentgw_serve_failed")
		}
	}()
	s.logger.Info("agentgw_started", "socket", s.cfg.SocketPath, "socket_mode", fmt.Sprintf("%o", s.cfg.SocketMode))
	return nil
}

func (s *Server) prepareSocket() error {
	info, err := os.Lstat(s.cfg.SocketPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("agentgw: stat socket: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return errors.New("agentgw: existing socket path is not a socket")
	}
	conn, dialErr := net.DialTimeout("unix", s.cfg.SocketPath, 200*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return errors.New("agentgw: another agent adapter is already listening")
	}
	if err := os.Remove(s.cfg.SocketPath); err != nil {
		return fmt.Errorf("agentgw: remove stale socket: %w", err)
	}
	return nil
}

// Close stops the HTTP server and removes only the socket this server created.
func (s *Server) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	if s.httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.httpServer.Shutdown(shutdownCtx)
		cancel()
	}
	if s.listener != nil {
		_ = s.listener.Close()
	}
	s.wg.Wait()
	if s.socketInfo != nil {
		if current, err := os.Lstat(s.cfg.SocketPath); err == nil && os.SameFile(current, s.socketInfo) {
			_ = os.Remove(s.cfg.SocketPath)
		}
	}
	return nil
}

// Serve starts and blocks until ctx is canceled.
func (s *Server) Serve(ctx context.Context) error {
	if err := s.Start(ctx); err != nil {
		return err
	}
	<-s.ctx.Done()
	return s.Close()
}

func (s *Server) now() time.Time { return s.cfg.Clock.Now().UTC() }

func (s *Server) nextID() (domain.ID, error) { return s.cfg.IDs.NewID() }

func (s *Server) peerAllowed(conn net.Conn) (uint32, uint32, bool) {
	credFn := s.cfg.PeerCred
	if credFn == nil {
		credFn = peerCredential
	}
	uid, gid, err := credFn(conn)
	if err != nil {
		return 0, 0, false
	}
	if uid != s.cfg.AllowedUID {
		return uid, gid, false
	}
	if s.cfg.AllowedGID != nil && gid != *s.cfg.AllowedGID {
		return uid, gid, false
	}
	return uid, gid, true
}

func (s *Server) acquirePoll(agentID string) bool {
	s.pollMu.Lock()
	defer s.pollMu.Unlock()
	if s.activePoll[agentID] >= s.cfg.MaxPollsPerAgent {
		return false
	}
	s.activePoll[agentID]++
	return true
}

func (s *Server) releasePoll(agentID string) {
	s.pollMu.Lock()
	defer s.pollMu.Unlock()
	if s.activePoll[agentID] <= 1 {
		delete(s.activePoll, agentID)
		return
	}
	s.activePoll[agentID]--
}

// ensureIdentity returns the tenant scope and local Mode A identity. On
// heartbeat bootstrap the identity is created/reused with the supplied
// versions; other endpoints require a previously heartbeated identity.
func (s *Server) ensureIdentity(ctx context.Context, req *agentproto.HeartbeatRequest) (domain.TenantScope, domain.LocalAgent, error) {
	tenant, err := s.cfg.Store.Tenants().GetBySlug(ctx, s.cfg.TenantSlug)
	if err != nil {
		return domain.TenantScope{}, domain.LocalAgent{}, domain.NewError(agentproto.ProblemTemporarilyUnavail, "local tenant is unavailable")
	}
	if tenant.Status != domain.TenantActive {
		return domain.TenantScope{}, domain.LocalAgent{}, domain.NewError(agentproto.ProblemTemporarilyUnavail, "local tenant is not active")
	}
	scope, err := domain.NewTenantScope(tenant.ID)
	if err != nil {
		return domain.TenantScope{}, domain.LocalAgent{}, err
	}
	agent, err := s.cfg.Store.LocalAgents().GetLocalAgent(ctx, scope)
	if err == nil {
		return scope, agent, nil
	}
	if !domain.IsCode(err, domain.ProblemNotFound) {
		return domain.TenantScope{}, domain.LocalAgent{}, err
	}
	if req == nil {
		return domain.TenantScope{}, domain.LocalAgent{}, domain.NewError(agentproto.ProblemAgentUnauthenticated, "agent identity is not established")
	}
	osName, arch := "linux", "amd64"
	if req.Host != nil {
		if req.Host.OS != "" {
			osName = req.Host.OS
		}
		if req.Host.Arch != "" {
			arch = req.Host.Arch
		}
	}
	agent, err = s.cfg.Engine.EnsureLocalAgent(ctx, s.cfg.TenantSlug, s.cfg.ServerName, req.ProtocolVersion, req.AgentVersion, osName, arch, ops.Capabilities())
	if err != nil {
		return domain.TenantScope{}, domain.LocalAgent{}, err
	}
	return scope, agent, nil
}
