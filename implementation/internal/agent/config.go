// Package agent implements the unprivileged M4 local Agent runtime: strict
// configuration, local identity, durable step journal, bounded local audit
// buffer, desired-state cache foundation, typed helper client integration and
// the heartbeat/poll/ack/result loop over the Mode A Unix socket.
package agent

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"h2mp.local/h2mp/internal/agentproto"
	buildversion "h2mp.local/h2mp/internal/version"
)

// Version is the release build version string (ldflags-overridable).
var Version = buildversion.Build().Version

const (
	DefaultServerSocket   = "/run/h2mp/agent.sock"
	DefaultHelperSocket   = "/run/h2mp/helper.sock"
	DefaultStateDir       = "/var/lib/h2mp-agent"
	DefaultConfigPath     = "/etc/h2mp/agent.json"
	MaxConfigBytes        = 16 * 1024
	MaxStateFileBytes     = 1 << 20
	MaxJournalEntries     = 512
	MaxAuditEvents        = 256
	MaxDesiredStateBytes  = 64 * 1024
	DefaultRequestTimeout = 10
	DefaultHelperTimeout  = 10
	DefaultHeartbeat      = 30
	DefaultPollWait       = 20
	DefaultMaxBackoff     = 60
)

// Config is the strict JSON Agent configuration. It contains no secrets;
// remote enrollment tokens and TLS private keys live in separate 0600 files
// whose paths are referenced here.
type Config struct {
	Mode                     string  `json:"mode,omitempty"` // local (default) or remote
	ServerSocket             string  `json:"server_socket"`
	HelperSocket             string  `json:"helper_socket"`
	StateDir                 string  `json:"state_dir"`
	RequestTimeoutSeconds    int     `json:"request_timeout_s"`
	HelperTimeoutSeconds     int     `json:"helper_timeout_s"`
	HeartbeatIntervalSeconds int     `json:"heartbeat_interval_s"`
	PollWaitSeconds          int     `json:"poll_wait_s"`
	MaxBackoffSeconds        int     `json:"max_backoff_s"`
	LogLevel                 string  `json:"log_level"`
	AccountingSocket         string  `json:"accounting_socket,omitempty"`
	AccountingAllowedUID     *uint32 `json:"accounting_allowed_uid,omitempty"`
	AccountingAllowedGID     *uint32 `json:"accounting_allowed_gid,omitempty"`
	// Mode B remote transport fields (all disabled in local Mode A).
	ControlPlaneURL          string `json:"control_plane_url,omitempty"`
	TLSCAFile                string `json:"tls_ca_file,omitempty"`
	TLSCertFile              string `json:"tls_cert_file,omitempty"`
	TLSKeyFile               string `json:"tls_key_file,omitempty"`
	EnrollmentTokenFile      string `json:"enrollment_token_file,omitempty"`
	AuthdControlSocket       string `json:"authd_control_socket,omitempty"`
	AuthdSyncIntervalSeconds int    `json:"authd_sync_interval_s,omitempty"`
}

// DefaultConfig returns secure Mode A defaults.
func DefaultConfig() Config {
	return Config{
		Mode:                     "local",
		ServerSocket:             DefaultServerSocket,
		HelperSocket:             DefaultHelperSocket,
		StateDir:                 DefaultStateDir,
		RequestTimeoutSeconds:    DefaultRequestTimeout,
		HelperTimeoutSeconds:     DefaultHelperTimeout,
		HeartbeatIntervalSeconds: DefaultHeartbeat,
		PollWaitSeconds:          DefaultPollWait,
		MaxBackoffSeconds:        DefaultMaxBackoff,
		LogLevel:                 "info",
		AuthdSyncIntervalSeconds: 15,
	}
}

// EffectiveMode returns "local" for the backward-compatible empty value.
func (c Config) EffectiveMode() string {
	if strings.TrimSpace(c.Mode) == "" {
		return "local"
	}
	return strings.ToLower(strings.TrimSpace(c.Mode))
}

// IsRemote reports whether the Agent uses outbound mTLS HTTPS transport.
func (c Config) IsRemote() bool { return c.EffectiveMode() == "remote" }

func validateHTTPSURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("control_plane_url must be an https URL without credentials/query/fragment")
	}
	if u.Path != "" && u.Path != "/" {
		return errors.New("control_plane_url must not contain a path")
	}
	return nil
}

func validateAbsolutePath(field, value string, maxLen int) error {
	if strings.TrimSpace(value) != value || value == "" {
		return fmt.Errorf("%s: must be non-empty without surrounding whitespace", field)
	}
	if len(value) > maxLen {
		return fmt.Errorf("%s: exceeds maximum length", field)
	}
	if strings.ContainsRune(value, 0) || strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%s: contains invalid characters", field)
	}
	// Unix-style absolute paths (including configured defaults) remain valid
	// on every build platform; Windows-style paths are validated by filepath.
	if strings.HasPrefix(value, "/") && !strings.ContainsAny(value, "\\") {
		if path.Clean(value) != value {
			return fmt.Errorf("%s: must be a clean path", field)
		}
		return nil
	}
	if !filepath.IsAbs(value) {
		return fmt.Errorf("%s: must be an absolute path", field)
	}
	if filepath.Clean(value) != value {
		return fmt.Errorf("%s: must be a clean path", field)
	}
	return nil
}

// Validate checks config bounds and closed enums.
func (c Config) Validate() error {
	mode := c.EffectiveMode()
	if mode != "local" && mode != "remote" {
		return errors.New("mode: must be local or remote")
	}
	if mode == "local" {
		if err := validateAbsolutePath("server_socket", c.ServerSocket, 256); err != nil {
			return err
		}
	} else if c.ServerSocket != "" {
		if err := validateAbsolutePath("server_socket", c.ServerSocket, 256); err != nil {
			return err
		}
	}
	if err := validateAbsolutePath("helper_socket", c.HelperSocket, 256); err != nil {
		return err
	}
	if err := validateAbsolutePath("state_dir", c.StateDir, 256); err != nil {
		return err
	}
	if c.ServerSocket != "" && c.ServerSocket == c.HelperSocket {
		return errors.New("server_socket and helper_socket must differ")
	}
	if mode == "remote" {
		if err := validateHTTPSURL(c.ControlPlaneURL); err != nil {
			return err
		}
		if err := validateAbsolutePath("tls_ca_file", c.TLSCAFile, 512); err != nil {
			return err
		}
		if err := validateAbsolutePath("tls_cert_file", c.TLSCertFile, 512); err != nil {
			return err
		}
		if err := validateAbsolutePath("tls_key_file", c.TLSKeyFile, 512); err != nil {
			return err
		}
		if c.TLSCAFile == c.TLSCertFile || c.TLSCAFile == c.TLSKeyFile || c.TLSCertFile == c.TLSKeyFile {
			return errors.New("remote TLS CA/cert/key files must differ")
		}
		if c.EnrollmentTokenFile != "" {
			if err := validateAbsolutePath("enrollment_token_file", c.EnrollmentTokenFile, 512); err != nil {
				return err
			}
		}
		if c.AuthdControlSocket != "" {
			if err := validateAbsolutePath("authd_control_socket", c.AuthdControlSocket, 256); err != nil {
				return err
			}
			if c.AuthdSyncIntervalSeconds != 0 && (c.AuthdSyncIntervalSeconds < 5 || c.AuthdSyncIntervalSeconds > 3600) {
				return errors.New("authd_sync_interval_s: must be between 5 and 3600")
			}
		} else if c.AuthdSyncIntervalSeconds != 0 && (c.AuthdSyncIntervalSeconds < 5 || c.AuthdSyncIntervalSeconds > 3600) {
			return errors.New("authd_sync_interval_s: must be between 5 and 3600")
		}
	} else {
		if c.ControlPlaneURL != "" || c.TLSCAFile != "" || c.TLSCertFile != "" || c.TLSKeyFile != "" || c.EnrollmentTokenFile != "" {
			return errors.New("remote transport fields are not allowed in local mode")
		}
	}
	if c.StateDir == "/" || c.StateDir == "\\" || filepath.Dir(c.StateDir) == c.StateDir || path.Dir(c.StateDir) == c.StateDir {
		return errors.New("state_dir: refusing filesystem root")
	}
	if c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 120 {
		return errors.New("request_timeout_s: must be between 1 and 120")
	}
	if c.HelperTimeoutSeconds < 1 || c.HelperTimeoutSeconds > 60 {
		return errors.New("helper_timeout_s: must be between 1 and 60")
	}
	if c.HeartbeatIntervalSeconds < 5 || c.HeartbeatIntervalSeconds > 300 {
		return errors.New("heartbeat_interval_s: must be between 5 and 300")
	}
	if c.PollWaitSeconds < 0 || c.PollWaitSeconds > agentproto.MaxPollWaitSeconds {
		return fmt.Errorf("poll_wait_s: must be between 0 and %d", agentproto.MaxPollWaitSeconds)
	}
	if c.MaxBackoffSeconds < 1 || c.MaxBackoffSeconds > 600 {
		return errors.New("max_backoff_s: must be between 1 and 600")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("log_level: must be debug, info, warn or error")
	}
	if c.AccountingSocket != "" {
		if err := validateAbsolutePath("accounting_socket", c.AccountingSocket, 256); err != nil {
			return err
		}
		if c.AccountingSocket == c.ServerSocket || c.AccountingSocket == c.HelperSocket {
			return errors.New("accounting_socket must differ from server/helper sockets")
		}
	}
	return nil
}

// LoadConfig reads a bounded strict JSON config file and validates it.
func LoadConfig(path string) (Config, error) {
	if err := validateAbsolutePath("config_path", path, 512); err != nil {
		return Config{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return Config{}, errors.New("config: must be a regular non-symlink file")
	}
	if err := checkConfigFileMode(path); err != nil {
		return Config{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: open: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return Config{}, fmt.Errorf("config: read: %w", err)
	}
	if len(data) > MaxConfigBytes {
		return Config{}, errors.New("config: exceeds size limit")
	}
	var cfg Config
	if err := agentproto.DecodeStrict(data, &cfg, 4); err != nil {
		return Config{}, errors.New("config: invalid strict JSON")
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}
