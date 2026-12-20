package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"strings"
	"syscall"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/logging"
)

func main() {
	os.Exit(Main(os.Args[1:], os.Stdout, os.Stderr))
}

// Main executes the h2mp-helper command line.
func Main(args []string, stdout, stderr io.Writer) int {
	sub := "serve"
	rest := args
	if len(args) > 0 {
		switch args[0] {
		case "serve", "install", "install-core", "version":
			sub = args[0]
			rest = args[1:]
		}
	}
	switch sub {
	case "version":
		_, _ = fmt.Fprintln(stdout, helper.Version())
		return 0
	case "install":
		return runInstall(rest, stdout, stderr)
	case "install-core":
		return runInstallCore(rest, stdout, stderr)
	default:
		return runServe(rest, stdout, stderr)
	}
}

func resolveUser(name string) (uint32, uint32, error) {
	account, err := user.Lookup(name)
	if err != nil {
		return 0, 0, err
	}
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil {
		return 0, 0, err
	}
	gid, err := strconv.ParseUint(account.Gid, 10, 32)
	if err != nil {
		return 0, 0, err
	}
	return uint32(uid), uint32(gid), nil
}

func resolveGroup(name string) (int, error) {
	group, err := user.LookupGroup(name)
	if err != nil {
		return 0, err
	}
	gid, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil {
		return 0, err
	}
	return int(gid), nil
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfg := helper.DefaultConfig()
	socketPath := fs.String("socket", cfg.SocketPath, "fixed helper Unix socket path")
	socketMode := fs.String("socket-mode", "0600", "socket mode (0600 or 0660)")
	socketGID := fs.String("socket-gid", "", "numeric socket group GID (optional)")
	socketGroup := fs.String("socket-group", "", "socket group name (optional)")
	allowedUID := fs.Uint("allowed-uid", 0, "allowed peer UID")
	allowedGID := fs.String("allowed-gid", "", "numeric allowed peer GID (optional)")
	allowedUser := fs.String("allowed-user", "", "allowed peer user name (optional)")
	allowedGroup := fs.String("allowed-group", "", "allowed peer group name (optional)")
	fileGID := fs.String("file-gid", "", "fixed file group GID for writes (optional)")
	coreUser := fs.String("core-user", "", "fixed hysteria core service user for core file ownership (optional)")
	coreGroup := fs.String("core-group", "", "fixed hysteria core service group for core file ownership (optional)")
	coreUID := fs.String("core-uid", "", "numeric core service UID (optional alternative to core-user)")
	coreGID := fs.String("core-gid", "", "numeric core service GID (optional alternative to core-group)")
	rootDir := fs.String("root-dir", cfg.RootDir, "fixed /etc/h2mp root")
	stateDir := fs.String("state-dir", cfg.StateDir, "helper state directory")
	systemctl := fs.String("systemctl", cfg.SystemctlPath, "fixed systemctl binary")
	nft := fs.String("nft", cfg.NFTablesPath, "fixed nftables binary")
	maxFrame := fs.Int("max-frame", cfg.MaxFrame, "maximum request frame bytes")
	maxContent := fs.Int("max-content", cfg.MaxContent, "maximum file content bytes")
	maxConnections := fs.Int("max-connections", cfg.MaxConnections, "maximum concurrent connections")
	requestTimeout := fs.Duration("request-timeout", cfg.RequestTimeout, "per-frame read timeout")
	commandTimeout := fs.Duration("command-timeout", cfg.CommandTimeout, "fixed privileged command timeout")
	logLevel := fs.String("log-level", "info", "debug, info, warn, error")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	mode, err := strconv.ParseUint(*socketMode, 8, 32)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "error: socket-mode must be an octal mode")
		return 2
	}
	resolvedUID := uint32(*allowedUID)
	resolvedGID := (*int)(nil)
	if *allowedUser != "" {
		uid, gid, err := resolveUser(*allowedUser)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup allowed user: %v\n", err)
			return 2
		}
		resolvedUID = uid
		if *allowedGID == "" && *allowedGroup == "" {
			// UID is the primary check; group is optional.
			_ = gid
		}
	}
	if *allowedGID != "" {
		value, err := strconv.Atoi(*allowedGID)
		if err != nil || value < 0 {
			_, _ = fmt.Fprintln(stderr, "error: allowed-gid must be non-negative")
			return 2
		}
		resolvedGID = &value
	}
	if *allowedGroup != "" {
		value, err := resolveGroup(*allowedGroup)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup allowed group: %v\n", err)
			return 2
		}
		resolvedGID = &value
	}
	socketGIDValue := (*int)(nil)
	if *socketGID != "" {
		value, err := strconv.Atoi(*socketGID)
		if err != nil || value < 0 {
			_, _ = fmt.Fprintln(stderr, "error: socket-gid must be non-negative")
			return 2
		}
		socketGIDValue = &value
	}
	if *socketGroup != "" {
		value, err := resolveGroup(*socketGroup)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup socket group: %v\n", err)
			return 2
		}
		socketGIDValue = &value
	}
	fileGIDValue := (*int)(nil)
	if *fileGID != "" {
		value, err := strconv.Atoi(*fileGID)
		if err != nil || value < 0 {
			_, _ = fmt.Fprintln(stderr, "error: file-gid must be non-negative")
			return 2
		}
		fileGIDValue = &value
	}
	resolvedCoreUID := (*uint32)(nil)
	resolvedCoreGID := (*int)(nil)
	if *coreUser != "" {
		uid, gid, err := resolveUser(*coreUser)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup core user: %v\n", err)
			return 2
		}
		resolvedCoreUID = &uid
		value := int(gid)
		resolvedCoreGID = &value
	}
	if *coreUID != "" {
		value, err := strconv.ParseUint(*coreUID, 10, 32)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "error: core-uid must be a non-negative integer")
			return 2
		}
		uid32 := uint32(value)
		resolvedCoreUID = &uid32
	}
	if *coreGroup != "" {
		value, err := resolveGroup(*coreGroup)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup core group: %v\n", err)
			return 2
		}
		resolvedCoreGID = &value
	}
	if *coreGID != "" {
		value, err := strconv.Atoi(*coreGID)
		if err != nil || value < 0 {
			_, _ = fmt.Fprintln(stderr, "error: core-gid must be non-negative")
			return 2
		}
		resolvedCoreGID = &value
	}
	logger, err := logging.New(stderr, logging.Options{Level: *logLevel, Service: "h2mp-helper", Version: helper.Version()})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	cfg.SocketPath = *socketPath
	cfg.SocketMode = os.FileMode(mode)
	cfg.SocketGID = socketGIDValue
	cfg.AllowedUID = resolvedUID
	if resolvedGID != nil {
		value := uint32(*resolvedGID)
		cfg.AllowedGID = &value
	}
	cfg.RootDir = *rootDir
	cfg.StateDir = *stateDir
	cfg.SystemctlPath = *systemctl
	cfg.NFTablesPath = *nft
	cfg.MaxFrame = *maxFrame
	cfg.MaxContent = *maxContent
	cfg.MaxConnections = *maxConnections
	cfg.RequestTimeout = *requestTimeout
	cfg.CommandTimeout = *commandTimeout
	cfg.FileGID = fileGIDValue
	cfg.CoreUID = resolvedCoreUID
	cfg.CoreGID = resolvedCoreGID
	cfg.Logger = logger
	server, err := helper.NewServer(cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.Serve(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_ = stdout
	return 0
}

func runInstallCore(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install-core", flag.ContinueOnError)
	fs.SetOutput(stderr)
	binaryPath := fs.String("binary", "", "verified pinned official Hysteria binary to install")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || strings.TrimSpace(*binaryPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --binary is required")
		return 2
	}
	identity, err := helper.InstallCore(*binaryPath, core.FixedBinaryPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "core installed: %s\nversion: %s\ncommit: %s\nsha256: %s\nsize: %d\n",
		identity.Path, identity.Version.Version, identity.Version.CommitHash, identity.SHA256, identity.Size)
	return 0
}

func runInstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rootDir := fs.String("root-dir", "/etc/h2mp", "fixed config root")
	stateDir := fs.String("state-dir", "/var/lib/h2mp", "state root")
	runtimeDir := fs.String("runtime-dir", "/run/h2mp", "runtime/socket directory")
	systemdDir := fs.String("systemd-dir", "/etc/systemd/system", "systemd unit directory")
	binaryDir := fs.String("binary-dir", "/usr/local/lib/h2mp", "fixed binary directory")
	createUsers := fs.Bool("create-users", false, "create fixed h2mp/h2mp-agent/hysteria service users")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	err := helper.Install(helper.InstallOptions{
		RootDir: *rootDir, StateDir: *stateDir, RuntimeDir: *runtimeDir,
		SystemdDir: *systemdDir, BinaryDir: *binaryDir, CreateUsers: *createUsers, Output: stdout,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
