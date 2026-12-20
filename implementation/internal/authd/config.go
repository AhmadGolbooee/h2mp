package authd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DefaultControlSocket  = "/run/h2mp-authd/control.sock"
	DefaultStateDir       = "/var/lib/h2mp-authd"
	DefaultRuntimeDir     = "/run/h2mp-authd"
	DefaultCPSocket       = "/run/h2mp/authd.sock"
	DefaultConfigPath     = "/etc/h2mp-authd/authd.json"
	DefaultMaxConcurrency = 32
	DefaultRequestTimeout = 2
	DefaultRateLimit      = 60
	DefaultRateWindow     = 60
	DefaultMaxStateBytes  = 4 * 1024 * 1024
	MaxConfigBytes        = 32 * 1024
)

// Config is the strict JSON authd configuration file. It contains no secrets.
type Config struct {
	ControlSocket          string `json:"control_socket"`
	StateDir               string `json:"state_dir"`
	RuntimeDir             string `json:"runtime_dir"`
	CPSocket               string `json:"cp_socket"`
	MaxConcurrency         int    `json:"max_concurrency"`
	RequestTimeoutSeconds  int    `json:"request_timeout_seconds"`
	RateLimitAttempts      int    `json:"rate_limit_attempts"`
	RateLimitWindowSeconds int    `json:"rate_limit_window_seconds"`
	MaxStateBytes          int    `json:"max_state_bytes"`
	LogLevel               string `json:"log_level"`
}

// DefaultConfig returns secure unprivileged defaults.
func DefaultConfig() Config {
	return Config{
		ControlSocket: DefaultControlSocket, StateDir: DefaultStateDir, RuntimeDir: DefaultRuntimeDir,
		CPSocket: DefaultCPSocket, MaxConcurrency: DefaultMaxConcurrency,
		RequestTimeoutSeconds: DefaultRequestTimeout, RateLimitAttempts: DefaultRateLimit,
		RateLimitWindowSeconds: DefaultRateWindow, MaxStateBytes: DefaultMaxStateBytes, LogLevel: "info",
	}
}

func validateAbsClean(field, value string, maxLen int) error {
	if strings.TrimSpace(value) != value || value == "" || len(value) > maxLen {
		return fmt.Errorf("%s: must be a non-empty absolute path", field)
	}
	if strings.ContainsRune(value, 0) || strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%s: contains invalid characters", field)
	}
	if strings.HasPrefix(value, "/") && !strings.Contains(value, `\`) {
		if filepath.ToSlash(filepath.Clean(value)) != value {
			return fmt.Errorf("%s: must be a clean absolute path", field)
		}
	} else if !filepath.IsAbs(value) || filepath.Clean(value) != value {
		return fmt.Errorf("%s: must be a clean absolute path", field)
	}
	if value == "/" || filepath.Dir(value) == value {
		return fmt.Errorf("%s: refusing filesystem root", field)
	}
	return nil
}

// Validate checks config bounds and closed enums.
func (c Config) Validate() error {
	if err := validateAbsClean("control_socket", c.ControlSocket, 256); err != nil {
		return err
	}
	if err := validateAbsClean("state_dir", c.StateDir, 256); err != nil {
		return err
	}
	if err := validateAbsClean("runtime_dir", c.RuntimeDir, 256); err != nil {
		return err
	}
	if err := validateAbsClean("cp_socket", c.CPSocket, 256); err != nil {
		return err
	}
	if c.ControlSocket == c.CPSocket {
		return errors.New("control_socket and cp_socket must differ")
	}
	if c.StateDir == c.RuntimeDir {
		return errors.New("state_dir and runtime_dir must differ")
	}
	if c.MaxConcurrency < 1 || c.MaxConcurrency > 512 {
		return errors.New("max_concurrency: must be between 1 and 512")
	}
	if c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 8 {
		return errors.New("request_timeout_seconds: must be between 1 and 8 (below Core's 10s timeout)")
	}
	if c.RateLimitAttempts < 1 || c.RateLimitAttempts > 100000 {
		return errors.New("rate_limit_attempts: must be between 1 and 100000")
	}
	if c.RateLimitWindowSeconds < 1 || c.RateLimitWindowSeconds > 3600 {
		return errors.New("rate_limit_window_seconds: must be between 1 and 3600")
	}
	if c.MaxStateBytes < 64*1024 || c.MaxStateBytes > MaxControlBodyBytes {
		return errors.New("max_state_bytes: out of range")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("log_level: must be debug, info, warn or error")
	}
	return nil
}

// LoadConfig reads a bounded strict JSON config file. The file must be a
// regular non-symlink owner-only file (mode 0600).
func LoadConfig(path string) (Config, error) {
	if err := validateAbsClean("config_path", path, 512); err != nil {
		return Config{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return Config{}, errors.New("config: must be a regular non-symlink file")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return Config{}, errors.New("config: file mode must not grant group/world access")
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
	if err := decodeStrictJSON(data, &cfg, MaxConfigBytes, 4); err != nil {
		return Config{}, errors.New("config: invalid strict JSON")
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}
