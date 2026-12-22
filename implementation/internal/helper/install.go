package helper

import (
	"embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
)

//go:embed units/*.service
var unitFiles embed.FS

// InstallOptions configures the M3 install slice. It is intentionally path-
// fixed; the full installer/update pipeline remains M11.
type InstallOptions struct {
	RootDir     string
	StateDir    string
	RuntimeDir  string
	SystemdDir  string
	BinaryDir   string
	CreateUsers bool
	Output      io.Writer
}

// Install creates fixed service directories, optional fixed service users, and
// hardened unit templates with root-owned modes. It never accepts arbitrary
// commands or user-controlled shell arguments.
func Install(opts InstallOptions) error {
	if opts.RootDir == "" {
		opts.RootDir = "/etc/h2mp"
	}
	if opts.StateDir == "" {
		opts.StateDir = "/var/lib/h2mp"
	}
	if opts.RuntimeDir == "" {
		opts.RuntimeDir = "/run/h2mp"
	}
	if opts.SystemdDir == "" {
		opts.SystemdDir = "/etc/systemd/system"
	}
	if opts.BinaryDir == "" {
		opts.BinaryDir = "/usr/local/lib/h2mp"
	}
	if opts.Output == nil {
		opts.Output = io.Discard
	}
	dirs := []struct {
		path string
		mode os.FileMode
	}{
		{opts.RootDir, 0o750},
		{filepath.Join(opts.RootDir, "instances"), 0o700},
		{filepath.Join(opts.RootDir, "certs"), 0o700},
		{opts.StateDir, 0o700},
		{filepath.Join(opts.StateDir, "helper"), 0o700},
		{filepath.Join(opts.StateDir, "helper", "firewall"), 0o700},
		{filepath.Join(opts.StateDir, "agent"), 0o700},
		{opts.RuntimeDir, 0o750},
		{opts.SystemdDir, 0o755},
		{opts.BinaryDir, 0o755},
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir.path, dir.mode); err != nil {
			return fmt.Errorf("install: create %s: %w", dir.path, err)
		}
		if err := os.Chmod(dir.path, dir.mode); err != nil {
			return fmt.Errorf("install: chmod %s: %w", dir.path, err)
		}
	}
	if opts.CreateUsers {
		if err := ensureServiceUsers(); err != nil {
			return err
		}
	}
	entries, err := unitFiles.ReadDir("units")
	if err != nil {
		return fmt.Errorf("install: read embedded units: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := unitFiles.ReadFile(filepath.ToSlash(filepath.Join("units", entry.Name())))
		if err != nil {
			return err
		}
		target := filepath.Join(opts.SystemdDir, entry.Name())
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return fmt.Errorf("install: write unit %s: %w", target, err)
		}
		if err := os.Chmod(target, 0o644); err != nil {
			return fmt.Errorf("install: chmod unit %s: %w", target, err)
		}
	}
	fmt.Fprintln(opts.Output, "h2mp helper/server/agent directories and unit templates installed")
	fmt.Fprintln(opts.Output, "enable with: systemctl daemon-reload && systemctl enable --now h2mp-helper.service h2mp-server.service h2mp-agent.service")
	return nil
}

// EnsureServiceUsers creates the fixed unprivileged service users used by the
// Standalone installation if they do not already exist. It never changes an
// existing user's shell, home or group membership.
func EnsureServiceUsers() error { return ensureServiceUsers() }

// RemoveServiceUsers removes the fixed H2MP service users/groups only when
// explicitly requested by an operator after service stop. Missing accounts are
// ignored; other users/groups are never touched.
func RemoveServiceUsers() error {
	userdel := "/usr/sbin/userdel"
	groupdel := "/usr/sbin/groupdel"
	if _, err := os.Stat(userdel); err != nil {
		return fmt.Errorf("remove users: userdel unavailable")
	}
	for _, name := range []string{"h2mp-agent", "h2mp-authd", "h2mp", "hysteria"} {
		if _, err := user.Lookup(name); err != nil {
			continue
		}
		if out, err := exec.Command(userdel, name).CombinedOutput(); err != nil {
			return fmt.Errorf("remove user %s: %w (%s)", name, err, string(out))
		}
	}
	if _, err := os.Stat(groupdel); err != nil {
		return nil
	}
	for _, name := range []string{"h2mp-agent", "h2mp-authd", "h2mp", "hysteria"} {
		if _, err := user.LookupGroup(name); err != nil {
			continue
		}
		_, _ = exec.Command(groupdel, name).CombinedOutput()
	}
	return nil
}

func ensureServiceUsers() error {
	for _, spec := range []struct {
		name string
		args []string
	}{
		{"h2mp", []string{"-r", "-U", "-M", "-d", "/nonexistent", "-s", "/usr/sbin/nologin", "h2mp"}},
		{"h2mp-agent", []string{"-r", "-U", "-M", "-d", "/nonexistent", "-s", "/usr/sbin/nologin", "h2mp-agent"}},
		{"h2mp-authd", []string{"-r", "-U", "-M", "-d", "/nonexistent", "-s", "/usr/sbin/nologin", "h2mp-authd"}},
		{"hysteria", []string{"-r", "-U", "-M", "-d", "/nonexistent", "-s", "/usr/sbin/nologin", "hysteria"}},
	} {
		if _, err := user.Lookup(spec.name); err == nil {
			continue
		}
		path := "/usr/sbin/useradd"
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("install: useradd unavailable; create %s manually", spec.name)
		}
		cmd := exec.Command(path, spec.args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("install: create user %s: %w (%s)", spec.name, err, string(output))
		}
	}
	return nil
}
