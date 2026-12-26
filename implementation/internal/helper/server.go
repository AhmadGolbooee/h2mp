package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/logging"
	buildversion "h2mp.local/h2mp/internal/version"
)

// Config configures the root helper. All paths are fixed by the caller/unit;
// no RPC request can change them.
type Config struct {
	SocketPath         string
	SocketDirMode      os.FileMode
	SocketDirGID       *int
	SocketMode         os.FileMode
	SocketGID          *int
	AllowedUID         uint32
	AllowedGID         *uint32
	RootDir            string
	StateDir           string
	AgentStateDir      string
	AuthdRoot          string
	AuthdStateDir      string
	SystemctlPath      string
	NFTablesPath       string
	MaxFrame           int
	MaxContent         int
	MaxConnections     int
	MaxRequestsPerConn int
	RequestTimeout     time.Duration
	CommandTimeout     time.Duration
	Logger             logging.Logger
	RequireRoot        bool
	FileGID            *int
	CoreBinaryPath     string
	CoreUID            *uint32
	CoreGID            *int
	// UpdateApplier is wired by the h2mp-helper composition root to the
	// existing signed Agent installer logic. It applies a verified staged
	// Agent bundle without restarting services; the Agent activates afterward.
	UpdateApplier func(ctx context.Context, updateID, archivePath, publicKeyPath string) (map[string]any, error)
}

// DefaultConfig returns the M3 fixed defaults. The installer/systemd unit must
// set AllowedUID/AllowedGID and paths appropriate to the host.
func DefaultConfig() Config {
	return Config{
		SocketPath:         "/run/h2mp/helper.sock",
		SocketDirMode:      0o750,
		SocketMode:         0o600,
		AllowedUID:         0,
		RootDir:            "/etc/h2mp",
		StateDir:           "/var/lib/h2mp/helper",
		AgentStateDir:      "/var/lib/h2mp-agent",
		AuthdRoot:          "/etc/h2mp-authd",
		AuthdStateDir:      "/var/lib/h2mp-authd",
		SystemctlPath:      "/usr/bin/systemctl",
		NFTablesPath:       "/usr/sbin/nft",
		MaxFrame:           DefaultMaxFrame,
		MaxContent:         DefaultMaxContent,
		MaxConnections:     32,
		MaxRequestsPerConn: DefaultMaxRequests,
		RequestTimeout:     15 * time.Second,
		CommandTimeout:     15 * time.Second,
		RequireRoot:        true,
		CoreBinaryPath:     core.FixedBinaryPath,
	}
}

// Server is the root helper Unix-socket service.
type Server struct {
	cfg        Config
	logger     logging.Logger
	listener   *net.UnixListener
	socketInfo os.FileInfo
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	connSem    chan struct{}
}

// NewServer validates config and prepares fixed directories. It fails closed
// on insecure socket/root/state paths or on missing Linux runtime requirements.
func NewServer(cfg Config) (*Server, error) {
	if cfg.SocketPath == "" {
		cfg.SocketPath = DefaultConfig().SocketPath
	}
	if !filepath.IsAbs(cfg.SocketPath) {
		return nil, errors.New("helper: socket path must be absolute")
	}
	if cfg.SocketDirMode == 0 {
		cfg.SocketDirMode = DefaultConfig().SocketDirMode
	}
	if cfg.SocketMode == 0 {
		cfg.SocketMode = DefaultConfig().SocketMode
	}
	if cfg.RootDir == "" {
		cfg.RootDir = DefaultConfig().RootDir
	}
	if cfg.StateDir == "" {
		cfg.StateDir = DefaultConfig().StateDir
	}
	if cfg.AgentStateDir == "" {
		cfg.AgentStateDir = DefaultConfig().AgentStateDir
	}
	if cfg.AuthdRoot == "" {
		cfg.AuthdRoot = DefaultConfig().AuthdRoot
	}
	if cfg.AuthdStateDir == "" {
		cfg.AuthdStateDir = DefaultConfig().AuthdStateDir
	}
	if cfg.SystemctlPath == "" {
		cfg.SystemctlPath = DefaultConfig().SystemctlPath
	}
	if cfg.NFTablesPath == "" {
		cfg.NFTablesPath = DefaultConfig().NFTablesPath
	}
	if !filepath.IsAbs(cfg.SystemctlPath) || !executablePath(cfg.SystemctlPath) {
		return nil, errors.New("helper: fixed systemctl binary is not executable")
	}
	if !filepath.IsAbs(cfg.NFTablesPath) || !executablePath(cfg.NFTablesPath) {
		return nil, errors.New("helper: fixed nft binary is not executable")
	}
	if cfg.CoreBinaryPath == "" {
		cfg.CoreBinaryPath = core.FixedBinaryPath
	}
	if !filepath.IsAbs(cfg.CoreBinaryPath) || filepath.Clean(cfg.CoreBinaryPath) != cfg.CoreBinaryPath || strings.ContainsRune(cfg.CoreBinaryPath, '\x00') {
		return nil, errors.New("helper: core binary path must be a fixed clean absolute path")
	}
	if cfg.SocketMode != 0o600 && cfg.SocketMode != 0o660 {
		return nil, errors.New("helper: socket mode must be 0600 or 0660")
	}
	if cfg.SocketDirMode&0o022 != 0 {
		return nil, errors.New("helper: socket directory mode must not be group/world writable")
	}
	if cfg.MaxFrame <= 0 {
		cfg.MaxFrame = DefaultMaxFrame
	}
	if cfg.MaxContent <= 0 || cfg.MaxContent > cfg.MaxFrame {
		cfg.MaxContent = DefaultMaxContent
		if cfg.MaxContent > cfg.MaxFrame {
			cfg.MaxContent = cfg.MaxFrame
		}
	}
	if cfg.MaxConnections <= 0 {
		cfg.MaxConnections = DefaultConfig().MaxConnections
	}
	if cfg.MaxRequestsPerConn <= 0 {
		cfg.MaxRequestsPerConn = DefaultMaxRequests
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = DefaultConfig().RequestTimeout
	}
	if cfg.CommandTimeout <= 0 {
		cfg.CommandTimeout = DefaultConfig().CommandTimeout
	}
	if cfg.RequireRoot {
		if uid := currentEUID(); uid != 0 {
			return nil, errors.New("helper: must run as root")
		}
	}
	if _, err := os.Stat(cfg.RootDir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(cfg.RootDir, 0o750); err != nil {
			return nil, fmt.Errorf("helper: create root dir: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("helper: root dir: %w", err)
	}
	if err := ensureSecureDirectory(cfg.RootDir, 0o750); err != nil {
		return nil, err
	}
	if cfg.CoreGID != nil {
		if err := prepareCoreRootDirs(cfg.RootDir, cfg.CoreGID); err != nil {
			return nil, err
		}
	}
	for _, sub := range []string{"instances", "certs"} {
		path := filepath.Join(cfg.RootDir, sub)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(path, 0o700); err != nil {
				return nil, fmt.Errorf("helper: create %s: %w", sub, err)
			}
		}
		if err := ensureSecureDirectory(path, 0o700); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(cfg.StateDir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
			return nil, fmt.Errorf("helper: create state dir: %w", err)
		}
	}
	if err := ensureSecureDirectory(cfg.StateDir, 0o700); err != nil {
		return nil, err
	}
	fwDir := filepath.Join(cfg.StateDir, "firewall")
	if err := os.MkdirAll(fwDir, 0o700); err != nil {
		return nil, fmt.Errorf("helper: create firewall state: %w", err)
	}
	if err := ensureSecureDirectory(fwDir, 0o700); err != nil {
		return nil, err
	}
	dirGID := cfg.SocketDirGID
	if dirGID == nil {
		// Backward compatible default for standalone/test configs that only
		// set a socket group: use it when the helper has to create the dir.
		dirGID = cfg.SocketGID
	}
	if err := ensureSocketDirectory(filepath.Dir(cfg.SocketPath), cfg.SocketDirMode, dirGID); err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		var err error
		logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-helper"})
		if err != nil {
			return nil, err
		}
	}
	return &Server{cfg: cfg, logger: logger}, nil
}

func ensureSecureDirectory(path string, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("helper: stat dir %s: %w", path, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("helper: %s is not a safe directory", path)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("helper: %s is group/world writable", path)
	}
	_ = mode
	return nil
}

func ensureSocketDirectory(path string, mode os.FileMode, gid *int) error {
	if !filepath.IsAbs(path) {
		return errors.New("helper: socket directory must be absolute")
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("helper: socket directory is not safe")
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("helper: socket directory is group/world writable")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(path, mode); err != nil {
			return fmt.Errorf("helper: create socket directory: %w", err)
		}
		if err := os.Chmod(path, mode); err != nil {
			return fmt.Errorf("helper: set socket directory mode: %w", err)
		}
		// Shared runtime directories such as /run/h2mp are owned by the CP
		// unit (h2mp:h2mp). Only set a group when creating a missing directory;
		// never retag an existing shared directory with the helper socket's
		// narrower group, which would make it untraversable by h2mp-authd.
		if gid != nil {
			if err := os.Chown(path, -1, *gid); err != nil {
				return fmt.Errorf("helper: set socket directory group: %w", err)
			}
		}
	} else {
		return fmt.Errorf("helper: stat socket directory: %w", err)
	}
	return nil
}

// Start binds/listens and starts the accept loop. Call Close to stop.
func (s *Server) Start(ctx context.Context) error {
	if err := s.prepareSocket(); err != nil {
		return err
	}
	addr := &net.UnixAddr{Name: s.cfg.SocketPath, Net: "unix"}
	listener, err := net.ListenUnix("unix", addr)
	if err != nil {
		return fmt.Errorf("helper: listen: %w", err)
	}
	s.listener = listener
	s.listener.SetUnlinkOnClose(false)
	if err := os.Chmod(s.cfg.SocketPath, s.cfg.SocketMode); err != nil {
		_ = listener.Close()
		_ = os.Remove(s.cfg.SocketPath)
		return fmt.Errorf("helper: set socket mode: %w", err)
	}
	if s.cfg.SocketGID != nil {
		if err := os.Chown(s.cfg.SocketPath, -1, *s.cfg.SocketGID); err != nil {
			_ = listener.Close()
			_ = os.Remove(s.cfg.SocketPath)
			return fmt.Errorf("helper: set socket group: %w", err)
		}
	}
	info, err := os.Lstat(s.cfg.SocketPath)
	if err != nil {
		_ = listener.Close()
		return fmt.Errorf("helper: stat socket: %w", err)
	}
	s.socketInfo = info
	s.connSem = make(chan struct{}, s.cfg.MaxConnections)
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.restoreFirewallOnStartup()
	s.wg.Add(1)
	go s.acceptLoop()
	s.logger.Info("helper_started", "socket", s.cfg.SocketPath, "socket_mode", fmt.Sprintf("%o", s.cfg.SocketMode))
	return nil
}

func (s *Server) prepareSocket() error {
	info, err := os.Lstat(s.cfg.SocketPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("helper: stat socket: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return errors.New("helper: existing socket path is not a socket")
	}
	if liveSocket(s.cfg.SocketPath, 200*time.Millisecond) {
		return errors.New("helper: another helper is already listening")
	}
	if err := os.Remove(s.cfg.SocketPath); err != nil {
		return fmt.Errorf("helper: remove stale socket: %w", err)
	}
	return nil
}

// Close stops accepting, waits for active connections, and removes the socket
// only if it is still the socket created by this server.
func (s *Server) Close() error {
	if s.cancel != nil {
		s.cancel()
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
	s.logger.Info("helper_stopped")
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

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.logger.Error("helper_accept_failed", "error", err.Error())
			continue
		}
		select {
		case s.connSem <- struct{}{}:
		default:
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = conn.Write(mustEncode(ErrorResponse("", CodeUnavailable, "helper busy")))
			_ = conn.Close()
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() { <-s.connSem }()
			s.handleConnection(conn)
		}()
	}
}

func mustEncode(resp Response) []byte {
	data, err := EncodeResponse(resp)
	if err != nil {
		return []byte(`{"ok":false,"error":{"code":"internal_error","message":"response error"}}` + "\n")
	}
	return data
}

func (s *Server) handleConnection(conn *net.UnixConn) {
	defer conn.Close()
	creds, err := peerCredential(conn)
	if err != nil {
		s.logger.Error("helper_peercred_failed", "error", err.Error())
		_, _ = conn.Write(mustEncode(ErrorResponse("", CodePermissionDenied, "peer credentials unavailable")))
		return
	}
	allowed := creds.UID == s.cfg.AllowedUID && (s.cfg.AllowedGID == nil || creds.GID == *s.cfg.AllowedGID)
	s.logger.Info("helper_peer", "uid", creds.UID, "gid", creds.GID, "pid", creds.PID, "allowed", allowed)
	if !allowed {
		_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
		_, _ = conn.Write(mustEncode(ErrorResponse("", CodePermissionDenied, "peer credentials do not match helper policy")))
		return
	}
	reader := bufio.NewReaderSize(conn, s.cfg.MaxFrame+1)
	for i := 0; i < s.cfg.MaxRequestsPerConn; i++ {
		_ = conn.SetReadDeadline(time.Now().Add(s.cfg.RequestTimeout))
		frame, err := readFrame(reader, s.cfg.MaxFrame)
		if err != nil {
			if errors.Is(err, errFrameTooLarge) {
				_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
				_, _ = conn.Write(mustEncode(ErrorResponse("", CodeFrameTooLarge, "request frame exceeds limit")))
			}
			return
		}
		s.logger.Info("helper_request", "uid", creds.UID, "gid", creds.GID, "bytes", len(frame))
		resp := s.processFrame(s.ctx, frame)
		_ = conn.SetWriteDeadline(time.Now().Add(s.cfg.RequestTimeout))
		if _, err := conn.Write(mustEncode(resp)); err != nil {
			return
		}
	}
}

var errFrameTooLarge = errors.New("frame too large")

func readFrame(reader *bufio.Reader, max int) ([]byte, error) {
	var raw []byte
	for {
		part, err := reader.ReadSlice('\n')
		total := len(raw) + len(part)
		if err == nil {
			frameLen := total - 1
			if frameLen > max {
				return nil, errFrameTooLarge
			}
			raw = append(raw, part...)
			return raw[:len(raw)-1], nil
		}
		if total > max {
			return nil, errFrameTooLarge
		}
		raw = append(raw, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return nil, err
	}
}

func (s *Server) processFrame(ctx context.Context, frame []byte) (resp Response) {
	req, rpcError := decodeStrictFrame(frame, DefaultMaxDepth)
	if rpcError != nil {
		return Response{OK: false, Error: rpcError}
	}
	defer func() {
		if recover() != nil {
			resp = ErrorResponse(req.ID, CodeInternalError, "request failed")
		}
	}()
	start := time.Now()
	result, rpcError := s.dispatch(ctx, req)
	if rpcError != nil {
		s.logger.Info("helper_result", "id", req.ID, "op", req.Op, "outcome", "error", "code", rpcError.Code, "duration_ms", time.Since(start).Milliseconds())
		return ErrorResponse(req.ID, rpcError.Code, rpcError.Message)
	}
	s.logger.Info("helper_result", "id", req.ID, "op", req.Op, "outcome", "ok", "duration_ms", time.Since(start).Milliseconds())
	return SuccessResponse(req.ID, result)
}

func (s *Server) dispatch(ctx context.Context, req parsedRequest) (any, *RPCError) {
	switch req.Op {
	case OpPing:
		var params instanceParams
		if err := decodeParams(req.Params, &params); err != nil || params.Instance != "" {
			return nil, rpcErr(CodeInvalidParams, "ping takes no params")
		}
		return map[string]any{"pong": true, "protocol": ProtocolVersion, "helper_version": Version()}, nil
	case OpStatusGet:
		var params instanceParams
		if err := decodeParams(req.Params, &params); err != nil || validateInstance(params.Instance) != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid instance identifier")
		}
		return s.status(params.Instance), nil
	case OpConfigWrite, OpCertWrite:
		var params writeParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid write params")
		}
		return s.writeFile(ctx, req.Op, params)
	case OpCoreConfigWrite, OpCoreCertWrite:
		var params coreWriteParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid core write params")
		}
		return s.writeCoreFile(ctx, req.Op, params)
	case OpCoreBinaryVerify:
		var params emptyParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid core verify params")
		}
		return s.verifyCoreBinary(ctx)
	case OpServiceStart, OpServiceStop, OpServiceRestart, OpServiceReload, OpServiceStatus:
		var params instanceParams
		if err := decodeParams(req.Params, &params); err != nil || validateInstance(params.Instance) != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid instance identifier")
		}
		return s.service(ctx, req.Op, params.Instance)
	case OpFirewallSnapshot, OpFirewallPlan, OpFirewallApply, OpFirewallRollback, OpFirewallObserve:
		return s.firewall(ctx, req.Op, req.Params)
	case OpNetworkPortCheck:
		return s.networkPortCheck(ctx, req.Params)
	case OpNodeBackupCreate, OpNodeBackupVerify, OpNodeBackupRestore:
		var params nodeBackupParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid node backup params")
		}
		return s.nodeBackup(ctx, req.Op, params)
	case OpNodeUpdateApply:
		var params nodeUpdateParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid node update params")
		}
		return s.nodeUpdateApply(ctx, params)
	case OpNodeUpdateActivate:
		var params emptyParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid update activate params")
		}
		return s.nodeUpdateActivate()
	case OpDiagnosticsRead:
		var params diagnosticsParams
		if err := decodeParams(req.Params, &params); err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid diagnostics params")
		}
		if params.Topic != "helper" {
			return nil, rpcErr(CodeInvalidParams, "diagnostics topic not allowed")
		}
		return map[string]any{
			"helper_version": Version(), "protocol": ProtocolVersion,
			"max_frame": s.cfg.MaxFrame, "max_content": s.cfg.MaxContent,
			"max_connections": s.cfg.MaxConnections, "max_requests_per_conn": s.cfg.MaxRequestsPerConn,
		}, nil
	default:
		return nil, rpcErr(CodeUnknownOp, "operation not allowed")
	}
}

func (s *Server) status(instance string) map[string]any {
	return map[string]any{
		"helper_version": Version(), "protocol": ProtocolVersion,
		"instance": instance, "state": "ready",
	}
}

// Version returns the release build version string (ldflags-overridable).
func Version() string { return buildversion.Build().Version }

func currentEUID() int {
	return os.Geteuid()
}

// logNoSecrets is a small guard used by tests to keep request payloads out of
// logs; operation params/content are intentionally never passed to logging.
func logNoSecrets(message string) string { return strings.TrimSpace(message) }
