package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/ops"
)

type backupKeyCP interface {
	BackupKey(ctx context.Context, agentID, backupID string) (agentproto.BackupKeyResponse, error)
}

type updateArtifactCP interface {
	DownloadUpdate(ctx context.Context, agentID, updateID string) ([]byte, string, error)
}

func validHex64(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, ch := range v {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func (rt *Runtime) fetchBackupKey(ctx context.Context, backupID string) (string, executionOutcome) {
	provider, ok := rt.client.(backupKeyCP)
	if !ok {
		return "", failureOutcome(agentproto.ErrorClassPermanent, "remote_lifecycle_unavailable", "backup key retrieval unavailable in this mode")
	}
	resp, err := provider.BackupKey(ctx, rt.identity.AgentID, backupID)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Code == agentproto.ProblemNotFound {
			return "", failureOutcome(agentproto.ErrorClassPermanent, "backup_not_found", "backup key is not available")
		}
		if isTransientCPError(err) {
			return "", failureOutcome(agentproto.ErrorClassTransient, "backup_key_unavailable", "backup key temporarily unavailable")
		}
		return "", failureOutcome(agentproto.ErrorClassPermanent, "backup_key_denied", "backup key retrieval rejected")
	}
	if resp.BackupID != backupID || len(resp.KeyHex) != 64 {
		return "", failureOutcome(agentproto.ErrorClassPermanent, "backup_key_invalid", "backup key response invalid")
	}
	if _, err := hex.DecodeString(resp.KeyHex); err != nil {
		return "", failureOutcome(agentproto.ErrorClassPermanent, "backup_key_invalid", "backup key response invalid")
	}
	return resp.KeyHex, executionOutcome{}
}

func (rt *Runtime) executeNodeLifecycleTask(ctx context.Context, a agentproto.Assignment, canonical string) executionOutcome {
	switch a.Type {
	case ops.TaskNodeBackupCreate, ops.TaskNodeBackupVerify, ops.TaskNodeBackupRestore:
		var p ops.NodeBackupParams
		if err := agentproto.DecodeStrict([]byte(canonical), &p, 4); err != nil {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid node backup parameters")
		}
		keyHex, keyOut := rt.fetchBackupKey(ctx, p.BackupID)
		if !keyOut.success() {
			return keyOut
		}
		step := 0
		op := helper.OpNodeBackupCreate
		switch a.Type {
		case ops.TaskNodeBackupVerify:
			op = helper.OpNodeBackupVerify
		case ops.TaskNodeBackupRestore:
			op = helper.OpNodeBackupRestore
		}
		if op == helper.OpNodeBackupRestore {
			var out struct {
				BackupID           string `json:"backup_id"`
				Restored           bool   `json:"restored"`
				Files              int    `json:"files"`
				PreRestoreBackupID string `json:"pre_restore_backup_id"`
				ArchiveSHA256      string `json:"archive_sha256"`
				SizeBytes          int64  `json:"size_bytes"`
				PlaintextSHA256    string `json:"plaintext_sha256"`
			}
			oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, op, map[string]any{"backup_id": p.BackupID, "key_hex": keyHex}, &out)
			if !oc.success() {
				return oc
			}
			if out.BackupID != p.BackupID || !out.Restored || out.Files < 1 || !strings.HasPrefix(out.PreRestoreBackupID, "pre-restore-") || !validHex64(out.ArchiveSHA256) || !validHex64(out.PlaintextSHA256) {
				return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed node restore result")
			}
			payload, _ := json.Marshal(map[string]any{
				"backup_id": out.BackupID, "restored": true, "files": out.Files,
				"pre_restore_backup_id": out.PreRestoreBackupID, "archive_sha256": out.ArchiveSHA256,
				"size_bytes": out.SizeBytes, "plaintext_sha256": out.PlaintextSHA256,
			})
			return executionOutcome{Result: payload}
		}
		var out struct {
			BackupID        string `json:"backup_id"`
			Verified        bool   `json:"verified"`
			ArchiveSHA256   string `json:"archive_sha256"`
			SizeBytes       int64  `json:"size_bytes"`
			Files           int    `json:"files"`
			PlaintextSize   int64  `json:"plaintext_size"`
			PlaintextSHA256 string `json:"plaintext_sha256"`
			Idempotent      bool   `json:"idempotent"`
		}
		oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, op, map[string]any{"backup_id": p.BackupID, "key_hex": keyHex}, &out)
		if !oc.success() {
			return oc
		}
		if out.BackupID != p.BackupID || out.Files < 1 || !validHex64(out.ArchiveSHA256) || out.SizeBytes <= 0 {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed node backup result")
		}
		if a.Type == ops.TaskNodeBackupVerify && !out.Verified {
			return failureOutcome(agentproto.ErrorClassPermanent, "backup_verify_failed", "node backup verification failed")
		}
		payload, _ := json.Marshal(map[string]any{
			"backup_id": out.BackupID, "archive_sha256": out.ArchiveSHA256, "size_bytes": out.SizeBytes,
			"files": out.Files, "plaintext_size": out.PlaintextSize, "verified": true,
			"plaintext_sha256": out.PlaintextSHA256, "idempotent": out.Idempotent,
		})
		return executionOutcome{Result: payload}
	case ops.TaskNodeUpdateApply:
		var p ops.NodeUpdateApplyParams
		if err := agentproto.DecodeStrict([]byte(canonical), &p, 4); err != nil {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid node update parameters")
		}
		provider, ok := rt.client.(updateArtifactCP)
		if !ok {
			return failureOutcome(agentproto.ErrorClassPermanent, "remote_lifecycle_unavailable", "update artifact retrieval unavailable in this mode")
		}
		data, digest, err := provider.DownloadUpdate(ctx, rt.identity.AgentID, p.UpdateID)
		if err != nil {
			if isTransientCPError(err) {
				return failureOutcome(agentproto.ErrorClassTransient, "update_artifact_unavailable", "update artifact temporarily unavailable")
			}
			return failureOutcome(agentproto.ErrorClassPermanent, "update_artifact_denied", "update artifact retrieval rejected")
		}
		sum := sha256.Sum256(data)
		actual := hex.EncodeToString(sum[:])
		if len(data) == 0 || actual != p.BundleSHA256 || (digest != "" && digest != actual) {
			return failureOutcome(agentproto.ErrorClassPermanent, "update_digest_mismatch", "downloaded update digest mismatch")
		}
		updatesDir := filepath.Join(rt.cfg.StateDir, "updates")
		if err := os.MkdirAll(updatesDir, 0o700); err != nil {
			return failureOutcome(agentproto.ErrorClassPermanent, "update_stage_failed", "update staging directory unavailable")
		}
		if err := os.Chmod(updatesDir, 0o700); err != nil {
			return failureOutcome(agentproto.ErrorClassPermanent, "update_stage_failed", "update staging directory insecure")
		}
		archivePath := filepath.Join(updatesDir, p.UpdateID+".tar.gz")
		if err := writeFileAtomic(archivePath, data, 0o600); err != nil {
			return failureOutcome(agentproto.ErrorClassPermanent, "update_stage_failed", "update staging write failed")
		}
		step := 0
		var out struct {
			UpdateID            string `json:"update_id"`
			Applied             bool   `json:"applied"`
			Version             string `json:"version"`
			Commit              string `json:"commit"`
			Channel             string `json:"channel"`
			CoreInstalledSHA256 string `json:"core_installed_sha256"`
			ManifestSHA256      string `json:"manifest_sha256"`
			RestartRequired     bool   `json:"restart_required"`
		}
		oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, helper.OpNodeUpdateApply, map[string]any{
			"update_id": p.UpdateID, "bundle_sha256": p.BundleSHA256, "public_key_hex": p.PublicKeyHex,
		}, &out)
		if !oc.success() {
			return oc
		}
		if out.UpdateID != p.UpdateID || !out.Applied || out.Version != p.Version || out.Channel != "agent" || !validHex64(out.CoreInstalledSHA256) || !validHex64(out.ManifestSHA256) {
			return failureOutcome(agentproto.ErrorClassPermanent, "update_outcome_invalid", "signed update result failed target-side validation")
		}
		_ = os.Remove(archivePath)
		payload, _ := json.Marshal(map[string]any{
			"update_id": out.UpdateID, "version": out.Version, "commit": out.Commit, "applied": true,
			"channel": "agent", "core_installed_sha256": out.CoreInstalledSHA256,
			"manifest_sha256": out.ManifestSHA256, "restart_required": true,
		})
		return executionOutcome{Result: payload}
	default:
		return failureOutcome(agentproto.ErrorClassValidation, "unsupported_operation", "unsupported node lifecycle operation")
	}
}

func (rt *Runtime) activateUpdateAfterReport(a agentproto.Assignment) {
	if rt.helper == nil {
		return
	}
	callCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out struct {
		Activated bool `json:"activated"`
	}
	oc := callHelperTyped(callCtx, rt.helper, helperRequestID(a.TaskID, a.Attempt)+"-activate", helper.OpNodeUpdateActivate, map[string]any{}, &out)
	if !oc.success() || !out.Activated {
		rt.logger.Error("agent_update_activate_failed", "task_id", a.TaskID, "code", oc.ErrorCode)
	}
}
