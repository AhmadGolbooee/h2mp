package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"golang.org/x/crypto/argon2"
)

// BackupKDFParams are the documented M9 backup recovery-key Argon2id parameters.
var BackupKDFParams = PasswordParams{MemoryKiB: 64 * 1024, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32}

// DeriveBackupRecoveryKey derives a 32-byte archive key from an operator
// recovery key and salt using Argon2id.
func DeriveBackupRecoveryKey(recoveryKey string, salt []byte) ([]byte, error) {
	if len(recoveryKey) < 12 || len(recoveryKey) > 1024 {
		return nil, errors.New("recovery key must be 12-1024 characters")
	}
	if len(salt) < 8 || len(salt) > 64 {
		return nil, errors.New("backup salt length invalid")
	}
	params := BackupKDFParams
	if err := ValidatePasswordParams(params); err != nil {
		return nil, err
	}
	return argon2.IDKey([]byte(recoveryKey), salt, params.Iterations, params.MemoryKiB, params.Parallelism, params.KeyLength), nil
}

// DeriveAutomatedBackupKey derives the deterministic archive key used for
// scheduled backups from the master key. Restore requires the same master key.
func DeriveAutomatedBackupKey(master MasterKey) ([]byte, error) {
	if master.IsZero() {
		return nil, errors.New("master key unavailable")
	}
	mac := hmac.New(sha256.New, master.Bytes())
	_, _ = mac.Write([]byte("h2mp:backup:automated:v1"))
	return mac.Sum(nil), nil
}

// BackupKeyFingerprint returns a non-secret fingerprint for a backup key.
func BackupKeyFingerprint(key []byte) string {
	if len(key) == 0 {
		return ""
	}
	sum := sha256.Sum256(append([]byte("h2mp:backup-key-fingerprint:v1:"), key...))
	return hex.EncodeToString(sum[:])
}

// FingerprintRecoveryKey returns a non-secret fingerprint for an operator
// recovery key without running the full KDF (used only for display).
func FingerprintRecoveryKey(recoveryKey string) string {
	sum := sha256.Sum256([]byte("h2mp:backup-recovery-fingerprint:v1:" + recoveryKey))
	return hex.EncodeToString(sum[:])
}
