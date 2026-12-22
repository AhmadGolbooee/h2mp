// Package pgbackup implements the M12 PostgreSQL backup archive envelope.
// pg_dump/pg_restore and WAL tools remain external PostgreSQL client
// prerequisites; this package handles authenticated encrypted storage,
// metadata, compatibility checks and verification without exposing secrets.
package pgbackup

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/backup"
	"h2mp.local/h2mp/internal/crypto"
)

const (
	ArchiveFormatVersion = 1
	ArchiveDatabase      = "postgresql"
	maxDumpBytes         = 512 << 20
)

// Metadata is non-secret backup compatibility and provenance information.
type Metadata struct {
	FormatVersion      int       `json:"format_version"`
	BackupID           string    `json:"backup_id"`
	CreatedAt          time.Time `json:"created_at"`
	Database           string    `json:"database"`
	ArchiveFormat      string    `json:"archive_format"`
	PgDumpVersion      string    `json:"pg_dump_version"`
	PgServerVersion    string    `json:"pg_server_version"`
	PgServerMajor      int       `json:"pg_server_major"`
	SchemaVersion      int       `json:"schema_version"`
	PlatformVersion    string    `json:"platform_version"`
	SourceDatabase     string    `json:"source_database,omitempty"`
	PlaintextSHA256    string    `json:"plaintext_sha256"`
	PlaintextSize      int64     `json:"plaintext_size"`
	ArchiveSHA256      string    `json:"archive_sha256"`
	ArchiveSize        int64     `json:"archive_size"`
	KeyMode            string    `json:"key_mode"`
	RecoveryPointLSN   string    `json:"recovery_point_lsn,omitempty"`
	RecoveryTargetTime string    `json:"recovery_target_time,omitempty"`
}

func metaMap(m Metadata) map[string]string {
	return map[string]string{
		"format_version":       strconv.Itoa(m.FormatVersion),
		"backup_id":            m.BackupID,
		"archive_format":       m.ArchiveFormat,
		"pg_dump_version":      m.PgDumpVersion,
		"pg_server_version":    m.PgServerVersion,
		"pg_server_major":      strconv.Itoa(m.PgServerMajor),
		"source_database":      m.SourceDatabase,
		"recovery_point_lsn":   m.RecoveryPointLSN,
		"recovery_target_time": m.RecoveryTargetTime,
	}
}

func metadataFromManifest(manifest backup.Manifest) (Metadata, error) {
	if manifest.Database != ArchiveDatabase {
		return Metadata{}, errors.New("archive is not a PostgreSQL backup")
	}
	m := Metadata{
		FormatVersion: ArchiveFormatVersion, CreatedAt: manifest.CreatedAt, Database: manifest.Database,
		SchemaVersion: manifest.SchemaVersion, PlatformVersion: manifest.PlatformVersion,
		PlaintextSHA256: manifest.PlaintextSHA256, PlaintextSize: manifest.PlaintextSize, KeyMode: manifest.KeyMode,
	}
	if manifest.Meta == nil {
		return Metadata{}, errors.New("PostgreSQL backup archive metadata missing")
	}
	m.BackupID = manifest.Meta["backup_id"]
	m.ArchiveFormat = manifest.Meta["archive_format"]
	m.PgDumpVersion = manifest.Meta["pg_dump_version"]
	m.PgServerVersion = manifest.Meta["pg_server_version"]
	m.PgServerMajor, _ = strconv.Atoi(manifest.Meta["pg_server_major"])
	m.SourceDatabase = manifest.Meta["source_database"]
	m.RecoveryPointLSN = manifest.Meta["recovery_point_lsn"]
	m.RecoveryTargetTime = manifest.Meta["recovery_target_time"]
	if m.BackupID == "" || m.ArchiveFormat == "" || m.PgServerMajor < 12 || m.SchemaVersion < 0 {
		return Metadata{}, errors.New("PostgreSQL backup archive metadata invalid")
	}
	return m, nil
}

// EncryptDump encrypts a pg_dump custom-format file with AES-256-GCM using a
// recovery-key-derived key. The archive is written atomically with mode 0600.
func EncryptDump(archivePath, dumpPath, recoveryKey string, meta Metadata) (Metadata, error) {
	if len(recoveryKey) < 12 || len(recoveryKey) > 1024 {
		return meta, errors.New("recovery key must be 12-1024 characters")
	}
	info, err := os.Lstat(dumpPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > maxDumpBytes {
		return meta, errors.New("PostgreSQL dump file is missing or invalid")
	}
	plaintext, err := os.ReadFile(dumpPath)
	if err != nil {
		return meta, errors.New("PostgreSQL dump file is unreadable")
	}
	defer func() {
		for i := range plaintext {
			plaintext[i] = 0
		}
	}()
	meta.FormatVersion = ArchiveFormatVersion
	meta.Database = ArchiveDatabase
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	if meta.BackupID == "" {
		return meta, errors.New("backup_id is required")
	}
	if meta.ArchiveFormat == "" || meta.PgDumpVersion == "" || meta.PgServerVersion == "" || meta.PgServerMajor < 12 {
		return meta, errors.New("PostgreSQL tool/server version metadata is required")
	}
	salt := make([]byte, crypto.BackupKDFParams.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return meta, errors.New("backup salt generation failed")
	}
	key, err := crypto.DeriveBackupRecoveryKey(recoveryKey, salt)
	if err != nil {
		return meta, errors.New("recovery key derivation failed")
	}
	manifest := backup.Manifest{
		Version: 1, CreatedAt: meta.CreatedAt, Scope: "control_plane", KeyMode: "recovery_key",
		KDF: "argon2id", SaltB64: base64.RawStdEncoding.EncodeToString(salt),
		KDFParams:     backup.FormatKDFParams(crypto.BackupKDFParams.MemoryKiB, crypto.BackupKDFParams.Iterations, crypto.BackupKDFParams.Parallelism, crypto.BackupKDFParams.KeyLength),
		SchemaVersion: meta.SchemaVersion, PlatformVersion: meta.PlatformVersion,
		Database: ArchiveDatabase, Meta: metaMap(meta),
	}
	hash, size, err := backup.Create(archivePath, plaintext, key, manifest)
	if err != nil {
		return meta, errors.New("PostgreSQL backup encryption failed")
	}
	psum := sha256.Sum256(plaintext)
	meta.PlaintextSHA256 = hex.EncodeToString(psum[:])
	meta.PlaintextSize = int64(len(plaintext))
	meta.ArchiveSHA256 = hash
	meta.ArchiveSize = size
	meta.KeyMode = "recovery_key"
	// Write a non-secret sidecar metadata file next to the archive for
	// operational inspection; it contains no credentials or plaintext.
	sidecar := strings.TrimSuffix(archivePath, filepath.Ext(archivePath)) + ".meta.json"
	raw, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(sidecar, append(raw, '\n'), 0o600); err != nil {
		_ = os.Remove(archivePath)
		return meta, errors.New("PostgreSQL backup metadata write failed")
	}
	return meta, nil
}

// Inspect verifies archive structure and optionally decrypts with recoveryKey.
func Inspect(archivePath, recoveryKey string) (Metadata, error) {
	manifest, hash, size, err := backup.Inspect(archivePath)
	if err != nil {
		return Metadata{}, errors.New("backup archive is invalid")
	}
	meta, err := metadataFromManifest(manifest)
	if err != nil {
		return meta, err
	}
	meta.ArchiveSHA256 = hash
	meta.ArchiveSize = size
	if recoveryKey != "" {
		if _, err := decryptManifest(archivePath, manifest, recoveryKey); err != nil {
			return meta, err
		}
	}
	return meta, nil
}

func decryptManifest(archivePath string, manifest backup.Manifest, recoveryKey string) ([]byte, error) {
	if manifest.KeyMode != "recovery_key" || manifest.KDF != "argon2id" {
		return nil, errors.New("unsupported PostgreSQL backup key mode")
	}
	salt, err := base64.RawStdEncoding.DecodeString(manifest.SaltB64)
	if err != nil || len(salt) == 0 {
		return nil, errors.New("backup salt invalid")
	}
	key, err := crypto.DeriveBackupRecoveryKey(recoveryKey, salt)
	if err != nil {
		return nil, errors.New("recovery key invalid")
	}
	plaintext, _, err := backup.Decrypt(archivePath, key)
	if err != nil {
		return nil, errors.New("backup decryption failed (wrong key or tampered archive)")
	}
	return plaintext, nil
}

// DecryptDump verifies and writes the dump to a 0600 temporary/isolated file.
func DecryptDump(archivePath, recoveryKey, destPath string) (Metadata, error) {
	manifest, hash, size, err := backup.Inspect(archivePath)
	if err != nil {
		return Metadata{}, errors.New("backup archive is invalid")
	}
	meta, err := metadataFromManifest(manifest)
	if err != nil {
		return meta, err
	}
	if meta.ArchiveSHA256 != "" && meta.ArchiveSHA256 != hash {
		return meta, errors.New("backup archive checksum mismatch")
	}
	plaintext, err := decryptManifest(archivePath, manifest, recoveryKey)
	if err != nil {
		return meta, err
	}
	defer func() {
		for i := range plaintext {
			plaintext[i] = 0
		}
	}()
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return meta, errors.New("restore staging directory unavailable")
	}
	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".pg-restore-*")
	if err != nil {
		return meta, errors.New("restore staging file unavailable")
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil && os.PathSeparator != '\\' {
		cleanup()
		return meta, errors.New("restore staging permissions failed")
	}
	if _, err := tmp.Write(plaintext); err != nil {
		cleanup()
		return meta, errors.New("restore staging write failed")
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return meta, errors.New("restore staging sync failed")
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return meta, errors.New("restore staging close failed")
	}
	if err := os.Rename(tmpName, destPath); err != nil {
		_ = os.Remove(tmpName)
		return meta, errors.New("restore staging rename failed")
	}
	meta.ArchiveSHA256 = hash
	meta.ArchiveSize = size
	return meta, nil
}

// CheckCompatibility rejects incompatible schema or PostgreSQL major versions.
func CheckCompatibility(meta Metadata, targetSchemaVersion, targetPgMajor int) error {
	if meta.FormatVersion != ArchiveFormatVersion || meta.Database != ArchiveDatabase {
		return errors.New("unsupported PostgreSQL backup format")
	}
	if meta.SchemaVersion > targetSchemaVersion {
		return fmt.Errorf("backup schema version %d is newer than target %d", meta.SchemaVersion, targetSchemaVersion)
	}
	if meta.PgServerMajor != targetPgMajor {
		return fmt.Errorf("backup PostgreSQL major version %d does not match target major %d", meta.PgServerMajor, targetPgMajor)
	}
	return nil
}

// Fingerprint returns a short non-secret hash prefix for logs/evidence.
func Fingerprint(hash string) string {
	if len(hash) < 12 {
		return hash
	}
	return hash[:12]
}
