package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// BundleFormatVersion is the M11 signed multi-artifact release bundle format.
const BundleFormatVersion = 1

// Signed bundle channels. Standalone installs the full Control Plane + Agent;
// Agent installs only the node components without h2mp-server or its unit.
const (
	ChannelStandalone = "standalone"
	ChannelAgent      = "agent"
)

// RequiredBundleBinaries returns the binaries required for a channel.
func RequiredBundleBinaries(channel string) ([]string, error) {
	switch channel {
	case ChannelStandalone:
		return []string{"h2mp", "h2mp-server", "h2mp-agent", "h2mp-helper", "h2mp-authd", "h2mp-wizard"}, nil
	case ChannelAgent:
		return []string{"h2mp", "h2mp-agent", "h2mp-helper", "h2mp-authd", "h2mp-wizard"}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported channel %q", ErrInvalidManifest, channel)
	}
}

// RequiredBundleUnits returns the systemd unit templates required for a channel.
func RequiredBundleUnits(channel string) ([]string, error) {
	switch channel {
	case ChannelStandalone:
		return []string{"h2mp-helper.service", "h2mp-server.service", "h2mp-agent.service", "h2mp-authd.service", "h2mp-instance@.service"}, nil
	case ChannelAgent:
		return []string{"h2mp-helper.service", "h2mp-agent.service", "h2mp-authd.service", "h2mp-instance@.service"}, nil
	default:
		return nil, fmt.Errorf("%w: unsupported channel %q", ErrInvalidManifest, channel)
	}
}

// ValidateBundleArtifacts checks required and forbidden runtime artifacts for
// a channel. Signature/order checks remain the responsibility of Verify*.
func ValidateBundleArtifacts(m BundleManifest) error {
	binaries, err := RequiredBundleBinaries(m.Channel)
	if err != nil {
		return err
	}
	units, err := RequiredBundleUnits(m.Channel)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(m.Artifacts))
	for _, a := range m.Artifacts {
		seen[a.Path] = true
	}
	for _, name := range binaries {
		if !seen["bin/"+name] {
			return fmt.Errorf("%w: bundle missing bin/%s", ErrInvalidManifest, name)
		}
	}
	if !seen["core/hysteria-linux-amd64"] {
		return fmt.Errorf("%w: bundle missing core/hysteria-linux-amd64", ErrInvalidManifest)
	}
	for _, name := range units {
		if !seen["units/"+name] {
			return fmt.Errorf("%w: bundle missing units/%s", ErrInvalidManifest, name)
		}
	}
	if m.Channel == ChannelAgent {
		if seen["bin/h2mp-server"] || seen["units/h2mp-server.service"] {
			return fmt.Errorf("%w: Agent bundle must not contain Control Plane server artifacts", ErrInvalidManifest)
		}
	}
	return nil
}

// BundleManifest describes a complete, signed release bundle. It is
// distinct from the M0 single-artifact Manifest so v1 placeholder semantics
// remain unchanged while the bundle format is versioned independently.
type BundleManifest struct {
	FormatVersion int              `json:"format_version"`
	Version       string           `json:"version"`
	Commit        string           `json:"commit"`
	BuildDate     string           `json:"build_date"`
	Channel       string           `json:"channel"`
	OS            string           `json:"os"`
	Arch          string           `json:"arch"`
	MinVersion    string           `json:"min_version,omitempty"`
	CoreVersion   string           `json:"core_version"`
	CoreCommit    string           `json:"core_commit"`
	CoreSHA256    string           `json:"core_sha256"`
	CoreSize      int64            `json:"core_size"`
	CreatedAt     string           `json:"created_at"`
	Artifacts     []BundleArtifact `json:"artifacts"`
}

// BundleArtifact is one declared file in a release bundle. Paths are relative
// POSIX paths without traversal or symlinks.
type BundleArtifact struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Mode   string `json:"mode"`
}

var bundlePathPattern = regexp.MustCompile(`^[A-Za-z0-9._@-]+(/[A-Za-z0-9._@-]+)*$`)

// Validate fails closed on unsupported versions, missing fields, malformed
// hashes/modes/paths and duplicate artifacts.
func (m BundleManifest) Validate() error {
	if m.FormatVersion != BundleFormatVersion {
		return fmt.Errorf("%w: bundle format %d, want %d", ErrUnsupportedFormat, m.FormatVersion, BundleFormatVersion)
	}
	for name, value := range map[string]string{
		"version": m.Version, "commit": m.Commit, "build_date": m.BuildDate,
		"os": m.OS, "arch": m.Arch, "core_version": m.CoreVersion,
		"core_commit": m.CoreCommit, "core_sha256": m.CoreSHA256, "created_at": m.CreatedAt,
	} {
		if strings.TrimSpace(value) == "" || len(value) > 256 || strings.ContainsAny(value, "\x00\r\n") {
			return fmt.Errorf("%w: %s missing or invalid", ErrInvalidManifest, name)
		}
	}
	if m.Channel != ChannelStandalone && m.Channel != ChannelAgent {
		return fmt.Errorf("%w: unsupported channel %q", ErrInvalidManifest, m.Channel)
	}
	if m.MinVersion != "" {
		if _, err := CompareVersions(m.MinVersion, m.Version); err != nil {
			return fmt.Errorf("%w: invalid min_version", ErrInvalidManifest)
		}
	}
	if !validSHA256(m.CoreSHA256) {
		return fmt.Errorf("%w: invalid core_sha256", ErrInvalidManifest)
	}
	if m.CoreSize <= 0 || m.CoreSize > 1<<31 {
		return fmt.Errorf("%w: invalid core_size", ErrInvalidManifest)
	}
	if _, err := time.Parse(time.RFC3339, m.CreatedAt); err != nil {
		return fmt.Errorf("%w: created_at must be RFC3339", ErrInvalidManifest)
	}
	if len(m.Artifacts) == 0 || len(m.Artifacts) > 128 {
		return fmt.Errorf("%w: artifact count invalid", ErrInvalidManifest)
	}
	seen := map[string]bool{}
	for _, a := range m.Artifacts {
		if !validBundlePath(a.Path) || seen[a.Path] {
			return fmt.Errorf("%w: invalid or duplicate artifact path", ErrInvalidManifest)
		}
		seen[a.Path] = true
		if !validSHA256(a.SHA256) {
			return fmt.Errorf("%w: invalid artifact sha256 for %s", ErrInvalidManifest, a.Path)
		}
		if a.Size <= 0 || a.Size > 1<<31 {
			return fmt.Errorf("%w: invalid artifact size for %s", ErrInvalidManifest, a.Path)
		}
		if _, err := strconv.ParseUint(a.Mode, 8, 32); err != nil || len(a.Mode) != 4 {
			return fmt.Errorf("%w: invalid artifact mode for %s", ErrInvalidManifest, a.Path)
		}
	}
	return nil
}

func validSHA256(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func validBundlePath(p string) bool {
	if p == "" || len(p) > 240 || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\:\x00") {
		return false
	}
	clean := path.Clean(p)
	if clean != p || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	return bundlePathPattern.MatchString(p)
}

// BundleCanonical returns deterministic canonical JSON for signing.
func BundleCanonical(m BundleManifest) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	artifacts := append([]BundleArtifact(nil), m.Artifacts...)
	for i := 0; i < len(artifacts); i++ {
		for j := i + 1; j < len(artifacts); j++ {
			if artifacts[j].Path < artifacts[i].Path {
				artifacts[i], artifacts[j] = artifacts[j], artifacts[i]
			}
		}
	}
	m.Artifacts = artifacts
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("%w: encode bundle manifest: %v", ErrInvalidManifest, err)
	}
	return raw, nil
}

// SignBundle returns a detached Ed25519 signature over canonical bundle bytes.
func SignBundle(priv ed25519.PrivateKey, m BundleManifest) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%w: invalid private key length", ErrInvalidSignature)
	}
	canonical, err := BundleCanonical(m)
	if err != nil {
		return nil, err
	}
	return ed25519.Sign(priv, canonical), nil
}

// VerifyBundle validates and verifies a detached signature.
func VerifyBundle(pub ed25519.PublicKey, m BundleManifest, sig []byte) error {
	if len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%w: invalid public key or signature length", ErrInvalidSignature)
	}
	canonical, err := BundleCanonical(m)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, canonical, sig) {
		return ErrInvalidSignature
	}
	return nil
}

// DecodeBundleManifest strictly decodes and validates bundle manifest JSON.
func DecodeBundleManifest(data []byte) (BundleManifest, error) {
	var m BundleManifest
	if len(data) == 0 || len(data) > MaxManifestBytes*4 {
		return m, fmt.Errorf("%w: bundle manifest missing or too large", ErrInvalidManifest)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return BundleManifest{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return BundleManifest{}, fmt.Errorf("%w: trailing data after bundle manifest", ErrInvalidManifest)
	}
	if err := m.Validate(); err != nil {
		return BundleManifest{}, err
	}
	return m, nil
}

// GenerateSigningKey creates a new Ed25519 release signing key pair.
func GenerateSigningKey() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return pub, priv, nil
}

// LoadSigningKeyFile loads a 32-byte Ed25519 seed from hex text. The file must
// be a regular non-symlink file; on POSIX its mode must not be group/world
// readable.
func LoadSigningKeyFile(path string) (ed25519.PrivateKey, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("signing key must be a regular non-symlink file")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("signing key file mode must not grant group/world access")
	}
	if info.Size() > 512 {
		return nil, errors.New("signing key file too large")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("signing key must be 32-byte hex seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// LoadPublicKeyFile loads an Ed25519 public key from hex text.
func LoadPublicKeyFile(path string) (ed25519.PublicKey, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 512 {
		return nil, errors.New("public key must be a regular non-symlink file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pub, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("public key must be 32-byte hex")
	}
	return ed25519.PublicKey(pub), nil
}

// WritePublicKeyFile writes a hex Ed25519 public key with 0644 mode.
func WritePublicKeyFile(path string, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid public key")
	}
	return os.WriteFile(path, []byte(hex.EncodeToString(pub)+"\n"), 0o644)
}

// WriteSigningKeyFile writes a new hex seed with 0600 mode and refuses to
// overwrite an existing key.
func WriteSigningKeyFile(path string, priv ed25519.PrivateKey) error {
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("invalid signing key")
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("signing key file already exists; refusing to overwrite")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	seed := priv.Seed()
	if _, err := fmt.Fprintf(f, "%s\n", hex.EncodeToString(seed)); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

// VerifiedBundle is the result of verifying a bundle directory.
type VerifiedBundle struct {
	Dir          string
	Manifest     BundleManifest
	ManifestRaw  []byte
	ManifestHash string
	Artifacts    map[string]BundleArtifact
}

// VerifyBundleDirectory verifies manifest.json/manifest.sig against an
// explicitly supplied trusted public key, then verifies every declared
// artifact's type, digest, size and mode. It rejects symlinks, undeclared
// files under runtime directories and unsafe paths.
func VerifyBundleDirectory(dir, publicKeyPath string) (VerifiedBundle, error) {
	var out VerifiedBundle
	dir, err := filepath.Abs(dir)
	if err != nil {
		return out, err
	}
	pub, err := LoadPublicKeyFile(publicKeyPath)
	if err != nil {
		return out, fmt.Errorf("load trusted public key: %w", err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return out, fmt.Errorf("read manifest: %w", err)
	}
	m, err := DecodeBundleManifest(manifestBytes)
	if err != nil {
		return out, err
	}
	sig, err := os.ReadFile(filepath.Join(dir, "manifest.sig"))
	if err != nil {
		return out, fmt.Errorf("read signature: %w", err)
	}
	sigText := strings.TrimSpace(string(sig))
	decoded, err := hex.DecodeString(sigText)
	if err != nil || len(decoded) != ed25519.SignatureSize {
		return out, ErrInvalidSignature
	}
	if err := VerifyBundle(pub, m, decoded); err != nil {
		return out, err
	}
	out.Dir = dir
	out.Manifest = m
	out.ManifestRaw = append([]byte(nil), manifestBytes...)
	sum := sha256.Sum256(manifestBytes)
	out.ManifestHash = hex.EncodeToString(sum[:])
	out.Artifacts = make(map[string]BundleArtifact, len(m.Artifacts))
	declared := map[string]bool{}
	for _, a := range m.Artifacts {
		full := filepath.Join(dir, filepath.FromSlash(a.Path))
		relCheck, err := filepath.Rel(dir, full)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			return out, fmt.Errorf("%w: artifact path escapes bundle", ErrInvalidManifest)
		}
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return out, fmt.Errorf("artifact %s missing or not a regular non-symlink file", a.Path)
		}
		if info.Size() != a.Size {
			return out, fmt.Errorf("artifact %s size mismatch", a.Path)
		}
		mode, _ := strconv.ParseUint(a.Mode, 8, 32)
		if runtime.GOOS != "windows" && info.Mode().Perm() != os.FileMode(mode) {
			return out, fmt.Errorf("artifact %s mode mismatch", a.Path)
		}
		f, err := os.Open(full)
		if err != nil {
			return out, fmt.Errorf("open artifact %s: %w", a.Path, err)
		}
		h := sha256.New()
		n, copyErr := io.Copy(h, f)
		_ = f.Close()
		if copyErr != nil || n != a.Size {
			return out, fmt.Errorf("read artifact %s failed", a.Path)
		}
		if actual := hex.EncodeToString(h.Sum(nil)); actual != a.SHA256 {
			return out, fmt.Errorf("artifact %s digest mismatch", a.Path)
		}
		out.Artifacts[a.Path] = a
		declared[a.Path] = true
	}
	// Reject undeclared files in runtime-bearing directories; top-level docs
	// (release notes/checksums/license/public key) may be present but cannot be
	// installed as privileged runtime assets.
	for _, runtimeDir := range []string{"bin", "core", "units"} {
		entries, err := os.ReadDir(filepath.Join(dir, runtimeDir))
		if err != nil {
			return out, fmt.Errorf("bundle %s directory missing", runtimeDir)
		}
		for _, entry := range entries {
			rel := runtimeDir + "/" + entry.Name()
			if !declared[rel] {
				return out, fmt.Errorf("undeclared runtime bundle file %s", rel)
			}
		}
	}
	return out, nil
}

// CompareVersions compares dotted numeric versions with optional prerelease
// suffix (e.g. 1.0.0-m10). Invalid versions return an error.
func CompareVersions(a, b string) (int, error) {
	pa, preA, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	pb, preB, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1, nil
		}
		if pa[i] > pb[i] {
			return 1, nil
		}
	}
	// A version without prerelease is newer than one with prerelease.
	if preA == "" && preB != "" {
		return 1, nil
	}
	if preA != "" && preB == "" {
		return -1, nil
	}
	return comparePrerelease(preA, preB), nil
}

var versionPattern = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?$`)

func parseVersion(v string) ([3]int, string, error) {
	var out [3]int
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return out, "", errors.New("invalid semantic version")
	}
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return out, "", errors.New("invalid semantic version")
		}
		out[i] = n
	}
	return out, m[4], nil
}

func comparePrerelease(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		if i >= len(as) {
			return -1
		}
		if i >= len(bs) {
			return 1
		}
		if as[i] == bs[i] {
			continue
		}
		an, aErr := strconv.Atoi(as[i])
		bn, bErr := strconv.Atoi(bs[i])
		switch {
		case aErr == nil && bErr == nil:
			if an < bn {
				return -1
			}
			return 1
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			if as[i] < bs[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
