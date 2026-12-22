package helper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func validUpdateID(id string) bool {
	return nodeBackupIDPattern.MatchString(id) || (len(id) == 36 && strings.Count(id, "-") == 4)
}

func (s *Server) nodeUpdateApply(ctx context.Context, params nodeUpdateParams) (any, *RPCError) {
	if ctx.Err() != nil {
		return nil, rpcErr(CodeTimeout, "request canceled")
	}
	if !validUpdateID(params.UpdateID) {
		return nil, rpcErr(CodeInvalidParams, "invalid update id")
	}
	if len(params.BundleSHA256) != 64 || len(params.PublicKeyHex) != 64 {
		return nil, rpcErr(CodeInvalidParams, "invalid update verification parameters")
	}
	for _, text := range []string{params.BundleSHA256, params.PublicKeyHex} {
		for _, ch := range text {
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				return nil, rpcErr(CodeInvalidParams, "invalid update verification parameters")
			}
		}
	}
	if s.cfg.UpdateApplier == nil {
		return nil, rpcErr(CodeUnavailable, "update applier unavailable")
	}
	archivePath := filepath.Join(s.cfg.AgentStateDir, "updates", params.UpdateID+".tar.gz")
	info, err := os.Lstat(archivePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > 64*1024*1024 {
		return nil, rpcErr(CodeInvalidParams, "staged update archive is missing or invalid")
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "staged update archive unreadable")
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, io.LimitReader(f, 64*1024*1024+1))
	_ = f.Close()
	if copyErr != nil || hex.EncodeToString(h.Sum(nil)) != params.BundleSHA256 {
		return nil, rpcErr(CodeDigestMismatch, "staged update archive digest mismatch")
	}
	if err := os.MkdirAll(s.cfg.StateDir, 0o700); err != nil {
		return nil, rpcErr(CodeOperationFailed, "helper state directory unavailable")
	}
	pubFile, err := os.CreateTemp(s.cfg.StateDir, "update-pub-*")
	if err != nil {
		return nil, rpcErr(CodeOperationFailed, "update verification key staging failed")
	}
	pubPath := pubFile.Name()
	defer os.Remove(pubPath)
	_ = pubFile.Chmod(0o600)
	if _, err := pubFile.WriteString(params.PublicKeyHex + "\n"); err != nil {
		_ = pubFile.Close()
		return nil, rpcErr(CodeOperationFailed, "update verification key staging failed")
	}
	if err := pubFile.Close(); err != nil {
		return nil, rpcErr(CodeOperationFailed, "update verification key staging failed")
	}
	result, err := s.cfg.UpdateApplier(ctx, params.UpdateID, archivePath, pubPath)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, rpcErr(CodeTimeout, "update apply timed out")
		}
		return nil, rpcErr(CodeOperationFailed, "signed Agent update apply failed")
	}
	if result == nil {
		result = map[string]any{}
	}
	result["update_id"] = params.UpdateID
	result["applied"] = true
	return result, nil
}

func (s *Server) nodeUpdateActivate() (any, *RPCError) {
	if err := Systemctl("restart", "h2mp-agent.service"); err != nil {
		return nil, rpcErr(CodeOperationFailed, "Agent service activation failed")
	}
	return map[string]any{"activated": true, "unit": "h2mp-agent.service"}, nil
}
