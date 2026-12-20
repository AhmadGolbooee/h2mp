// Package crypto provides M1 cryptographic primitives for secret storage:
// master-key file custody, AES-256-GCM envelope encryption, and keyed HMAC.
package crypto

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	// MasterKeySize is the AES-256 key size in bytes.
	MasterKeySize = 32
	// DefaultMasterKeyDir is the planned Linux state directory for the master key.
	DefaultMasterKeyDir = "/var/lib/h2mp"
	// DefaultMasterKeyPath is the baseline master-key file location (G-B14).
	DefaultMasterKeyPath = "/var/lib/h2mp/master.key"
)

// MasterKey holds 32 bytes of key material. It redacts itself when formatted.
type MasterKey struct {
	key [MasterKeySize]byte
}

// NewMasterKeyFromBytes copies exactly 32 bytes into a MasterKey.
func NewMasterKeyFromBytes(raw []byte) (MasterKey, error) {
	var key MasterKey
	if len(raw) != MasterKeySize {
		return key, fmt.Errorf("master key must be exactly %d bytes", MasterKeySize)
	}
	copy(key.key[:], raw)
	return key, nil
}

// GenerateMasterKey returns a random master key.
func GenerateMasterKey() (MasterKey, error) {
	var key MasterKey
	if _, err := rand.Read(key.key[:]); err != nil {
		return key, fmt.Errorf("generate master key: %w", err)
	}
	return key, nil
}

// Bytes returns a copy of the key bytes. Callers must not log it.
func (k MasterKey) Bytes() []byte {
	out := make([]byte, MasterKeySize)
	copy(out, k.key[:])
	return out
}

// IsZero reports whether the key is all zero bytes (uninitialized).
func (k MasterKey) IsZero() bool {
	var acc byte
	for _, b := range k.key {
		acc |= b
	}
	return acc == 0
}

// String redacts the key.
func (k MasterKey) String() string { return "[REDACTED]" }

// GoString redacts the key.
func (k MasterKey) GoString() string { return "[REDACTED]" }

// MarshalJSON redacts the key.
func (k MasterKey) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

// SaveMasterKeyFile writes key to path with owner-only permissions.
// The parent directory is created with 0700 on POSIX systems.
func SaveMasterKeyFile(path string, key MasterKey) error {
	if path == "" {
		return errors.New("master key path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create master key directory: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("set master key directory permissions: %w", err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".master.key-*")
	if err != nil {
		return fmt.Errorf("create temporary master key file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		cleanup()
		return fmt.Errorf("set temporary master key permissions: %w", err)
	}
	if _, err := tmp.Write(key.key[:]); err != nil {
		cleanup()
		return fmt.Errorf("write master key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync master key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close master key: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace master key: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("set master key permissions: %w", err)
		}
	}
	return nil
}

// GenerateMasterKeyFile generates a random key and saves it to path.
func GenerateMasterKeyFile(path string) (MasterKey, error) {
	key, err := GenerateMasterKey()
	if err != nil {
		return MasterKey{}, err
	}
	if err := SaveMasterKeyFile(path, key); err != nil {
		return MasterKey{}, err
	}
	return key, nil
}

// LoadMasterKeyFile loads a master key from path, failing closed on missing,
// wrong-size, non-regular, or (on POSIX) group/world-accessible files.
func LoadMasterKeyFile(path string) (MasterKey, error) {
	var key MasterKey
	if path == "" {
		return key, errors.New("master key path is empty")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return key, fmt.Errorf("stat master key file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return key, errors.New("master key path must be a regular file")
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm()&0o077 != 0 {
			return key, fmt.Errorf("master key file permissions are too open (%o); expected owner-only", info.Mode().Perm())
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return key, fmt.Errorf("open master key file: %w", err)
	}
	defer file.Close()
	var raw [MasterKeySize + 1]byte
	n, readErr := file.Read(raw[:])
	if readErr != nil && n == 0 {
		return key, fmt.Errorf("read master key file: %w", readErr)
	}
	if n != MasterKeySize {
		return key, fmt.Errorf("master key file must contain exactly %d bytes", MasterKeySize)
	}
	copy(key.key[:], raw[:MasterKeySize])
	return key, nil
}
