// Package testutil provides stdlib-only helpers for M0 tests.
package testutil

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/version"
)

// TempDir creates and returns a test-scoped temporary directory.
func TempDir(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

// WriteFile writes data to dir/name with 0600 permissions and returns the path.
func WriteFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	RequireNoError(t, os.WriteFile(path, data, 0o600), "write test file")
	return path
}

// EphemeralKeypair generates an ephemeral Ed25519 key pair for tests.
func EphemeralKeypair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	RequireNoError(t, err, "generate ephemeral ed25519 keypair")
	return pub, priv
}

// SHA256Hex returns the lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// FixedClock is a deterministic clock for tests.
type FixedClock struct {
	current time.Time
}

// NewFixedClock returns a clock fixed at t (UTC).
func NewFixedClock(t time.Time) *FixedClock {
	return &FixedClock{current: t.UTC()}
}

// Now returns the fixed current time.
func (c *FixedClock) Now() time.Time {
	return c.current
}

// Advance moves the clock forward by d.
func (c *FixedClock) Advance(d time.Duration) {
	c.current = c.current.Add(d)
}

// Set updates the fixed time to t (UTC).
func (c *FixedClock) Set(t time.Time) {
	c.current = t.UTC()
}

// SetBuildInfo overrides version package build variables for a test and
// restores the previous values on cleanup.
func SetBuildInfo(t *testing.T, versionValue, commit, date, dirty string) {
	t.Helper()
	oldVersion, oldCommit, oldDate, oldDirty := version.Version, version.Commit, version.Date, version.Dirty
	version.Version, version.Commit, version.Date, version.Dirty = versionValue, commit, date, dirty
	t.Cleanup(func() {
		version.Version, version.Commit, version.Date, version.Dirty = oldVersion, oldCommit, oldDate, oldDirty
	})
}

// Require fails the test if cond is false.
func Require(t *testing.T, cond bool, format string, args ...any) {
	t.Helper()
	if !cond {
		t.Fatalf(format, args...)
	}
}

// RequireEqual fails the test if got and want differ.
func RequireEqual[T comparable](t *testing.T, got, want T, message string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", message, got, want)
	}
}

// RequireNoError fails the test if err is non-nil.
func RequireNoError(t *testing.T, err error, message string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", message, err)
	}
}

// DecodeJSON decodes a single JSON value from r.
func DecodeJSON(t *testing.T, r io.Reader, target any) {
	t.Helper()
	if err := json.NewDecoder(r).Decode(target); err != nil {
		t.Fatalf("decode json: %v", err)
	}
}
