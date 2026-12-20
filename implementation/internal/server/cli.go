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
	"path/filepath"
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
		case "serve", "bootstrap", "keygen", "version":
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

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	defaults := DefaultConfig()
	listen := fs.String("listen", defaults.ListenAddr, "listen address (loopback default)")
	dbPath := fs.String("db", defaults.DBPath, "SQLite database path")
	masterKey := fs.String("master-key", defaults.MasterKeyPath, "master key file path (must already exist)")
	trustedProxies := fs.String("trusted-proxy", "", "comma-separated CIDRs allowed to supply X-Forwarded-For (disabled by default)")
	tlsCert := fs.String("tls-cert", "", "TLS certificate file (required for non-loopback listeners)")
	tlsKey := fs.String("tls-key", "", "TLS private key file")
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
	logger, err := logging.New(stderr, logging.Options{Level: *logLevel, Service: "h2mp-server", Version: Version})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	cfg := defaults
	cfg.ListenAddr = *listen
	cfg.DBPath = *dbPath
	cfg.MasterKeyPath = *masterKey
	cfg.TrustedProxies = proxies
	cfg.TLSCertFile = *tlsCert
	cfg.TLSKeyFile = *tlsKey
	cfg.Logger = logger
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := New(ctx, cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer func() { _ = srv.Close() }()
	logger.Info("server_started", "listen", cfg.ListenAddr, "tls", cfg.TLSCertFile != "", "db_path", cfg.DBPath)
	if err := srv.Run(ctx); err != nil {
		logger.Error("server_stopped", "error", err.Error())
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	logger.Info("server_shutdown")
	return 0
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
	dbPath := fs.String("db", DefaultConfig().DBPath, "SQLite database path")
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
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := Bootstrap(ctx, BootstrapConfig{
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
