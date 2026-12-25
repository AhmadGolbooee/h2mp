package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"h2mp.local/h2mp/internal/install"
	"h2mp.local/h2mp/internal/release"
)

const helperInstallPath = "/usr/local/lib/h2mp/h2mp-helper"

// helperInstalled reports whether the fixed helper binary is present and
// executable.
func helperInstalled() bool {
	info, err := os.Lstat(helperInstallPath)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// bootstrapHelperFromBundle verifies the signed release bundle against the
// caller-supplied trusted public key and installs bundle/bin/h2mp-helper at
// the fixed helper path when it is missing or differs. A clean host therefore
// never requires a manual helper copy before `h2mp-wizard install` or
// `h2mp-wizard enroll --node-side`.
func bootstrapHelperFromBundle(bundleDir, publicKeyPath, channel string) (string, bool, error) {
	if strings.TrimSpace(bundleDir) == "" || strings.TrimSpace(publicKeyPath) == "" {
		return "", false, errors.New("--bundle and --public-key are required to bootstrap the helper from the signed bundle")
	}
	var (
		verified release.VerifiedBundle
		err      error
	)
	if channel == release.ChannelAgent {
		verified, err = install.VerifyAgentBundle(bundleDir, publicKeyPath)
	} else {
		verified, err = install.VerifyBundle(bundleDir, publicKeyPath)
	}
	if err != nil {
		return "", false, fmt.Errorf("release bundle verification failed: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(verified.Dir, "bin", "h2mp-helper"))
	if err != nil {
		return "", false, fmt.Errorf("read helper from verified bundle: %w", err)
	}
	if current, readErr := os.ReadFile(helperInstallPath); readErr == nil && bytes.Equal(current, data) {
		return verified.Manifest.Version, false, nil
	}
	dir := filepath.Dir(helperInstallPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, fmt.Errorf("create helper directory: %w", err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return "", false, fmt.Errorf("set helper directory mode: %w", err)
	}
	if err := writeFileAtomic(helperInstallPath, data, 0o755); err != nil {
		return "", false, fmt.Errorf("install verified helper: %w", err)
	}
	return verified.Manifest.Version, true, nil
}

// ensureHelperReady verifies/bootstraps the helper before any helper verb is
// invoked. When no bundle is provided (verify/resume-only run on an existing
// host) the helper must already be installed.
func ensureHelperReady(bundleDir, publicKeyPath, channel string, out io.Writer) error {
	if strings.TrimSpace(bundleDir) != "" {
		version, installed, err := bootstrapHelperFromBundle(bundleDir, publicKeyPath, channel)
		if err != nil {
			return err
		}
		if installed {
			fmt.Fprintf(out, "  helper bootstrapped from verified bundle %s\n", version)
		}
		return nil
	}
	if !helperInstalled() {
		return fmt.Errorf("%s is not installed; pass --bundle and --public-key so the wizard can bootstrap it from the signed bundle", helperInstallPath)
	}
	return nil
}
