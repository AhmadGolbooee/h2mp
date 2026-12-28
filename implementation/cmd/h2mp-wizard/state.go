package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// wizardState is the resumable, non-secret progress record (spec §5). It
// contains only flags/IDs/dates — never tokens, passwords or key material.
type wizardState struct {
	Version    string    `json:"version"`
	Profile    string    `json:"profile"`
	StartedAt  time.Time `json:"started_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	Stages     []string  `json:"stages_done"`
	PanelURL   string    `json:"panel_url,omitempty"`
	Hostname   string    `json:"hostname,omitempty"`
	ApexDomain string    `json:"apex_domain,omitempty"`
	CertID     string    `json:"certificate_id,omitempty"`
	ApexCertID string    `json:"apex_certificate_id,omitempty"`
	ProviderID string    `json:"dns_provider_id,omitempty"`
	DNSMethod  string    `json:"dns_method,omitempty"`
	AccountID  string    `json:"acme_account_id,omitempty"`
	AdminUser  string    `json:"admin_username,omitempty"`
}

func loadState(path string) (*wizardState, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &wizardState{Version: version}, nil
	}
	if err != nil {
		return nil, err
	}
	var st wizardState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse wizard state %s: %w", path, err)
	}
	return &st, nil
}

func (st *wizardState) save(path string) error {
	st.UpdatedAt = time.Now().UTC()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (st *wizardState) markDone(stage string) {
	for _, s := range st.Stages {
		if s == stage {
			return
		}
	}
	st.Stages = append(st.Stages, stage)
}

// saveStateOrWarn persists stage progress immediately so an interrupted run
// resumes from the last completed stage.
func saveStateOrWarn(st *wizardState, path string, stderr io.Writer) {
	if err := st.save(path); err != nil {
		fmt.Fprintf(stderr, "warning: could not persist wizard state: %v\n", err)
	}
}

func (st *wizardState) isDone(stage string) bool {
	for _, s := range st.Stages {
		if s == stage {
			return true
		}
	}
	return false
}

// ---- external process helpers (fixed argv, no shell) ----

// runHelper runs an h2mp-helper verb and returns its exit code. Output passes
// through so the operator sees the installer's own messages.
func runHelper(stdout, stderr io.Writer, args ...string) (int, error) {
	return runProcess("/usr/local/lib/h2mp/h2mp-helper", stdout, stderr, args...)
}

func runCLI(stdout, stderr io.Writer, args ...string) (int, error) {
	return runProcess("/usr/local/bin/h2mp", stdout, stderr, args...)
}

func runProcess(bin string, stdout, stderr io.Writer, args ...string) (int, error) {
	if _, err := os.Stat(bin); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 127, fmt.Errorf("%s not found", bin)
		}
		return 127, err
	}
	// #nosec G204 -- fixed binary path, caller-supplied argv list, no shell.
	cmd := exec.Command(bin, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 1, err
}

// captureHelper runs a helper verb capturing stdout (used for doctor --json).
func captureHelper(stderr io.Writer, args ...string) ([]byte, int, error) {
	if _, err := os.Stat("/usr/local/lib/h2mp/h2mp-helper"); err != nil {
		return nil, 127, fmt.Errorf("/usr/local/lib/h2mp/h2mp-helper not found")
	}
	// #nosec G204 -- fixed binary path.
	cmd := exec.Command("/usr/local/lib/h2mp/h2mp-helper", args...)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	err := cmd.Run()
	if err == nil {
		return []byte(out.String()), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return []byte(out.String()), exitErr.ExitCode(), nil
	}
	return []byte(out.String()), 1, err
}

// writeFileAtomic writes a 0600 root-owned file via temp+rename, refusing to
// clobber a symlink (mirrors the installer's fixed-file safety posture).
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink; refusing to write", path)
	}
	tmp, err := os.CreateTemp(dir, ".wizard-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// lookPathExist reports whether a path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func trimQuotes(s string) string {
	return strings.Trim(s, "\"'")
}

// wizardOptions holds the resolved wizard install invocation. Stdin carries
// the interactive prompt reader; oneTimeSecret is the in-memory one-time
// admin credential relay — it is never persisted to the state file.
type wizardOptions struct {
	Profile       string
	BundleDir     string
	PublicKeyPath string
	BaseURL       string
	Hostname      string
	ApexDomain    string
	PanelLabel    string
	IPv4          string
	IPv6          string
	PanelProxied  bool
	CFTokenEnv    string
	CFTokenFD     int
	CFBaseURL     string
	DNSMethod     string
	Staging       bool
	Email         string
	APIKeyEnv     string
	Yes           bool
	Upgrade       bool
	NoTLS         bool
	NoFirewall    bool
	StatePath     string
	AdminUsername string
	TenantSlug    string
	Stdin         *bufio.Reader

	// in-memory only (not serialized)
	oneTimeSecret string
	// TenantSlugNow mirrors the tenant used for this run.
	TenantSlugNow string
}
