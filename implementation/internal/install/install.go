package install

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/release"
	"h2mp.local/h2mp/internal/server"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

var requiredBinaries = []string{"h2mp", "h2mp-server", "h2mp-agent", "h2mp-helper", "h2mp-authd"}

// panelOnlyBinaries is the runtime binary set for a Control-Plane-only
// installation (D4): no local Agent binary.
var panelOnlyBinaries = []string{"h2mp", "h2mp-server", "h2mp-helper", "h2mp-authd"}

var requiredUnits = []string{
	"h2mp-helper.service", "h2mp-server.service", "h2mp-agent.service",
	"h2mp-authd.service", "h2mp-instance@.service",
}

// panelOnlyUnits installs no local Agent or Hysteria instance unit.
var panelOnlyUnits = []string{"h2mp-helper.service", "h2mp-server.service", "h2mp-authd.service"}

var fixedServiceOrder = []string{"h2mp-authd.service", "h2mp-server.service", "h2mp-helper.service", "h2mp-agent.service"}

var panelOnlyServiceOrder = []string{"h2mp-authd.service", "h2mp-server.service", "h2mp-helper.service"}

func runtimeBinaries(opts Options) []string {
	if opts.PanelOnly {
		return panelOnlyBinaries
	}
	return requiredBinaries
}

func runtimeUnits(opts Options) []string {
	if opts.PanelOnly {
		return panelOnlyUnits
	}
	return requiredUnits
}

func runtimeServiceOrder(opts Options) []string {
	if opts.PanelOnly {
		return panelOnlyServiceOrder
	}
	return fixedServiceOrder
}

// Test seams for failure-path exercises (migration and post-upgrade health
// rollback). Production code always uses the concrete implementations.
var (
	migrateDatabaseForInstall = migrateDatabase
	startServicesForInstall   = startServices
	stopServicesForInstall    = stopServices
)

func validateVerifiedBundleForChannel(v release.VerifiedBundle, channel string) error {
	m := v.Manifest
	if m.Channel != channel || m.OS != "linux" || m.Arch != "amd64" {
		return fmt.Errorf("unsupported bundle target %s %s/%s (channel %s, want %s)", m.Channel, m.OS, m.Arch, m.Channel, channel)
	}
	if _, err := release.CompareVersions(m.Version, m.Version); err != nil {
		return errors.New("bundle version is not a supported semantic version")
	}
	if _, err := time.Parse(time.RFC3339, m.BuildDate); err != nil {
		return errors.New("bundle build_date must be RFC3339")
	}
	pin := core.Pinned()
	if m.CoreVersion != pin.Version || m.CoreCommit != pin.Commit || m.CoreSHA256 != pin.SHA256 || m.CoreSize != pin.Size {
		return errors.New("bundle Core pin does not match the approved Hysteria v2.14.1 artifact")
	}
	return release.ValidateBundleArtifacts(m)
}

func validateVerifiedBundle(v release.VerifiedBundle) error {
	return validateVerifiedBundleForChannel(v, release.ChannelStandalone)
}

// VerifyAgentBundle verifies a signed Agent-only release bundle and its
// channel-specific layout (no h2mp-server binary or unit).
func VerifyAgentBundle(bundleDir, publicKeyPath string) (release.VerifiedBundle, error) {
	v, err := release.VerifyBundleDirectory(bundleDir, publicKeyPath)
	if err != nil {
		return v, err
	}
	if err := validateVerifiedBundleForChannel(v, release.ChannelAgent); err != nil {
		return v, err
	}
	return v, nil
}

// VerifyBundle verifies a signed release bundle against an explicit trusted
// public key and validates the required Standalone layout and pinned Core.
func VerifyBundle(bundleDir, publicKeyPath string) (release.VerifiedBundle, error) {
	v, err := release.VerifyBundleDirectory(bundleDir, publicKeyPath)
	if err != nil {
		return v, err
	}
	if err := validateVerifiedBundle(v); err != nil {
		return v, err
	}
	return v, nil
}

func validateUnitContent(name string, data []byte) error {
	text := string(data)
	if len(text) > 32*1024 || strings.Contains(text, "sh "+"-c") || strings.Contains(text, "powershell") {
		return fmt.Errorf("unit %s contains forbidden content", name)
	}
	for _, token := range []string{"NoNewPrivileges=yes", "ProtectSystem=strict", "ProtectHome=yes", "PrivateTmp=yes", "RestrictAddressFamilies=", "UMask=0077"} {
		if !strings.Contains(text, token) {
			return fmt.Errorf("unit %s is missing hardening directive %s", name, token)
		}
	}
	if name == "h2mp-instance@.service" {
		for _, token := range []string{"--disable-update-check", "HYSTERIA_DISABLE_UPDATE_CHECK=1", "SSL_CERT_FILE=/run/h2mp-authd/ca.pem"} {
			if !strings.Contains(text, token) {
				return fmt.Errorf("instance unit is missing required safety token %s", token)
			}
		}
	}
	if name == "h2mp-server.service" && strings.Contains(text, "--listen 0.0.0.0") && !strings.Contains(text, "--tls-cert") {
		return errors.New("server unit must not expose plain HTTP on a public interface")
	}
	if name == "h2mp-server.service" {
		// TLS wiring contract (installer campaign G-1): the unit may consume a
		// root-controlled, non-secret flag environment file. The leading "-"
		// keeps pre-wizard installations (file absent) running unchanged.
		const envFileContract = "EnvironmentFile=-/etc/h2mp/server-flags.env"
		if !strings.Contains(text, envFileContract) {
			return fmt.Errorf("server unit is missing required directive %s", envFileContract)
		}
		// The unit omits --listen on purpose (the server defaults to
		// 127.0.0.1:8080 and server-flags.env may move it); it must never
		// expose plain HTTP on a public interface without TLS.
		if !strings.Contains(text, "ExecStart=/usr/local/lib/h2mp/h2mp-server serve ") {
			return errors.New("server unit ExecStart must invoke the fixed h2mp-server serve entry point")
		}
	}
	return nil
}

func checkNoForeignFiles(opts Options) error {
	allowed := map[string]map[string]bool{
		opts.ConfigRoot:     {"instances": true, "certs": true, "panel-tls": true, "agent.json": true, "server-flags.env": true},
		opts.AuthdRoot:      {"authd.json": true},
		opts.StateRoot:      {"h2mp.db": true, "h2mp.db-wal": true, "h2mp.db-shm": true, "master.key": true, "helper": true, "backups": true, "restore-workspace": true, "install.json": true, "upgrade-snapshots": true, "wizard-state.json": true, "agent-ca": true},
		opts.AgentStateRoot: {"desired-state": true, "accounting": true, "journal.json": true, "audit-buffer.json": true, "status.json": true, "identity.json": true, "accounting-targets.json": true},
		opts.AuthdStateRoot: {"state.json": true, "offline-accounting.json": true, "audit-queue.jsonl": true, "pki": true},
	}
	for dir, names := range allowed {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, "pre-upgrade-") || strings.HasPrefix(name, ".h2mp-install-") || strings.HasPrefix(name, "upgrade-") || strings.HasPrefix(name, ".authd-tmp-") || strings.HasPrefix(name, ".master.key-") || strings.HasPrefix(name, ".restore-db-") || strings.HasPrefix(name, ".preupgrade-") || strings.HasPrefix(name, "h2mp.db.pre-restore-") || strings.HasPrefix(name, ".tmp-") {
				continue
			}
			if !names[name] {
				return fmt.Errorf("conflicting file or directory %s exists; refusing to overwrite existing data", filepath.Join(dir, name))
			}
		}
	}
	return nil
}

func prepareDirectories(opts Options, ids serviceIDs) error {
	type dirSpec struct {
		path string
		mode os.FileMode
		uid  int
		gid  int
	}
	specs := []dirSpec{
		{opts.ConfigRoot, 0o751, 0, 0},
		{filepath.Join(opts.ConfigRoot, "instances"), 0o750, 0, ids.hysteriaGID},
		{filepath.Join(opts.ConfigRoot, "certs"), 0o700, 0, 0},
		{filepath.Join(opts.ConfigRoot, "panel-tls"), 0o700, ids.h2mpUID, ids.h2mpGID},
		{opts.AuthdRoot, 0o750, ids.authdUID, ids.h2mpGID},
		{opts.StateRoot, 0o700, ids.h2mpUID, ids.h2mpGID},
		{filepath.Join(opts.StateRoot, "helper"), 0o700, 0, 0},
		{filepath.Join(opts.StateRoot, "helper", "firewall"), 0o700, 0, 0},
		{opts.AgentStateRoot, 0o700, ids.agentUID, ids.agentGID},
		{filepath.Join(opts.StateRoot, "backups"), 0o700, ids.h2mpUID, ids.h2mpGID},
		{opts.AuthdStateRoot, 0o700, ids.authdUID, ids.h2mpGID},
		{opts.RuntimeRoot, 0o750, 0, ids.h2mpGID},
		{opts.AuthdRuntimeRoot, 0o755, ids.authdUID, ids.h2mpGID},
		{opts.AgentRuntimeRoot, 0o755, ids.agentUID, ids.agentGID},
		{opts.SystemdRoot, 0o755, 0, 0},
		{opts.BinaryRoot, 0o755, 0, 0},
		{opts.CLIBinDir, 0o755, 0, 0},
	}
	if opts.PanelOnly {
		// Control-Plane-only (D4): no local Agent state or runtime directory.
		filtered := specs[:0]
		for _, spec := range specs {
			if spec.path == opts.AgentStateRoot || spec.path == opts.AgentRuntimeRoot {
				continue
			}
			filtered = append(filtered, spec)
		}
		specs = filtered
	}
	for _, spec := range specs {
		if err := mkdirOwned(opts, spec.path, spec.mode, spec.uid, spec.gid); err != nil {
			return err
		}
	}
	return nil
}

func installBinaries(opts Options, v release.VerifiedBundle) error {
	for _, name := range runtimeBinaries(opts) {
		src := filepath.Join(v.Dir, "bin", name)
		dst := filepath.Join(opts.BinaryRoot, name)
		if err := copyFileAtomicOwned(opts, src, dst, 0o755, 0, 0); err != nil {
			return fmt.Errorf("install binary %s: %w", name, err)
		}
	}
	// Install the CLI (and the signed orchestrator) into /usr/local/bin so
	// operators can run `h2mp` / `h2mp-wizard` directly.
	if opts.CLIBinDir != opts.BinaryRoot {
		for _, name := range []string{"h2mp", "h2mp-wizard"} {
			src := filepath.Join(v.Dir, "bin", name)
			if err := copyFileAtomicOwned(opts, src, filepath.Join(opts.CLIBinDir, name), 0o755, 0, 0); err != nil {
				return fmt.Errorf("install %s binary: %w", name, err)
			}
		}
	}
	return nil
}

func installCoreBinary(opts Options, v release.VerifiedBundle) (core.BinaryIdentity, error) {
	src := filepath.Join(v.Dir, "core", "hysteria-linux-amd64")
	target := filepath.Join(opts.BinaryRoot, "hysteria")
	if opts.SkipOwnership {
		// Non-root/portable tests do not execute the privileged core installer.
		return core.BinaryIdentity{Path: target, SHA256: v.Manifest.CoreSHA256, Size: v.Manifest.CoreSize}, nil
	}
	identity, err := helper.InstallCore(src, target)
	if err != nil {
		return core.BinaryIdentity{}, fmt.Errorf("install pinned Core: %w", err)
	}
	if identity.SHA256 != v.Manifest.CoreSHA256 || identity.Size != v.Manifest.CoreSize {
		return core.BinaryIdentity{}, errors.New("installed Core identity mismatch")
	}
	return identity, nil
}

// installWebsite copies the signed static Cloud Panah website from the
// release bundle (website/cloud-panah/*) to the fixed WebsiteRoot served by
// h2mp-server. Bundles without website artifacts are tolerated for backward
// compatibility with older signed releases and test fixtures.
// ensureWebsiteDirectories creates the website root and guarantees its parent
// (/usr/local/share/h2mp) is traversable by the unprivileged h2mp server user.
// The installer runs with umask 077, so MkdirAll would otherwise create the
// parent directory mode 0700 root:root and h2mp-server would fail with
// "website files: permission denied".
func ensureWebsiteDirectories(opts Options) error {
	if err := mkdirOwned(opts, filepath.Dir(opts.WebsiteRoot), 0o755, 0, 0); err != nil {
		return fmt.Errorf("create website parent directory: %w", err)
	}
	if err := mkdirOwned(opts, opts.WebsiteRoot, 0o755, 0, 0); err != nil {
		return fmt.Errorf("create website root: %w", err)
	}
	return nil
}

func installWebsite(opts Options, v release.VerifiedBundle) error {
	const prefix = "website/cloud-panah/"
	hasIndex := false
	var paths []string
	for path := range v.Artifacts {
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		rel := strings.TrimPrefix(path, prefix)
		if rel == "" || strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\\\x00\r\n") {
			return fmt.Errorf("website artifact path is unsafe: %q", path)
		}
		if rel == "index.html" {
			hasIndex = true
		}
		paths = append(paths, path)
	}
	if !hasIndex {
		return nil
	}
	if err := ensureWebsiteDirectories(opts); err != nil {
		return err
	}
	sort.Strings(paths)
	for _, path := range paths {
		rel := strings.TrimPrefix(path, prefix)
		dst := filepath.Join(opts.WebsiteRoot, filepath.FromSlash(rel))
		if err := mkdirOwned(opts, filepath.Dir(dst), 0o755, 0, 0); err != nil {
			return fmt.Errorf("create website directory: %w", err)
		}
		if err := copyFileAtomicOwned(opts, filepath.Join(v.Dir, filepath.FromSlash(path)), dst, 0o644, 0, 0); err != nil {
			return fmt.Errorf("install website file %s: %w", rel, err)
		}
	}
	return nil
}

func installUnits(opts Options, v release.VerifiedBundle) error {
	for _, name := range runtimeUnits(opts) {
		data, err := os.ReadFile(filepath.Join(v.Dir, "units", name))
		if err != nil {
			return fmt.Errorf("read unit %s: %w", name, err)
		}
		if err := validateUnitContent(name, data); err != nil {
			return err
		}
		if err := writeFileAtomicOwned(opts, filepath.Join(opts.SystemdRoot, name), data, 0o644, 0, 0); err != nil {
			return fmt.Errorf("install unit %s: %w", name, err)
		}
	}
	return nil
}

func writeOrValidateAgentConfig(opts Options, ids serviceIDs) error {
	existing, err := os.Lstat(opts.AgentConfigPath)
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0 {
			return errors.New("agent config path is not a regular non-symlink file")
		}
		if _, err := agent.LoadConfig(opts.AgentConfigPath); err != nil {
			return fmt.Errorf("existing agent config is invalid: %w", err)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	cfg := agent.DefaultConfig()
	cfg.ServerSocket = filepath.Join(opts.RuntimeRoot, "agent.sock")
	cfg.HelperSocket = filepath.Join(opts.RuntimeRoot, "helper.sock")
	cfg.StateDir = opts.AgentStateRoot
	cfg.AccountingSocket = filepath.Join(opts.AgentRuntimeRoot, "accounting.sock")
	gid := uint32(ids.h2mpGID)
	cfg.AccountingAllowedGID = &gid
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomicOwned(opts, opts.AgentConfigPath, append(raw, '\n'), 0o600, ids.agentUID, ids.agentGID); err != nil {
		return err
	}
	if _, err := agent.LoadConfig(opts.AgentConfigPath); err != nil {
		return fmt.Errorf("generated agent config failed validation: %w", err)
	}
	return nil
}

func writeOrValidateAuthdConfig(opts Options, ids serviceIDs) error {
	existing, err := os.Lstat(opts.AuthdConfigPath)
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0 {
			return errors.New("authd config path is not a regular non-symlink file")
		}
		if _, err := authd.LoadConfig(opts.AuthdConfigPath); err != nil {
			return fmt.Errorf("existing authd config is invalid: %w", err)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	cfg := authd.DefaultConfig()
	cfg.ControlSocket = filepath.Join(opts.AuthdRuntimeRoot, "control.sock")
	cfg.RuntimeDir = opts.AuthdRuntimeRoot
	cfg.StateDir = opts.AuthdStateRoot
	cfg.CPSocket = filepath.Join(opts.RuntimeRoot, "authd.sock")
	cfg.AgentAccountingSocket = filepath.Join(opts.AgentRuntimeRoot, "accounting.sock")
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomicOwned(opts, opts.AuthdConfigPath, append(raw, '\n'), 0o600, ids.authdUID, ids.h2mpGID); err != nil {
		return err
	}
	if _, err := authd.LoadConfig(opts.AuthdConfigPath); err != nil {
		return fmt.Errorf("generated authd config failed validation: %w", err)
	}
	return nil
}

func ensureMasterKey(opts Options, ids serviceIDs) error {
	if info, err := os.Lstat(opts.MasterKeyPath); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("master key path is not a regular non-symlink file")
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			return errors.New("existing master key has insecure group/world permissions; fix mode to 0600 before installing")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if _, err := crypto.GenerateMasterKeyFile(opts.MasterKeyPath); err != nil {
			return fmt.Errorf("generate master key: %w", err)
		}
	} else {
		return err
	}
	if _, err := crypto.LoadMasterKeyFile(opts.MasterKeyPath); err != nil {
		return fmt.Errorf("master key invalid: %w", err)
	}
	if err := chmodIfNeeded(opts.MasterKeyPath, 0o600); err != nil {
		return err
	}
	return chownIfNeeded(opts, opts.MasterKeyPath, ids.h2mpUID, ids.h2mpGID)
}

func chownSQLiteFiles(opts Options, ids serviceIDs) error {
	for _, path := range []string{opts.DBPath, opts.DBPath + "-wal", opts.DBPath + "-shm"} {
		if info, err := os.Lstat(path); err == nil {
			if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is not a regular file", path)
			}
			if err := chmodIfNeeded(path, 0o600); err != nil {
				return err
			}
			if err := chownIfNeeded(opts, path, ids.h2mpUID, ids.h2mpGID); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func migrateDatabase(ctx context.Context, opts Options, ids serviceIDs, version string) (int, error) {
	st, err := sqlite.Open(ctx, opts.DBPath, store.Options{Version: version})
	if err != nil {
		return 0, fmt.Errorf("open database: %w", err)
	}
	schema, err := st.Migrate(ctx, 0)
	if err != nil {
		_ = st.Close()
		return 0, fmt.Errorf("migrate database: %w", err)
	}
	// Keep the persisted installation row aligned with the migrated schema so
	// API/Web Panel metadata does not report the pre-upgrade schema version.
	if installation, getErr := st.Installation().Get(ctx); getErr == nil {
		if installation.SchemaVersion != schema || (strings.TrimSpace(version) != "" && installation.ProductVersion != version) {
			installation.SchemaVersion = schema
			if strings.TrimSpace(version) != "" {
				installation.ProductVersion = version
			}
			installation.UpdatedAt = time.Now().UTC()
			if updateErr := st.Installation().Update(ctx, installation); updateErr != nil {
				_ = st.Close()
				return 0, fmt.Errorf("update installation metadata: %w", updateErr)
			}
		}
	} else if !domain.IsCode(getErr, domain.ProblemNotFound) {
		_ = st.Close()
		return 0, fmt.Errorf("read installation metadata: %w", getErr)
	}
	if err := st.Close(); err != nil {
		return 0, err
	}
	if err := chownSQLiteFiles(opts, ids); err != nil {
		return 0, err
	}
	return schema, nil
}

func installationInitialized(ctx context.Context, dbPath string) (bool, error) {
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	st, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		return false, err
	}
	defer st.Close()
	if _, err := st.Installation().Get(ctx); err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func bootstrapInstallation(ctx context.Context, opts Options, ids serviceIDs, version string) (bool, bool, string, error) {
	initialized, err := installationInitialized(ctx, opts.DBPath)
	if err != nil {
		return false, false, "", fmt.Errorf("check installation state: %w", err)
	}
	if initialized {
		return false, true, "", nil
	}
	if !opts.Bootstrap {
		return false, false, "", nil
	}
	if opts.SecretWriter == nil {
		return false, false, "", errors.New("first-run bootstrap requires TTY or --secret-fd for the one-time admin credential")
	}
	res, err := server.Bootstrap(ctx, server.BootstrapConfig{
		DBPath: opts.DBPath, MasterKeyPath: opts.MasterKeyPath,
		TenantSlug: opts.TenantSlug, TenantName: opts.TenantName,
		AdminUsername: opts.AdminUsername, AdminDisplayName: opts.AdminDisplayName,
		AdminEmail: opts.AdminEmail, InstanceName: opts.InstanceName, Version: version,
	})
	if err != nil {
		return false, false, "", fmt.Errorf("bootstrap failed: %w", err)
	}
	if _, err := fmt.Fprintln(opts.SecretWriter, res.OneTimePassword); err != nil {
		return false, false, "", errors.New("one-time admin credential delivery failed")
	}
	if err := chownSQLiteFiles(opts, ids); err != nil {
		return false, false, "", err
	}
	return true, true, res.AdminUsername, nil
}

func startServices(opts Options) error {
	if err := helper.Systemctl("daemon-reload", ""); err != nil {
		return err
	}
	for _, unit := range runtimeServiceOrder(opts) {
		if err := helper.Systemctl("enable", unit); err != nil {
			return err
		}
		if err := helper.Systemctl("start", unit); err != nil {
			return err
		}
	}
	return waitHealthy(opts, 20*time.Second)
}

func stopServices(opts Options) error {
	// Stop dependents first. Instance units are stopped by Upgrade/Uninstall
	// separately using safe names discovered from /etc/h2mp/instances.
	order := runtimeServiceOrder(opts)
	// Reverse: server before authd, helper, agent? Keep a fixed safe order
	// with dependents stopped first.
	var firstErr error
	for _, unit := range []string{"h2mp-agent.service", "h2mp-helper.service", "h2mp-server.service", "h2mp-authd.service"} {
		if !containsString(order, unit) {
			continue
		}
		if err := helper.Systemctl("stop", unit); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

type healthProbe struct {
	url    string
	client *http.Client
}

// healthProbes returns the loopback health endpoints to try. A fresh install
// serves plain HTTP on PanelListen, while the guided wizard persists TLS
// wiring in /etc/h2mp/server-flags.env and restarts the panel on its public
// HTTPS listener; upgrades must probe that listener too or they would roll
// back a healthy TLS-configured panel.
func healthProbes(opts Options) []healthProbe {
	probes := []healthProbe{{
		url:    "http://" + opts.PanelListen + "/healthz",
		client: &http.Client{Timeout: 2 * time.Second},
	}}
	data, err := os.ReadFile(filepath.Join(opts.ConfigRoot, "server-flags.env"))
	if err != nil {
		return probes
	}
	var listen, tlsCert string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch strings.TrimSpace(key) {
		case "H2MP_SERVE_LISTEN":
			listen = value
		case "H2MP_SERVE_TLS_CERT":
			tlsCert = value
		}
	}
	if listen == "" {
		return probes
	}
	port := listenPort(listen)
	if port == "" {
		return probes
	}
	if tlsCert != "" {
		transport := &http.Transport{TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // loopback-only health probe
		}}
		probes = append(probes, healthProbe{
			url:    "https://127.0.0.1:" + port + "/healthz",
			client: &http.Client{Timeout: 2 * time.Second, Transport: transport},
		})
	} else {
		probes = append(probes, healthProbe{
			url:    "http://127.0.0.1:" + port + "/healthz",
			client: &http.Client{Timeout: 2 * time.Second},
		})
	}
	return probes
}

func listenPort(listen string) string {
	idx := strings.LastIndex(listen, ":")
	if idx < 0 || idx == len(listen)-1 {
		return ""
	}
	port := listen[idx+1:]
	if len(port) > 5 || port == "0" {
		return ""
	}
	for _, ch := range port {
		if ch < '0' || ch > '9' {
			return ""
		}
	}
	return port
}

func waitHealthy(opts Options, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	probes := healthProbes(opts)
	var lastErr error
	for time.Now().Before(deadline) {
		allActive := true
		for _, unit := range runtimeServiceOrder(opts) {
			active, err := helper.SystemctlActive(unit)
			if err != nil || !active {
				allActive = false
				break
			}
		}
		if allActive {
			var errs []string
			for _, probe := range probes {
				resp, err := probe.client.Get(probe.url)
				if err == nil {
					_ = resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						return nil
					}
					errs = append(errs, fmt.Sprintf("%s returned HTTP %d", probe.url, resp.StatusCode))
				} else {
					errs = append(errs, err.Error())
				}
			}
			lastErr = fmt.Errorf("health probes failed: %s", strings.Join(errs, "; "))
		} else {
			lastErr = errors.New("one or more H2MP services are not active")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("services did not become healthy")
	}
	return fmt.Errorf("service health check failed: %w", lastErr)
}

// Install performs a verified fresh Standalone installation or an idempotent
// same-version reinstall/resume. Existing master key, DB, configs, certs and
// backups are never overwritten.
func Install(ctx context.Context, opts Options) (Result, error) {
	var result Result
	if err := opts.normalize(); err != nil {
		return result, err
	}
	if err := checkRoot(opts); err != nil {
		return result, err
	}
	if err := validatePlatform(opts); err != nil {
		return result, err
	}
	if opts.Bootstrap && opts.SecretWriter == nil && !opts.SkipOwnership {
		// Allow already-initialized idempotent reruns without a secret channel;
		// otherwise require a secret channel before mutating the host.
		initialized, checkErr := installationInitialized(ctx, opts.DBPath)
		if checkErr != nil {
			return result, checkErr
		}
		if !initialized {
			return result, errors.New("first-run install requires an interactive TTY or --secret-fd for the one-time admin credential")
		}
	}
	if strings.TrimSpace(opts.BundleDir) == "" || strings.TrimSpace(opts.PublicKeyPath) == "" {
		return result, errors.New("signed release bundle directory and trusted public key are required")
	}
	verified, err := VerifyBundle(opts.BundleDir, opts.PublicKeyPath)
	if err != nil {
		return result, fmt.Errorf("release bundle verification failed: %w", err)
	}
	meta, metaErr := loadMetadata(opts.MetadataPath)
	existing := metaErr == nil
	if existing {
		if meta.Version != verified.Manifest.Version || meta.Commit != verified.Manifest.Commit {
			return result, fmt.Errorf("existing installation %s (%s) differs from bundle %s (%s); use upgrade", meta.Version, meta.Commit, verified.Manifest.Version, verified.Manifest.Commit)
		}
	} else if !errors.Is(metaErr, os.ErrNotExist) {
		return result, fmt.Errorf("existing install metadata is invalid: %w", metaErr)
	}
	if err := checkNoForeignFiles(opts); err != nil {
		return result, err
	}
	if !existing && !opts.SkipOwnership {
		if err := helper.ProbeTCPBind(opts.PanelListen); err != nil {
			return result, fmt.Errorf("panel listen address %s is unavailable: %w", opts.PanelListen, err)
		}
	}
	if !opts.SkipOwnership {
		if err := helper.EnsureServiceUsers(); err != nil {
			return result, err
		}
	}
	ids, err := resolveServiceIDs(opts)
	if err != nil {
		return result, err
	}
	if err := prepareDirectories(opts, ids); err != nil {
		return result, err
	}
	if err := ensureMasterKey(opts, ids); err != nil {
		return result, err
	}
	if err := installBinaries(opts, verified); err != nil {
		return result, err
	}
	var coreIdentity core.BinaryIdentity
	if !opts.PanelOnly {
		coreIdentity, err = installCoreBinary(opts, verified)
		if err != nil {
			return result, err
		}
	}
	if err := installUnits(opts, verified); err != nil {
		return result, err
	}
	if err := installWebsite(opts, verified); err != nil {
		return result, err
	}
	if !opts.PanelOnly {
		if err := writeOrValidateAgentConfig(opts, ids); err != nil {
			return result, err
		}
	}
	if err := writeOrValidateAuthdConfig(opts, ids); err != nil {
		return result, err
	}
	schema, err := migrateDatabaseForInstall(ctx, opts, ids, verified.Manifest.Version)
	if err != nil {
		return result, err
	}
	bootstrapped, alreadyInitialized, adminUsername, err := bootstrapInstallation(ctx, opts, ids, verified.Manifest.Version)
	if err != nil {
		return result, err
	}
	now := nowRFC3339()
	installedAt := now
	if existing && meta.InstalledAt != "" {
		installedAt = meta.InstalledAt
	}
	newMeta := Metadata{
		Version: verified.Manifest.Version, Commit: verified.Manifest.Commit,
		BuildDate: verified.Manifest.BuildDate, Channel: verified.Manifest.Channel,
		OS: verified.Manifest.OS, Arch: verified.Manifest.Arch, MinVersion: verified.Manifest.MinVersion,
		SchemaVersion: schema, ManifestSHA256: verified.ManifestHash,
		CoreVersion: verified.Manifest.CoreVersion, CoreCommit: verified.Manifest.CoreCommit,
		CoreSHA256: verified.Manifest.CoreSHA256, CoreSize: verified.Manifest.CoreSize,
		InstalledAt: installedAt, UpdatedAt: now, PanelOnly: opts.PanelOnly,
	}
	if err := writeMetadata(opts, newMeta); err != nil {
		return result, err
	}
	result = Result{
		Version: newMeta.Version, Commit: newMeta.Commit, SchemaVersion: schema,
		AlreadyInitialized: alreadyInitialized, Bootstrapped: bootstrapped, AdminUsername: adminUsername,
		Reinstalled: existing, CoreInstalledSHA256: coreIdentity.SHA256, ManifestSHA256: verified.ManifestHash,
		PanelOnly: opts.PanelOnly,
	}
	if opts.Start {
		if err := startServicesForInstall(opts); err != nil {
			return result, err
		}
		result.ServicesStarted = true
	}
	if opts.PanelOnly {
		fmt.Fprintf(opts.Output, "H2MP %s installed (schema %d, control-plane-only: no local agent or Hysteria core)\n", newMeta.Version, schema)
	} else {
		fmt.Fprintf(opts.Output, "H2MP %s installed (schema %d, core %s verified)\n", newMeta.Version, schema, coreIdentity.SHA256)
	}
	if bootstrapped {
		fmt.Fprintln(opts.Output, "First-run administrator created; one-time password delivered only to the secret output channel.")
	} else if existing {
		fmt.Fprintln(opts.Output, "Existing installation preserved; first-run secrets were not reset.")
	}
	return result, nil
}

// Upgrade verifies and stages a newer (or same-version) signed release bundle,
// creates a verified encrypted pre-upgrade backup, applies forward-only
// migrations and rolls back binaries/DB on migration or health failure.
func Upgrade(ctx context.Context, opts Options) (Result, error) {
	var result Result
	if err := opts.normalize(); err != nil {
		return result, err
	}
	if err := checkRoot(opts); err != nil {
		return result, err
	}
	if err := validatePlatform(opts); err != nil {
		return result, err
	}
	if strings.TrimSpace(opts.BundleDir) == "" || strings.TrimSpace(opts.PublicKeyPath) == "" {
		return result, errors.New("signed release bundle directory and trusted public key are required")
	}
	verified, err := VerifyBundle(opts.BundleDir, opts.PublicKeyPath)
	if err != nil {
		return result, fmt.Errorf("release bundle verification failed: %w", err)
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil {
		return result, fmt.Errorf("existing installation metadata unavailable: %w", err)
	}
	if opts.PanelOnly && !meta.PanelOnly {
		return result, errors.New("existing installation is not control-plane-only; refusing to switch profile during upgrade")
	}
	// Upgrades preserve the installed profile (D4).
	opts.PanelOnly = meta.PanelOnly
	cmp, err := release.CompareVersions(verified.Manifest.Version, meta.Version)
	if err != nil {
		return result, err
	}
	if cmp < 0 {
		return result, fmt.Errorf("refusing downgrade from %s to %s", meta.Version, verified.Manifest.Version)
	}
	if verified.Manifest.MinVersion != "" {
		minCmp, err := release.CompareVersions(meta.Version, verified.Manifest.MinVersion)
		if err != nil || minCmp < 0 {
			return result, fmt.Errorf("installed version %s is older than bundle minimum %s", meta.Version, verified.Manifest.MinVersion)
		}
	}
	ids, err := resolveServiceIDs(opts)
	if err != nil {
		return result, err
	}
	if err := prepareDirectories(opts, ids); err != nil {
		return result, err
	}
	// Verify existing secrets/configs remain valid before touching services.
	if err := ensureMasterKey(opts, ids); err != nil {
		return result, err
	}
	if !opts.PanelOnly {
		if err := writeOrValidateAgentConfig(opts, ids); err != nil {
			return result, err
		}
	}
	if err := writeOrValidateAuthdConfig(opts, ids); err != nil {
		return result, err
	}
	// Snapshot binaries/units/metadata for rollback.
	snapshotDir := filepath.Join(opts.StateRoot, "upgrade-snapshots", "pre-"+time.Now().UTC().Format("20060102T150405Z"))
	if err := mkdirOwned(opts, snapshotDir, 0o700, 0, 0); err != nil {
		return result, err
	}
	for _, name := range runtimeBinaries(opts) {
		src := filepath.Join(opts.BinaryRoot, name)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := copyFileAtomicOwned(opts, src, filepath.Join(snapshotDir, name), 0o755, 0, 0); err != nil {
				return result, err
			}
		}
	}
	if _, statErr := os.Stat(filepath.Join(opts.BinaryRoot, "hysteria")); !opts.PanelOnly && statErr == nil {
		if err := copyFileAtomicOwned(opts, filepath.Join(opts.BinaryRoot, "hysteria"), filepath.Join(snapshotDir, "hysteria"), 0o755, 0, 0); err != nil {
			return result, err
		}
	}
	for _, name := range runtimeUnits(opts) {
		src := filepath.Join(opts.SystemdRoot, name)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := copyFileAtomicOwned(opts, src, filepath.Join(snapshotDir, name), 0o644, 0, 0); err != nil {
				return result, err
			}
		}
	}
	// Snapshot the existing static website (if any) for rollback.
	hadWebsite := false
	if entries, readErr := os.ReadDir(opts.WebsiteRoot); readErr == nil {
		hadWebsite = true
		_ = mkdirOwned(opts, filepath.Join(snapshotDir, "website"), 0o700, 0, 0)
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			src := filepath.Join(opts.WebsiteRoot, entry.Name())
			_ = copyFileAtomicOwned(opts, src, filepath.Join(snapshotDir, "website", entry.Name()), 0o644, 0, 0)
		}
	}
	oldMetaRaw, _ := json.MarshalIndent(meta, "", "  ")
	_ = writeFileAtomicOwned(opts, filepath.Join(snapshotDir, "install.json"), append(oldMetaRaw, '\n'), 0o644, 0, 0)
	// Encrypted pre-upgrade backup.
	backupPath, err := createPreUpgradeBackup(ctx, opts, ids, meta)
	if err != nil {
		return result, err
	}
	result.PreUpgradeBackup = backupPath
	result.UpgradedFrom = meta.Version
	// Stop instance units discovered safely from the instances directory.
	activeInstances := discoverInstanceUnits(opts)
	for _, unit := range activeInstances {
		_ = helper.Systemctl("stop", unit)
	}
	if err := stopServicesForInstall(opts); err != nil {
		return result, fmt.Errorf("stop services before upgrade: %w", err)
	}
	rollback := func(cause error) (Result, error) {
		_ = stopServicesForInstall(opts)
		// Restore DB from encrypted pre-upgrade backup using master key.
		restoreErr := restoreDatabaseFromArchive(ctx, opts, ids, backupPath, false)
		// Restore binaries/units/metadata snapshot.
		for _, name := range append(append([]string{}, runtimeBinaries(opts)...), "hysteria") {
			src := filepath.Join(snapshotDir, name)
			if _, statErr := os.Stat(src); statErr == nil {
				_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.BinaryRoot, name), 0o755, 0, 0)
			}
		}
		for _, name := range runtimeUnits(opts) {
			src := filepath.Join(snapshotDir, name)
			if _, statErr := os.Stat(src); statErr == nil {
				_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.SystemdRoot, name), 0o644, 0, 0)
			}
		}
		_ = copyFileAtomicOwned(opts, filepath.Join(snapshotDir, "install.json"), opts.MetadataPath, 0o644, 0, 0)
		if hadWebsite {
			if entries, readErr := os.ReadDir(filepath.Join(snapshotDir, "website")); readErr == nil {
				_ = ensureWebsiteDirectories(opts)
				for _, entry := range entries {
					if entry.IsDir() {
						continue
					}
					_ = copyFileAtomicOwned(opts, filepath.Join(snapshotDir, "website", entry.Name()), filepath.Join(opts.WebsiteRoot, entry.Name()), 0o644, 0, 0)
				}
			}
		} else {
			_ = os.RemoveAll(opts.WebsiteRoot)
		}
		if opts.Start {
			_ = helper.Systemctl("daemon-reload", "")
			_ = startServicesForInstall(opts)
			for _, unit := range activeInstances {
				_ = helper.Systemctl("start", unit)
			}
		}
		if restoreErr != nil {
			return result, fmt.Errorf("upgrade failed (%v) and rollback encountered an error (%v); restore manually from %s", cause, restoreErr, backupPath)
		}
		return result, fmt.Errorf("upgrade failed and was rolled back: %w", cause)
	}
	// Apply new binaries/core/units.
	if err := installBinaries(opts, verified); err != nil {
		return rollback(err)
	}
	var coreIdentity core.BinaryIdentity
	if !opts.PanelOnly {
		coreIdentity, err = installCoreBinary(opts, verified)
		if err != nil {
			return rollback(err)
		}
	}
	if err := installUnits(opts, verified); err != nil {
		return rollback(err)
	}
	if err := installWebsite(opts, verified); err != nil {
		return rollback(err)
	}
	schema, err := migrateDatabaseForInstall(ctx, opts, ids, verified.Manifest.Version)
	if err != nil {
		return rollback(fmt.Errorf("migration failed: %w", err))
	}
	newMeta := Metadata{
		Version: verified.Manifest.Version, Commit: verified.Manifest.Commit,
		BuildDate: verified.Manifest.BuildDate, Channel: verified.Manifest.Channel,
		OS: verified.Manifest.OS, Arch: verified.Manifest.Arch, MinVersion: verified.Manifest.MinVersion,
		SchemaVersion: schema, ManifestSHA256: verified.ManifestHash,
		CoreVersion: verified.Manifest.CoreVersion, CoreCommit: verified.Manifest.CoreCommit,
		CoreSHA256: verified.Manifest.CoreSHA256, CoreSize: verified.Manifest.CoreSize,
		InstalledAt: meta.InstalledAt, UpdatedAt: nowRFC3339(), PanelOnly: opts.PanelOnly,
	}
	if err := writeMetadata(opts, newMeta); err != nil {
		return rollback(err)
	}
	result = Result{
		Version: newMeta.Version, Commit: newMeta.Commit, SchemaVersion: schema,
		AlreadyInitialized: true, Reinstalled: cmp == 0, UpgradedFrom: meta.Version,
		PreUpgradeBackup: backupPath, CoreInstalledSHA256: coreIdentity.SHA256, ManifestSHA256: verified.ManifestHash,
		PanelOnly: opts.PanelOnly,
	}
	if opts.Start {
		if err := startServicesForInstall(opts); err != nil {
			return rollback(fmt.Errorf("post-upgrade service health check failed: %w", err))
		}
		for _, unit := range activeInstances {
			if err := helper.Systemctl("start", unit); err != nil {
				return rollback(fmt.Errorf("instance unit %s failed to restart: %w", unit, err))
			}
		}
		result.ServicesStarted = true
	}
	fmt.Fprintf(opts.Output, "H2MP upgraded %s -> %s (schema %d); pre-upgrade backup: %s\n", meta.Version, newMeta.Version, schema, backupPath)
	return result, nil
}

func discoverInstanceUnits(opts Options) []string {
	entries, err := os.ReadDir(filepath.Join(opts.ConfigRoot, "instances"))
	if err != nil {
		return nil
	}
	var units []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if len(name) < 1 || len(name) > 32 {
			continue
		}
		valid := true
		for _, r := range name {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				valid = false
				break
			}
		}
		if valid {
			units = append(units, "h2mp-instance@"+name+".service")
		}
	}
	return units
}

// Uninstall removes the H2MP application (units, binaries, runtime sockets,
// only the H2MP firewall table) and preserves config/data/master key/backups/
// certs by default. PurgeConfig/PurgeData require ConfirmPurge.
func Uninstall(opts Options) error {
	if err := opts.normalize(); err != nil {
		return err
	}
	if err := checkRoot(opts); err != nil {
		return err
	}
	if (opts.PurgeConfig || opts.PurgeData || opts.RemoveUsers) && !opts.ConfirmPurge {
		return errors.New("destructive uninstall requires explicit confirmation")
	}
	for _, unit := range discoverInstanceUnits(opts) {
		_ = helper.Systemctl("stop", unit)
		_ = helper.Systemctl("disable", unit)
	}
	for _, unit := range []string{"h2mp-agent.service", "h2mp-helper.service", "h2mp-server.service", "h2mp-authd.service"} {
		_ = helper.Systemctl("stop", unit)
		_ = helper.Systemctl("disable", unit)
	}
	for _, unit := range requiredUnits {
		_ = os.Remove(filepath.Join(opts.SystemdRoot, unit))
	}
	_ = helper.Systemctl("daemon-reload", "")
	if !opts.SkipOwnership {
		_ = helper.RemoveFirewallTable()
	}
	for _, name := range append(append([]string{}, requiredBinaries...), "hysteria") {
		_ = os.Remove(filepath.Join(opts.BinaryRoot, name))
	}
	// Remove the H2MP-owned binary directory only when empty; foreign files are
	// never recursively deleted.
	_ = os.Remove(opts.BinaryRoot)
	if opts.CLIBinDir != opts.BinaryRoot {
		for _, name := range []string{"h2mp", "h2mp-wizard"} {
			_ = os.Remove(filepath.Join(opts.CLIBinDir, name))
		}
	}
	_ = os.Remove(opts.MetadataPath)
	_ = os.RemoveAll(opts.WebsiteRoot)
	for _, path := range []string{
		filepath.Join(opts.RuntimeRoot, "agent.sock"), filepath.Join(opts.RuntimeRoot, "helper.sock"),
		filepath.Join(opts.RuntimeRoot, "authd.sock"), filepath.Join(opts.AuthdRuntimeRoot, "control.sock"),
		filepath.Join(opts.AgentRuntimeRoot, "accounting.sock"),
	} {
		_ = os.Remove(path)
	}
	_ = os.Remove(opts.RuntimeRoot)
	_ = os.Remove(opts.AuthdRuntimeRoot)
	_ = os.Remove(opts.AgentRuntimeRoot)
	if opts.PurgeConfig {
		_ = os.RemoveAll(opts.ConfigRoot)
		_ = os.RemoveAll(opts.AuthdRoot)
	}
	if opts.PurgeData {
		_ = os.RemoveAll(opts.StateRoot)
		_ = os.RemoveAll(opts.AgentStateRoot)
		_ = os.RemoveAll(opts.AuthdStateRoot)
	}
	if opts.RemoveUsers {
		if !opts.SkipOwnership {
			if err := helper.RemoveServiceUsers(); err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(opts.Output, "H2MP application removed; configuration/data/master key/certificates/backups preserved unless explicitly purged.")
	return nil
}
