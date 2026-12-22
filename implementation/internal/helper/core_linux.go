//go:build linux

package helper

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
)

func prepareCoreRootDirs(rootDir string, coreGID *int) error {
	if coreGID == nil {
		return nil
	}
	// The config root stays root-owned and traversable for unprivileged
	// service configs (agent.json is 0600 owned by h2mp-agent); only the
	// instances subdirectory is group-owned by hysteria for Core reads.
	if err := os.Chmod(rootDir, 0o751); err != nil {
		return err
	}
	if err := os.Chown(rootDir, 0, 0); err != nil {
		return err
	}
	instances := filepath.Join(rootDir, "instances")
	if _, err := os.Lstat(instances); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(instances, 0o750); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	info, err := os.Lstat(instances)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("helper: instances directory is not safe")
	}
	if err := os.Chmod(instances, 0o750); err != nil {
		return err
	}
	return os.Chown(instances, -1, *coreGID)
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	remaining := l.limit - l.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = l.buf.Write(p[:remaining])
		} else {
			_, _ = l.buf.Write(p)
		}
	}
	return len(p), nil
}

func runFixedCoreVersion(ctx context.Context, binary string, timeout time.Duration) (string, *RPCError) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binary, "version")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HYSTERIA_DISABLE_UPDATE_CHECK=1"}
	out := &limitedBuffer{limit: 64 * 1024}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return "", rpcErr(CodeTimeout, "core version check timed out")
		}
		return "", rpcErr(CodeOperationFailed, "core version check failed")
	}
	return out.buf.String(), nil
}

func (s *Server) verifyCoreBinary(ctx context.Context) (any, *RPCError) {
	pin := core.Pinned()
	digest, size, err := core.VerifyBinary(s.cfg.CoreBinaryPath, pin.SHA256, pin.Size)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, rpcErr(CodeNotFound, "core binary is not installed")
		}
		if strings.Contains(err.Error(), "digest mismatch") || strings.Contains(err.Error(), "size mismatch") {
			return nil, rpcErr(CodeDigestMismatch, "core binary does not match pinned artifact")
		}
		return nil, rpcErr(CodeOperationFailed, "core binary verification failed")
	}
	output, rpcError := runFixedCoreVersion(ctx, s.cfg.CoreBinaryPath, s.cfg.CommandTimeout)
	if rpcError != nil {
		return nil, rpcError
	}
	info, err := core.ParseVersionOutput(output)
	if err != nil || core.ValidateVersionInfo(info, pin) != nil {
		return nil, rpcErr(CodeOperationFailed, "core binary version mismatch")
	}
	return map[string]any{
		"sha256": digest, "size": size, "version": info.Version, "commit": info.CommitHash,
		"platform": info.Platform, "arch": info.Architecture, "toolchain": info.Toolchain,
		"build_type": info.BuildType, "pinned": true,
	}, nil
}

// InstallCore verifies the pinned official binary and atomically installs it
// to targetPath (the CLI always passes the fixed path /usr/local/lib/h2mp/hysteria).
// VerifyCoreBinary verifies an installed pinned Core binary (hash, size and
// version/commit) without modifying it.
func VerifyCoreBinary(path string) (core.BinaryIdentity, error) {
	var out core.BinaryIdentity
	if path == "" {
		path = core.FixedBinaryPath
	}
	pin := core.Pinned()
	digest, size, err := core.VerifyBinary(path, pin.SHA256, pin.Size)
	if err != nil {
		return out, err
	}
	output, rpcError := runFixedCoreVersion(context.Background(), path, 15*time.Second)
	if rpcError != nil {
		return out, errors.New("helper: core version check failed")
	}
	info, err := core.ParseVersionOutput(output)
	if err != nil || core.ValidateVersionInfo(info, pin) != nil {
		return out, errors.New("helper: core version/commit mismatch")
	}
	return core.BinaryIdentity{Path: path, SHA256: digest, Size: size, Version: info}, nil
}

func InstallCore(binaryPath, targetPath string) (core.BinaryIdentity, error) {
	var out core.BinaryIdentity
	if targetPath == "" {
		targetPath = core.FixedBinaryPath
	}
	if !filepath.IsAbs(targetPath) || filepath.Clean(targetPath) != targetPath || filepath.Base(targetPath) != "hysteria" || strings.ContainsRune(targetPath, 0) {
		return out, errors.New("helper: invalid core target path")
	}
	pin := core.Pinned()
	sourceInfo, err := os.Lstat(binaryPath)
	if err != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Mode()&os.ModeSymlink != 0 {
		return out, errors.New("helper: core source binary is not a regular file")
	}
	if sourceInfo.Size() != pin.Size {
		return out, errors.New("helper: core source binary size mismatch")
	}
	f, err := os.Open(binaryPath)
	if err != nil {
		return out, errors.New("helper: open core source binary")
	}
	data, err := io.ReadAll(io.LimitReader(f, pin.Size+1))
	_ = f.Close()
	if err != nil || int64(len(data)) != pin.Size {
		return out, errors.New("helper: read core source binary")
	}
	if core.SHA256Hex(data) != pin.SHA256 {
		return out, errors.New("helper: core source binary digest mismatch")
	}
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return out, errors.New("helper: create core binary directory")
	}
	if err := os.Chmod(targetDir, 0o755); err != nil {
		return out, errors.New("helper: chmod core binary directory")
	}
	if existing, err := os.Lstat(targetPath); err == nil {
		if !existing.Mode().IsRegular() || existing.Mode()&os.ModeSymlink != 0 {
			return out, errors.New("helper: existing core target is not a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return out, errors.New("helper: stat core target")
	}
	tmp, err := os.CreateTemp(targetDir, ".core-binary-*")
	if err != nil {
		return out, errors.New("helper: create core temp file")
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return out, errors.New("helper: write core temp file")
	}
	if err := tmp.Chmod(0o755); err != nil {
		cleanup()
		return out, errors.New("helper: chmod core temp file")
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return out, errors.New("helper: sync core temp file")
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return out, errors.New("helper: close core temp file")
	}
	output, rpcError := runFixedCoreVersion(context.Background(), tmpName, 15*time.Second)
	if rpcError != nil {
		_ = os.Remove(tmpName)
		return out, errors.New("helper: core binary version check failed")
	}
	info, err := core.ParseVersionOutput(output)
	if err != nil || core.ValidateVersionInfo(info, pin) != nil {
		_ = os.Remove(tmpName)
		return out, errors.New("helper: core binary version/commit mismatch")
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return out, errors.New("helper: install core binary failed")
	}
	digest, size, err := core.VerifyBinary(targetPath, pin.SHA256, pin.Size)
	if err != nil {
		return out, err
	}
	out = core.BinaryIdentity{
		Path: targetPath, SHA256: digest, Size: size, Version: info,
	}
	return out, nil
}
