// Package backup implements the M9 encrypted control-plane backup archive.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	magic           = "H2MPBK1\n"
	maxHeaderBytes  = 64 * 1024
	maxArchiveBytes = 4 << 30
)

type KDFParams struct {
	MemoryKiB   uint32 `json:"memory_kib"`
	Iterations  uint32 `json:"iterations"`
	Parallelism uint8  `json:"parallelism"`
	KeyLength   uint32 `json:"key_length"`
}

type Manifest struct {
	Version         int               `json:"version"`
	CreatedAt       time.Time         `json:"created_at"`
	Scope           string            `json:"scope"`
	KeyMode         string            `json:"key_mode"`
	KDF             string            `json:"kdf"`
	SaltB64         string            `json:"salt_b64,omitempty"`
	KDFParams       KDFParams         `json:"kdf_params,omitempty"`
	NonceB64        string            `json:"nonce_b64"`
	PlaintextSHA256 string            `json:"plaintext_sha256"`
	PlaintextSize   int64             `json:"plaintext_size"`
	SchemaVersion   int               `json:"schema_version"`
	PlatformVersion string            `json:"platform_version"`
	Database        string            `json:"database"`
	Meta            map[string]string `json:"meta,omitempty"`
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("backup path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tmp, mode); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, mode)
	}
	return nil
}

// Create writes an encrypted archive containing plaintext source bytes.
func Create(destPath string, plaintext []byte, key []byte, manifest Manifest) (string, int64, error) {
	if len(key) != 32 {
		return "", 0, errors.New("backup key must be 32 bytes")
	}
	if int64(len(plaintext)) > maxArchiveBytes {
		return "", 0, errors.New("backup payload too large")
	}
	if manifest.Version == 0 {
		manifest.Version = 1
	}
	if manifest.CreatedAt.IsZero() {
		manifest.CreatedAt = time.Now().UTC()
	}
	sum := sha256.Sum256(plaintext)
	manifest.PlaintextSHA256 = hex.EncodeToString(sum[:])
	manifest.PlaintextSize = int64(len(plaintext))
	if manifest.Database == "" {
		manifest.Database = "sqlite"
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", 0, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", 0, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", 0, err
	}
	manifest.NonceB64 = base64.RawStdEncoding.EncodeToString(nonce)
	header, err := json.Marshal(manifest)
	if err != nil {
		return "", 0, err
	}
	if len(header) > maxHeaderBytes {
		return "", 0, errors.New("backup manifest too large")
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, header)
	var out bytes.Buffer
	out.WriteString(magic)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(header)))
	out.Write(length[:])
	out.Write(header)
	out.Write(ciphertext)
	data := out.Bytes()
	if err := writeAtomic(destPath, data, 0o600); err != nil {
		return "", 0, err
	}
	fileSum := sha256.Sum256(data)
	return hex.EncodeToString(fileSum[:]), int64(len(data)), nil
}

func readArchive(path string) (Manifest, []byte, []byte, []byte, error) {
	var manifest Manifest
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, nil, nil, nil, err
	}
	if len(data) < len(magic)+4+12 || !bytes.HasPrefix(data, []byte(magic)) {
		return manifest, nil, nil, nil, errors.New("not an H2MP backup archive")
	}
	headerLen := int(binary.BigEndian.Uint32(data[len(magic) : len(magic)+4]))
	headerStart := len(magic) + 4
	if headerLen <= 0 || headerLen > maxHeaderBytes || headerStart+headerLen > len(data) {
		return manifest, nil, nil, nil, errors.New("invalid backup manifest length")
	}
	header := data[headerStart : headerStart+headerLen]
	if err := json.Unmarshal(header, &manifest); err != nil {
		return manifest, nil, nil, nil, errors.New("invalid backup manifest")
	}
	if manifest.Version != 1 {
		return manifest, nil, nil, nil, errors.New("unsupported backup archive version")
	}
	nonce, err := base64.RawStdEncoding.DecodeString(manifest.NonceB64)
	if err != nil || len(nonce) != 12 {
		return manifest, nil, nil, nil, errors.New("invalid backup nonce")
	}
	ciphertext := data[headerStart+headerLen:]
	if len(ciphertext) == 0 {
		return manifest, nil, nil, nil, errors.New("empty backup ciphertext")
	}
	return manifest, header, nonce, ciphertext, nil
}

// Inspect verifies archive structure and returns the manifest and archive hash.
func Inspect(path string) (Manifest, string, int64, error) {
	manifest, _, _, _, err := readArchive(path)
	if err != nil {
		return manifest, "", 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest, "", 0, err
	}
	sum := sha256.Sum256(data)
	return manifest, hex.EncodeToString(sum[:]), int64(len(data)), nil
}

// Decrypt decrypts and verifies an archive with the derived archive key.
func Decrypt(path string, key []byte) ([]byte, Manifest, error) {
	var manifest Manifest
	if len(key) != 32 {
		return nil, manifest, errors.New("backup key must be 32 bytes")
	}
	m, header, nonce, ciphertext, err := readArchive(path)
	if err != nil {
		return nil, m, err
	}
	manifest = m
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, manifest, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, manifest, err
	}
	plaintext, err := aead.Open(nil, nonce, ciphertext, header)
	if err != nil {
		return nil, manifest, errors.New("backup decryption failed (wrong key or tampered archive)")
	}
	if int64(len(plaintext)) != manifest.PlaintextSize {
		return nil, manifest, errors.New("backup plaintext size mismatch")
	}
	sum := sha256.Sum256(plaintext)
	if hex.EncodeToString(sum[:]) != manifest.PlaintextSHA256 {
		return nil, manifest, errors.New("backup plaintext checksum mismatch")
	}
	return plaintext, manifest, nil
}

// WriteRestoredFile writes decrypted bytes to a server-controlled path atomically.
func WriteRestoredFile(path string, plaintext []byte) error {
	if len(plaintext) == 0 {
		return errors.New("empty restore payload")
	}
	return writeAtomic(path, plaintext, 0o600)
}

// CopyFileHash computes a file SHA-256 without loading the entire file.
func CopyFileHash(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// FormatKDFParams converts KDF parameters for the manifest.
func FormatKDFParams(memoryKiB, iterations uint32, parallelism uint8, keyLength uint32) KDFParams {
	return KDFParams{MemoryKiB: memoryKiB, Iterations: iterations, Parallelism: parallelism, KeyLength: keyLength}
}

// ValidateManifestScope validates the backup scope supported by M9.
func ValidateManifestScope(scope string) error {
	if scope != "control_plane" {
		return fmt.Errorf("scope %q is not supported by the M9 local backup engine", scope)
	}
	return nil
}
