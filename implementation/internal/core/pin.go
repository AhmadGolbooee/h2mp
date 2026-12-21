// Package core implements M5 official Hysteria 2 Core integration building
// blocks: pinned artifact verification, typed config generation/validation,
// self-signed certificate slice, and the loopback-only read-only stats client.
// It does not implement the Hysteria protocol or any M6+ functionality.
package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// OfficialRepository is the recorded upstream origin of the pinned source.
	OfficialRepository = "github.com/apernet/hysteria"
	// OfficialVersion is the pinned official Core version.
	OfficialVersion = "v2.14.1"
	// OfficialCommit is the pinned official Core commit.
	OfficialCommit = "9e099131c474a699d2c310bab676d0d717c497f0"
	// OfficialAppDate is the fixed commit timestamp used for reproducible builds.
	OfficialAppDate = "2026-12-15T21:57:24Z"
	// OfficialToolchain is the Go toolchain used for the reproducible build.
	OfficialToolchain = "go1.27.3"
	// OfficialQUICVersion is the pinned quic-go module version from core/go.mod.
	OfficialQUICVersion = "github.com/apernet/quic-go/v0.65.1-0.20261109005002-2895f039137a"
	// ExpectedSHA256LinuxAMD64 is the reproducible build digest for linux/amd64.
	ExpectedSHA256LinuxAMD64 = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2"
	// ExpectedSizeLinuxAMD64 is the reproducible build size for linux/amd64.
	ExpectedSizeLinuxAMD64 int64 = 25313440
	// OfficialOS and OfficialArch identify the pinned target artifact.
	OfficialOS   = "linux"
	OfficialArch = "amd64"
	// FixedBinaryPath is the only path helper will verify/install the core to.
	FixedBinaryPath = "/usr/local/lib/h2mp/hysteria"
	// CoreUser and CoreGroup are the dedicated unprivileged core service account.
	CoreUser  = "hysteria"
	CoreGroup = "hysteria"
	// MaxSelfSignedValidityDays bounds generated certificate lifetime.
	MaxSelfSignedValidityDays = 365
	DefaultSelfSignedDays     = 90
	// MaxImportedValidityDays bounds imported/ACME certificate lifetime.
	MaxImportedValidityDays = 397
)

// Pin describes the approved official Core pin and reproducible build inputs.
type Pin struct {
	Version      string
	Commit       string
	Repository   string
	OS           string
	Arch         string
	AppDate      string
	Toolchain    string
	QUICVersion  string
	SHA256       string
	Size         int64
	Capabilities []string
}

// Pinned returns the pinned official Core metadata.
func Pinned() Pin {
	return Pin{
		Version: OfficialVersion, Commit: OfficialCommit, Repository: OfficialRepository,
		OS: OfficialOS, Arch: OfficialArch, AppDate: OfficialAppDate, Toolchain: OfficialToolchain,
		QUICVersion: OfficialQUICVersion, SHA256: ExpectedSHA256LinuxAMD64, Size: ExpectedSizeLinuxAMD64,
		Capabilities: []string{
			"core.server.v2.14.1", "config.static_password", "config.static_userpass",
			"config.auth_http_placeholder", "config.self_signed_tls", "config.mtls_client_ca",
			"stats.traffic_readonly", "stats.loopback_auth", "tls.cert_hot_reload",
			"update_check_disable",
		},
	}
}

// BinaryIdentity is the verified identity of a Core binary.
type BinaryIdentity struct {
	Path    string
	SHA256  string
	Size    int64
	Version VersionInfo
}

// VersionInfo is the parsed output of `hysteria version`.
type VersionInfo struct {
	Version      string
	BuildDate    string
	BuildType    string
	Toolchain    string
	CommitHash   string
	Platform     string
	Architecture string
	Libraries    string
}

// VerifyBinary hashes a regular non-symlink binary and checks expected digest/size.
func VerifyBinary(path, expectedSHA string, expectedSize int64) (string, int64, error) {
	if strings.TrimSpace(path) == "" {
		return "", 0, errors.New("core: binary path is required")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, fmt.Errorf("core: binary unavailable: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", 0, errors.New("core: binary must be a regular non-symlink file")
	}
	if expectedSize > 0 && info.Size() != expectedSize {
		return "", 0, errors.New("core: binary size mismatch")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("core: open binary: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("core: hash binary: %w", err)
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if expectedSHA != "" && !strings.EqualFold(digest, expectedSHA) {
		return "", 0, errors.New("core: binary digest mismatch")
	}
	return digest, n, nil
}

// ParseVersionOutput parses fixed key/value lines emitted by `hysteria version`.
func ParseVersionOutput(output string) (VersionInfo, error) {
	var out VersionInfo
	if len(output) > 64*1024 {
		return out, errors.New("core: version output exceeds limit")
	}
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Version":
			out.Version = value
		case "BuildDate":
			out.BuildDate = value
		case "BuildType":
			out.BuildType = value
		case "Toolchain":
			out.Toolchain = value
		case "CommitHash":
			out.CommitHash = value
		case "Platform":
			out.Platform = value
		case "Architecture":
			out.Architecture = value
		case "Libraries":
			out.Libraries = value
		}
	}
	if out.Version == "" || out.CommitHash == "" || out.Platform == "" || out.Architecture == "" {
		return out, errors.New("core: incomplete version output")
	}
	return out, nil
}

// ValidateVersionInfo verifies parsed version output matches the approved pin.
func ValidateVersionInfo(info VersionInfo, pin Pin) error {
	if info.Version != pin.Version || info.CommitHash != pin.Commit ||
		info.Platform != pin.OS || info.Architecture != pin.Arch {
		return errors.New("core: binary version/commit/platform mismatch")
	}
	if pin.Toolchain != "" && info.Toolchain != pin.Toolchain {
		return errors.New("core: binary toolchain mismatch")
	}
	if pin.QUICVersion != "" && !strings.Contains(info.Libraries, "quic-go="+pin.QUICVersion) {
		return errors.New("core: binary dependency version mismatch")
	}
	if info.BuildType != "" && info.BuildType != "release" {
		return errors.New("core: binary build type is not release")
	}
	return nil
}
