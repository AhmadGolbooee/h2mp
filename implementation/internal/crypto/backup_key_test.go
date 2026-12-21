package crypto

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func testMaster(t *testing.T, fill byte) MasterKey {
	t.Helper()
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = fill + byte(i)
	}
	master, err := NewMasterKeyFromBytes(raw)
	if err != nil {
		t.Fatalf("parse master key: %v", err)
	}
	return master
}

func TestBackupRecoveryKeyDerivationAndValidation(t *testing.T) {
	salt := []byte("0123456789abcdef")
	key1, err := DeriveBackupRecoveryKey("correct horse battery staple", salt)
	if err != nil || len(key1) != 32 {
		t.Fatalf("derive: %v len=%d", err, len(key1))
	}
	key2, err := DeriveBackupRecoveryKey("correct horse battery staple", salt)
	if err != nil || !bytes.Equal(key1, key2) {
		t.Fatalf("derivation is not deterministic: %v", err)
	}
	differentKey, err := DeriveBackupRecoveryKey("different recovery key 123", salt)
	if err != nil || bytes.Equal(key1, differentKey) {
		t.Fatalf("different recovery keys produced same archive key: %v", err)
	}
	differentSalt, err := DeriveBackupRecoveryKey("correct horse battery staple", []byte("fedcba9876543210"))
	if err != nil || bytes.Equal(key1, differentSalt) {
		t.Fatalf("different salts produced same archive key: %v", err)
	}
	for _, tc := range []struct {
		key  string
		salt []byte
	}{
		{"short", salt},
		{strings.Repeat("k", 1025), salt},
		{"correct horse battery staple", []byte("short")},
		{"correct horse battery staple", bytes.Repeat([]byte("s"), 65)},
	} {
		if _, err := DeriveBackupRecoveryKey(tc.key, tc.salt); err == nil {
			t.Fatalf("invalid recovery key/salt accepted: keylen=%d saltlen=%d", len(tc.key), len(tc.salt))
		}
	}
}

func TestAutomatedBackupKeyFingerprintAndZeroMaster(t *testing.T) {
	masterA := testMaster(t, 1)
	masterB := testMaster(t, 9)
	keyA, err := DeriveAutomatedBackupKey(masterA)
	if err != nil || len(keyA) != 32 {
		t.Fatalf("automated key: %v len=%d", err, len(keyA))
	}
	keyA2, err := DeriveAutomatedBackupKey(masterA)
	if err != nil || !bytes.Equal(keyA, keyA2) {
		t.Fatalf("automated key not deterministic: %v", err)
	}
	keyB, err := DeriveAutomatedBackupKey(masterB)
	if err != nil || bytes.Equal(keyA, keyB) {
		t.Fatalf("different masters produced same automated key: %v", err)
	}
	if _, err := DeriveAutomatedBackupKey(MasterKey{}); err == nil {
		t.Fatal("zero master key accepted")
	}
	fingerprint := BackupKeyFingerprint(keyA)
	if len(fingerprint) != 64 || fingerprint == hex.EncodeToString(keyA) {
		t.Fatalf("fingerprint must be non-secret: %q", fingerprint)
	}
	if BackupKeyFingerprint(nil) != "" || BackupKeyFingerprint([]byte{}) != "" {
		t.Fatal("empty key should have empty fingerprint")
	}
	recoveryFingerprint := FingerprintRecoveryKey("correct horse battery staple")
	if len(recoveryFingerprint) != 64 || strings.Contains(recoveryFingerprint, "correct") {
		t.Fatalf("recovery fingerprint leaked input: %q", recoveryFingerprint)
	}
}
