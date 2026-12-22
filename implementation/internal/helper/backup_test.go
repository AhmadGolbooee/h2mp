package helper

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/nodebackup"
)

func TestNodeBackupCreateVerifyRestoreRollback(t *testing.T) {
	base := t.TempDir()
	cfg := DefaultConfig()
	cfg.RequireRoot = false
	cfg.RootDir = filepath.Join(base, "etc-h2mp")
	cfg.StateDir = filepath.Join(base, "helper-state")
	cfg.AgentStateDir = filepath.Join(base, "agent-state")
	cfg.AuthdRoot = filepath.Join(base, "etc-authd")
	cfg.AuthdStateDir = filepath.Join(base, "authd-state")
	for _, dir := range []string{
		cfg.RootDir, filepath.Join(cfg.RootDir, "instances", "edge", "tls"), filepath.Join(cfg.RootDir, "certs"),
		cfg.StateDir, filepath.Join(cfg.StateDir, "firewall"), cfg.AgentStateDir, cfg.AuthdRoot, filepath.Join(cfg.AuthdStateDir, "pki"),
		filepath.Join(base, "run"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(cfg.RootDir, "agent.json"), `{"mode":"remote"}`)
	write(filepath.Join(cfg.RootDir, "agent-cp-ca.pem"), "ca")
	write(filepath.Join(cfg.RootDir, "instances", "edge", "config.yaml"), "listen: :443\n")
	write(filepath.Join(cfg.RootDir, "instances", "edge", "tls", "fullchain.pem"), "cert")
	write(filepath.Join(cfg.AuthdRoot, "authd.json"), `{"control_socket":"/run/h2mp-authd/control.sock"}`)
	write(filepath.Join(cfg.AuthdStateDir, "state.json"), `{"revision":"1"}`)
	write(filepath.Join(cfg.AuthdStateDir, "pki", "ca.key"), "secret-key-material")

	srv := &Server{cfg: cfg}
	keyHex := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	backupID := "bk-test-0001"
	res, rpcErr := srv.nodeBackup(context.Background(), OpNodeBackupCreate, nodeBackupParams{BackupID: backupID, KeyHex: keyHex})
	if rpcErr != nil {
		t.Fatalf("create: %+v", rpcErr)
	}
	created := res.(map[string]any)
	if created["backup_id"] != backupID || created["files"].(int) < 5 {
		t.Fatalf("create result: %+v", created)
	}
	// Idempotent retry with same key returns existing archive.
	if _, rpcErr := srv.nodeBackup(context.Background(), OpNodeBackupCreate, nodeBackupParams{BackupID: backupID, KeyHex: keyHex}); rpcErr != nil {
		t.Fatalf("idempotent create retry: %+v", rpcErr)
	}
	verifyRes, rpcErr := srv.nodeBackup(context.Background(), OpNodeBackupVerify, nodeBackupParams{BackupID: backupID, KeyHex: keyHex})
	if rpcErr != nil || verifyRes.(map[string]any)["verified"] != true {
		t.Fatalf("verify: %+v %+v", verifyRes, rpcErr)
	}
	// Modify live files then restore; pre-restore snapshot must be created and original data restored.
	write(filepath.Join(cfg.RootDir, "instances", "edge", "config.yaml"), "changed-after-backup\n")
	write(filepath.Join(cfg.AuthdStateDir, "state.json"), `{"revision":"2"}`)
	restoreRes, rpcErr := srv.nodeBackup(context.Background(), OpNodeBackupRestore, nodeBackupParams{BackupID: backupID, KeyHex: keyHex})
	if rpcErr != nil {
		t.Fatalf("restore: %+v", rpcErr)
	}
	restored := restoreRes.(map[string]any)
	if restored["restored"] != true || restored["backup_id"] != backupID {
		t.Fatalf("restore result: %+v", restored)
	}
	preID, _ := restored["pre_restore_backup_id"].(string)
	if preID == "" {
		t.Fatalf("missing pre-restore snapshot id")
	}
	prePath := srv.nodeBackupArchivePath(preID)
	if info, err := os.Lstat(prePath); err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("pre-restore snapshot missing or insecure mode: %v %v", info, err)
	}
	body, _ := os.ReadFile(filepath.Join(cfg.RootDir, "instances", "edge", "config.yaml"))
	if string(body) != "listen: :443\n" {
		t.Fatalf("config not restored: %q", body)
	}
	stateBody, _ := os.ReadFile(filepath.Join(cfg.AuthdStateDir, "state.json"))
	if string(stateBody) != `{"revision":"1"}` {
		t.Fatalf("authd state not restored: %q", stateBody)
	}
	// Wrong key and tampered archive fail closed.
	if _, rpcErr := srv.nodeBackup(context.Background(), OpNodeBackupVerify, nodeBackupParams{BackupID: backupID, KeyHex: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); rpcErr == nil {
		t.Fatal("wrong backup key accepted")
	}
	tampered := filepath.Join(cfg.StateDir, "backups", backupID+".h2mpnb")
	raw, _ := os.ReadFile(tampered)
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(tampered, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := srv.nodeBackup(context.Background(), OpNodeBackupVerify, nodeBackupParams{BackupID: backupID, KeyHex: keyHex}); rpcErr == nil {
		t.Fatal("tampered archive accepted")
	}
	// Archive mode is restricted.
	if info, err := os.Lstat(tampered); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		t.Fatalf("node backup archive permissions too open: %v %v", info, err)
	}
}

func TestNodeBackupRejectsTraversalAndUnlistedPaths(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("evil")
	if err := tw.WriteHeader(&tar.Header{Name: "etc/h2mp/instances/../../evil", Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	sum := sha256.Sum256(body)
	manifest := []nodebackup.FileEntry{{Path: "etc/h2mp/instances/../../evil", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Mode: "0600"}}
	if _, _, err := extractNodeBackupTar(buf.Bytes(), manifest); err == nil {
		t.Fatal("path traversal payload accepted")
	}
	// Unlisted absolute path.
	sum2 := sha256.Sum256([]byte("x"))
	if validNodeBackupPath("/etc/h2mp/agent.json") || validNodeBackupPath("etc/passwd") || validNodeBackupPath("var/lib/h2mp/helper/x") {
		t.Fatal("unlisted node backup path accepted")
	}
	_ = sum2
	_ = time.Now()
}
