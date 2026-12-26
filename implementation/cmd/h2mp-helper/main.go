package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/install"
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
		case "serve", "install", "install-core", "upgrade", "uninstall", "doctor", "status", "version":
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
	case "upgrade":
		return runUpgrade(rest, stdout, stderr)
	case "uninstall":
		return runUninstall(rest, stdout, stderr)
	case "doctor":
		return runDoctor(rest, stdout, stderr)
	case "status":
		return runStatus(rest, stdout, stderr)
	default:
		return runServe(rest, stdout, stderr)
	}
}

func ttyWriter(w io.Writer) io.Writer {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return nil
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	return f
}

func secretWriterFromFD(fd int) (io.Writer, error) {
	if fd <= 0 {
		return nil, nil
	}
	f := os.NewFile(uintptr(fd), "secret-fd")
	if f == nil {
		return nil, fmt.Errorf("invalid secret fd %d", fd)
	}
	return f, nil
}

func writeResult(stdout io.Writer, jsonOut bool, value any, text string) {
	if jsonOut {
		raw, _ := json.Marshal(value)
		_, _ = fmt.Fprintln(stdout, string(raw))
		return
	}
	_, _ = fmt.Fprintln(stdout, text)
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
	socketDirGID := fs.String("socket-dir-gid", "", "numeric group GID for a newly created socket directory (optional)")
	socketDirGroup := fs.String("socket-dir-group", "", "group name for a newly created socket directory (optional)")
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
	agentStateDir := fs.String("agent-state-dir", cfg.AgentStateDir, "fixed Agent state directory (node backups)")
	authdRoot := fs.String("authd-root", cfg.AuthdRoot, "fixed authd config root (node backups)")
	authdStateDir := fs.String("authd-state-dir", cfg.AuthdStateDir, "fixed authd state directory (node backups)")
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
	socketDirGIDValue := (*int)(nil)
	if *socketDirGID != "" {
		value, err := strconv.Atoi(*socketDirGID)
		if err != nil || value < 0 {
			_, _ = fmt.Fprintln(stderr, "error: socket-dir-gid must be non-negative")
			return 2
		}
		socketDirGIDValue = &value
	}
	if *socketDirGroup != "" {
		value, err := resolveGroup(*socketDirGroup)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: lookup socket directory group: %v\n", err)
			return 2
		}
		socketDirGIDValue = &value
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
	cfg.SocketDirGID = socketDirGIDValue
	cfg.SocketGID = socketGIDValue
	cfg.AllowedUID = resolvedUID
	if resolvedGID != nil {
		value := uint32(*resolvedGID)
		cfg.AllowedGID = &value
	}
	cfg.RootDir = *rootDir
	cfg.StateDir = *stateDir
	cfg.AgentStateDir = *agentStateDir
	cfg.AuthdRoot = *authdRoot
	cfg.AuthdStateDir = *authdStateDir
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
	installOpts := install.DefaultOptions()
	installOpts.ConfigRoot = cfg.RootDir
	installOpts.AgentConfigPath = filepath.Join(cfg.RootDir, "agent.json")
	stateRoot := cfg.StateDir
	if filepath.Base(filepath.Clean(stateRoot)) == "helper" {
		stateRoot = filepath.Dir(filepath.Clean(stateRoot))
	}
	installOpts.StateRoot = stateRoot
	installOpts.AgentStateRoot = cfg.AgentStateDir
	installOpts.AuthdRoot = cfg.AuthdRoot
	installOpts.AuthdStateRoot = cfg.AuthdStateDir
	installOpts.RuntimeRoot = filepath.Dir(cfg.SocketPath)
	installOpts.AuthdRuntimeRoot = "/run/h2mp-authd"
	installOpts.AgentRuntimeRoot = "/run/h2mp-agent"
	installOpts.SystemdRoot = "/etc/systemd/system"
	installOpts.BinaryRoot = "/usr/local/lib/h2mp"
	installOpts.CLIBinDir = "/usr/local/bin"
	cfg.UpdateApplier = func(ctx context.Context, updateID, archivePath, publicKeyPath string) (map[string]any, error) {
		result, err := install.ApplyAgentUpdateStage(ctx, installOpts, archivePath, publicKeyPath)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"version": result.Version, "commit": result.Commit, "channel": result.Channel,
			"core_installed_sha256": result.CoreInstalledSHA256, "manifest_sha256": result.ManifestSHA256,
			"restart_required": true,
		}, nil
	}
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
	cliBinDir := fs.String("cli-bin-dir", "/usr/local/bin", "CLI binary directory")
	createUsers := fs.Bool("create-users", false, "legacy M3 install: create fixed service users")
	bundle := fs.String("bundle", "", "verified signed release bundle directory")
	publicKey := fs.String("public-key", "", "trusted Ed25519 release public key file")
	start := fs.Bool("start", true, "enable and start H2MP services")
	bootstrap := fs.Bool("bootstrap", true, "perform first-run administrator bootstrap")
	secretFD := fs.Int("secret-fd", 0, "write one-time admin credential to this file descriptor")
	adminUsername := fs.String("admin-username", "owner", "initial Owner username")
	adminDisplayName := fs.String("admin-display-name", "", "initial Owner display name")
	adminEmail := fs.String("admin-email", "", "initial Owner email")
	tenantSlug := fs.String("tenant-slug", "default", "default tenant slug")
	tenantName := fs.String("tenant-name", "", "default tenant name")
	instanceName := fs.String("instance-name", "", "installation display name")
	jsonOut := fs.Bool("json", false, "emit JSON result (never contains secrets)")
	mode := fs.String("mode", "standalone", "install mode: standalone or agent")
	panelOnly := fs.Bool("panel-only", false, "control-plane-only install: no local Agent service/binary or Hysteria core (wizard profile control-plane, decision D4)")
	controlPlaneURL := fs.String("control-plane-url", "", "Control Plane HTTPS URL (agent mode)")
	cpCAFile := fs.String("cp-ca-file", "", "pinned Control Plane TLS CA PEM file (agent mode)")
	tokenFile := fs.String("enrollment-token-file", "", "0600 file containing one-time enrollment token (agent mode)")
	tokenFD := fs.Int("enrollment-token-fd", 0, "read one-time enrollment token from this file descriptor (agent mode)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	installMode := strings.ToLower(strings.TrimSpace(*mode))
	if installMode != "standalone" && installMode != "agent" {
		_, _ = fmt.Fprintln(stderr, "error: --mode must be standalone or agent")
		return 2
	}
	if installMode == "agent" && *panelOnly {
		_, _ = fmt.Fprintln(stderr, "error: --panel-only is only valid for standalone installs")
		return 2
	}
	if installMode == "agent" {
		if strings.TrimSpace(*bundle) == "" || strings.TrimSpace(*publicKey) == "" {
			_, _ = fmt.Fprintln(stderr, "error: Agent install requires --bundle and --public-key")
			return 2
		}
		if *tokenFile != "" && *tokenFD > 0 {
			_, _ = fmt.Fprintln(stderr, "error: use only one of --enrollment-token-file or --enrollment-token-fd")
			return 2
		}
		opts := install.DefaultOptions()
		opts.BundleDir = *bundle
		opts.PublicKeyPath = *publicKey
		opts.ConfigRoot = *rootDir
		opts.AgentConfigPath = filepath.Join(*rootDir, "agent.json")
		opts.StateRoot = *stateDir
		opts.MetadataPath = filepath.Join(*stateDir, "install.json")
		opts.RuntimeRoot = *runtimeDir
		opts.SystemdRoot = *systemdDir
		opts.BinaryRoot = *binaryDir
		opts.CLIBinDir = *cliBinDir
		opts.Start = *start
		opts.Output = stdout
		if *jsonOut {
			opts.Output = stderr
		}
		opts.ControlPlaneURL = strings.TrimSpace(*controlPlaneURL)
		opts.CPCAPath = strings.TrimSpace(*cpCAFile)
		opts.EnrollmentTokenPath = strings.TrimSpace(*tokenFile)
		if *tokenFD > 0 {
			f := os.NewFile(uintptr(*tokenFD), "enrollment-token-fd")
			if f == nil {
				_, _ = fmt.Fprintln(stderr, "error: invalid enrollment-token-fd")
				return 2
			}
			data, readErr := io.ReadAll(io.LimitReader(f, 1025))
			_ = f.Close()
			if readErr != nil || len(data) > 1024 {
				_, _ = fmt.Fprintln(stderr, "error: could not read enrollment token from fd")
				return 2
			}
			opts.EnrollmentTokenBytes = data
		}
		result, err := install.InstallAgent(context.Background(), opts)
		for i := range opts.EnrollmentTokenBytes {
			opts.EnrollmentTokenBytes[i] = 0
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		writeResult(stdout, *jsonOut, result, fmt.Sprintf("installed agent version=%s core_sha256=%s services_started=%v", result.Version, result.CoreInstalledSHA256, result.ServicesStarted))
		return 0
	}
	if strings.TrimSpace(*controlPlaneURL) != "" || strings.TrimSpace(*cpCAFile) != "" || strings.TrimSpace(*tokenFile) != "" || *tokenFD > 0 {
		_, _ = fmt.Fprintln(stderr, "error: Agent enrollment/Control Plane flags require --mode agent")
		return 2
	}
	if strings.TrimSpace(*bundle) == "" {
		// Legacy M3 directory/unit slice (used by M3 tests and custom harnesses).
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
	opts := install.DefaultOptions()
	opts.BundleDir = *bundle
	opts.PublicKeyPath = *publicKey
	opts.ConfigRoot = *rootDir
	opts.AgentConfigPath = filepath.Join(*rootDir, "agent.json")
	opts.StateRoot = *stateDir
	opts.DBPath = filepath.Join(*stateDir, "h2mp.db")
	opts.MasterKeyPath = filepath.Join(*stateDir, "master.key")
	opts.MetadataPath = filepath.Join(*stateDir, "install.json")
	opts.RuntimeRoot = *runtimeDir
	opts.SystemdRoot = *systemdDir
	opts.BinaryRoot = *binaryDir
	opts.CLIBinDir = *cliBinDir
	opts.Start = *start
	opts.Bootstrap = *bootstrap
	opts.PanelOnly = *panelOnly
	opts.AdminUsername = *adminUsername
	opts.AdminDisplayName = *adminDisplayName
	opts.AdminEmail = *adminEmail
	opts.TenantSlug = *tenantSlug
	opts.TenantName = *tenantName
	opts.InstanceName = *instanceName
	opts.Output = stdout
	if *jsonOut {
		opts.Output = stderr
	}
	if *secretFD > 0 {
		writer, err := secretWriterFromFD(*secretFD)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		opts.SecretWriter = writer
	} else if tty := ttyWriter(stdout); tty != nil {
		// TTY-only one-time secret delivery; non-interactive runs must use --secret-fd.
		opts.SecretWriter = tty
	}
	result, err := install.Install(context.Background(), opts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	writeResult(stdout, *jsonOut, result, fmt.Sprintf("installed version=%s schema=%d core_sha256=%s services_started=%v", result.Version, result.SchemaVersion, result.CoreInstalledSHA256, result.ServicesStarted))
	return 0
}

func runUpgrade(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bundle := fs.String("bundle", "", "verified signed release bundle directory")
	publicKey := fs.String("public-key", "", "trusted Ed25519 release public key file")
	start := fs.Bool("start", true, "start services after upgrade")
	rollback := fs.Bool("rollback", false, "explicit rollback using --backup and --snapshot-dir")
	backupPath := fs.String("backup", "", "pre-upgrade encrypted backup archive")
	snapshotDir := fs.String("snapshot-dir", "", "pre-upgrade binary/unit snapshot directory")
	confirm := fs.Bool("confirm", false, "confirm explicit rollback")
	mode := fs.String("mode", "standalone", "upgrade mode: standalone or agent")
	panelOnly := fs.Bool("panel-only", false, "upgrade a control-plane-only installation (must match installed metadata)")
	jsonOut := fs.Bool("json", false, "emit JSON result")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	upgradeMode := strings.ToLower(strings.TrimSpace(*mode))
	if upgradeMode != "standalone" && upgradeMode != "agent" {
		_, _ = fmt.Fprintln(stderr, "error: --mode must be standalone or agent")
		return 2
	}
	if upgradeMode == "agent" && *panelOnly {
		_, _ = fmt.Fprintln(stderr, "error: --panel-only is only valid for standalone installs")
		return 2
	}
	opts := install.DefaultOptions()
	opts.Start = *start
	opts.PanelOnly = *panelOnly
	opts.Output = stdout
	if *jsonOut {
		opts.Output = stderr
	}
	if *rollback {
		if !*confirm {
			_, _ = fmt.Fprintln(stderr, "error: explicit rollback requires --confirm")
			return 2
		}
		if upgradeMode == "agent" {
			if err := install.RollbackAgentUpgrade(opts, *snapshotDir); err != nil {
				_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			writeResult(stdout, *jsonOut, map[string]any{"rolled_back": true, "channel": "agent"}, "Agent rollback completed")
			return 0
		}
		opts.BackupPath = *backupPath
		if err := install.RollbackUpgrade(context.Background(), opts, *snapshotDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		writeResult(stdout, *jsonOut, map[string]any{"rolled_back": true}, "rollback completed")
		return 0
	}
	opts.BundleDir = *bundle
	opts.PublicKeyPath = *publicKey
	var result install.Result
	var err error
	if upgradeMode == "agent" {
		result, err = install.UpgradeAgent(context.Background(), opts)
	} else {
		result, err = install.Upgrade(context.Background(), opts)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if upgradeMode == "agent" {
		writeResult(stdout, *jsonOut, result, fmt.Sprintf("upgraded agent %s -> %s", result.UpgradedFrom, result.Version))
		return 0
	}
	writeResult(stdout, *jsonOut, result, fmt.Sprintf("upgraded %s -> %s schema=%d backup=%s", result.UpgradedFrom, result.Version, result.SchemaVersion, result.PreUpgradeBackup))
	return 0
}

func runUninstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	purgeConfig := fs.Bool("purge-config", false, "also delete /etc/h2mp and /etc/h2mp-authd")
	purgeData := fs.Bool("purge-data", false, "also delete /var/lib/h2mp (database, master key, certs/backups) and authd state")
	removeUsers := fs.Bool("remove-users", false, "also remove fixed H2MP service users/groups")
	confirmPurge := fs.Bool("confirm-purge", false, "explicit confirmation for destructive purge options")
	mode := fs.String("mode", "standalone", "uninstall mode: standalone or agent")
	jsonOut := fs.Bool("json", false, "emit JSON result")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	uninstallMode := strings.ToLower(strings.TrimSpace(*mode))
	if uninstallMode != "standalone" && uninstallMode != "agent" {
		_, _ = fmt.Fprintln(stderr, "error: --mode must be standalone or agent")
		return 2
	}
	opts := install.DefaultOptions()
	opts.PurgeConfig = *purgeConfig
	opts.PurgeData = *purgeData
	opts.RemoveUsers = *removeUsers
	opts.ConfirmPurge = *confirmPurge
	opts.Output = stdout
	if *jsonOut {
		opts.Output = stderr
	}
	var err error
	if uninstallMode == "agent" {
		err = install.UninstallAgent(opts)
	} else {
		err = install.Uninstall(opts)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	writeResult(stdout, *jsonOut, map[string]any{"uninstalled": true, "channel": uninstallMode, "purge_config": *purgeConfig, "purge_data": *purgeData, "remove_users": *removeUsers}, "uninstalled")
	return 0
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "emit JSON checks")
	mode := fs.String("mode", "standalone", "doctor mode: standalone or agent")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	doctorMode := strings.ToLower(strings.TrimSpace(*mode))
	if doctorMode != "standalone" && doctorMode != "agent" {
		_, _ = fmt.Fprintln(stderr, "error: --mode must be standalone or agent")
		return 2
	}
	opts := install.DefaultOptions()
	var checks []install.Check
	var ok bool
	if doctorMode == "agent" {
		checks, ok = install.DoctorAgent(context.Background(), opts)
	} else {
		checks, ok = install.Doctor(context.Background(), opts)
	}
	if *jsonOut {
		raw, _ := json.Marshal(map[string]any{"ok": ok, "channel": doctorMode, "checks": checks})
		_, _ = fmt.Fprintln(stdout, string(raw))
	} else {
		for _, check := range checks {
			status := "PASS"
			if !check.OK {
				status = "FAIL"
			}
			_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", status, check.Name, check.Detail)
		}
	}
	if !ok {
		return 1
	}
	return 0
}

func runStatus(args []string, stdout, stderr io.Writer) int {
	// status is a read-only posture/health alias; no state is mutated.
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "emit JSON checks")
	mode := fs.String("mode", "standalone", "status mode: standalone or agent")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintln(stderr, "error: unexpected positional arguments")
		return 2
	}
	modeVal := strings.ToLower(strings.TrimSpace(*mode))
	if modeVal != "standalone" && modeVal != "agent" {
		_, _ = fmt.Fprintln(stderr, "error: --mode must be standalone or agent")
		return 2
	}
	opts := install.DefaultOptions()
	var checks []install.Check
	var ok bool
	if modeVal == "agent" {
		checks, ok = install.DoctorAgent(context.Background(), opts)
	} else {
		checks, ok = install.Doctor(context.Background(), opts)
	}
	if *jsonOut {
		raw, _ := json.Marshal(map[string]any{"ok": ok, "channel": modeVal, "checks": checks})
		_, _ = fmt.Fprintln(stdout, string(raw))
	} else {
		_, _ = fmt.Fprintf(stdout, "channel=%s ok=%v checks=%d\n", modeVal, ok, len(checks))
		for _, check := range checks {
			status := "PASS"
			if !check.OK {
				status = "FAIL"
			}
			_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", status, check.Name, check.Detail)
		}
	}
	if !ok {
		return 1
	}
	return 0
}
