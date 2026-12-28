package server

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/logging"
)

// Main executes the h2mp-server command line and returns a process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	sub := "serve"
	rest := args
	if len(args) > 0 {
		switch args[0] {
		case "serve", "bootstrap", "keygen", "rotate-key", "version", "pg-archive":
			sub = args[0]
			rest = args[1:]
		}
	}
	switch sub {
	case "version":
		_, _ = fmt.Fprintln(stdout, Version)
		return 0
	case "keygen":
		return runKeygen(rest, stdout, stderr)
	case "rotate-key":
		return runRotateKey(rest, stdout, stderr)
	case "pg-archive":
		return runPGArchive(rest, stdout, stderr)
	case "bootstrap":
		return runBootstrap(rest, stdout, stderr)
	default:
		return runServe(rest, stdout, stderr)
	}
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q", part)
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

func readSecretFile(path string, max int) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("secret file must be a regular non-symlink file")
	}
	if os.PathSeparator != '\\' && info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("secret file mode must not grant group/world access")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return "", err
	}
	if len(data) > max {
		return "", errors.New("secret file exceeds limit")
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "", errors.New("secret file is empty")
	}
	return value, nil
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	defaults := DefaultConfig()
	listen := fs.String("listen", defaults.ListenAddr, "listen address (loopback default)")
	dbDriver := fs.String("db-driver", "sqlite", "database driver: sqlite or postgres")
	dbPath := fs.String("db", defaults.DBPath, "SQLite database path")
	postgresDSNFile := fs.String("postgres-dsn-file", "", "0600 file containing the PostgreSQL DSN (never passed in argv)")
	masterKey := fs.String("master-key", defaults.MasterKeyPath, "master key file path (must already exist)")
	trustedProxies := fs.String("trusted-proxy", "", "comma-separated CIDRs allowed to supply X-Forwarded-For (disabled by default)")
	tlsCert := fs.String("tls-cert", "", "TLS certificate file (required for non-loopback listeners)")
	tlsKey := fs.String("tls-key", "", "TLS private key file")
	websiteDir := fs.String("website-dir", "", "optional static Cloud Panah website directory served on website-host")
	websiteHost := fs.String("website-host", "", "hostname served by the static Cloud Panah website (separate from the panel hostname)")
	websiteCert := fs.String("website-tls-cert", "", "TLS certificate file for the website hostname")
	websiteKey := fs.String("website-tls-key", "", "TLS private key file for the website hostname")
	httpRedirect := fs.String("http-redirect", "", "optional plain-HTTP listener address that redirects to HTTPS (requires TLS)")
	agentSocket := fs.String("agent-socket", "", "Mode A local Agent Unix socket path (disabled when empty)")
	agentSocketMode := fs.String("agent-socket-mode", "0660", "local Agent socket mode (0600 or 0660)")
	agentAllowedUser := fs.String("agent-allowed-user", "", "OS user allowed to connect to the local Agent socket")
	agentAllowedUID := fs.String("agent-allowed-uid", "", "numeric OS UID allowed to connect to the local Agent socket")
	agentAllowedGID := fs.String("agent-allowed-gid", "", "optional numeric OS GID allowed to connect to the local Agent socket")
	agentTenantSlug := fs.String("agent-tenant-slug", "default", "local Mode A tenant slug")
	agentServerName := fs.String("agent-server-name", "local", "local Mode A server name")
	agentMaxPolls := fs.Int("agent-max-polls", 2, "maximum concurrent long-polls per Agent")
	agentListen := fs.String("agent-listen", "", "remote Agent mTLS HTTPS listen address (disabled when empty)")
	agentCADir := fs.String("agent-ca-dir", "", "directory for the separate Agent client-certificate CA (0600 key)")
	agentCertTTL := fs.Duration("agent-cert-ttl", 30*24*time.Hour, "remote Agent client certificate lifetime")
	agentRotationOverlap := fs.Duration("agent-rotation-overlap", 24*time.Hour, "old Agent certificate overlap after rotation")
	authdSocket := fs.String("authd-socket", "", "Mode A authd internal Unix socket path (disabled when empty)")
	authdSocketMode := fs.String("authd-socket-mode", "0660", "authd internal socket mode (0600 or 0660)")
	authdAllowedUser := fs.String("authd-allowed-user", "", "OS user allowed to connect to the authd internal socket")
	authdAllowedUID := fs.String("authd-allowed-uid", "", "numeric OS UID allowed to connect to the authd internal socket")
	authdAllowedGID := fs.String("authd-allowed-gid", "", "optional numeric OS GID allowed for the authd internal socket")
	authdControlSocket := fs.String("authd-control-socket", "", "authd control Unix socket path for state push (disabled when empty)")
	authdSyncInterval := fs.Duration("authd-sync-interval", time.Second, "authd state synchronization interval")
	logLevel := fs.String("log-level", "info", "log level: debug, info, warn, error")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	proxies, err := parseTrustedProxies(*trustedProxies)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	var allowedUID *uint32
	var allowedGID *uint32
	var socketMode os.FileMode
	if strings.TrimSpace(*agentSocket) != "" {
		mode, err := strconv.ParseUint(strings.TrimSpace(*agentSocketMode), 8, 32)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error: agent-socket-mode must be an octal mode")
			return 2
		}
		socketMode = os.FileMode(mode)
		uidValue := strings.TrimSpace(*agentAllowedUID)
		if userValue := strings.TrimSpace(*agentAllowedUser); userValue != "" {
			if uidValue != "" {
				_, _ = fmt.Fprintln(stderr, "error: specify either agent-allowed-user or agent-allowed-uid, not both")
				return 2
			}
			account, err := user.Lookup(userValue)
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "error: lookup agent allowed user: %v\n", err)
				return 2
			}
			uidValue = account.Uid
		}
		if uidValue == "" {
			_, _ = fmt.Fprintln(stderr, "error: agent socket requires --agent-allowed-user or --agent-allowed-uid")
			return 2
		}
		parsedUID, err := strconv.ParseUint(uidValue, 10, 32)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error: agent-allowed-uid must be a non-negative integer")
			return 2
		}
		uid32 := uint32(parsedUID)
		allowedUID = &uid32
		if rawGID := strings.TrimSpace(*agentAllowedGID); rawGID != "" {
			parsedGID, err := strconv.ParseUint(rawGID, 10, 32)
			if err != nil {
				_, _ = fmt.Fprintln(stderr, "error: agent-allowed-gid must be a non-negative integer")
				return 2
			}
			gid32 := uint32(parsedGID)
			allowedGID = &gid32
		}
	}
	var authdUID *uint32
	var authdGID *uint32
	var authdMode os.FileMode
	if strings.TrimSpace(*authdSocket) != "" {
		mode, err := strconv.ParseUint(strings.TrimSpace(*authdSocketMode), 8, 32)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error: authd-socket-mode must be an octal mode")
			return 2
		}
		authdMode = os.FileMode(mode)
		uidValue := strings.TrimSpace(*authdAllowedUID)
		if userValue := strings.TrimSpace(*authdAllowedUser); userValue != "" {
			if uidValue != "" {
				_, _ = fmt.Fprintln(stderr, "error: specify either authd-allowed-user or authd-allowed-uid, not both")
				return 2
			}
			account, err := user.Lookup(userValue)
			if err != nil {
				_, _ = fmt.Fprintf(stderr, "error: lookup authd allowed user: %v\n", err)
				return 2
			}
			uidValue = account.Uid
		}
		if uidValue == "" {
			_, _ = fmt.Fprintln(stderr, "error: authd socket requires --authd-allowed-user or --authd-allowed-uid")
			return 2
		}
		parsedUID, err := strconv.ParseUint(uidValue, 10, 32)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error: authd-allowed-uid must be a non-negative integer")
			return 2
		}
		uid32 := uint32(parsedUID)
		authdUID = &uid32
		if rawGID := strings.TrimSpace(*authdAllowedGID); rawGID != "" {
			parsedGID, err := strconv.ParseUint(rawGID, 10, 32)
			if err != nil {
				_, _ = fmt.Fprintln(stderr, "error: authd-allowed-gid must be a non-negative integer")
				return 2
			}
			gid32 := uint32(parsedGID)
			authdGID = &gid32
		}
	}
	logBuffer := logging.NewBuffer(500)
	logger, err := logging.New(io.MultiWriter(stderr, logBuffer), logging.Options{Level: *logLevel, Service: "h2mp-server", Version: Version})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	cfg := defaults
	cfg.LogBuffer = logBuffer
	cfg.ListenAddr = *listen
	cfg.DBDriver = strings.ToLower(strings.TrimSpace(*dbDriver))
	cfg.DBPath = *dbPath
	if strings.TrimSpace(*postgresDSNFile) != "" {
		dsn, readErr := readSecretFile(*postgresDSNFile, 8*1024)
		if readErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: read postgres dsn file: %v\n", readErr)
			return 2
		}
		cfg.PostgresDSN = dsn
	}
	cfg.MasterKeyPath = *masterKey
	cfg.TrustedProxies = proxies
	cfg.TLSCertFile = *tlsCert
	cfg.TLSKeyFile = *tlsKey
	cfg.WebsiteDir = strings.TrimSpace(*websiteDir)
	cfg.WebsiteHost = strings.TrimSpace(*websiteHost)
	cfg.WebsiteCertFile = strings.TrimSpace(*websiteCert)
	cfg.WebsiteKeyFile = strings.TrimSpace(*websiteKey)
	cfg.HTTPRedirectAddr = strings.TrimSpace(*httpRedirect)
	cfg.AgentSocketPath = strings.TrimSpace(*agentSocket)
	cfg.AgentSocketMode = socketMode
	cfg.AgentAllowedUID = allowedUID
	cfg.AgentAllowedGID = allowedGID
	cfg.AgentTenantSlug = *agentTenantSlug
	cfg.AgentServerName = *agentServerName
	cfg.AgentMaxPolls = *agentMaxPolls
	cfg.AgentListenAddr = strings.TrimSpace(*agentListen)
	cfg.AgentCADir = strings.TrimSpace(*agentCADir)
	cfg.AgentCertificateTTL = *agentCertTTL
	cfg.AgentRotationOverlap = *agentRotationOverlap
	cfg.AuthdSocketPath = strings.TrimSpace(*authdSocket)
	cfg.AuthdSocketMode = authdMode
	cfg.AuthdAllowedUID = authdUID
	cfg.AuthdAllowedGID = authdGID
	cfg.AuthdControlSocket = strings.TrimSpace(*authdControlSocket)
	cfg.AuthdSyncInterval = *authdSyncInterval
	cfg.Logger = logger
	if applied := applyServeFlagEnvironment(fs, &cfg); applied > 0 {
		logger.Info("serve_flag_environment_applied", "keys", applied)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := New(ctx, cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer func() { _ = srv.Close() }()
	logger.Info("server_started", "listen", cfg.ListenAddr, "tls", cfg.TLSCertFile != "", "db_driver", cfg.DBDriver, "agent_socket_enabled", cfg.AgentSocketPath != "", "remote_agent_enabled", cfg.AgentListenAddr != "")
	if err := srv.Run(ctx); err != nil {
		logger.Error("server_stopped", "error", err.Error())
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	logger.Info("server_shutdown")
	return 0
}

// applyServeFlagEnvironment implements the installer TLS-wiring contract
// (G-1): systemd loads the root-controlled, non-secret flag file
// `/etc/h2mp/server-flags.env` (unit directive `EnvironmentFile=-...`), and
// this fallback maps a fixed allowlist of those variables onto serve config.
// Rules: an explicit command-line flag always wins (detected via fs.Visit, so
// a flag passed with its default value still counts as explicit); absent or
// empty variables change nothing; unknown variables are ignored; no secret
// material is ever read from the environment. The shipped unit deliberately
// omits --listen so the flag file can move the panel to its public listener.
func applyServeFlagEnvironment(fs *flag.FlagSet, cfg *Config) int {
	read := func(key string) string { return strings.TrimSpace(os.Getenv(key)) }
	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	flagSet := func(name string) bool { return setFlags[name] }
	applied := 0
	apply := func(key, target string, set func(string)) {
		value := read(key)
		if value == "" {
			return
		}
		if flagSet(target) {
			return
		}
		set(value)
		applied++
	}
	apply("H2MP_SERVE_LISTEN", "listen", func(v string) { cfg.ListenAddr = v })
	apply("H2MP_SERVE_TLS_CERT", "tls-cert", func(v string) { cfg.TLSCertFile = v })
	apply("H2MP_SERVE_TLS_KEY", "tls-key", func(v string) { cfg.TLSKeyFile = v })
	apply("H2MP_SERVE_WEBSITE_DIR", "website-dir", func(v string) { cfg.WebsiteDir = v })
	apply("H2MP_SERVE_WEBSITE_HOST", "website-host", func(v string) { cfg.WebsiteHost = v })
	apply("H2MP_SERVE_WEBSITE_TLS_CERT", "website-tls-cert", func(v string) { cfg.WebsiteCertFile = v })
	apply("H2MP_SERVE_WEBSITE_TLS_KEY", "website-tls-key", func(v string) { cfg.WebsiteKeyFile = v })
	apply("H2MP_SERVE_HTTP_REDIRECT", "http-redirect", func(v string) { cfg.HTTPRedirectAddr = v })
	apply("H2MP_SERVE_TRUSTED_PROXY", "trusted-proxy", func(v string) {
		prefixes, err := parseTrustedProxies(v)
		if err != nil {
			return
		}
		cfg.TrustedProxies = prefixes
	})
	apply("H2MP_SERVE_AGENT_LISTEN", "agent-listen", func(v string) { cfg.AgentListenAddr = v })
	apply("H2MP_SERVE_AGENT_CA_DIR", "agent-ca-dir", func(v string) { cfg.AgentCADir = v })
	return applied
}

func runKeygen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("path", crypto.DefaultMasterKeyPath, "master key file path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if filepath.Clean(*path) == "" {
		_, _ = fmt.Fprintln(stderr, "error: key path is required")
		return 2
	}
	if _, err := os.Stat(*path); err == nil {
		_, _ = fmt.Fprintln(stderr, "error: master key file already exists; refusing to overwrite")
		return 1
	} else if !errors.Is(err, os.ErrNotExist) {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if _, err := crypto.GenerateMasterKeyFile(*path); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "master key written to %s (mode 0600 on POSIX)\n", *path)
	return 0
}

func runBootstrap(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bootstrap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbDriver := fs.String("db-driver", "sqlite", "database driver: sqlite or postgres")
	dbPath := fs.String("db", DefaultConfig().DBPath, "SQLite database path")
	postgresDSNFile := fs.String("postgres-dsn-file", "", "0600 file containing the PostgreSQL DSN")
	masterKey := fs.String("master-key", crypto.DefaultMasterKeyPath, "master key file path (must already exist)")
	tenantSlug := fs.String("tenant-slug", "default", "default tenant slug")
	tenantName := fs.String("tenant-name", "", "tenant display name")
	username := fs.String("username", "owner", "initial Owner username")
	displayName := fs.String("display-name", "", "initial Owner display name")
	email := fs.String("email", "", "initial Owner email")
	instanceName := fs.String("instance-name", "", "installation display name")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dsn := ""
	if strings.TrimSpace(*postgresDSNFile) != "" {
		value, readErr := readSecretFile(*postgresDSNFile, 8*1024)
		if readErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: read postgres dsn file: %v\n", readErr)
			return 2
		}
		dsn = value
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := Bootstrap(ctx, BootstrapConfig{
		Driver: strings.ToLower(strings.TrimSpace(*dbDriver)), PostgresDSN: dsn,
		DBPath: *dbPath, MasterKeyPath: *masterKey, TenantSlug: *tenantSlug, TenantName: *tenantName,
		AdminUsername: *username, AdminDisplayName: *displayName, AdminEmail: *email, InstanceName: *instanceName,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "installation_id: %s\n", result.InstallationID)
	_, _ = fmt.Fprintf(stdout, "tenant_id: %s\n", result.TenantID)
	_, _ = fmt.Fprintf(stdout, "tenant_slug: %s\n", result.TenantSlug)
	_, _ = fmt.Fprintf(stdout, "admin_username: %s\n", result.AdminUsername)
	_, _ = fmt.Fprintf(stdout, "one_time_password: %s\n", result.OneTimePassword)
	_, _ = fmt.Fprintf(stdout, "expires_at: %s\n", result.ExpiresAt.UTC().Format(time.RFC3339))
	_, _ = fmt.Fprintln(stdout, "Store this one-time password now; it is shown only once and must be changed at first login.")
	return 0
}
