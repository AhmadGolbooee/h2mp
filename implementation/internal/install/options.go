// Package install implements the M11 Standalone (Mode A) signed release
// installer, upgrade/rollback, offline restore, uninstall and local posture
// doctor. Privileged actions are limited to fixed H2MP paths, fixed service
// units and the pinned Core binary; no shell or arbitrary command/path/URL is
// accepted.
package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/helper"
)

const (
	DefaultConfigRoot    = "/etc/h2mp"
	DefaultAgentConfig   = "/etc/h2mp/agent.json"
	DefaultAuthdRoot     = "/etc/h2mp-authd"
	DefaultAuthdConfig   = "/etc/h2mp-authd/authd.json"
	DefaultStateRoot     = "/var/lib/h2mp"
	DefaultAgentState    = "/var/lib/h2mp-agent"
	DefaultDBPath        = "/var/lib/h2mp/h2mp.db"
	DefaultMasterKeyPath = "/var/lib/h2mp/master.key"
	DefaultAuthdState    = "/var/lib/h2mp-authd"
	DefaultRuntimeRoot   = "/run/h2mp"
	DefaultAuthdRuntime  = "/run/h2mp-authd"
	DefaultAgentRuntime  = "/run/h2mp-agent"
	DefaultSystemdRoot   = "/etc/systemd/system"
	DefaultBinaryRoot    = "/usr/local/lib/h2mp"
	DefaultCLIBinDir     = "/usr/local/bin"
	DefaultWebsiteRoot   = "/usr/local/share/h2mp/cloud-panah"
	DefaultMetadataPath  = "/var/lib/h2mp/install.json"
	DefaultPanelListen   = "127.0.0.1:8080"
	MinFreeBytes         = 256 << 20
)

// Options configures installer/upgrade/uninstall/doctor operations. Defaults
// are fixed production paths; tests may override paths in disposable roots.
type Options struct {
	BundleDir        string
	PublicKeyPath    string
	ConfigRoot       string
	AgentConfigPath  string
	AuthdRoot        string
	AuthdConfigPath  string
	StateRoot        string
	AgentStateRoot   string
	DBPath           string
	MasterKeyPath    string
	AuthdStateRoot   string
	RuntimeRoot      string
	AuthdRuntimeRoot string
	AgentRuntimeRoot string
	SystemdRoot      string
	BinaryRoot       string
	CLIBinDir        string
	WebsiteRoot      string
	MetadataPath     string
	PanelListen      string
	Start            bool
	Bootstrap        bool
	// PanelOnly installs a genuine Control-Plane-only host (wizard profile
	// `control-plane`, owner decision D4): no local Agent service/unit/config,
	// no h2mp-agent binary and no pinned Hysteria core binary. P1/P4 keep the
	// full stack.
	PanelOnly                bool
	AdminUsername            string
	AdminDisplayName         string
	AdminEmail               string
	TenantSlug               string
	TenantName               string
	InstanceName             string
	SecretWriter             io.Writer
	Output                   io.Writer
	SkipOwnership            bool
	AllowUnsupportedPlatform bool
	// BackupPath is used by offline restore and explicit recovery.
	BackupPath string
	// RecoveryKey, when non-empty, decrypts a manual backup archive. It is
	// supplied by the CLI from a TTY/secret FD/env, never argv.
	RecoveryKey string
	// ConfirmPurge is required for config/data destructive uninstall.
	PurgeConfig  bool
	PurgeData    bool
	RemoveUsers  bool
	ConfirmPurge bool
	// Agent-only Mode B installation inputs. The enrollment token is supplied
	// via a 0600 file or caller-provided secret bytes, never logged/committed.
	ControlPlaneURL      string
	CPCAPath             string
	EnrollmentTokenPath  string
	EnrollmentTokenBytes []byte
}

// DefaultOptions returns secure production defaults.
func DefaultOptions() Options {
	return Options{
		ConfigRoot: DefaultConfigRoot, AgentConfigPath: DefaultAgentConfig,
		AuthdRoot: DefaultAuthdRoot, AuthdConfigPath: DefaultAuthdConfig,
		StateRoot: DefaultStateRoot, AgentStateRoot: DefaultAgentState, DBPath: DefaultDBPath, MasterKeyPath: DefaultMasterKeyPath,
		AuthdStateRoot: DefaultAuthdState, RuntimeRoot: DefaultRuntimeRoot,
		AuthdRuntimeRoot: DefaultAuthdRuntime, AgentRuntimeRoot: DefaultAgentRuntime,
		SystemdRoot: DefaultSystemdRoot, BinaryRoot: DefaultBinaryRoot, CLIBinDir: DefaultCLIBinDir,
		WebsiteRoot: DefaultWebsiteRoot,
		MetadataPath: DefaultMetadataPath, PanelListen: DefaultPanelListen,
		Start: true, Bootstrap: true, TenantSlug: "default", AdminUsername: "owner",
		Output: io.Discard,
	}
}

func (o *Options) normalize() error {
	d := DefaultOptions()
	setDefault := func(dst *string, v string) {
		if strings.TrimSpace(*dst) == "" {
			*dst = v
		}
	}
	setDefault(&o.ConfigRoot, d.ConfigRoot)
	setDefault(&o.AgentConfigPath, d.AgentConfigPath)
	setDefault(&o.AuthdRoot, d.AuthdRoot)
	setDefault(&o.AuthdConfigPath, d.AuthdConfigPath)
	setDefault(&o.StateRoot, d.StateRoot)
	setDefault(&o.AgentStateRoot, d.AgentStateRoot)
	setDefault(&o.DBPath, d.DBPath)
	setDefault(&o.MasterKeyPath, d.MasterKeyPath)
	setDefault(&o.AuthdStateRoot, d.AuthdStateRoot)
	setDefault(&o.RuntimeRoot, d.RuntimeRoot)
	setDefault(&o.AuthdRuntimeRoot, d.AuthdRuntimeRoot)
	setDefault(&o.AgentRuntimeRoot, d.AgentRuntimeRoot)
	setDefault(&o.SystemdRoot, d.SystemdRoot)
	setDefault(&o.BinaryRoot, d.BinaryRoot)
	setDefault(&o.CLIBinDir, d.CLIBinDir)
	setDefault(&o.WebsiteRoot, d.WebsiteRoot)
	setDefault(&o.MetadataPath, d.MetadataPath)
	setDefault(&o.PanelListen, d.PanelListen)
	setDefault(&o.TenantSlug, d.TenantSlug)
	setDefault(&o.AdminUsername, d.AdminUsername)
	if o.Output == nil {
		o.Output = io.Discard
	}
	for name, path := range map[string]string{
		"config_root": o.ConfigRoot, "agent_config": o.AgentConfigPath, "authd_root": o.AuthdRoot,
		"authd_config": o.AuthdConfigPath, "state_root": o.StateRoot, "agent_state": o.AgentStateRoot, "db_path": o.DBPath,
		"master_key": o.MasterKeyPath, "authd_state": o.AuthdStateRoot, "runtime_root": o.RuntimeRoot,
		"authd_runtime": o.AuthdRuntimeRoot, "agent_runtime": o.AgentRuntimeRoot,
		"systemd_root": o.SystemdRoot, "binary_root": o.BinaryRoot, "cli_bin_dir": o.CLIBinDir,
		"website_root": o.WebsiteRoot, "metadata_path": o.MetadataPath,
	} {
		if err := validateAbsPath(path); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func validateAbsPath(p string) error {
	if p == "" || strings.ContainsAny(p, "\x00\r\n") || strings.TrimSpace(p) != p {
		return errors.New("must be a clean absolute path")
	}
	if strings.HasPrefix(p, "/") {
		if filepath.ToSlash(filepath.Clean(p)) != p || p == "/" {
			return errors.New("must be a clean absolute path")
		}
		return nil
	}
	// Allow clean Windows absolute paths for portable non-root tests; the
	// production installer itself only runs on Linux paths.
	if filepath.IsAbs(p) && filepath.Clean(p) == p && filepath.Dir(p) != p {
		return nil
	}
	return errors.New("must be a clean absolute path")
}

// Metadata is the non-secret installed release record.
type Metadata struct {
	Version        string `json:"version"`
	Commit         string `json:"commit"`
	BuildDate      string `json:"build_date"`
	Channel        string `json:"channel"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	MinVersion     string `json:"min_version,omitempty"`
	SchemaVersion  int    `json:"schema_version"`
	ManifestSHA256 string `json:"manifest_sha256"`
	CoreVersion    string `json:"core_version"`
	CoreCommit     string `json:"core_commit"`
	CoreSHA256     string `json:"core_sha256"`
	CoreSize       int64  `json:"core_size"`
	InstalledAt    string `json:"installed_at"`
	UpdatedAt      string `json:"updated_at"`
	// PanelOnly records a Control-Plane-only installation (no local Agent,
	// no Hysteria core). Omitted/false means the full standalone stack.
	PanelOnly bool `json:"panel_only,omitempty"`
}

// Result summarizes an install/upgrade operation.
type Result struct {
	Channel             string `json:"channel,omitempty"`
	Version             string `json:"version"`
	Commit              string `json:"commit"`
	SchemaVersion       int    `json:"schema_version"`
	AlreadyInitialized  bool   `json:"already_initialized"`
	Bootstrapped        bool   `json:"bootstrapped"`
	AdminUsername       string `json:"admin_username,omitempty"`
	Reinstalled         bool   `json:"reinstalled"`
	UpgradedFrom        string `json:"upgraded_from,omitempty"`
	PreUpgradeBackup    string `json:"pre_upgrade_backup,omitempty"`
	ServicesStarted     bool   `json:"services_started"`
	CoreInstalledSHA256 string `json:"core_installed_sha256"`
	ManifestSHA256      string `json:"manifest_sha256"`
	PanelOnly           bool   `json:"panel_only,omitempty"`
}

type serviceIDs struct {
	h2mpUID, h2mpGID         int
	agentUID, agentGID       int
	authdUID, authdGID       int
	hysteriaUID, hysteriaGID int
}

func resolveServiceIDs(opts Options) (serviceIDs, error) {
	var ids serviceIDs
	if opts.SkipOwnership {
		return ids, nil
	}
	if runtime.GOOS != "linux" {
		return ids, errors.New("service users require Linux")
	}
	lookup := func(name string) (int, int, error) {
		u, err := user.Lookup(name)
		if err != nil {
			return 0, 0, fmt.Errorf("required service user %s is missing", name)
		}
		uid, err := strconv.Atoi(u.Uid)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid uid for %s", name)
		}
		gid, err := strconv.Atoi(u.Gid)
		if err != nil {
			return 0, 0, fmt.Errorf("invalid gid for %s", name)
		}
		return uid, gid, nil
	}
	var err error
	if ids.h2mpUID, ids.h2mpGID, err = lookup("h2mp"); err != nil {
		return ids, err
	}
	if ids.agentUID, ids.agentGID, err = lookup("h2mp-agent"); err != nil {
		return ids, err
	}
	if ids.authdUID, ids.authdGID, err = lookup("h2mp-authd"); err != nil {
		return ids, err
	}
	if ids.hysteriaUID, ids.hysteriaGID, err = lookup("hysteria"); err != nil {
		return ids, err
	}
	return ids, nil
}

func checkRoot(opts Options) error {
	if opts.SkipOwnership {
		return nil
	}
	if runtime.GOOS != "linux" {
		return errors.New("the Standalone installer requires Linux")
	}
	if os.Geteuid() != 0 {
		return errors.New("the Standalone installer must run as root")
	}
	return nil
}

func parseOSRelease(raw string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}
		fields[strings.TrimSpace(key)] = value
	}
	return fields
}

func parseMajorVersion(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	start := 0
	for start < len(raw) && (raw[start] < '0' || raw[start] > '9') {
		start++
	}
	end := start
	for end < len(raw) && raw[end] >= '0' && raw[end] <= '9' {
		end++
	}
	if end == start {
		return 0, false
	}
	n, err := strconv.Atoi(raw[start:end])
	if err != nil {
		return 0, false
	}
	return n, true
}

// supportedDistribution validates the documented M13 amd64 distro matrix:
// Ubuntu 22.04/24.04 LTS, Debian 12+, and RHEL-family 9 (RHEL/Rocky/Alma).
func supportedDistribution(fields map[string]string) error {
	id := strings.ToLower(strings.TrimSpace(fields["ID"]))
	versionID := strings.TrimSpace(fields["VERSION_ID"])
	switch id {
	case "ubuntu":
		if versionID != "22.04" && versionID != "24.04" {
			return fmt.Errorf("unsupported Ubuntu version %q; supported: 22.04, 24.04", versionID)
		}
		return nil
	case "debian":
		major, ok := parseMajorVersion(versionID)
		if !ok || major < 12 {
			return fmt.Errorf("unsupported Debian version %q; supported: 12+", versionID)
		}
		return nil
	case "rhel", "rocky", "almalinux", "centos":
		major, ok := parseMajorVersion(versionID)
		if !ok || major != 9 {
			return fmt.Errorf("unsupported RHEL-family version %q; supported: major 9", versionID)
		}
		return nil
	default:
		return fmt.Errorf("unsupported Linux distribution %q %q; supported: Ubuntu 22.04/24.04, Debian 12+, RHEL-family 9", fields["ID"], versionID)
	}
}

func supportedSystemdVersion(version string) bool {
	lower := strings.ToLower(version)
	idx := strings.Index(lower, "systemd ")
	if idx < 0 {
		return false
	}
	major, ok := parseMajorVersion(lower[idx+len("systemd "):])
	if !ok {
		return false
	}
	// Validated matrix: Ubuntu 22.04 (249), Debian 12/RHEL 9 (252),
	// Ubuntu 24.04 (255); 256/257 were accepted by the M11 installer baseline.
	return major >= 249 && major <= 257
}

func validatePlatform(opts Options) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		if opts.AllowUnsupportedPlatform {
			return nil
		}
		return fmt.Errorf("unsupported platform %s/%s; supported: Linux amd64 (Ubuntu 22.04/24.04, Debian 12+, RHEL-family 9)", runtime.GOOS, runtime.GOARCH)
	}
	if !opts.AllowUnsupportedPlatform {
		raw, err := os.ReadFile("/etc/os-release")
		if err != nil {
			return errors.New("cannot determine Linux distribution (/etc/os-release unavailable)")
		}
		fields := parseOSRelease(string(raw))
		if err := supportedDistribution(fields); err != nil {
			return err
		}
		if info, err := os.Stat("/run/systemd/system"); err != nil || !info.IsDir() {
			return errors.New("systemd is required (system state is not running)")
		}
		if _, err := os.Stat("/usr/sbin/nft"); err != nil {
			return errors.New("nftables (/usr/sbin/nft) is required; install it first (apt-get install -y nftables or dnf install -y nftables)")
		}
		version, err := helper.SystemctlVersion()
		if err != nil {
			return err
		}
		if !supportedSystemdVersion(version) {
			return fmt.Errorf("unsupported systemd version: %s", version)
		}
	}
	if !opts.SkipOwnership {
		free, err := helper.DiskFreeBytes(opts.StateRoot)
		if err != nil {
			if _, statErr := os.Stat("/"); statErr != nil {
				return fmt.Errorf("disk space check failed: %w", err)
			}
			free, _ = helper.DiskFreeBytes("/")
		}
		if free > 0 && free < MinFreeBytes {
			return fmt.Errorf("insufficient free disk space: %d bytes available, need at least %d", free, MinFreeBytes)
		}
	}
	return nil
}

func chownIfNeeded(opts Options, path string, uid, gid int) error {
	if opts.SkipOwnership || runtime.GOOS == "windows" {
		return nil
	}
	if err := os.Chown(path, uid, gid); err != nil {
		return fmt.Errorf("chown %s: %w", path, err)
	}
	return nil
}

func chmodIfNeeded(path string, mode os.FileMode) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	return os.Chmod(path, mode)
}

func mkdirOwned(opts Options, path string, mode os.FileMode, uid, gid int) error {
	if err := os.MkdirAll(path, mode); err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a safe directory", path)
	}
	if err := chmodIfNeeded(path, mode); err != nil {
		return err
	}
	return chownIfNeeded(opts, path, uid, gid)
}

func writeFileAtomicOwned(opts Options, path string, data []byte, mode os.FileMode, uid, gid int) error {
	dir := filepath.Dir(path)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is not a regular non-symlink file", path)
		}
	}
	tmp, err := os.CreateTemp(dir, ".h2mp-install-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(mode); err != nil && runtime.GOOS != "windows" {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := chownIfNeeded(opts, tmpName, uid, gid); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := chmodIfNeeded(tmpName, mode); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func copyFileAtomicOwned(opts Options, src, dst string, mode os.FileMode, uid, gid int) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileAtomicOwned(opts, dst, data, mode, uid, gid)
}

func loadMetadata(path string) (Metadata, error) {
	var m Metadata
	raw, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if len(raw) > 64*1024 {
		return m, errors.New("install metadata too large")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, errors.New("install metadata invalid")
	}
	if m.Version == "" || m.Commit == "" || m.ManifestSHA256 == "" || (m.Channel != "agent" && m.SchemaVersion <= 0) {
		return m, errors.New("install metadata incomplete")
	}
	return m, nil
}

func writeMetadata(opts Options, m Metadata) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicOwned(opts, opts.MetadataPath, append(raw, '\n'), 0o644, 0, 0)
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

func contextWithTimeout(parent context.Context, seconds int) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, time.Duration(seconds)*time.Second)
}
