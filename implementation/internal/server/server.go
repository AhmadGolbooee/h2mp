// Package server wires the M2 identity/API service into an HTTP server with
// fail-closed master-key loading, SQLite persistence, TLS enforcement for
// non-loopback listeners and graceful shutdown.
package server

import (
	"context"
	"crypto/tls"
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
	"h2mp.local/h2mp/internal/agentremote"
	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/store/sqlite"
	buildversion "h2mp.local/h2mp/internal/version"
	"h2mp.local/h2mp/internal/web"
)

// Version is the release build version string (ldflags-overridable).
var Version = buildversion.Build().Version

// Config configures the HTTP server.
type Config struct {
	ListenAddr       string
	DBDriver         string // sqlite (default) or postgres
	PostgresDSN      string // secret; supplied from a 0600 file or environment, never logged
	DBPath           string
	MasterKeyPath    string
	TrustedProxies   []netip.Prefix
	TLSCertFile      string
	TLSKeyFile       string
	// Optional static Cloud Panah demo website served on the main/apex domain
	// via SNI certificate selection on the same HTTPS listener as the panel.
	WebsiteDir      string
	WebsiteHost     string
	WebsiteCertFile string
	WebsiteKeyFile  string
	HTTPRedirectAddr string // optional plain-HTTP listener that redirects to HTTPS
	Version          string
	Logger           logging.Logger
	LogBuffer        *logging.Buffer
	Clock            domain.Clock
	AppConfig        app.Config

	// Mode A local Agent adapter (optional; disabled when AgentSocketPath is empty).
	AgentSocketPath string
	AgentSocketMode os.FileMode
	AgentAllowedUID *uint32
	AgentAllowedGID *uint32
	AgentTenantSlug string
	AgentServerName string
	AgentMaxPolls   int

	// M12 remote mTLS Agent gateway (disabled when AgentListenAddr is empty).
	AgentListenAddr      string
	AgentCADir           string
	AgentCertificateTTL  time.Duration
	AgentRotationOverlap time.Duration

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

// Server owns the persistence store, application service and HTTP servers.
type Server struct {
	cfg            Config
	store          *sqlite.Store // SQLite handle retained for Mode A compatibility; nil in PostgreSQL mode.
	data           store.Store
	dbDriver       string
	svc            *app.Service
	handler        http.Handler
	httpServer     *http.Server
	redirectServer *http.Server
	agent          *agentgw.Server
	remoteAgent    *agentremote.Gateway
	remoteTLS      *tls.Config
	authdInternal  *authdInternalServer
	authdCoord     *authdCoordinator
	authdSyncStop  chan struct{}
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
	if strings.TrimSpace(cfg.HTTPRedirectAddr) != "" {
		if !hasCert {
			return errors.New("server: HTTP redirect listener requires TLS certificate and key")
		}
		if strings.TrimSpace(cfg.HTTPRedirectAddr) == strings.TrimSpace(cfg.ListenAddr) {
			return errors.New("server: HTTP redirect listener must differ from HTTPS listener")
		}
	}
	websiteConfigured := strings.TrimSpace(cfg.WebsiteDir) != "" || strings.TrimSpace(cfg.WebsiteHost) != "" ||
		strings.TrimSpace(cfg.WebsiteCertFile) != "" || strings.TrimSpace(cfg.WebsiteKeyFile) != ""
	if websiteConfigured {
		if !hasCert {
			return errors.New("server: website serving requires the panel TLS certificate/key")
		}
		if strings.TrimSpace(cfg.WebsiteDir) == "" || strings.TrimSpace(cfg.WebsiteHost) == "" ||
			strings.TrimSpace(cfg.WebsiteCertFile) == "" || strings.TrimSpace(cfg.WebsiteKeyFile) == "" {
			return errors.New("server: website-dir, website-host, website-tls-cert and website-tls-key must be configured together")
		}
		if _, err := normalizeWebsiteHost(cfg.WebsiteHost); err != nil {
			return fmt.Errorf("server: %w", err)
		}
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
	var certReloader *certificateReloader
	if strings.TrimSpace(cfg.TLSCertFile) != "" {
		var certErr error
		certReloader, certErr = newCertificateReloader(cfg.TLSCertFile, cfg.TLSKeyFile)
		if certErr != nil {
			return nil, fmt.Errorf("server: load TLS certificate: %w", certErr)
		}
	}
	var websiteReloader *certificateReloader
	var siteHandler *websiteHandler
	if strings.TrimSpace(cfg.WebsiteDir) != "" {
		websiteHost, hostErr := normalizeWebsiteHost(cfg.WebsiteHost)
		if hostErr != nil {
			return nil, fmt.Errorf("server: %w", hostErr)
		}
		cfg.WebsiteHost = websiteHost
		var siteErr error
		siteHandler, siteErr = newWebsiteHandler(cfg.WebsiteDir, websiteHost)
		if siteErr != nil {
			return nil, fmt.Errorf("server: website files: %w", siteErr)
		}
		var certErr error
		websiteReloader, certErr = newCertificateReloader(cfg.WebsiteCertFile, cfg.WebsiteKeyFile)
		if certErr != nil {
			return nil, fmt.Errorf("server: load website TLS certificate: %w", certErr)
		}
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
	driver := strings.ToLower(strings.TrimSpace(cfg.DBDriver))
	if driver == "" {
		driver = "sqlite"
	}
	if driver != "sqlite" && driver != "postgres" {
		return nil, errors.New("server: db driver must be sqlite or postgres")
	}
	var st *sqlite.Store
	var data store.Store
	if driver == "postgres" {
		if strings.TrimSpace(cfg.PostgresDSN) == "" {
			return nil, errors.New("server: PostgreSQL DSN is required for postgres driver")
		}
		pg, openErr := postgres.Open(ctx, cfg.PostgresDSN, store.Options{Clock: cfg.Clock, Version: cfg.Version})
		if openErr != nil {
			return nil, fmt.Errorf("server: open postgres database: %w", openErr)
		}
		data = pg
	} else {
		sqliteStore, openErr := sqlite.Open(ctx, cfg.DBPath, store.Options{Clock: cfg.Clock, Version: cfg.Version})
		if openErr != nil {
			return nil, fmt.Errorf("server: open database: %w", openErr)
		}
		st = sqliteStore
		data = sqliteStore
	}
	if _, migrateErr := data.Migrate(ctx, 0); migrateErr != nil {
		_ = data.Close()
		return nil, fmt.Errorf("server: migrate database: %w", migrateErr)
	}
	// Keep the persisted installation metadata aligned with the live migrated
	// schema and running build (direct deployments and startup migrations may
	// otherwise leave installation.schema_version stale).
	if inst, getErr := data.Installation().Get(ctx); getErr == nil {
		liveSchema, schemaErr := data.SchemaVersion(ctx)
		if schemaErr == nil && (inst.SchemaVersion != liveSchema || (strings.TrimSpace(cfg.Version) != "" && inst.ProductVersion != cfg.Version)) {
			inst.SchemaVersion = liveSchema
			if strings.TrimSpace(cfg.Version) != "" {
				inst.ProductVersion = cfg.Version
			}
			if cfg.Clock != nil {
				inst.UpdatedAt = cfg.Clock.Now().UTC()
			} else {
				inst.UpdatedAt = time.Now().UTC()
			}
			if updateErr := data.Installation().Update(ctx, inst); updateErr != nil {
				_ = data.Close()
				return nil, fmt.Errorf("server: update installation metadata: %w", updateErr)
			}
		}
	} else if !domain.IsCode(getErr, domain.ProblemNotFound) {
		_ = data.Close()
		return nil, fmt.Errorf("server: read installation metadata: %w", getErr)
	}
	appCfg := cfg.AppConfig
	if appCfg.PasswordParams == (crypto.PasswordParams{}) {
		appCfg = app.DefaultConfig()
	}
	if appCfg.BackupDir == "" && driver == "sqlite" {
		appCfg.BackupDir = filepath.Join(filepath.Dir(cfg.DBPath), "backups")
	}
	if appCfg.RestoreDir == "" && driver == "sqlite" {
		appCfg.RestoreDir = filepath.Join(filepath.Dir(cfg.DBPath), "restore-workspace")
	}
	if appCfg.UpdateDir == "" {
		if appCfg.BackupDir != "" {
			appCfg.UpdateDir = filepath.Join(appCfg.BackupDir, "updates")
		} else {
			appCfg.UpdateDir = filepath.Join(filepath.Dir(cfg.DBPath), "updates")
		}
	}
	if strings.TrimSpace(cfg.TLSCertFile) != "" {
		appCfg.PanelTLSCertPath = cfg.TLSCertFile
		appCfg.PanelTLSKeyPath = cfg.TLSKeyFile
	}
	svc, err := app.New(app.Options{
		Store: data, Clock: cfg.Clock, MasterKey: master, Config: appCfg, Version: cfg.Version,
	})
	if err != nil {
		_ = data.Close()
		return nil, err
	}
	apiHandler, err := api.New(svc, api.Config{
		TrustedProxies: cfg.TrustedProxies, Logger: logger, LogBuffer: cfg.LogBuffer, Clock: cfg.Clock,
	})
	if err != nil {
		_ = data.Close()
		return nil, err
	}
	panelHandler := web.New(apiHandler)
	handler := panelHandler
	if siteHandler != nil {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if siteHandler.matches(r) {
				siteHandler.ServeHTTP(w, r)
				return
			}
			panelHandler.ServeHTTP(w, r)
		})
	}
	var agentServer *agentgw.Server
	if cfg.AgentSocketPath != "" {
		if cfg.AgentAllowedUID == nil {
			_ = data.Close()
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
			Store: data, Engine: svc.Ops(), Clock: cfg.Clock, IDs: svc.IDs(),
			TenantSlug: cfg.AgentTenantSlug, ServerName: cfg.AgentServerName,
			MaxPollsPerAgent: cfg.AgentMaxPolls, DesiredState: svc,
			AccountingTargets: svc, Usage: svc, Logger: logger,
		})
		if err != nil {
			_ = data.Close()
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
			_ = data.Close()
			return nil, err
		}
	}
	var authdCoord *authdCoordinator
	if cfg.AuthdControlSocket != "" {
		authdCoord = newAuthdCoordinator(cfg.AuthdControlSocket, svc, logger, 2*time.Second)
		svc.SetAuthdCoordinator(authdCoord)
	}
	var remoteAgent *agentremote.Gateway
	var remoteTLS *tls.Config
	if strings.TrimSpace(cfg.AgentListenAddr) != "" {
		if strings.TrimSpace(cfg.AgentCADir) == "" {
			if agentServer != nil {
				_ = agentServer.Close()
			}
			_ = data.Close()
			return nil, errors.New("server: remote Agent listener requires --agent-ca-dir")
		}
		if cfg.TLSCertFile == "" || cfg.TLSKeyFile == "" {
			if agentServer != nil {
				_ = agentServer.Close()
			}
			_ = data.Close()
			return nil, errors.New("server: remote Agent listener requires TLS certificate and key")
		}
		ca, caErr := agentremote.LoadOrCreateCA(cfg.AgentCADir)
		if caErr != nil {
			if agentServer != nil {
				_ = agentServer.Close()
			}
			_ = data.Close()
			return nil, caErr
		}
		remoteTLS = &tls.Config{GetCertificate: certReloader.GetCertificate, MinVersion: tls.VersionTLS12, ClientAuth: tls.RequestClientCert}
		remoteAgent, err = agentremote.NewGateway(agentremote.Config{
			Store: data, Engine: svc.Ops(), Clock: cfg.Clock, IDs: svc.IDs(), CA: ca,
			HashToken: svc.HashEnrollmentToken, DesiredState: svc, AccountingTargets: svc,
			Usage: svc, AuthdState: svc, BackupKeys: svc, UpdateArtifacts: svc,
			Logger: logger, MaxPollsPerAgent: cfg.AgentMaxPolls,
			CertificateTTL: cfg.AgentCertificateTTL, RotationOverlap: cfg.AgentRotationOverlap,
		})
		if err != nil {
			if agentServer != nil {
				_ = agentServer.Close()
			}
			_ = data.Close()
			return nil, err
		}
	}
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// 150s: synchronous ACME DNS-01 issuance (bounded at 120s upstream)
		// legitimately exceeds 30s; a shorter WriteTimeout closes the
		// connection before the handler's response and the client observes a
		// bare EOF. The wizard's own client timeout (120s) stays the effective
		// bound from the operator's side.
		WriteTimeout:   150 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	if certReloader != nil {
		getCertificate := certReloader.GetCertificate
		if websiteReloader != nil {
			websiteHost := cfg.WebsiteHost
			getCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
				if hello != nil && tlsServerName(hello.ServerName) == websiteHost {
					return websiteReloader.GetCertificate(hello)
				}
				return certReloader.GetCertificate(hello)
			}
		}
		httpSrv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: getCertificate}
	}
	var redirectSrv *http.Server
	if strings.TrimSpace(cfg.HTTPRedirectAddr) != "" {
		// ACME HTTP-01 renewals must work while the redirect listener owns
		// port 80: serve active challenge tokens in-process and redirect all
		// other plaintext requests to HTTPS.
		if svc != nil {
			svc.EnableExternalHTTP01Challenge()
		}
		redirectSrv = &http.Server{
			Addr: cfg.HTTPRedirectAddr,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if serveACMEHTTP01(svc, w, r) {
					return
				}
				redirectToHTTPS(w, r)
			}),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      10 * time.Second,
			IdleTimeout:       30 * time.Second,
			MaxHeaderBytes:    1 << 16,
		}
	}
	return &Server{cfg: cfg, store: st, data: data, dbDriver: driver, svc: svc, handler: handler, httpServer: httpSrv, redirectServer: redirectSrv, agent: agentServer, remoteAgent: remoteAgent, remoteTLS: remoteTLS, authdInternal: authdInternal, authdCoord: authdCoord}, nil
}

// serveACMEHTTP01 answers active HTTP-01 challenge requests from the panel's
// in-process token store. It returns false for any other request so the caller
// can fall back to the HTTPS redirect.
func serveACMEHTTP01(svc *app.Service, w http.ResponseWriter, r *http.Request) bool {
	if svc == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	const prefix = "/.well-known/acme-challenge/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	token := strings.TrimPrefix(r.URL.Path, prefix)
	if token == "" || strings.Contains(token, "/") {
		return false
	}
	value, ok := svc.ACMEHTTP01Token(token)
	if !ok {
		return false
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(value))
	}
	return true
}

// redirectToHTTPS issues a permanent redirect for any plaintext HTTP request,
// preserving host and path and never accepting credentials over plaintext.
func redirectToHTTPS(w http.ResponseWriter, r *http.Request) {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		http.Error(w, "host required", http.StatusBadRequest)
		return
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if strings.ContainsAny(host, "/\\\r\n\x00") {
		http.Error(w, "invalid host", http.StatusBadRequest)
		return
	}
	target := "https://" + host + r.URL.RequestURI()
	http.Redirect(w, r, target, http.StatusPermanentRedirect)
}

// Handler returns the API HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

// Service returns the application service.
func (s *Server) Service() *app.Service { return s.svc }

// Store returns the SQLite store for Mode A compatibility (nil in postgres mode).
func (s *Server) Store() *sqlite.Store { return s.store }

// DataStore returns the active persistence store (SQLite or PostgreSQL).
func (s *Server) DataStore() store.Store { return s.data }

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
	if s.data == nil {
		return nil
	}
	return s.data.Close()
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
	if tenants, err := s.data.Tenants().List(serveCtx); err == nil {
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
				if _, err := s.svc.RunRemoteLifecycleTick(callCtx, "server"); err != nil && serveCtx.Err() == nil && s.cfg.Logger != nil {
					s.cfg.Logger.Error("remote_lifecycle_tick_failed")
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
	var remoteHTTP *http.Server
	var remoteErrCh chan error
	if s.remoteAgent != nil {
		agentLn, listenErr := net.Listen("tcp", s.cfg.AgentListenAddr)
		if listenErr != nil {
			return fmt.Errorf("server: listen remote Agent gateway %s: %w", s.cfg.AgentListenAddr, listenErr)
		}
		tlsLn := tls.NewListener(agentLn, s.remoteTLS)
		remoteHTTP = &http.Server{
			Handler: s.remoteAgent, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
			WriteTimeout: 35 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 1 << 20,
		}
		remoteErrCh = make(chan error, 1)
		go func() {
			err := remoteHTTP.Serve(tlsLn)
			if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
				err = nil
			}
			remoteErrCh <- err
		}()
		s.cfg.Logger.Info("agentgw_remote_started", "listen", s.cfg.AgentListenAddr)
	}
	if s.redirectServer != nil {
		redirectLn, listenErr := net.Listen("tcp", s.cfg.HTTPRedirectAddr)
		if listenErr != nil {
			return fmt.Errorf("server: listen HTTP redirect %s: %w", s.cfg.HTTPRedirectAddr, listenErr)
		}
		go func() {
			if err := s.redirectServer.Serve(redirectLn); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				if s.cfg.Logger != nil {
					s.cfg.Logger.Error("http_redirect_failed")
				}
			}
		}()
		s.cfg.Logger.Info("http_redirect_started", "listen", s.cfg.HTTPRedirectAddr)
	}
	errCh := make(chan error, 1)
	go func() {
		var err error
		if s.cfg.TLSCertFile != "" {
			err = s.httpServer.ServeTLS(ln, "", "")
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
		mainErr := s.httpServer.Shutdown(shutdownCtx)
		if s.redirectServer != nil {
			_ = s.redirectServer.Shutdown(shutdownCtx)
		}
		if remoteHTTP != nil {
			remoteCtx, remoteCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer remoteCancel()
			if remoteErr := remoteHTTP.Shutdown(remoteCtx); remoteErr != nil && mainErr == nil {
				mainErr = remoteErr
			}
		}
		return mainErr
	}
	waitAgent := func() error {
		if agentErrCh == nil {
			return nil
		}
		return <-agentErrCh
	}
	waitRemote := func() error {
		if remoteErrCh == nil {
			return nil
		}
		return <-remoteErrCh
	}
	select {
	case err := <-errCh:
		cancel()
		agentErr := waitAgent()
		remoteErr := waitRemote()
		if err == nil {
			err = agentErr
		}
		if err == nil {
			err = remoteErr
		}
		return err
	case remoteErr := <-remoteErrCh:
		remoteErrCh = nil
		cancel()
		shutdownErr := shutdownHTTP()
		serveErr := <-errCh
		agentErr := waitAgent()
		if remoteErr != nil {
			return remoteErr
		}
		if shutdownErr != nil {
			return shutdownErr
		}
		if serveErr != nil {
			return serveErr
		}
		return agentErr
	case agentErr := <-agentErrCh:
		agentErrCh = nil
		shutdownErr := shutdownHTTP()
		serveErr := <-errCh
		remoteErr := waitRemote()
		if agentErr != nil {
			return agentErr
		}
		if shutdownErr != nil {
			return shutdownErr
		}
		if serveErr != nil {
			return serveErr
		}
		return remoteErr
	case <-ctx.Done():
		shutdownErr := shutdownHTTP()
		serveErr := <-errCh
		cancel()
		agentErr := waitAgent()
		remoteErr := waitRemote()
		if shutdownErr != nil {
			return shutdownErr
		}
		if serveErr != nil {
			return serveErr
		}
		if agentErr != nil {
			return agentErr
		}
		return remoteErr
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
	Driver           string
	PostgresDSN      string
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
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	var st store.Store
	if driver == "postgres" {
		if strings.TrimSpace(cfg.PostgresDSN) == "" {
			return result, errors.New("bootstrap: PostgreSQL DSN is required")
		}
		pg, openErr := postgres.Open(ctx, cfg.PostgresDSN, store.Options{Clock: cfg.Clock, Version: cfg.Version})
		if openErr != nil {
			return result, fmt.Errorf("bootstrap: open postgres database: %w", openErr)
		}
		st = pg
	} else if driver == "sqlite" {
		sqliteStore, openErr := sqlite.Open(ctx, cfg.DBPath, store.Options{Clock: cfg.Clock, Version: cfg.Version})
		if openErr != nil {
			return result, fmt.Errorf("bootstrap: open database: %w", openErr)
		}
		st = sqliteStore
	} else {
		return result, errors.New("bootstrap: db driver must be sqlite or postgres")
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
