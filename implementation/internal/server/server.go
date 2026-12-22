// Package server wires the M2 identity/API service into an HTTP server with
// fail-closed master-key loading, SQLite persistence, TLS enforcement for
// non-loopback listeners and graceful shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentgw"
	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	buildversion "h2mp.local/h2mp/internal/version"
	"h2mp.local/h2mp/internal/web"
)

// Version is the release build version string (ldflags-overridable).
var Version = buildversion.Build().Version

// Config configures the HTTP server.
type Config struct {
	ListenAddr     string
	DBPath         string
	MasterKeyPath  string
	TrustedProxies []netip.Prefix
	TLSCertFile    string
	TLSKeyFile     string
	Version        string
	Logger         logging.Logger
	LogBuffer      *logging.Buffer
	Clock          domain.Clock
	AppConfig      app.Config

	// Mode A local Agent adapter (optional; disabled when AgentSocketPath is empty).
	AgentSocketPath string
	AgentSocketMode os.FileMode
	AgentAllowedUID *uint32
	AgentAllowedGID *uint32
	AgentTenantSlug string
	AgentServerName string
	AgentMaxPolls   int

	// M6 authd local integration (optional; disabled when paths are empty).
	AuthdSocketPath    string
	AuthdSocketMode    os.FileMode
	AuthdAllowedUID    *uint32
	AuthdAllowedGID    *uint32
	AuthdPeerCred      func(net.Conn) (uint32, uint32, error)
	AuthdControlSocket string
	AuthdSyncInterval  time.Duration
}

// DefaultConfig returns secure M2 defaults: loopback HTTP, local SQLite DB and
// the documented master-key file location. The local Agent socket is disabled
// by default to preserve existing server behavior.
func DefaultConfig() Config {
	return Config{
		ListenAddr:      "127.0.0.1:8080",
		DBPath:          "h2mp.db",
		MasterKeyPath:   crypto.DefaultMasterKeyPath,
		Version:         Version,
		AppConfig:       app.DefaultConfig(),
		AgentSocketMode: agentgw.DefaultSocketMode,
		AgentTenantSlug: "default",
		AgentServerName: "local",
		AgentMaxPolls:   agentgw.DefaultMaxPolls,
	}
}

// Server owns the SQLite store, application service and HTTP server.
type Server struct {
	cfg           Config
	store         *sqlite.Store
	svc           *app.Service
	handler       http.Handler
	httpServer    *http.Server
	agent         *agentgw.Server
	authdInternal *authdInternalServer
	authdCoord    *authdCoordinator
	authdSyncStop chan struct{}
}

// IsLoopbackListen reports whether addr binds only to a loopback interface.
func IsLoopbackListen(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false, nil
	}
	return ip.IsLoopback(), nil
}

func validateListener(cfg Config) error {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		return errors.New("server: listen address is required")
	}
	loopback, err := IsLoopbackListen(cfg.ListenAddr)
	if err != nil {
		return err
	}
	hasCert := strings.TrimSpace(cfg.TLSCertFile) != ""
	hasKey := strings.TrimSpace(cfg.TLSKeyFile) != ""
	if hasCert != hasKey {
		return errors.New("server: TLS certificate and key must be configured together")
	}
	if !loopback && !hasCert {
		return errors.New("server: refusing non-loopback plain HTTP; configure TLS certificate and key")
	}
	return nil
}

// New opens the SQLite store, applies migrations, loads the master key (fail
// closed if missing/invalid) and constructs the API handler.
func New(ctx context.Context, cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = DefaultConfig().ListenAddr
	}
	if cfg.DBPath == "" {
		cfg.DBPath = DefaultConfig().DBPath
	}
	if cfg.MasterKeyPath == "" {
		cfg.MasterKeyPath = crypto.DefaultMasterKeyPath
	}
	if cfg.Version == "" {
		cfg.Version = Version
	}
	if err := validateListener(cfg); err != nil {
		return nil, err
	}
	master, err := crypto.LoadMasterKeyFile(cfg.MasterKeyPath)
	if err != nil {
		return nil, fmt.Errorf("server: load master key: %w", err)
	}
	logger := cfg.Logger
	if logger == nil {
		logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-server", Version: cfg.Version})
		if err != nil {
			return nil, err
		}
	}
	st, err := sqlite.Open(ctx, cfg.DBPath, store.Options{Clock: cfg.Clock, Version: cfg.Version})
	if err != nil {
		return nil, fmt.Errorf("server: open database: %w", err)
	}
	if _, err := st.Migrate(ctx, 0); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("server: migrate database: %w", err)
	}
	appCfg := cfg.AppConfig
	if appCfg.PasswordParams == (crypto.PasswordParams{}) {
		appCfg = app.DefaultConfig()
	}
	if appCfg.BackupDir == "" {
		appCfg.BackupDir = filepath.Join(filepath.Dir(cfg.DBPath), "backups")
	}
	if appCfg.RestoreDir == "" {
		appCfg.RestoreDir = filepath.Join(filepath.Dir(cfg.DBPath), "restore-workspace")
	}
	svc, err := app.New(app.Options{
		Store: st, Clock: cfg.Clock, MasterKey: master, Config: appCfg, Version: cfg.Version,
	})
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	apiHandler, err := api.New(svc, api.Config{
		TrustedProxies: cfg.TrustedProxies, Logger: logger, LogBuffer: cfg.LogBuffer, Clock: cfg.Clock,
	})
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	handler := web.New(apiHandler)
	var agentServer *agentgw.Server
	if cfg.AgentSocketPath != "" {
		if cfg.AgentAllowedUID == nil {
			_ = st.Close()
			return nil, errors.New("server: agent socket requires an allowed peer UID")
		}
		if cfg.AgentTenantSlug == "" {
			cfg.AgentTenantSlug = "default"
		}
		if cfg.AgentServerName == "" {
			cfg.AgentServerName = "local"
		}
		agentServer, err = agentgw.NewServer(agentgw.Config{
			SocketPath: cfg.AgentSocketPath, SocketMode: cfg.AgentSocketMode,
			AllowedUID: *cfg.AgentAllowedUID, AllowedGID: cfg.AgentAllowedGID,
			Store: st, Engine: svc.Ops(), Clock: cfg.Clock, IDs: svc.IDs(),
			TenantSlug: cfg.AgentTenantSlug, ServerName: cfg.AgentServerName,
			MaxPollsPerAgent: cfg.AgentMaxPolls, DesiredState: svc,
			AccountingTargets: svc, Usage: svc, Logger: logger,
		})
		if err != nil {
			_ = st.Close()
			return nil, err
		}
	}
	var authdInternal *authdInternalServer
	if cfg.AuthdSocketPath != "" {
		authdInternal, err = newAuthdInternalServer(cfg, svc, logger)
		if err != nil {
			if agentServer != nil {
				_ = agentServer.Close()
			}
			_ = st.Close()
			return nil, err
		}
	}
	var authdCoord *authdCoordinator
	if cfg.AuthdControlSocket != "" {
		authdCoord = newAuthdCoordinator(cfg.AuthdControlSocket, svc, logger, 2*time.Second)
		svc.SetAuthdCoordinator(authdCoord)
	}
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	return &Server{cfg: cfg, store: st, svc: svc, handler: handler, httpServer: httpSrv, agent: agentServer, authdInternal: authdInternal, authdCoord: authdCoord}, nil
}

// Handler returns the API HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

// Service returns the application service.
func (s *Server) Service() *app.Service { return s.svc }

// Store returns the SQLite store.
func (s *Server) Store() *sqlite.Store { return s.store }

// AgentServer returns the optional Mode A local Agent adapter (nil when disabled).
func (s *Server) AgentServer() *agentgw.Server { return s.agent }

// Close closes the local Agent adapter (if any) and underlying database.
func (s *Server) Close() error {
	if s.authdSyncStop != nil {
		close(s.authdSyncStop)
		s.authdSyncStop = nil
	}
	if s.authdInternal != nil {
		_ = s.authdInternal.Close()
	}
	if s.agent != nil {
		_ = s.agent.Close()
	}
	if s.store == nil {
		return nil
	}
	return s.store.Close()
}

// Serve serves on ln (and the optional local Agent socket) until ctx is
// canceled, then shuts down gracefully.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	serveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var agentErrCh chan error
	if s.agent != nil {
		agentErrCh = make(chan error, 1)
		go func() { agentErrCh <- s.agent.Serve(serveCtx) }()
	}
	if s.authdInternal != nil {
		if err := s.authdInternal.Start(serveCtx); err != nil {
			return err
		}
	}
	if s.authdCoord != nil {
		s.authdSyncStop = make(chan struct{})
		interval := s.cfg.AuthdSyncInterval
		if interval <= 0 {
			interval = time.Second
		}
		go s.authdCoord.run(serveCtx, interval)
	}
	// M9 bounded automation: default alert rules/jobs, local metrics sampling,
	// due scheduled jobs. All work is bounded per tick and stops with serveCtx.
	if tenants, err := s.store.Tenants().List(serveCtx); err == nil {
		for _, tenant := range tenants {
			if tenant.Status == domain.TenantActive {
				_ = s.svc.InitializeTenantAutomation(serveCtx, tenant.ID)
			}
		}
	}
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-serveCtx.Done():
				return
			case <-ticker.C:
				callCtx, cancel := context.WithTimeout(serveCtx, 20*time.Second)
				if _, err := s.svc.RunMonitoringTick(callCtx); err != nil && serveCtx.Err() == nil && s.cfg.Logger != nil {
					s.cfg.Logger.Error("monitoring_tick_failed")
				}
				if _, err := s.svc.RunDueScheduledJobs(callCtx, "server"); err != nil && serveCtx.Err() == nil && s.cfg.Logger != nil {
					s.cfg.Logger.Error("scheduled_jobs_tick_failed")
				}
				cancel()
			}
		}
	}()
	// M7 background accounting sweep (expiry/quota/reservation reconciliation).
	go func() {
		interval := s.cfg.AppConfig.AccountingSweepInterval
		if interval <= 0 {
			interval = 30 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-serveCtx.Done():
				return
			case <-ticker.C:
				callCtx, cancel := context.WithTimeout(serveCtx, 30*time.Second)
				if _, err := s.svc.SweepAccounting(callCtx); err != nil && serveCtx.Err() == nil && s.cfg.Logger != nil {
					s.cfg.Logger.Error("accounting_sweep_failed")
				}
				cancel()
			}
		}
	}()
	errCh := make(chan error, 1)
	go func() {
		var err error
		if s.cfg.TLSCertFile != "" {
			err = s.httpServer.ServeTLS(ln, s.cfg.TLSCertFile, s.cfg.TLSKeyFile)
		} else {
			err = s.httpServer.Serve(ln)
		}
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()
	shutdownHTTP := func() error {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		return s.httpServer.Shutdown(shutdownCtx)
	}
	waitAgent := func() error {
		if agentErrCh == nil {
			return nil
		}
		return <-agentErrCh
	}
	select {
	case err := <-errCh:
		cancel()
		agentErr := waitAgent()
		if err == nil {
			err = agentErr
		}
		return err
	case agentErr := <-agentErrCh:
		agentErrCh = nil
		shutdownErr := shutdownHTTP()
		serveErr := <-errCh
		if agentErr != nil {
			return agentErr
		}
		if shutdownErr != nil {
			return shutdownErr
		}
		return serveErr
	case <-ctx.Done():
		shutdownErr := shutdownHTTP()
		serveErr := <-errCh
		cancel()
		agentErr := waitAgent()
		if shutdownErr != nil {
			return shutdownErr
		}
		if serveErr != nil {
			return serveErr
		}
		return agentErr
	}
}

// Run listens on the configured address and serves until ctx is canceled.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("server: listen %s: %w", s.cfg.ListenAddr, err)
	}
	return s.Serve(ctx, ln)
}

// BootstrapConfig configures local-only first-run bootstrap.
type BootstrapConfig struct {
	DBPath           string
	MasterKeyPath    string
	TenantSlug       string
	TenantName       string
	AdminUsername    string
	AdminDisplayName string
	AdminEmail       string
	InstanceName     string
	Version          string
	Clock            domain.Clock
	AppConfig        app.Config
}

// Bootstrap performs local-only first-run initialization and returns the
// one-time Owner credential. It requires an existing master-key file.
func Bootstrap(ctx context.Context, cfg BootstrapConfig) (app.BootstrapResult, error) {
	var result app.BootstrapResult
	if cfg.DBPath == "" {
		cfg.DBPath = DefaultConfig().DBPath
	}
	if cfg.MasterKeyPath == "" {
		cfg.MasterKeyPath = crypto.DefaultMasterKeyPath
	}
	if cfg.Version == "" {
		cfg.Version = Version
	}
	master, err := crypto.LoadMasterKeyFile(cfg.MasterKeyPath)
	if err != nil {
		return result, fmt.Errorf("bootstrap: load master key: %w", err)
	}
	st, err := sqlite.Open(ctx, cfg.DBPath, store.Options{Clock: cfg.Clock, Version: cfg.Version})
	if err != nil {
		return result, fmt.Errorf("bootstrap: open database: %w", err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		return result, fmt.Errorf("bootstrap: migrate database: %w", err)
	}
	appCfg := cfg.AppConfig
	if appCfg.PasswordParams == (crypto.PasswordParams{}) {
		appCfg = app.DefaultConfig()
	}
	svc, err := app.New(app.Options{Store: st, Clock: cfg.Clock, MasterKey: master, Config: appCfg, Version: cfg.Version})
	if err != nil {
		return result, err
	}
	return svc.Bootstrap(ctx, app.BootstrapInput{
		TenantSlug: cfg.TenantSlug, TenantName: cfg.TenantName, AdminUsername: cfg.AdminUsername,
		AdminDisplayName: cfg.AdminDisplayName, AdminEmail: cfg.AdminEmail, InstanceName: cfg.InstanceName,
	})
}
