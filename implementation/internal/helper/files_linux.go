//go:build linux

package helper

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

var (
	configFilePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}\.(yaml|yml|json)$`)
	certFilePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}\.(crt|pem|key)$`)
)

func (s *Server) writeFile(ctx context.Context, op string, params writeParams) (any, *RPCError) {
	if ctx.Err() != nil {
		return nil, rpcErr(CodeTimeout, "request canceled")
	}
	if strings.ContainsRune(params.Path, 0) || strings.Contains(params.Path, "\\") || strings.HasPrefix(params.Path, "/") || strings.Contains(params.Path, "..") {
		return nil, rpcErr(CodeInvalidParams, "invalid path")
	}
	if len(params.Content) > s.cfg.MaxContent {
		return nil, rpcErr(CodeFrameTooLarge, "content exceeds limit")
	}
	if !validateSHA256Hex(params.SHA256) {
		return nil, rpcErr(CodeInvalidParams, "invalid content digest format")
	}
	digest := sha256.Sum256([]byte(params.Content))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(digest[:])), []byte(params.SHA256)) != 1 {
		return nil, rpcErr(CodeInvalidParams, "content digest does not match content")
	}
	parts := strings.Split(params.Path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, rpcErr(CodeInvalidParams, "path not in helper allowlist")
	}
	dir := parts[0]
	filename := parts[1]
	mode := uint32(0o640)
	switch op {
	case OpConfigWrite:
		if dir != "instances" || !configFilePattern.MatchString(filename) {
			return nil, rpcErr(CodeInvalidParams, "path not in helper allowlist")
		}
	case OpCertWrite:
		if dir != "certs" || !certFilePattern.MatchString(filename) {
			return nil, rpcErr(CodeInvalidParams, "path not in helper allowlist")
		}
		if strings.HasSuffix(filename, ".key") {
			mode = 0o600
		}
	default:
		return nil, rpcErr(CodeUnknownOp, "operation not allowed")
	}
	if err := safeAtomicWrite(s.cfg.RootDir, dir, filename, []byte(params.Content), mode, s.cfg.FileGID); err != nil {
		if rpcErr, ok := err.(*RPCError); ok {
			return nil, rpcErr
		}
		return nil, rpcErr(CodeOperationFailed, "file write failed")
	}
	return map[string]any{
		"written": params.Path, "bytes": len(params.Content), "sha256": params.SHA256,
		"mode": fmt.Sprintf("%04o", mode),
	}, nil
}

func safeAtomicWrite(rootDir, dir, filename string, data []byte, mode uint32, gid *int) error {
	rootFD, err := unix.Open(rootDir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open root directory: %w", err)
	}
	defer unix.Close(rootFD)
	dirFD, err := unix.Openat(rootFD, dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open target directory: %w", err)
	}
	defer unix.Close(dirFD)
	var stat unix.Stat_t
	if err := unix.Fstat(dirFD, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return fmt.Errorf("target directory is not a safe directory")
	}
	var existing unix.Stat_t
	if err := unix.Fstatat(dirFD, filename, &existing, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if existing.Mode&unix.S_IFMT != unix.S_IFREG {
			return rpcErr(CodeInvalidParams, "target is not a regular file")
		}
	} else if err != unix.ENOENT {
		return fmt.Errorf("stat target: %w", err)
	}
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		return fmt.Errorf("random temp name: %w", err)
	}
	tmpName := path.Join(dir, ".tmp-"+hex.EncodeToString(random))
	tmpFD, err := unix.Openat(dirFD, path.Base(tmpName), unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	cleanup := func() {
		_ = unix.Close(tmpFD)
		_ = unix.Unlinkat(dirFD, path.Base(tmpName), 0)
	}
	written := 0
	for written < len(data) {
		n, err := unix.Write(tmpFD, data[written:])
		if err != nil {
			cleanup()
			return fmt.Errorf("write temp file: %w", err)
		}
		if n <= 0 {
			cleanup()
			return fmt.Errorf("short temp write")
		}
		written += n
	}
	if err := unix.Fchmod(tmpFD, mode); err != nil {
		cleanup()
		return fmt.Errorf("set temp mode: %w", err)
	}
	if gid != nil {
		if err := unix.Fchown(tmpFD, -1, *gid); err != nil {
			cleanup()
			return fmt.Errorf("set temp group: %w", err)
		}
	}
	if err := unix.Fsync(tmpFD); err != nil {
		cleanup()
		return fmt.Errorf("fsync temp file: %w", err)
	}
	if err := unix.Close(tmpFD); err != nil {
		_ = unix.Unlinkat(dirFD, path.Base(tmpName), 0)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := unix.Renameat(dirFD, path.Base(tmpName), dirFD, filename); err != nil {
		_ = unix.Unlinkat(dirFD, path.Base(tmpName), 0)
		return fmt.Errorf("rename temp file: %w", err)
	}
	_ = unix.Fsync(dirFD)
	var final unix.Stat_t
	if err := unix.Fstatat(dirFD, filename, &final, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		_ = unix.Unlinkat(dirFD, filename, 0)
		return fmt.Errorf("verify target: %w", err)
	}
	if final.Mode&unix.S_IFMT != unix.S_IFREG || final.Mode&0o777 != mode {
		_ = unix.Unlinkat(dirFD, filename, 0)
		return fmt.Errorf("target mode/type verification failed")
	}
	if gid != nil && int(final.Gid) != *gid {
		_ = unix.Unlinkat(dirFD, filename, 0)
		return fmt.Errorf("target group verification failed")
	}
	return nil
}
