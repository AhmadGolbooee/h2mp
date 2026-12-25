package install

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/release"
)

var (
	requiredAgentBinaries = []string{"h2mp", "h2mp-agent", "h2mp-helper", "h2mp-authd"}
	requiredAgentUnits    = []string{"h2mp-helper.service", "h2mp-agent.service", "h2mp-authd.service", "h2mp-instance@.service"}
	fixedAgentUnitOrder   = []string{"h2mp-authd.service", "h2mp-helper.service", "h2mp-agent.service"}
)

func agentTLSDir(opts Options) string { return filepath.Join(opts.AgentStateRoot, "tls") }
func agentCertPath(opts Options) string {
	return filepath.Join(agentTLSDir(opts), "agent.crt")
}
func agentKeyPath(opts Options) string {
	return filepath.Join(agentTLSDir(opts), "agent.key")
}
func agentTokenPath(opts Options) string {
	return filepath.Join(opts.AgentStateRoot, "enroll.token")
}
func agentCPCAPath(opts Options) string {
	return filepath.Join(opts.ConfigRoot, "agent-cp-ca.pem")
}
func agentHelperState(opts Options) string {
	return filepath.Join(opts.StateRoot, "helper")
}

func validateCPCAFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("CP CA file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > 128*1024 {
		return nil, errors.New("CP CA file must be a regular non-symlink file up to 128 KiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("CP CA file is unreadable")
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("CP CA file must be a PEM certificate")
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return nil, errors.New("CP CA certificate is invalid")
	}
	if strings.TrimSpace(string(rest)) != "" {
		// Allow a bundle of certificates, but each block must be a certificate.
		for len(strings.TrimSpace(string(rest))) > 0 {
			next, tail := pem.Decode(rest)
			if next == nil || next.Type != "CERTIFICATE" {
				return nil, errors.New("CP CA file contains an invalid PEM block")
			}
			if _, err := x509.ParseCertificate(next.Bytes); err != nil {
				return nil, errors.New("CP CA certificate is invalid")
			}
			rest = tail
		}
	}
	return data, nil
}

func validateEnrollmentToken(raw string) (string, error) {
	token := strings.TrimSpace(raw)
	if len(token) < 32 || len(token) > 256 {
		return "", errors.New("enrollment token length is invalid")
	}
	for _, ch := range token {
		if ch <= 0x20 || ch >= 0x7f {
			return "", errors.New("enrollment token contains invalid characters")
		}
	}
	return token, nil
}

func readEnrollmentTokenSource(opts Options) (string, error) {
	if len(opts.EnrollmentTokenBytes) > 0 {
		if len(opts.EnrollmentTokenBytes) > 1024 {
			return "", errors.New("enrollment token input exceeds limit")
		}
		return validateEnrollmentToken(string(opts.EnrollmentTokenBytes))
	}
	path := strings.TrimSpace(opts.EnrollmentTokenPath)
	if path == "" {
		return "", errors.New("enrollment token file or fd is required for first Agent installation")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("enrollment token file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > 1024 {
		return "", errors.New("enrollment token file must be a regular non-symlink file up to 1 KiB")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("enrollment token file mode must not grant group/world access (use 0600)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("enrollment token file is unreadable")
	}
	return validateEnrollmentToken(string(data))
}

func checkNoForeignFilesAgent(opts Options) error {
	allowed := map[string]map[string]bool{
		opts.ConfigRoot:     {"instances": true, "certs": true, "agent.json": true, "agent-cp-ca.pem": true},
		opts.AuthdRoot:      {"authd.json": true},
		opts.StateRoot:      {"helper": true, "install.json": true, "upgrade-snapshots": true, "wizard-state.json": true},
		opts.AgentStateRoot: {"tls": true, "enroll.token": true, "desired-state": true, "accounting": true, "journal.json": true, "audit-buffer.json": true, "status.json": true, "identity.json": true, "accounting-targets.json": true},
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
			if strings.HasPrefix(name, "pre-upgrade-") || strings.HasPrefix(name, ".h2mp-install-") || strings.HasPrefix(name, "upgrade-") || strings.HasPrefix(name, ".tmp-") {
				continue
			}
			if !names[name] {
				return fmt.Errorf("conflicting file or directory %s exists; refusing to overwrite existing data", filepath.Join(dir, name))
			}
		}
	}
	return nil
}

func preflightAgentInstall(opts Options) error {
	if info, err := os.Lstat(opts.AgentConfigPath); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("agent config path is not a regular non-symlink file")
		}
		cfg, loadErr := agent.LoadConfig(opts.AgentConfigPath)
		if loadErr != nil {
			return fmt.Errorf("existing agent config is invalid: %w", loadErr)
		}
		if !cfg.IsRemote() {
			return errors.New("existing agent config is local Mode A; refusing to replace it with Agent-only remote config")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if strings.TrimSpace(opts.ControlPlaneURL) == "" {
			return errors.New("--control-plane-url is required for first Agent installation")
		}
		cfg := agent.DefaultConfig()
		cfg.Mode = "remote"
		cfg.ServerSocket = ""
		cfg.HelperSocket = filepath.Join(opts.RuntimeRoot, "helper.sock")
		cfg.StateDir = opts.AgentStateRoot
		cfg.ControlPlaneURL = strings.TrimSpace(opts.ControlPlaneURL)
		cfg.TLSCAFile = agentCPCAPath(opts)
		cfg.TLSCertFile = agentCertPath(opts)
		cfg.TLSKeyFile = agentKeyPath(opts)
		cfg.EnrollmentTokenFile = agentTokenPath(opts)
		cfg.AuthdControlSocket = filepath.Join(opts.AuthdRuntimeRoot, "control.sock")
		cfg.AuthdSyncIntervalSeconds = 15
		cfg.AccountingSocket = filepath.Join(opts.AgentRuntimeRoot, "accounting.sock")
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("generated remote Agent config is invalid: %w", err)
		}
	} else {
		return err
	}
	if _, err := os.Lstat(agentCPCAPath(opts)); err == nil {
		if _, err := validateCPCAFile(agentCPCAPath(opts)); err != nil {
			return fmt.Errorf("existing %w", err)
		}
		if strings.TrimSpace(opts.CPCAPath) != "" {
			data, err := validateCPCAFile(opts.CPCAPath)
			if err != nil {
				return err
			}
			cur, _ := os.ReadFile(agentCPCAPath(opts))
			if strings.TrimSpace(string(cur)) != strings.TrimSpace(string(data)) {
				return errors.New("existing pinned CP CA differs from supplied --cp-ca-file; refusing silent trust-anchor change")
			}
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if strings.TrimSpace(opts.CPCAPath) == "" {
			return errors.New("--cp-ca-file is required for first Agent installation")
		}
		if _, err := validateCPCAFile(opts.CPCAPath); err != nil {
			return err
		}
	} else {
		return err
	}
	if info, err := os.Lstat(agentTokenPath(opts)); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("existing enrollment token path is not a regular non-symlink file")
		}
		if _, err := readEnrollmentTokenSource(Options{EnrollmentTokenPath: agentTokenPath(opts)}); err != nil {
			return fmt.Errorf("existing %w", err)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if info, certErr := os.Lstat(agentCertPath(opts)); certErr != nil || !info.Mode().IsRegular() {
			if _, err := readEnrollmentTokenSource(opts); err != nil {
				return err
			}
		}
	} else {
		return err
	}
	return nil
}

func prepareAgentDirectories(opts Options, ids serviceIDs) error {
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
		{opts.AuthdRoot, 0o750, ids.authdUID, ids.h2mpGID},
		{opts.AuthdStateRoot, 0o700, ids.authdUID, ids.h2mpGID},
		{opts.AgentStateRoot, 0o700, ids.agentUID, ids.agentGID},
		{agentTLSDir(opts), 0o700, ids.agentUID, ids.agentGID},
		{opts.StateRoot, 0o751, 0, 0},
		{agentHelperState(opts), 0o700, 0, 0},
		{opts.RuntimeRoot, 0o750, 0, ids.h2mpGID},
		{opts.AuthdRuntimeRoot, 0o755, ids.authdUID, ids.h2mpGID},
		{opts.AgentRuntimeRoot, 0o755, ids.agentUID, ids.agentGID},
		{opts.SystemdRoot, 0o755, 0, 0},
		{opts.BinaryRoot, 0o755, 0, 0},
		{opts.CLIBinDir, 0o755, 0, 0},
	}
	for _, spec := range specs {
		if err := mkdirOwned(opts, spec.path, spec.mode, spec.uid, spec.gid); err != nil {
			return err
		}
	}
	return nil
}

func writeOrValidateAgentCPCA(opts Options, ids serviceIDs) error {
	path := agentCPCAPath(opts)
	existing, err := os.Lstat(path)
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0 {
			return errors.New("CP CA path is not a regular non-symlink file")
		}
		if _, err := validateCPCAFile(path); err != nil {
			return fmt.Errorf("existing %w", err)
		}
		if strings.TrimSpace(opts.CPCAPath) != "" {
			data, err := validateCPCAFile(opts.CPCAPath)
			if err != nil {
				return err
			}
			cur, _ := os.ReadFile(path)
			if strings.TrimSpace(string(cur)) != strings.TrimSpace(string(data)) {
				return errors.New("existing pinned CP CA differs from supplied --cp-ca-file; refusing silent trust-anchor change")
			}
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if strings.TrimSpace(opts.CPCAPath) == "" {
		return errors.New("--cp-ca-file is required for first Agent installation")
	}
	data, err := validateCPCAFile(opts.CPCAPath)
	if err != nil {
		return err
	}
	if err := writeFileAtomicOwned(opts, path, data, 0o644, 0, 0); err != nil {
		return err
	}
	return chownIfNeeded(opts, path, 0, 0)
}

func writeOrValidateAgentEnrollmentToken(opts Options, ids serviceIDs) error {
	path := agentTokenPath(opts)
	existing, err := os.Lstat(path)
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0 {
			return errors.New("existing enrollment token path is not a regular non-symlink file")
		}
		if _, err := readEnrollmentTokenSource(Options{EnrollmentTokenPath: path}); err != nil {
			return fmt.Errorf("existing %w", err)
		}
		// Preserve an existing pending token on idempotent reinstall/upgrade.
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// If a client certificate already exists, no token is needed (already enrolled).
	if info, certErr := os.Lstat(agentCertPath(opts)); certErr == nil && info.Mode().IsRegular() {
		return nil
	}
	token, err := readEnrollmentTokenSource(opts)
	if err != nil {
		return err
	}
	if err := writeFileAtomicOwned(opts, path, []byte(token+"\n"), 0o600, ids.agentUID, ids.agentGID); err != nil {
		return err
	}
	// Clear caller-owned token bytes after persisting to the restricted node file.
	for i := range opts.EnrollmentTokenBytes {
		opts.EnrollmentTokenBytes[i] = 0
	}
	return nil
}

func writeOrValidateRemoteAgentConfig(opts Options, ids serviceIDs) error {
	existing, err := os.Lstat(opts.AgentConfigPath)
	if err == nil {
		if !existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0 {
			return errors.New("agent config path is not a regular non-symlink file")
		}
		cfg, loadErr := agent.LoadConfig(opts.AgentConfigPath)
		if loadErr != nil {
			return fmt.Errorf("existing agent config is invalid: %w", loadErr)
		}
		if !cfg.IsRemote() {
			return errors.New("existing agent config is local Mode A; refusing to replace it with Agent-only remote config")
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if strings.TrimSpace(opts.ControlPlaneURL) == "" {
		return errors.New("--control-plane-url is required for first Agent installation")
	}
	cfg := agent.DefaultConfig()
	cfg.Mode = "remote"
	cfg.ServerSocket = ""
	cfg.HelperSocket = filepath.Join(opts.RuntimeRoot, "helper.sock")
	cfg.StateDir = opts.AgentStateRoot
	cfg.ControlPlaneURL = strings.TrimSpace(opts.ControlPlaneURL)
	cfg.TLSCAFile = agentCPCAPath(opts)
	cfg.TLSCertFile = agentCertPath(opts)
	cfg.TLSKeyFile = agentKeyPath(opts)
	cfg.EnrollmentTokenFile = agentTokenPath(opts)
	cfg.AuthdControlSocket = filepath.Join(opts.AuthdRuntimeRoot, "control.sock")
	cfg.AuthdSyncIntervalSeconds = 15
	cfg.AccountingSocket = filepath.Join(opts.AgentRuntimeRoot, "accounting.sock")
	gid := uint32(ids.h2mpGID)
	cfg.AccountingAllowedGID = &gid
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("generated remote Agent config is invalid: %w", err)
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomicOwned(opts, opts.AgentConfigPath, append(raw, '\n'), 0o600, ids.agentUID, ids.agentGID); err != nil {
		return err
	}
	if _, err := agent.LoadConfig(opts.AgentConfigPath); err != nil {
		return fmt.Errorf("generated remote Agent config failed validation: %w", err)
	}
	return nil
}

func installAgentBinaries(opts Options, v release.VerifiedBundle) error {
	for _, name := range requiredAgentBinaries {
		src := filepath.Join(v.Dir, "bin", name)
		dst := filepath.Join(opts.BinaryRoot, name)
		if err := copyFileAtomicOwned(opts, src, dst, 0o755, 0, 0); err != nil {
			return fmt.Errorf("install binary %s: %w", name, err)
		}
	}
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

func installAgentUnits(opts Options, v release.VerifiedBundle) error {
	for _, name := range requiredAgentUnits {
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

func ensureAgentOnlyHost(opts Options) error {
	if info, err := os.Lstat(filepath.Join(opts.BinaryRoot, "h2mp-server")); err == nil && info.Mode().IsRegular() {
		return errors.New("existing Control Plane binary h2mp-server found; refusing to mix Standalone and Agent-only installations")
	}
	if _, err := os.Lstat(filepath.Join(opts.SystemdRoot, "h2mp-server.service")); err == nil {
		return errors.New("existing Control Plane unit h2mp-server.service found; refusing to mix Standalone and Agent-only installations")
	}
	return nil
}

func startAgentServices(opts Options) error {
	if err := helper.Systemctl("daemon-reload", ""); err != nil {
		return err
	}
	for _, unit := range fixedAgentUnitOrder {
		if err := helper.Systemctl("enable", unit); err != nil {
			return err
		}
		if err := helper.Systemctl("start", unit); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		allActive := true
		for _, unit := range fixedAgentUnitOrder {
			active, err := helper.SystemctlActive(unit)
			if err != nil || !active {
				allActive = false
				break
			}
		}
		if allActive {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("Agent-only services did not become active")
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func stopAgentServices() error {
	var firstErr error
	for _, unit := range []string{"h2mp-agent.service", "h2mp-helper.service", "h2mp-authd.service"} {
		if err := helper.Systemctl("stop", unit); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// InstallAgent performs verified Agent-only installation or idempotent
// same-version reinstall. No Control Plane binary, unit, database or master
// key is created. Existing configs, certificates, keys and state are preserved.
func InstallAgent(ctx context.Context, opts Options) (Result, error) {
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
		return result, errors.New("signed Agent release bundle directory and trusted public key are required")
	}
	verified, err := VerifyAgentBundle(opts.BundleDir, opts.PublicKeyPath)
	if err != nil {
		return result, fmt.Errorf("Agent release bundle verification failed: %w", err)
	}
	meta, metaErr := loadMetadata(opts.MetadataPath)
	existing := metaErr == nil
	if existing {
		if meta.Channel != release.ChannelAgent {
			return result, fmt.Errorf("existing installation channel %q is not agent; use the Standalone installer or a separate host", meta.Channel)
		}
		if meta.Version != verified.Manifest.Version || meta.Commit != verified.Manifest.Commit {
			return result, fmt.Errorf("existing Agent installation %s (%s) differs from bundle %s (%s); use upgrade", meta.Version, meta.Commit, verified.Manifest.Version, verified.Manifest.Commit)
		}
	} else if !errors.Is(metaErr, os.ErrNotExist) {
		return result, fmt.Errorf("existing install metadata is invalid: %w", metaErr)
	}
	if err := ensureAgentOnlyHost(opts); err != nil {
		return result, err
	}
	if err := checkNoForeignFilesAgent(opts); err != nil {
		return result, err
	}
	if err := preflightAgentInstall(opts); err != nil {
		return result, err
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
	if err := prepareAgentDirectories(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateAgentCPCA(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateRemoteAgentConfig(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateAgentEnrollmentToken(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateAuthdConfig(opts, ids); err != nil {
		return result, err
	}
	if err := installAgentBinaries(opts, verified); err != nil {
		return result, err
	}
	coreIdentity, err := installCoreBinary(opts, verified)
	if err != nil {
		return result, err
	}
	if err := installAgentUnits(opts, verified); err != nil {
		return result, err
	}
	now := nowRFC3339()
	installedAt := now
	if existing && meta.InstalledAt != "" {
		installedAt = meta.InstalledAt
	}
	newMeta := Metadata{
		Version: verified.Manifest.Version, Commit: verified.Manifest.Commit,
		BuildDate: verified.Manifest.BuildDate, Channel: release.ChannelAgent,
		OS: verified.Manifest.OS, Arch: verified.Manifest.Arch, MinVersion: verified.Manifest.MinVersion,
		SchemaVersion: 0, ManifestSHA256: verified.ManifestHash,
		CoreVersion: verified.Manifest.CoreVersion, CoreCommit: verified.Manifest.CoreCommit,
		CoreSHA256: verified.Manifest.CoreSHA256, CoreSize: verified.Manifest.CoreSize,
		InstalledAt: installedAt, UpdatedAt: now,
	}
	if err := writeMetadata(opts, newMeta); err != nil {
		return result, err
	}
	result = Result{
		Channel: release.ChannelAgent, Version: newMeta.Version, Commit: newMeta.Commit,
		SchemaVersion: 0, AlreadyInitialized: existing, Reinstalled: existing,
		CoreInstalledSHA256: coreIdentity.SHA256, ManifestSHA256: verified.ManifestHash,
	}
	if opts.Start {
		if err := startAgentServices(opts); err != nil {
			return result, err
		}
		result.ServicesStarted = true
	}
	fmt.Fprintf(opts.Output, "H2MP Agent %s installed (channel agent, core %s verified)\n", newMeta.Version, coreIdentity.SHA256)
	return result, nil
}

// UpgradeAgent verifies and stages a newer signed Agent-only bundle, snapshots
// the previous binaries/units/metadata, and rolls back on failure. Existing
// config, credentials and state are preserved; no database exists on the node.
func UpgradeAgent(ctx context.Context, opts Options) (Result, error) {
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
		return result, errors.New("signed Agent release bundle directory and trusted public key are required")
	}
	verified, err := VerifyAgentBundle(opts.BundleDir, opts.PublicKeyPath)
	if err != nil {
		return result, fmt.Errorf("Agent release bundle verification failed: %w", err)
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil {
		return result, fmt.Errorf("existing Agent installation metadata unavailable: %w", err)
	}
	if meta.Channel != release.ChannelAgent {
		return result, fmt.Errorf("existing installation channel %q is not agent; refusing Agent-only upgrade", meta.Channel)
	}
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
	if err := prepareAgentDirectories(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateAgentCPCA(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateRemoteAgentConfig(opts, ids); err != nil {
		return result, err
	}
	if err := writeOrValidateAuthdConfig(opts, ids); err != nil {
		return result, err
	}
	snapshotDir := filepath.Join(opts.StateRoot, "upgrade-snapshots", "pre-"+time.Now().UTC().Format("20060102T150405Z"))
	if err := mkdirOwned(opts, snapshotDir, 0o700, 0, 0); err != nil {
		return result, err
	}
	for _, name := range append(append([]string{}, requiredAgentBinaries...), "hysteria") {
		src := filepath.Join(opts.BinaryRoot, name)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := copyFileAtomicOwned(opts, src, filepath.Join(snapshotDir, name), 0o755, 0, 0); err != nil {
				return result, err
			}
		}
	}
	for _, name := range requiredAgentUnits {
		src := filepath.Join(opts.SystemdRoot, name)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := copyFileAtomicOwned(opts, src, filepath.Join(snapshotDir, name), 0o644, 0, 0); err != nil {
				return result, err
			}
		}
	}
	oldMetaRaw, _ := json.MarshalIndent(meta, "", "  ")
	_ = writeFileAtomicOwned(opts, filepath.Join(snapshotDir, "install.json"), append(oldMetaRaw, '\n'), 0o644, 0, 0)
	rollback := func(cause error) (Result, error) {
		if opts.Start {
			_ = stopAgentServices()
		}
		for _, name := range append(append([]string{}, requiredAgentBinaries...), "hysteria") {
			src := filepath.Join(snapshotDir, name)
			if _, statErr := os.Stat(src); statErr == nil {
				_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.BinaryRoot, name), 0o755, 0, 0)
			}
		}
		for _, name := range requiredAgentUnits {
			src := filepath.Join(snapshotDir, name)
			if _, statErr := os.Stat(src); statErr == nil {
				_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.SystemdRoot, name), 0o644, 0, 0)
			}
		}
		_ = copyFileAtomicOwned(opts, filepath.Join(snapshotDir, "install.json"), opts.MetadataPath, 0o644, 0, 0)
		if opts.Start {
			_ = helper.Systemctl("daemon-reload", "")
			_ = startAgentServices(opts)
		}
		return result, fmt.Errorf("Agent upgrade failed and was rolled back: %w", cause)
	}
	if opts.Start {
		if err := stopAgentServices(); err != nil {
			return result, fmt.Errorf("stop Agent services before upgrade: %w", err)
		}
	}
	if err := installAgentBinaries(opts, verified); err != nil {
		return rollback(err)
	}
	coreIdentity, err := installCoreBinary(opts, verified)
	if err != nil {
		return rollback(err)
	}
	if err := installAgentUnits(opts, verified); err != nil {
		return rollback(err)
	}
	newMeta := Metadata{
		Version: verified.Manifest.Version, Commit: verified.Manifest.Commit,
		BuildDate: verified.Manifest.BuildDate, Channel: release.ChannelAgent,
		OS: verified.Manifest.OS, Arch: verified.Manifest.Arch, MinVersion: verified.Manifest.MinVersion,
		SchemaVersion: 0, ManifestSHA256: verified.ManifestHash,
		CoreVersion: verified.Manifest.CoreVersion, CoreCommit: verified.Manifest.CoreCommit,
		CoreSHA256: verified.Manifest.CoreSHA256, CoreSize: verified.Manifest.CoreSize,
		InstalledAt: meta.InstalledAt, UpdatedAt: nowRFC3339(),
	}
	if err := writeMetadata(opts, newMeta); err != nil {
		return rollback(err)
	}
	result = Result{
		Channel: release.ChannelAgent, Version: newMeta.Version, Commit: newMeta.Commit,
		SchemaVersion: 0, AlreadyInitialized: true, Reinstalled: cmp == 0, UpgradedFrom: meta.Version,
		CoreInstalledSHA256: coreIdentity.SHA256, ManifestSHA256: verified.ManifestHash,
	}
	if opts.Start {
		if err := startAgentServices(opts); err != nil {
			return rollback(fmt.Errorf("post-upgrade Agent service check failed: %w", err))
		}
		result.ServicesStarted = true
	}
	fmt.Fprintf(opts.Output, "H2MP Agent upgraded %s -> %s (channel agent)\n", meta.Version, newMeta.Version)
	return result, nil
}

// ApplyAgentUpdateStage verifies a staged signed Agent archive and applies it
// without restarting services. It reuses UpgradeAgent (same verification,
// snapshot and atomic file rules) so no installer logic is duplicated. The
// Agent reports the task result and then requests service activation; the
// Control Plane wave health gate verifies the new Agent heartbeat version.
func ApplyAgentUpdateStage(ctx context.Context, opts Options, archivePath, publicKeyPath string) (Result, error) {
	var result Result
	verified, bundleDir, cleanup, err := release.VerifyBundleArchive(archivePath, publicKeyPath)
	if err != nil {
		return result, fmt.Errorf("Agent update archive verification failed: %w", err)
	}
	defer cleanup()
	if err := validateVerifiedBundleForChannel(verified, release.ChannelAgent); err != nil {
		return result, err
	}
	opts.BundleDir = bundleDir
	opts.PublicKeyPath = publicKeyPath
	opts.Start = false
	return UpgradeAgent(ctx, opts)
}

// RollbackAgentUpgrade restores an explicit pre-upgrade Agent snapshot.
func RollbackAgentUpgrade(opts Options, snapshotDir string) error {
	if err := opts.normalize(); err != nil {
		return err
	}
	if err := checkRoot(opts); err != nil {
		return err
	}
	if strings.TrimSpace(snapshotDir) == "" {
		return errors.New("rollback requires --snapshot-dir")
	}
	if err := validateAbsPath(snapshotDir); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(snapshotDir, "install.json")); err != nil {
		return errors.New("Agent snapshot is missing install metadata")
	}
	if opts.Start {
		_ = stopAgentServices()
	}
	for _, name := range append(append([]string{}, requiredAgentBinaries...), "hysteria") {
		src := filepath.Join(snapshotDir, name)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := copyFileAtomicOwned(opts, src, filepath.Join(opts.BinaryRoot, name), 0o755, 0, 0); err != nil {
				return err
			}
		}
	}
	for _, name := range requiredAgentUnits {
		src := filepath.Join(snapshotDir, name)
		if _, statErr := os.Stat(src); statErr == nil {
			if err := copyFileAtomicOwned(opts, src, filepath.Join(opts.SystemdRoot, name), 0o644, 0, 0); err != nil {
				return err
			}
		}
	}
	if err := copyFileAtomicOwned(opts, filepath.Join(snapshotDir, "install.json"), opts.MetadataPath, 0o644, 0, 0); err != nil {
		return err
	}
	if opts.Start {
		if err := helper.Systemctl("daemon-reload", ""); err != nil {
			return err
		}
		return startAgentServices(opts)
	}
	return nil
}

// UninstallAgent removes only Agent-only application assets and preserves
// config, state, certificates and service users unless explicitly purged.
func UninstallAgent(opts Options) error {
	if err := opts.normalize(); err != nil {
		return err
	}
	if err := checkRoot(opts); err != nil {
		return err
	}
	if (opts.PurgeConfig || opts.PurgeData || opts.RemoveUsers) && !opts.ConfirmPurge {
		return errors.New("destructive uninstall requires explicit confirmation")
	}
	meta, metaErr := loadMetadata(opts.MetadataPath)
	if metaErr == nil && meta.Channel != release.ChannelAgent {
		return fmt.Errorf("existing installation channel %q is not agent; refusing Agent-only uninstall", meta.Channel)
	}
	for _, unit := range []string{"h2mp-agent.service", "h2mp-helper.service", "h2mp-authd.service"} {
		_ = helper.Systemctl("stop", unit)
		_ = helper.Systemctl("disable", unit)
	}
	for _, unit := range requiredAgentUnits {
		_ = os.Remove(filepath.Join(opts.SystemdRoot, unit))
	}
	_ = helper.Systemctl("daemon-reload", "")
	for _, name := range append(append([]string{}, requiredAgentBinaries...), "hysteria") {
		_ = os.Remove(filepath.Join(opts.BinaryRoot, name))
	}
	_ = os.Remove(opts.BinaryRoot)
	if opts.CLIBinDir != opts.BinaryRoot {
		for _, name := range []string{"h2mp", "h2mp-wizard"} {
			_ = os.Remove(filepath.Join(opts.CLIBinDir, name))
		}
	}
	_ = os.Remove(opts.MetadataPath)
	for _, path := range []string{
		filepath.Join(opts.RuntimeRoot, "helper.sock"),
		filepath.Join(opts.AuthdRuntimeRoot, "control.sock"),
		filepath.Join(opts.AuthdRuntimeRoot, "ca.pem"),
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
	if opts.RemoveUsers && !opts.SkipOwnership {
		if err := helper.RemoveServiceUsers(); err != nil {
			return err
		}
	}
	fmt.Fprintln(opts.Output, "H2MP Agent application removed; configuration/data/credentials/certificates preserved unless explicitly purged.")
	return nil
}

// DoctorAgent verifies Agent-only posture and health without printing secrets.
func DoctorAgent(ctx context.Context, opts Options) ([]Check, bool) {
	if err := opts.normalize(); err != nil {
		return []Check{{Name: "options", OK: false, Detail: err.Error()}}, false
	}
	var checks []Check
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		return addCheck(checks, "platform", false, "unsupported platform "+runtime.GOOS+"/"+runtime.GOARCH), false
	}
	ids, idErr := lookupFixedUIDGID()
	if idErr != nil {
		checks = addCheck(checks, "service_users", false, idErr.Error())
	} else {
		checks = addCheck(checks, "service_users", true, "fixed service users present")
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil {
		checks = addCheck(checks, "install_metadata", false, "installed Agent metadata missing or invalid")
	} else if meta.Channel != release.ChannelAgent {
		checks = addCheck(checks, "install_metadata", false, "installed metadata channel is not agent")
	} else {
		checks = addCheck(checks, "install_metadata", true, "installed Agent version "+meta.Version)
	}
	if idErr != nil {
		return checks, false
	}
	corePath := filepath.Join(opts.BinaryRoot, "hysteria")
	if identity, err := helper.VerifyCoreBinary(corePath); err != nil {
		checks = addCheck(checks, "core_binary", false, "pinned Core binary missing or invalid")
	} else {
		checks = addCheck(checks, "core_binary", true, "pinned v"+strings.TrimPrefix(identity.Version.Version, "v")+" digest verified")
	}
	binariesOK := true
	for _, name := range requiredAgentBinaries {
		path := filepath.Join(opts.BinaryRoot, name)
		if err := checkOwnerMode(path, 0o755, 0, 0, false); err != nil {
			binariesOK = false
			checks = addCheck(checks, "binary_"+name, false, err.Error())
		}
	}
	if binariesOK {
		checks = addCheck(checks, "binaries", true, "all four Agent release binaries present with root-owned 0755 mode")
	}
	if _, err := os.Lstat(filepath.Join(opts.BinaryRoot, "h2mp-server")); err == nil {
		checks = addCheck(checks, "no_control_plane_binary", false, "h2mp-server binary present on Agent-only host")
	} else {
		checks = addCheck(checks, "no_control_plane_binary", true, "no h2mp-server binary installed")
	}
	if _, err := os.Lstat(filepath.Join(opts.SystemdRoot, "h2mp-server.service")); err == nil {
		checks = addCheck(checks, "no_control_plane_unit", false, "h2mp-server unit present on Agent-only host")
	} else {
		checks = addCheck(checks, "no_control_plane_unit", true, "no h2mp-server unit installed")
	}
	expected := []struct {
		name string
		path string
		mode os.FileMode
		uid  int
		gid  int
		dir  bool
	}{
		{"config_root", opts.ConfigRoot, 0o751, 0, 0, true},
		{"instances_dir", filepath.Join(opts.ConfigRoot, "instances"), 0o750, 0, ids.hysteriaGID, true},
		{"certs_dir", filepath.Join(opts.ConfigRoot, "certs"), 0o700, 0, 0, true},
		{"cp_ca", agentCPCAPath(opts), 0o644, 0, 0, false},
		{"agent_state", opts.AgentStateRoot, 0o700, ids.agentUID, ids.agentGID, true},
		{"agent_tls_dir", agentTLSDir(opts), 0o700, ids.agentUID, ids.agentGID, true},
		{"helper_state_root", opts.StateRoot, 0o751, 0, 0, true},
		{"helper_state", agentHelperState(opts), 0o700, 0, 0, true},
		{"authd_root", opts.AuthdRoot, 0o750, ids.authdUID, ids.h2mpGID, true},
		{"authd_state", opts.AuthdStateRoot, 0o700, ids.authdUID, ids.h2mpGID, true},
		{"agent_config", opts.AgentConfigPath, 0o600, ids.agentUID, ids.agentGID, false},
		{"authd_config", opts.AuthdConfigPath, 0o600, ids.authdUID, ids.h2mpGID, false},
	}
	for _, item := range expected {
		if err := checkOwnerMode(item.path, item.mode, item.uid, item.gid, item.dir); err != nil {
			checks = addCheck(checks, item.name, false, err.Error())
		} else {
			checks = addCheck(checks, item.name, true, fmt.Sprintf("mode %04o owner %d:%d", item.mode, item.uid, item.gid))
		}
	}
	if cfg, err := agent.LoadConfig(opts.AgentConfigPath); err != nil {
		checks = addCheck(checks, "agent_config_valid", false, err.Error())
	} else if !cfg.IsRemote() {
		checks = addCheck(checks, "agent_config_valid", false, "Agent config is not remote mode")
	} else {
		checks = addCheck(checks, "agent_config_valid", true, "strict remote Agent config valid")
	}
	if _, err := authd.LoadConfig(opts.AuthdConfigPath); err != nil {
		checks = addCheck(checks, "authd_config_valid", false, err.Error())
	} else {
		checks = addCheck(checks, "authd_config_valid", true, "strict authd config valid")
	}
	if _, err := validateCPCAFile(agentCPCAPath(opts)); err != nil {
		checks = addCheck(checks, "cp_ca_valid", false, err.Error())
	} else {
		checks = addCheck(checks, "cp_ca_valid", true, "pinned CP CA PEM valid")
	}
	for _, item := range []struct{ name, path string }{
		{"agent_certificate", agentCertPath(opts)}, {"agent_private_key", agentKeyPath(opts)}, {"enrollment_token", agentTokenPath(opts)},
	} {
		info, err := os.Lstat(item.path)
		if errors.Is(err, os.ErrNotExist) {
			if item.name == "enrollment_token" {
				checks = addCheck(checks, item.name, true, "absent (Agent already enrolled)")
			} else {
				checks = addCheck(checks, item.name, false, "missing")
			}
			continue
		}
		if err != nil {
			checks = addCheck(checks, item.name, false, "unreadable")
			continue
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
			checks = addCheck(checks, item.name, false, "must be a regular 0600 non-symlink file")
			continue
		}
		checks = addCheck(checks, item.name, true, "regular 0600 file present")
	}
	unitsOK := true
	for _, name := range requiredAgentUnits {
		path := filepath.Join(opts.SystemdRoot, name)
		if err := checkOwnerMode(path, 0o644, 0, 0, false); err != nil {
			unitsOK = false
			checks = addCheck(checks, "unit_"+name, false, err.Error())
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil || validateUnitContent(name, data) != nil {
			unitsOK = false
			checks = addCheck(checks, "unit_"+name, false, "unit content failed hardening validation")
		}
	}
	if unitsOK {
		checks = addCheck(checks, "units_hardened", true, "Agent unit files present root-owned 0644 with hardening directives")
	}
	if runtime.GOOS == "linux" && !opts.SkipOwnership {
		sockets := []struct{ name, path string }{
			{"helper_socket", filepath.Join(opts.RuntimeRoot, "helper.sock")},
			{"authd_control_socket", filepath.Join(opts.AuthdRuntimeRoot, "control.sock")},
		}
		for _, sock := range sockets {
			info, err := os.Lstat(sock.path)
			if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o660 {
				checks = addCheck(checks, sock.name, false, "Unix socket 0660 missing or wrong mode")
			} else {
				checks = addCheck(checks, sock.name, true, "Unix socket 0660 present")
			}
		}
		for _, unit := range fixedAgentUnitOrder {
			active, err := helper.SystemctlActive(unit)
			if err != nil || !active {
				checks = addCheck(checks, "service_"+unit, false, "unit not active")
			} else {
				checks = addCheck(checks, "service_"+unit, true, "active")
			}
		}
	}
	if runtime.GOOS == "linux" && !opts.SkipOwnership {
		for _, name := range []string{"h2mp", "h2mp-agent", "h2mp-authd", "hysteria"} {
			if _, err := os.Stat("/etc/passwd"); err == nil {
				_ = name
			}
		}
	}
	allOK := true
	for _, c := range checks {
		if !c.OK {
			allOK = false
		}
	}
	_ = ctx
	return checks, allOK
}
