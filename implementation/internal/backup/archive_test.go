package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func TestArchiveCreateInspectDecryptAndTamper(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.h2mpbak")
	plaintext := []byte("M9 backup payload: schema data with canary-not-a-secret")
	manifest := Manifest{Version: 1, CreatedAt: time.Now().UTC(), Scope: "control_plane", KeyMode: "recovery_key", KDF: "argon2id", SchemaVersion: 8, PlatformVersion: "0.9.0-m9", Database: "sqlite"}
	hash, size, err := Create(path, plaintext, testKey(), manifest)
	if err != nil {
		t.Fatalf("create archive: %v", err)
	}
	if size <= 0 || len(hash) != 64 {
		t.Fatalf("archive size=%d hash=%q", size, hash)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != size {
		t.Fatalf("archive size=%d want %d", info.Size(), size)
	}
	gotManifest, gotHash, gotSize, err := Inspect(path)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if gotHash != hash || gotSize != size || gotManifest.Scope != "control_plane" {
		t.Fatalf("inspect metadata mismatch: %+v %s %d", gotManifest, gotHash, gotSize)
	}
	decoded, decodedManifest, err := Decrypt(path, testKey())
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(decoded, plaintext) || decodedManifest.SchemaVersion != 8 {
		t.Fatalf("decrypted payload mismatch")
	}
	wrongKey := testKey()
	wrongKey[0] ^= 0xff
	if _, _, err := Decrypt(path, wrongKey); err == nil {
		t.Fatal("wrong key accepted")
	}
	tampered, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered[len(tampered)-1] ^= 0xff
	tamperedPath := filepath.Join(dir, "tampered.h2mpbak")
	if err := os.WriteFile(tamperedPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Inspect(tamperedPath); err != nil {
		t.Fatalf("inspect should tolerate ciphertext tamper at structure level: %v", err)
	}
	if _, _, err := Decrypt(tamperedPath, testKey()); err == nil {
		t.Fatal("tampered archive decrypted")
	}
	newPath := filepath.Join(dir, "not-backup")
	if err := os.WriteFile(newPath, []byte("not a backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Inspect(newPath); err == nil {
		t.Fatal("invalid archive accepted")
	}
	if err := ValidateManifestScope("server"); err == nil {
		t.Fatal("unsupported scope accepted")
	}
}

func TestWriteRestoredFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "restored.db")
	if err := WriteRestoredFile(path, []byte("sqlite bytes")); err != nil {
		t.Fatalf("write restored file: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "sqlite bytes" {
		t.Fatalf("restored file=%q err=%v", data, err)
	}
	if err := WriteRestoredFile(filepath.Join(dir, "empty.db"), nil); err == nil {
		t.Fatal("empty restore payload accepted")
	}
}
