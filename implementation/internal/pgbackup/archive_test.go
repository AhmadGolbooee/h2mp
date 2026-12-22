package pgbackup

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPostgresBackupArchiveEncryptVerifyDecryptAndTamper(t *testing.T) {
	dir := t.TempDir()
	dumpPath := filepath.Join(dir, "dump.pgdump")
	dump := []byte("PGDMP-test-custom-dump-content")
	if err := os.WriteFile(dumpPath, dump, 0o600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(dir, "backup.h2mpbak")
	meta := Metadata{
		BackupID: "pg-test-0001", ArchiveFormat: "pg_dump_custom", PgDumpVersion: "pg_dump (PostgreSQL) 16.16",
		PgServerVersion: "16.2", PgServerMajor: 16, SchemaVersion: 11, PlatformVersion: "1.0.0-m12",
		SourceDatabase: "h2mp_test",
	}
	sealed, err := EncryptDump(archivePath, dumpPath, "test-recovery-key-123", meta)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if len(sealed.ArchiveSHA256) != 64 || sealed.ArchiveSize <= 0 || sealed.PlaintextSHA256 == "" {
		t.Fatalf("metadata incomplete: %+v", sealed)
	}
	if info, err := os.Stat(archivePath); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("archive mode: %v %v", info, err)
	}
	inspected, err := Inspect(archivePath, "test-recovery-key-123")
	if err != nil {
		t.Fatalf("inspect/decrypt: %v", err)
	}
	if inspected.BackupID != meta.BackupID || inspected.PgServerMajor != 16 || inspected.SchemaVersion != 11 || inspected.ArchiveSHA256 != sealed.ArchiveSHA256 {
		t.Fatalf("inspect metadata mismatch: %+v", inspected)
	}
	if _, err := Inspect(archivePath, "wrong-recovery-key-123"); err == nil {
		t.Fatal("wrong recovery key accepted")
	}
	outPath := filepath.Join(dir, "restored.pgdump")
	decoded, err := DecryptDump(archivePath, "test-recovery-key-123", outPath)
	if err != nil || decoded.BackupID != meta.BackupID {
		t.Fatalf("decrypt dump: %+v err=%v", decoded, err)
	}
	got, _ := os.ReadFile(outPath)
	if string(got) != string(dump) {
		t.Fatalf("decrypted dump mismatch")
	}
	if info, err := os.Stat(outPath); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("restored dump mode: %v %v", info, err)
	}
	// Compatibility checks.
	if err := CheckCompatibility(inspected, 11, 16); err != nil {
		t.Fatalf("compatible check failed: %v", err)
	}
	if err := CheckCompatibility(inspected, 10, 16); err == nil {
		t.Fatal("newer schema accepted for older target")
	}
	if err := CheckCompatibility(inspected, 11, 15); err == nil {
		t.Fatal("PostgreSQL major mismatch accepted")
	}
	// Tampered archive fails closed.
	raw, _ := os.ReadFile(archivePath)
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(archivePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(archivePath, "test-recovery-key-123"); err == nil {
		t.Fatal("tampered archive accepted")
	}
	if _, err := DecryptDump(archivePath, "test-recovery-key-123", filepath.Join(dir, "bad.dump")); err == nil {
		t.Fatal("tampered archive decrypted")
	}
}
