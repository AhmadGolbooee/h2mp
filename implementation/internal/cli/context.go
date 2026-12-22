package cli

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

type contextEntry struct {
	URL         string `json:"url"`
	TenantSlug  string `json:"tenant_slug,omitempty"`
	CAFile      string `json:"ca_file,omitempty"`
	TokenEnv    string `json:"token_env,omitempty"`
	TokenFile   string `json:"token_file,omitempty"`
	SessionFile string `json:"session_file,omitempty"`
}

type contextFile struct {
	CurrentContext string                  `json:"current_context"`
	Contexts       map[string]contextEntry `json:"contexts"`
}

type sessionFile struct {
	SessionToken string `json:"session_token"`
	CSRFToken    string `json:"csrf_token"`
}

func configPath(override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return filepath.Clean(override), nil
	}
	if env := strings.TrimSpace(os.Getenv("H2MP_CONFIG")); env != "" {
		return filepath.Clean(env), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return "", errors.New("cannot determine user config directory")
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "h2mp", "config.json"), nil
}

func loadContextFile(path string) (contextFile, error) {
	cf := contextFile{Contexts: map[string]contextEntry{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cf, nil
	}
	if err != nil {
		return cf, fmt.Errorf("read context file: %w", err)
	}
	if runtime.GOOS != "windows" {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
			return cf, fmt.Errorf("context file %s must have mode 0600", path)
		}
	}
	if err := json.Unmarshal(raw, &cf); err != nil {
		return cf, fmt.Errorf("context file %s is not valid JSON", path)
	}
	if cf.Contexts == nil {
		cf.Contexts = map[string]contextEntry{}
	}
	return cf, nil
}

func saveContextFile(path string, cf contextFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	raw, err := json.MarshalIndent(cf, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := writePrivateFile(path, raw); err != nil {
		return fmt.Errorf("write context file: %w", err)
	}
	return nil
}

func writePrivateFile(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

func validContextName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, ch := range name {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '-') {
			return false
		}
	}
	return name != "." && name != ".."
}

func defaultSessionPath(configFile, contextName string) string {
	return filepath.Join(filepath.Dir(configFile), "sessions", contextName+".json")
}

func loadSession(path string) (sessionFile, error) {
	var sf sessionFile
	raw, err := os.ReadFile(path)
	if err != nil {
		return sf, err
	}
	if runtime.GOOS != "windows" {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
			return sf, fmt.Errorf("session file %s must have mode 0600", path)
		}
	}
	if err := json.Unmarshal(raw, &sf); err != nil {
		return sessionFile{}, errors.New("session file is not valid JSON")
	}
	return sf, nil
}

func saveSession(path string, sf sessionFile) error {
	raw, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(path, append(raw, '\n'))
}

func removeSession(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}

func validateBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, errors.New("context URL must be an absolute URL")
	}
	if u.User != nil {
		return nil, errors.New("context URL must not contain credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("context URL must not contain query or fragment")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		host := strings.ToLower(u.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return nil, errors.New("non-loopback HTTP URLs are not allowed; use HTTPS")
		}
	default:
		return nil, errors.New("context URL must use https (or http for loopback only)")
	}
	return u, nil
}

func httpTLSConfig(caFile string) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caFile) == "" {
		return cfg, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read ca_file: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("ca_file does not contain valid PEM certificates")
	}
	cfg.RootCAs = pool
	return cfg, nil
}

var borrowedSecretFiles struct {
	mu    sync.Mutex
	files []*os.File
}

// borrowedSecretFile wraps a caller-owned file descriptor for reading/writing
// without taking ownership of it. os.NewFile installs a finalizer on its
// internal file object that would otherwise close the descriptor when the
// wrapper is collected, potentially closing an unrelated descriptor that reused
// the same number in-process (for example an HTTP connection or test server).
// The CLI is a short-lived command process, so retaining wrappers until process
// exit prevents the finalizer from ever closing a borrowed descriptor.
func borrowedSecretFile(fd int) *os.File {
	file := os.NewFile(uintptr(fd), "secret-fd")
	if file != nil {
		borrowedSecretFiles.mu.Lock()
		borrowedSecretFiles.files = append(borrowedSecretFiles.files, file)
		borrowedSecretFiles.mu.Unlock()
	}
	return file
}

// readSecret reads a secret from an environment variable, fd, stdin or TTY
// prompt without ever accepting it through argv.
func readSecret(stderr io.Writer, purpose, envName string, fd int, useStdin bool, required bool) (string, error) {
	if envName != "" {
		value := strings.TrimRight(os.Getenv(envName), "\r\n")
		if value == "" {
			return "", fmt.Errorf("environment variable %s is empty", envName)
		}
		return value, nil
	}
	if fd > 0 {
		file := borrowedSecretFile(fd)
		if file == nil {
			return "", errors.New("invalid secret file descriptor")
		}
		raw, err := io.ReadAll(io.LimitReader(file, 4096))
		if err != nil {
			return "", fmt.Errorf("read secret from fd %d: %w", fd, err)
		}
		value := strings.TrimRight(string(raw), "\r\n")
		if value == "" {
			return "", fmt.Errorf("secret from fd %d is empty", fd)
		}
		return value, nil
	}
	if useStdin {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return "", fmt.Errorf("read secret from stdin: %w", err)
		}
		value := strings.TrimRight(string(raw), "\r\n")
		if value == "" {
			return "", errors.New("secret from stdin is empty")
		}
		return value, nil
	}
	if isTTY(os.Stdin) {
		_, _ = fmt.Fprintf(stderr, "%s: ", purpose)
		raw, err := readLine(os.Stdin)
		if err != nil {
			return "", err
		}
		if raw == "" {
			return "", fmt.Errorf("%s is empty", purpose)
		}
		return raw, nil
	}
	if required {
		return "", fmt.Errorf("%s is required: use an env/file-descriptor/stdin option or run interactively (secrets are never accepted in argv)", purpose)
	}
	return "", nil
}

func readLine(r io.Reader) (string, error) {
	buf := make([]byte, 1)
	var out []byte
	for len(out) < 4096 {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			if buf[0] != '\r' {
				out = append(out, buf[0])
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", err
		}
	}
	return string(out), nil
}

func isTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
