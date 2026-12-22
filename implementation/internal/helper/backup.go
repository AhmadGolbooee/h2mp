package helper

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/nodebackup"
)

const (
	maxNodeBackupFiles = 512
	maxNodeBackupBytes = 32 << 20
)

var nodeBackupIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{7,63}$`)
var nodeBackupComponent = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$`)

func (s *Server) nodeBackupArchivePath(backupID string) string {
	return filepath.Join(s.cfg.StateDir, "backups", backupID+".h2mpnb")
}

func validNodeBackupPath(p string) bool {
	if p == "etc/h2mp/agent.json" || p == "etc/h2mp/agent-cp-ca.pem" || p == "etc/h2mp-authd/authd.json" {
		return true
	}
	prefix := ""
	switch {
	case strings.HasPrefix(p, "etc/h2mp/instances/"):
		prefix = "etc/h2mp/instances/"
	case strings.HasPrefix(p, "var/lib/h2mp-authd/"):
		prefix = "var/lib/h2mp-authd/"
	default:
		return false
	}
	rest := strings.TrimPrefix(p, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if !nodeBackupComponent.MatchString(part) || part == ".." || part == "." {
			return false
		}
	}
	return true
}

func (s *Server) nodeBackupFiles() (map[string][]byte, map[string]os.FileMode, error) {
	files := map[string][]byte{}
	modes := map[string]os.FileMode{}
	total := int64(0)
	add := func(archivePath, diskPath string) error {
		info, err := os.Lstat(diskPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("node backup path is not a regular non-symlink file")
		}
		if info.Size() > maxNodeBackupBytes || len(files) >= maxNodeBackupFiles {
			return errors.New("node backup exceeds safely bounded file/size limits")
		}
		total += info.Size()
		if total > maxNodeBackupBytes {
			return errors.New("node backup exceeds safely bounded file/size limits")
		}
		data, err := os.ReadFile(diskPath)
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if runtime.GOOS == "windows" {
			mode = 0o600
		}
		switch mode {
		case 0o600, 0o640, 0o644, 0o750, 0o755:
		default:
			return errors.New("node backup encountered an unsupported file mode")
		}
		files[archivePath] = data
		modes[archivePath] = mode
		return nil
	}
	for _, item := range []struct{ archive, disk string }{
		{"etc/h2mp/agent.json", filepath.Join(s.cfg.RootDir, "agent.json")},
		{"etc/h2mp/agent-cp-ca.pem", filepath.Join(s.cfg.RootDir, "agent-cp-ca.pem")},
		{"etc/h2mp-authd/authd.json", filepath.Join(s.cfg.AuthdRoot, "authd.json")},
	} {
		if err := add(item.archive, item.disk); err != nil {
			return nil, nil, err
		}
	}
	walk := func(base, archiveBase, diskBase string) error {
		return filepath.WalkDir(diskBase, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
			if path == diskBase {
				return nil
			}
			rel, err := filepath.Rel(diskBase, path)
			if err != nil {
				return err
			}
			archivePath := archiveBase + filepath.ToSlash(rel)
			if !validNodeBackupPath(archivePath) {
				return errors.New("node backup encountered an unsafe path")
			}
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("node backup encountered a symlink")
			}
			if info.IsDir() {
				return nil
			}
			return add(archivePath, path)
		})
	}
	if err := walk(s.cfg.RootDir, "etc/h2mp/instances/", filepath.Join(s.cfg.RootDir, "instances")); err != nil {
		return nil, nil, err
	}
	if err := walk(s.cfg.AuthdStateDir, "var/lib/h2mp-authd/", s.cfg.AuthdStateDir); err != nil {
		return nil, nil, err
	}
	if _, ok := files["etc/h2mp/agent.json"]; !ok {
		return nil, nil, errors.New("agent config is missing from node backup scope")
	}
	if _, ok := files["etc/h2mp-authd/authd.json"]; !ok {
		return nil, nil, errors.New("authd config is missing from node backup scope")
	}
	return files, modes, nil
}

func buildNodeBackupTar(files map[string][]byte, modes map[string]os.FileMode) ([]byte, []nodebackup.FileEntry, error) {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Header.ModTime = time.Unix(0, 0).UTC()
	tw := tar.NewWriter(gz)
	entries := make([]nodebackup.FileEntry, 0, len(paths))
	for _, p := range paths {
		data := files[p]
		mode := modes[p]
		if mode == 0 {
			mode = 0o600
		}
		if !validNodeBackupPath(p) || int64(len(data)) > maxNodeBackupBytes {
			return nil, nil, errors.New("node backup path/content invalid")
		}
		sum := sha256.Sum256(data)
		modeText := fmt.Sprintf("%04o", mode)
		entries = append(entries, nodebackup.FileEntry{Path: p, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Mode: modeText})
		if err := tw.WriteHeader(&tar.Header{Name: p, Typeflag: tar.TypeReg, Mode: int64(mode), Size: int64(len(data)), ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}); err != nil {
			return nil, nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), entries, nil
}

func extractNodeBackupTar(payload []byte, manifest []nodebackup.FileEntry) (map[string][]byte, map[string]os.FileMode, error) {
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, nil, errors.New("node backup payload is not valid gzip")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	modes := map[string]os.FileMode{}
	total := int64(0)
	count := 0
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, nil, errors.New("node backup payload is corrupt")
		}
		count++
		if count > maxNodeBackupFiles {
			return nil, nil, errors.New("node backup payload has too many files")
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return nil, nil, errors.New("node backup payload contains non-regular entry")
		}
		p := filepath.ToSlash(hdr.Name)
		if filepath.ToSlash(filepath.Clean(filepath.FromSlash(p))) != p || !validNodeBackupPath(p) || files[p] != nil {
			return nil, nil, errors.New("node backup payload contains unsafe or duplicate path")
		}
		if hdr.Size < 0 || hdr.Size > maxNodeBackupBytes {
			return nil, nil, errors.New("node backup payload file too large")
		}
		total += hdr.Size
		if total > maxNodeBackupBytes {
			return nil, nil, errors.New("node backup payload too large")
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size+1))
		if err != nil || int64(len(data)) != hdr.Size {
			return nil, nil, errors.New("node backup payload read failed")
		}
		mode := hdr.FileInfo().Mode().Perm()
		switch mode {
		case 0o600, 0o640, 0o644, 0o750, 0o755:
		default:
			return nil, nil, errors.New("node backup payload contains unsupported mode")
		}
		files[p] = data
		modes[p] = mode
	}
	if len(files) != len(manifest) {
		return nil, nil, errors.New("node backup payload does not match manifest")
	}
	for _, want := range manifest {
		data, ok := files[want.Path]
		if !ok {
			return nil, nil, errors.New("node backup payload missing manifest file")
		}
		sum := sha256.Sum256(data)
		if int64(len(data)) != want.Size || hex.EncodeToString(sum[:]) != want.SHA256 || fmt.Sprintf("%04o", modes[want.Path]) != want.Mode {
			return nil, nil, errors.New("node backup payload file fails manifest verification")
		}
	}
	return files, modes, nil
}

func (s *Server) nodeBackupDiskPath(archivePath string) (string, error) {
	switch archivePath {
	case "etc/h2mp/agent.json":
		return filepath.Join(s.cfg.RootDir, "agent.json"), nil
	case "etc/h2mp/agent-cp-ca.pem":
		return filepath.Join(s.cfg.RootDir, "agent-cp-ca.pem"), nil
	case "etc/h2mp-authd/authd.json":
		return filepath.Join(s.cfg.AuthdRoot, "authd.json"), nil
	}
	switch {
	case strings.HasPrefix(archivePath, "etc/h2mp/instances/"):
		return filepath.Join(s.cfg.RootDir, filepath.FromSlash(strings.TrimPrefix(archivePath, "etc/h2mp/"))), nil
	case strings.HasPrefix(archivePath, "var/lib/h2mp-authd/"):
		return filepath.Join(s.cfg.AuthdStateDir, filepath.FromSlash(strings.TrimPrefix(archivePath, "var/lib/h2mp-authd/"))), nil
	default:
		return "", errors.New("node backup path is outside allowlist")
	}
}

func ensureNoSymlinkParents(root, target string) error {
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("root directory is not safe")
	}
	rel, err := filepath.Rel(root, filepath.Dir(target))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("target escapes root")
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(cur, 0o750); err != nil {
				return err
			}
			if runtime.GOOS != "windows" {
				if uid, gid, _, _, statErr := StatOwner(filepath.Dir(cur)); statErr == nil {
					_ = os.Chown(cur, int(uid), int(gid))
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("target parent contains a non-directory or symlink")
		}
	}
	return nil
}

func (s *Server) writeNodeBackupFile(archivePath string, data []byte, mode os.FileMode) error {
	diskPath, err := s.nodeBackupDiskPath(archivePath)
	if err != nil {
		return err
	}
	root := s.cfg.RootDir
	if strings.HasPrefix(archivePath, "etc/h2mp-authd/") {
		root = s.cfg.AuthdRoot
	} else if strings.HasPrefix(archivePath, "var/lib/h2mp-authd/") {
		root = s.cfg.AuthdStateDir
	}
	if err := ensureNoSymlinkParents(root, diskPath); err != nil {
		return err
	}
	uid, gid := uint32(0), uint32(0)
	haveOwner := false
	if u, g, _, _, statErr := StatOwner(diskPath); statErr == nil {
		uid = u
		gid = g
		haveOwner = true
	} else if u, g, _, _, statErr := StatOwner(filepath.Dir(diskPath)); statErr == nil {
		uid = u
		gid = g
		haveOwner = true
	}
	dir := filepath.Dir(diskPath)
	tmp, err := os.CreateTemp(dir, ".tmp-node-restore-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if runtime.GOOS != "windows" {
		if haveOwner {
			if err := os.Chown(tmpName, int(uid), int(gid)); err != nil {
				_ = os.Remove(tmpName)
				return err
			}
		}
		if err := os.Chmod(tmpName, mode); err != nil {
			_ = os.Remove(tmpName)
			return err
		}
	}
	if err := os.Rename(tmpName, diskPath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Server) createNodeBackup(backupID, keyHex string) (map[string]any, *RPCError) {
	if !nodeBackupIDPattern.MatchString(backupID) {
		return nil, rpcErr(CodeInvalidParams, "invalid backup id")
	}
	key, err := nodebackup.ParseKeyHex(keyHex)
	if err != nil {
		return nil, rpcErr(CodeInvalidParams, "invalid backup key")
	}
	archivePath := s.nodeBackupArchivePath(backupID)
	if _, statErr := os.Lstat(archivePath); statErr == nil {
		plaintext, manifest, openErr := nodebackup.Open(archivePath, key)
		if openErr != nil || manifest.BackupID != backupID {
			return nil, rpcErr(CodeOperationFailed, "existing node backup does not match retry key")
		}
		if _, _, extractErr := extractNodeBackupTar(plaintext, manifest.Files); extractErr != nil {
			return nil, rpcErr(CodeOperationFailed, "existing node backup payload invalid")
		}
		_, hash, size, inspectErr := nodebackup.Inspect(archivePath)
		if inspectErr != nil {
			return nil, rpcErr(CodeOperationFailed, "existing node backup unreadable")
		}
		return map[string]any{"backup_id": backupID, "archive_sha256": hash, "size_bytes": size, "files": len(manifest.Files), "plaintext_size": manifest.PlaintextSize, "idempotent": true}, nil
	}
	files, modes, err := s.nodeBackupFiles()
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "node backup snapshot failed")
	}
	tarBytes, entries, err := buildNodeBackupTar(files, modes)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "node backup packaging failed")
	}
	manifest := nodebackup.Manifest{
		BackupID: backupID, CreatedAt: time.Now().UTC(), Scope: "server", PlatformVersion: Version(),
		Files: entries,
	}
	hash, size, sealed, err := nodebackup.Seal(archivePath, tarBytes, key, manifest)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "node backup encryption failed")
	}
	return map[string]any{
		"backup_id": backupID, "archive_sha256": hash, "size_bytes": size, "files": len(sealed.Files),
		"plaintext_size": sealed.PlaintextSize, "created_at": sealed.CreatedAt.UTC().Format(time.RFC3339Nano), "idempotent": false,
	}, nil
}

func (s *Server) verifyNodeBackup(backupID, keyHex string) (map[string]any, *RPCError) {
	if !nodeBackupIDPattern.MatchString(backupID) {
		return nil, rpcErr(CodeInvalidParams, "invalid backup id")
	}
	key, err := nodebackup.ParseKeyHex(keyHex)
	if err != nil {
		return nil, rpcErr(CodeInvalidParams, "invalid backup key")
	}
	archivePath := s.nodeBackupArchivePath(backupID)
	plaintext, manifest, err := nodebackup.Open(archivePath, key)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "node backup verification failed")
	}
	files, _, err := extractNodeBackupTar(plaintext, manifest.Files)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "node backup payload verification failed")
	}
	_, hash, size, err := nodebackup.Inspect(archivePath)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "node backup inspect failed")
	}
	return map[string]any{
		"backup_id": backupID, "verified": true, "archive_sha256": hash, "size_bytes": size,
		"files": len(files), "plaintext_sha256": manifest.PlaintextSHA256,
	}, nil
}

func (s *Server) restoreNodeBackup(backupID, keyHex string) (map[string]any, *RPCError) {
	if !nodeBackupIDPattern.MatchString(backupID) {
		return nil, rpcErr(CodeInvalidParams, "invalid backup id")
	}
	key, err := nodebackup.ParseKeyHex(keyHex)
	if err != nil {
		return nil, rpcErr(CodeInvalidParams, "invalid backup key")
	}
	archivePath := s.nodeBackupArchivePath(backupID)
	plaintext, manifest, err := nodebackup.Open(archivePath, key)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "backup archive failed verification")
	}
	newFiles, newModes, err := extractNodeBackupTar(plaintext, manifest.Files)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "backup payload failed validation")
	}
	// Durable pre-restore snapshot using a fresh id and the same ephemeral key.
	var random [4]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, rpcErr(CodeOperationFailed, "pre-restore snapshot id generation failed")
	}
	preID := "pre-restore-" + time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(random[:])
	ok, createErr := s.createNodeBackup(preID, keyHex)
	if createErr != nil {
		return nil, createErr
	}
	_ = ok
	// Capture old contents for in-memory rollback of applied files.
	oldFiles, oldModes, snapErr := s.nodeBackupFiles()
	if snapErr != nil {
		// Missing config files on a fresh node are acceptable; collect existing files only.
		oldFiles = map[string][]byte{}
		oldModes = map[string]os.FileMode{}
	}
	applied := make([]string, 0, len(newFiles))
	rollback := func() {
		for _, p := range applied {
			if old, exists := oldFiles[p]; exists {
				_ = s.writeNodeBackupFile(p, old, oldModes[p])
			} else {
				if diskPath, err := s.nodeBackupDiskPath(p); err == nil {
					_ = os.Remove(diskPath)
				}
			}
		}
	}
	paths := make([]string, 0, len(newFiles))
	for p := range newFiles {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := s.writeNodeBackupFile(p, newFiles[p], newModes[p]); err != nil {
			rollback()
			return nil, rpcErr(CodeOperationFailed, "node restore write failed; rolled back")
		}
		applied = append(applied, p)
	}
	_, hash, size, inspectErr := nodebackup.Inspect(archivePath)
	if inspectErr != nil {
		rollback()
		return nil, rpcErr(CodeOperationFailed, "node restore verification failed; rolled back")
	}
	return map[string]any{
		"backup_id": backupID, "restored": true, "files": len(applied),
		"pre_restore_backup_id": preID, "archive_sha256": hash, "size_bytes": size,
		"plaintext_sha256": manifest.PlaintextSHA256,
	}, nil
}

func (s *Server) nodeBackup(ctx context.Context, op string, params nodeBackupParams) (any, *RPCError) {
	if ctx.Err() != nil {
		return nil, rpcErr(CodeTimeout, "request canceled")
	}
	switch op {
	case OpNodeBackupCreate:
		return s.createNodeBackup(params.BackupID, params.KeyHex)
	case OpNodeBackupVerify:
		return s.verifyNodeBackup(params.BackupID, params.KeyHex)
	case OpNodeBackupRestore:
		return s.restoreNodeBackup(params.BackupID, params.KeyHex)
	default:
		return nil, rpcErr(CodeUnknownOp, "operation not allowed")
	}
}
