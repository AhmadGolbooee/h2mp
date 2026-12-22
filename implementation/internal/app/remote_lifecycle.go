package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/release"
	"h2mp.local/h2mp/internal/store"
)

// RemoteBackupView is returned when a node-scoped backup task is queued.
type RemoteBackupView struct {
	Backup          domain.Backup `json:"backup"`
	OperationTaskID string        `json:"operation_task_id"`
}

// RemoteRestoreView is returned when a node-scoped restore task is queued.
type RemoteRestoreView struct {
	Restore         domain.RestoreOperation `json:"restore"`
	OperationTaskID string                  `json:"operation_task_id"`
}

// UpdateArtifactView is public signed bundle metadata (no secrets).
type UpdateArtifactView struct {
	ID             string `json:"id"`
	Version        string `json:"version"`
	Commit         string `json:"commit"`
	Channel        string `json:"channel"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	SHA256         string `json:"sha256"`
	SizeBytes      int64  `json:"size_bytes"`
	ManifestSHA256 string `json:"manifest_sha256"`
	PublicKeyHex   string `json:"public_key_hex"`
	Status         string `json:"status"`
	CreatedAt      string `json:"created_at"`
}

// UpdatePlanTargetView is one server in a coordinated update wave plan.
type UpdatePlanTargetView struct {
	ServerID        string `json:"server_id"`
	Wave            int    `json:"wave"`
	Status          string `json:"status"`
	TaskID          string `json:"task_id,omitempty"`
	ErrorCode       string `json:"error_code,omitempty"`
	ObservedVersion string `json:"observed_version,omitempty"`
	Result          string `json:"result,omitempty"`
}

// UpdatePlanView is a durable coordinated update plan and its wave state.
type UpdatePlanView struct {
	ID             string                 `json:"id"`
	ArtifactID     string                 `json:"artifact_id"`
	Version        string                 `json:"version"`
	Status         string                 `json:"status"`
	CurrentWave    int                    `json:"current_wave"`
	WavePolicy     string                 `json:"wave_policy"`
	HealthGateSecs int                    `json:"health_gate_seconds"`
	AbortReason    string                 `json:"abort_reason,omitempty"`
	Targets        []UpdatePlanTargetView `json:"targets"`
	CreatedAt      string                 `json:"created_at"`
	UpdatedAt      string                 `json:"updated_at"`
}

type updateArtifactRecord struct {
	Version        string `json:"version"`
	Commit         string `json:"commit"`
	Channel        string `json:"channel"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	SHA256         string `json:"sha256"`
	SizeBytes      int64  `json:"size_bytes"`
	ManifestSHA256 string `json:"manifest_sha256"`
	PublicKeyHex   string `json:"public_key_hex"`
	StorageName    string `json:"storage_name"`
	CreatedBy      string `json:"created_by,omitempty"`
	CreatedAt      string `json:"created_at"`
}

type updatePlanState struct {
	ArtifactID     string                 `json:"artifact_id"`
	Version        string                 `json:"version"`
	BundleSHA256   string                 `json:"bundle_sha256"`
	PublicKeyHex   string                 `json:"public_key_hex"`
	Status         string                 `json:"status"`
	CurrentWave    int                    `json:"current_wave"`
	WavePolicy     string                 `json:"wave_policy"`
	HealthGateSecs int                    `json:"health_gate_seconds"`
	WaveStartedAt  time.Time              `json:"wave_started_at"`
	AbortReason    string                 `json:"abort_reason,omitempty"`
	Targets        []UpdatePlanTargetView `json:"targets"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

// UpdatePlanInput selects an uploaded signed Agent artifact and wave options.
type UpdatePlanInput struct {
	ArtifactID     string   `json:"artifact_id"`
	CanaryPercent  int      `json:"canary_percent,omitempty"`
	ServerIDs      []string `json:"server_ids,omitempty"`
	HealthGateSecs int      `json:"health_gate_seconds,omitempty"`
}

func (s *Service) updateRoot() string {
	if strings.TrimSpace(s.cfg.UpdateDir) != "" {
		return filepath.Clean(s.cfg.UpdateDir)
	}
	return filepath.Join(os.TempDir(), "h2mp-updates")
}

func (s *Service) remoteBackupKeyAAD(tenantID, backupID domain.ID) []byte {
	return SecretAAD(tenantID, backupID, "remote_backup_key")
}

func (s *Service) CreateNodeBackup(ctx context.Context, principal *Principal, serverID domain.ID) (RemoteBackupView, error) {
	var view RemoteBackupView
	if err := s.Authorize(ctx, principal, "backup:create"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	server, err := s.store.Servers().Get(ctx, scope, serverID)
	if err != nil {
		return view, err
	}
	if server.Kind != domain.ServerKindRemote || server.Status == domain.ServerRevoked || server.RevokedAt != nil || server.DecommissionedAt != nil {
		return view, domain.ConflictError("node backup requires an active remote server")
	}
	if _, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, serverID); err != nil {
		return view, domain.ConflictError("remote server has no enrolled Agent")
	}
	keyRaw, err := generateRandomKeyHex()
	if err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "backup key generation failed")
	}
	keyBytes, _ := hex.DecodeString(keyRaw)
	keyFingerprint := sha256.Sum256(keyBytes)
	id, err := s.nextID()
	if err != nil {
		return view, err
	}
	now := s.now()
	schemaVersion, err := s.store.SchemaVersion(ctx)
	if err != nil {
		return view, err
	}
	expires := now.AddDate(0, 0, s.backupRetentionDays(ctx, principal.TenantID))
	ciphertext, err := s.EncryptSecret([]byte(keyRaw), s.remoteBackupKeyAAD(scope.TenantID, id))
	if err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "backup key protection failed")
	}
	actorID := ""
	if principal.ActorID() != nil {
		actorID = *principal.ActorID()
	}
	backupRow := domain.Backup{
		ID: id, TenantID: scope.TenantID, Scope: "server", ServerID: &serverID, Status: "creating",
		Storage: "local_agent", Location: string(id) + ".h2mpnb", Encryption: "aes-256-gcm",
		KeyFingerprint: hex.EncodeToString(keyFingerprint[:]), ManifestSHA256: "", SizeBytes: 0,
		SchemaVersion: schemaVersion, PlatformVersion: s.version, CreatedBy: &actorID,
		CreatedAt: now, ExpiresAt: &expires,
	}
	keyPayload, _ := json.Marshal(map[string]any{"ciphertext": base64.StdEncoding.EncodeToString(ciphertext)})
	task, err := func() (domain.OperationTask, error) {
		var created domain.OperationTask
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			if err := tx.Backups().CreateBackup(ctx, scope, backupRow); err != nil {
				return err
			}
			keyRecord := domain.RemoteLifecycleRecord{
				TenantID: scope.TenantID, Kind: "backup_key", ID: string(id), Status: "active",
				Payload: string(keyPayload), CreatedAt: now, UpdatedAt: now, Version: 1,
			}
			if err := tx.RemoteLifecycle().Create(ctx, scope, keyRecord); err != nil {
				return err
			}
			params, _ := json.Marshal(map[string]any{"backup_id": string(id)})
			idem := "node-backup:" + string(id)
			task, err := s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
				Type: ops.TaskNodeBackupCreate, TargetType: "server", TargetID: string(serverID), ServerID: &serverID,
				Parameters: string(params), IdempotencyKey: &idem, CreatedBy: principalAdministratorID(principal),
				Actor: ops.Actor{Type: principal.ActorType, ID: principal.ActorID()},
			})
			if err != nil {
				return err
			}
			created = task
			_, err = s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "backup.remote_requested", ResourceType: "backup", ResourceID: stringPtr(string(id)),
				Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"server_id": string(serverID), "task_id": string(task.ID), "scope": "server"}),
			})
			return err
		})
		return created, err
	}()
	if err != nil {
		return view, err
	}
	view.Backup = backupRow
	view.OperationTaskID = string(task.ID)
	return view, nil
}

func generateRandomKeyHex() (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	return hex.EncodeToString(key), nil
}

func (s *Service) ListNodeBackups(ctx context.Context, principal *Principal, serverID domain.ID, limit int) ([]domain.Backup, error) {
	if err := s.Authorize(ctx, principal, "backup:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Servers().Get(ctx, scope, serverID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	items, err := s.store.Backups().ListBackups(ctx, scope, store.BackupFilter{Scope: "server", Limit: 200})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Backup, 0, len(items))
	for _, b := range items {
		if b.ServerID != nil && *b.ServerID == serverID && b.Status != "deleted" {
			out = append(out, b)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *Service) CreateNodeRestore(ctx context.Context, principal *Principal, backupID domain.ID, confirmation string) (RemoteRestoreView, error) {
	var view RemoteRestoreView
	if err := s.Authorize(ctx, principal, "backup:restore"); err != nil {
		return view, err
	}
	if strings.TrimSpace(confirmation) != "RESTORE "+string(backupID) {
		return view, domain.ValidationError("confirmation", "type RESTORE <backup-id> to confirm remote restore")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	b, err := s.store.Backups().GetBackup(ctx, scope, backupID)
	if err != nil {
		return view, err
	}
	if b.Scope != "server" || b.ServerID == nil {
		return view, domain.ConflictError("backup is not a remote node backup")
	}
	if b.Status != "completed" && b.Status != "verified" {
		return view, domain.ConflictError("backup is not completed/verified")
	}
	serverID := *b.ServerID
	server, err := s.store.Servers().Get(ctx, scope, serverID)
	if err != nil {
		return view, err
	}
	if server.Kind != domain.ServerKindRemote || server.Status == domain.ServerRevoked || server.RevokedAt != nil || server.DecommissionedAt != nil {
		return view, domain.ConflictError("target server is not active")
	}
	if _, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, serverID); err != nil {
		return view, domain.ConflictError("target server has no enrolled Agent")
	}
	restoreID, err := s.nextID()
	if err != nil {
		return view, err
	}
	now := s.now()
	restore := domain.RestoreOperation{
		ID: restoreID, TenantID: scope.TenantID, BackupID: backupID, TargetServerID: serverID,
		Status: "validating", Plan: metadataJSON(map[string]any{
			"backup_id": string(backupID), "target_server_id": string(serverID),
			"verification": "target-side helper restore result required", "scope": "server",
		}), Result: "{}", StartedAt: &now,
	}
	if actor := principal.ActorID(); actor != nil {
		restore.PerformedBy = actor
	}
	task, err := func() (domain.OperationTask, error) {
		var created domain.OperationTask
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			if err := tx.Backups().CreateRestoreOperation(ctx, scope, restore); err != nil {
				return err
			}
			params, _ := json.Marshal(map[string]any{"backup_id": string(backupID), "restore_id": string(restoreID)})
			idem := "node-restore:" + string(restoreID)
			task, err := s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
				Type: ops.TaskNodeBackupRestore, TargetType: "server", TargetID: string(serverID), ServerID: &serverID,
				Parameters: string(params), IdempotencyKey: &idem, CreatedBy: principalAdministratorID(principal),
				Actor: ops.Actor{Type: principal.ActorType, ID: principal.ActorID()},
			})
			if err != nil {
				return err
			}
			restore.OperationTaskID = &task.ID
			if err := tx.Backups().UpdateRestoreOperation(ctx, scope, restore); err != nil {
				return err
			}
			created = task
			_, err = s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "backup.remote_restore_requested", ResourceType: "restore_operation", ResourceID: stringPtr(string(restoreID)),
				Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"backup_id": string(backupID), "server_id": string(serverID), "task_id": string(task.ID)}),
			})
			return err
		})
		return created, err
	}()
	if err != nil {
		return view, err
	}
	view.Restore = restore
	view.OperationTaskID = string(task.ID)
	return view, nil
}

// BackupKeyForAgent returns the node backup key only to the owning Agent over mTLS.
func (s *Service) BackupKeyForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, backupID domain.ID) (agentproto.BackupKeyResponse, error) {
	var out agentproto.BackupKeyResponse
	b, err := s.store.Backups().GetBackup(ctx, scope, backupID)
	if err != nil {
		return out, domain.NotFoundError("backup not found")
	}
	if b.Scope != "server" || b.ServerID == nil || *b.ServerID != identity.ServerID {
		return out, domain.NotFoundError("backup not found")
	}
	if b.Status != "creating" && b.Status != "completed" && b.Status != "verified" {
		return out, domain.ConflictError("backup is not available")
	}
	record, err := s.store.RemoteLifecycle().Get(ctx, scope, "backup_key", string(backupID))
	if err != nil {
		return out, domain.NotFoundError("backup key not found")
	}
	var payload struct {
		Ciphertext string `json:"ciphertext"`
	}
	if err := json.Unmarshal([]byte(record.Payload), &payload); err != nil || payload.Ciphertext == "" {
		return out, domain.NewError(domain.ProblemInternalError, "backup key record invalid")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(payload.Ciphertext)
	if err != nil {
		return out, domain.NewError(domain.ProblemInternalError, "backup key record invalid")
	}
	plain, err := s.DecryptSecret(ciphertext, s.remoteBackupKeyAAD(scope.TenantID, backupID))
	if err != nil || len(plain) != 64 {
		return out, domain.NewError(domain.ProblemInternalError, "backup key unavailable")
	}
	if _, err := hex.DecodeString(string(plain)); err != nil {
		return out, domain.NewError(domain.ProblemInternalError, "backup key invalid")
	}
	out = agentproto.BackupKeyResponse{BackupID: string(backupID), KeyHex: string(plain)}
	return out, nil
}

// UploadUpdateBundle verifies a signed Agent-only release archive before
// storing it for mTLS distribution. The CP never trusts the archive on upload.
func (s *Service) UploadUpdateBundle(ctx context.Context, principal *Principal, publicKeyHex string, archive []byte) (UpdateArtifactView, error) {
	var view UpdateArtifactView
	if err := s.Authorize(ctx, principal, "update:apply"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	if len(archive) == 0 || len(archive) > 64*1024*1024 {
		return view, domain.ValidationError("archive", "bundle archive size is invalid")
	}
	publicKeyHex = strings.ToLower(strings.TrimSpace(publicKeyHex))
	if len(publicKeyHex) != 64 {
		return view, domain.ValidationError("public_key_hex", "must be 64 lowercase hex characters")
	}
	for _, ch := range publicKeyHex {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return view, domain.ValidationError("public_key_hex", "must be 64 lowercase hex characters")
		}
	}
	root := s.updateRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "update storage unavailable")
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return view, domain.NewError(domain.ProblemInternalError, "update storage is unsafe")
	}
	id, err := s.nextID()
	if err != nil {
		return view, err
	}
	tmpArchive := filepath.Join(root, ".verify-"+string(id)+".tar.gz")
	tmpPub := filepath.Join(root, ".verify-"+string(id)+".pub")
	defer os.Remove(tmpPub)
	defer os.Remove(tmpArchive)
	if err := writePrivateFile(tmpArchive, archive); err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "update archive staging failed")
	}
	if err := writePrivateFile(tmpPub, []byte(publicKeyHex+"\n")); err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "update verification key staging failed")
	}
	verified, _, cleanup, err := release.VerifyBundleArchive(tmpArchive, tmpPub)
	if err != nil {
		return view, domain.ValidationError("archive", "signed Agent bundle verification failed")
	}
	defer cleanup()
	m := verified.Manifest
	if err := validateAgentUpdateManifest(m); err != nil {
		return view, domain.ValidationError("archive", "%s", err.Error())
	}
	storageName := string(id) + ".tar.gz"
	finalPath := filepath.Join(root, storageName)
	if err := os.Rename(tmpArchive, finalPath); err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "update archive store failed")
	}
	_ = os.Chmod(finalPath, 0o600)
	sum := sha256.Sum256(archive)
	recPayload := updateArtifactRecord{
		Version: m.Version, Commit: m.Commit, Channel: m.Channel, OS: m.OS, Arch: m.Arch,
		SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(archive)), ManifestSHA256: verified.ManifestHash,
		PublicKeyHex: publicKeyHex, StorageName: storageName, CreatedBy: actorIDString(principal), CreatedAt: s.now().Format(time.RFC3339Nano),
	}
	payloadRaw, _ := json.Marshal(recPayload)
	now := s.now()
	record := domain.RemoteLifecycleRecord{
		TenantID: scope.TenantID, Kind: "update_artifact", ID: string(id), Status: "verified",
		Payload: string(payloadRaw), CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := s.store.RemoteLifecycle().Create(ctx, scope, record); err != nil {
		_ = os.Remove(finalPath)
		return view, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "update.artifact_uploaded", ResourceType: "update_artifact", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{
			"version": m.Version, "channel": m.Channel, "sha256": recPayload.SHA256, "size_bytes": len(archive), "manifest_sha256": verified.ManifestHash,
		}),
	})
	return updateArtifactViewFromRecord(record, recPayload), nil
}

func validateAgentUpdateManifest(m release.BundleManifest) error {
	if m.Channel != release.ChannelAgent || m.OS != "linux" || m.Arch != "amd64" {
		return errors.New("update bundle must be a signed Agent-only linux/amd64 bundle")
	}
	pin := core.Pinned()
	if m.CoreVersion != pin.Version || m.CoreCommit != pin.Commit || m.CoreSHA256 != pin.SHA256 || m.CoreSize != pin.Size {
		return errors.New("update bundle Core pin mismatch")
	}
	return release.ValidateBundleArtifacts(m)
}

func writePrivateFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Chmod(0o600); err != nil && os.PathSeparator != '\\' {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

func actorIDString(principal *Principal) string {
	if principal == nil || principal.ActorID() == nil {
		return ""
	}
	return *principal.ActorID()
}

func updateArtifactViewFromRecord(record domain.RemoteLifecycleRecord, a updateArtifactRecord) UpdateArtifactView {
	return UpdateArtifactView{
		ID: record.ID, Version: a.Version, Commit: a.Commit, Channel: a.Channel, OS: a.OS, Arch: a.Arch,
		SHA256: a.SHA256, SizeBytes: a.SizeBytes, ManifestSHA256: a.ManifestSHA256,
		PublicKeyHex: a.PublicKeyHex, Status: record.Status, CreatedAt: a.CreatedAt,
	}
}

func decodeUpdateArtifact(record domain.RemoteLifecycleRecord) (updateArtifactRecord, error) {
	var a updateArtifactRecord
	if err := json.Unmarshal([]byte(record.Payload), &a); err != nil || a.Version == "" || a.SHA256 == "" || a.StorageName == "" {
		return a, errors.New("update artifact metadata invalid")
	}
	return a, nil
}

func (s *Service) ListUpdateArtifacts(ctx context.Context, principal *Principal, limit int) ([]UpdateArtifactView, error) {
	if err := s.Authorize(ctx, principal, "update:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	records, err := s.store.RemoteLifecycle().List(ctx, scope, "update_artifact", limit)
	if err != nil {
		return nil, err
	}
	out := make([]UpdateArtifactView, 0, len(records))
	for _, r := range records {
		if a, err := decodeUpdateArtifact(r); err == nil {
			out = append(out, updateArtifactViewFromRecord(r, a))
		}
	}
	return out, nil
}

// UpdateArtifactForAgent delivers a stored signed artifact over mTLS.
func (s *Service) UpdateArtifactForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, updateID domain.ID) ([]byte, string, error) {
	record, err := s.store.RemoteLifecycle().Get(ctx, scope, "update_artifact", string(updateID))
	if err != nil {
		return nil, "", domain.NotFoundError("update artifact not found")
	}
	a, err := decodeUpdateArtifact(record)
	if err != nil {
		return nil, "", domain.NewError(domain.ProblemInternalError, "update artifact metadata invalid")
	}
	path := filepath.Join(s.updateRoot(), filepath.Base(a.StorageName))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != a.SizeBytes {
		return nil, "", domain.NewError(agentproto.ProblemArtifactUnavailable, "update artifact unavailable")
	}
	data, err := os.ReadFile(path)
	if err != nil || int64(len(data)) != a.SizeBytes {
		return nil, "", domain.NewError(agentproto.ProblemArtifactUnavailable, "update artifact unavailable")
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if actual != a.SHA256 {
		return nil, "", domain.NewError(agentproto.ProblemArtifactUnavailable, "update artifact integrity check failed")
	}
	return data, actual, nil
}

func (s *Service) CreateUpdatePlan(ctx context.Context, principal *Principal, input UpdatePlanInput) (UpdatePlanView, error) {
	var view UpdatePlanView
	if err := s.Authorize(ctx, principal, "update:apply"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	artifactRecord, err := s.store.RemoteLifecycle().Get(ctx, scope, "update_artifact", strings.TrimSpace(input.ArtifactID))
	if err != nil {
		return view, err
	}
	artifact, err := decodeUpdateArtifact(artifactRecord)
	if err != nil {
		return view, domain.ConflictError("update artifact metadata invalid")
	}
	servers, err := s.store.Servers().List(ctx, scope, 1000)
	if err != nil {
		return view, err
	}
	var selected []domain.Server
	if len(input.ServerIDs) > 0 {
		byID := map[domain.ID]domain.Server{}
		for _, srv := range servers {
			byID[srv.ID] = srv
		}
		seen := map[domain.ID]bool{}
		for _, raw := range input.ServerIDs {
			id, parseErr := domain.ParseID(strings.TrimSpace(raw))
			if parseErr != nil || seen[id] {
				return view, domain.ValidationError("server_ids", "invalid or duplicate server id")
			}
			seen[id] = true
			srv, ok := byID[id]
			if !ok {
				return view, domain.NotFoundError("server not found")
			}
			selected = append(selected, srv)
		}
	} else {
		for _, srv := range servers {
			if srv.Kind == domain.ServerKindRemote && srv.Status != domain.ServerRevoked && srv.RevokedAt == nil && srv.DecommissionedAt == nil {
				if _, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, srv.ID); err == nil {
					selected = append(selected, srv)
				}
			}
		}
	}
	if len(selected) == 0 {
		return view, domain.ConflictError("no active enrolled remote servers selected")
	}
	for _, srv := range selected {
		if srv.Kind != domain.ServerKindRemote || srv.Status == domain.ServerRevoked || srv.RevokedAt != nil || srv.DecommissionedAt != nil {
			return view, domain.ConflictError("update plan contains inactive or local server")
		}
		if _, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, srv.ID); err != nil {
			return view, domain.ConflictError("update plan contains server without enrolled Agent")
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].ID < selected[j].ID })
	canaryPercent := input.CanaryPercent
	if canaryPercent <= 0 {
		canaryPercent = 10
	}
	if canaryPercent > 100 {
		return view, domain.ValidationError("canary_percent", "must be between 1 and 100")
	}
	healthGate := input.HealthGateSecs
	if healthGate <= 0 {
		healthGate = 300
	}
	if healthGate < 10 || healthGate > 3600 {
		return view, domain.ValidationError("health_gate_seconds", "must be between 10 and 3600")
	}
	targets := make([]UpdatePlanTargetView, 0, len(selected))
	if len(selected) == 1 {
		targets = append(targets, UpdatePlanTargetView{ServerID: string(selected[0].ID), Wave: 1, Status: "pending"})
	} else {
		// Documented policy: canary (first server) -> percentage -> rest.
		targets = append(targets, UpdatePlanTargetView{ServerID: string(selected[0].ID), Wave: 1, Status: "pending"})
		remaining := selected[1:]
		pctCount := int(math.Ceil(float64(len(remaining)) * float64(canaryPercent) / 100.0))
		if pctCount < 1 {
			pctCount = 1
		}
		if pctCount >= len(remaining) {
			pctCount = len(remaining) - 1
		}
		if pctCount > 0 {
			for _, srv := range remaining[:pctCount] {
				targets = append(targets, UpdatePlanTargetView{ServerID: string(srv.ID), Wave: 2, Status: "pending"})
			}
		}
		for _, srv := range remaining[pctCount:] {
			targets = append(targets, UpdatePlanTargetView{ServerID: string(srv.ID), Wave: 3, Status: "pending"})
		}
	}
	planID, err := s.nextID()
	if err != nil {
		return view, err
	}
	now := s.now()
	state := updatePlanState{
		ArtifactID: artifactRecord.ID, Version: artifact.Version, BundleSHA256: artifact.SHA256,
		PublicKeyHex: artifact.PublicKeyHex, Status: "pending", CurrentWave: 1,
		WavePolicy: "canary -> percentage -> rest", HealthGateSecs: healthGate,
		WaveStartedAt: now, Targets: targets, CreatedAt: now, UpdatedAt: now,
	}
	payloadRaw, _ := json.Marshal(state)
	record := domain.RemoteLifecycleRecord{
		TenantID: scope.TenantID, Kind: "update_plan", ID: string(planID), Status: "pending",
		Payload: string(payloadRaw), CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.RemoteLifecycle().Create(ctx, scope, record); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "update.plan_created", ResourceType: "update_plan", ResourceID: stringPtr(string(planID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{
				"artifact_id": artifactRecord.ID, "version": artifact.Version, "targets": len(targets),
				"wave_policy": state.WavePolicy, "canary_percent": canaryPercent, "health_gate_seconds": healthGate,
			}),
		})
		return err
	}); err != nil {
		return view, err
	}
	if err := s.AdvanceUpdatePlan(ctx, scope, planID, ops.Actor{Type: principal.ActorType, ID: principal.ActorID()}); err != nil {
		return view, err
	}
	return s.GetUpdatePlan(ctx, principal, planID)
}

func updatePlanViewFromState(id string, state updatePlanState) UpdatePlanView {
	return UpdatePlanView{
		ID: id, ArtifactID: state.ArtifactID, Version: state.Version, Status: state.Status,
		CurrentWave: state.CurrentWave, WavePolicy: state.WavePolicy, HealthGateSecs: state.HealthGateSecs,
		AbortReason: state.AbortReason, Targets: append([]UpdatePlanTargetView(nil), state.Targets...),
		CreatedAt: state.CreatedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: state.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

func (s *Service) GetUpdatePlan(ctx context.Context, principal *Principal, planID domain.ID) (UpdatePlanView, error) {
	var view UpdatePlanView
	if err := s.Authorize(ctx, principal, "update:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	record, err := s.store.RemoteLifecycle().Get(ctx, scope, "update_plan", string(planID))
	if err != nil {
		return view, err
	}
	var state updatePlanState
	if err := json.Unmarshal([]byte(record.Payload), &state); err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "update plan state invalid")
	}
	return updatePlanViewFromState(record.ID, state), nil
}

func (s *Service) ListUpdatePlans(ctx context.Context, principal *Principal, limit int) ([]UpdatePlanView, error) {
	if err := s.Authorize(ctx, principal, "update:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	records, err := s.store.RemoteLifecycle().List(ctx, scope, "update_plan", limit)
	if err != nil {
		return nil, err
	}
	out := make([]UpdatePlanView, 0, len(records))
	for _, r := range records {
		var state updatePlanState
		if json.Unmarshal([]byte(r.Payload), &state) == nil {
			out = append(out, updatePlanViewFromState(r.ID, state))
		}
	}
	return out, nil
}

// AbortUpdatePlan halts future waves and cancels safely cancelable queued tasks.
func (s *Service) AbortUpdatePlan(ctx context.Context, principal *Principal, planID domain.ID, reason string) (UpdatePlanView, error) {
	var view UpdatePlanView
	if err := s.Authorize(ctx, principal, "update:apply"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "operator_abort"
	}
	if len(reason) > 128 || strings.ContainsAny(reason, "\x00\r\n") {
		return view, domain.ValidationError("reason", "invalid reason")
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		record, getErr := tx.RemoteLifecycle().Get(ctx, scope, "update_plan", string(planID))
		if getErr != nil {
			return getErr
		}
		var state updatePlanState
		if err := json.Unmarshal([]byte(record.Payload), &state); err != nil {
			return domain.NewError(domain.ProblemInternalError, "update plan state invalid")
		}
		if state.Status == "completed" || state.Status == "failed" || state.Status == "aborted" {
			return domain.ConflictError("update plan is already terminal")
		}
		now := s.now()
		for i := range state.Targets {
			if state.Targets[i].TaskID == "" {
				continue
			}
			taskID, parseErr := domain.ParseID(state.Targets[i].TaskID)
			if parseErr != nil {
				continue
			}
			task, getErr := tx.Tasks().Get(ctx, scope, taskID)
			if getErr != nil {
				continue
			}
			if task.Status == domain.TaskQueued || task.Status == domain.TaskLeased || task.Status == domain.TaskDispatched {
				code := "aborted"
				msg := "update plan aborted by operator"
				if _, finishErr := tx.Tasks().Finish(ctx, scope, task.ID, domain.TaskCancelled, nil, &code, &msg); finishErr == nil {
					state.Targets[i].Status = "cancelled"
					state.Targets[i].ErrorCode = code
				}
			}
		}
		state.Status = "aborted"
		state.AbortReason = reason
		state.UpdatedAt = now
		payloadRaw, _ := json.Marshal(state)
		record.Payload = string(payloadRaw)
		record.Status = state.Status
		record.UpdatedAt = now
		if err := tx.RemoteLifecycle().Update(ctx, scope, record); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "update.plan_aborted", ResourceType: "update_plan", ResourceID: stringPtr(string(planID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"reason": reason}),
		})
		return err
	})
	if err != nil {
		return view, err
	}
	return s.GetUpdatePlan(ctx, principal, planID)
}

// AdvanceUpdatePlan reconciles wave state and dispatches the next wave only
// after every target in the current wave reports success and its heartbeat
// reports the target Agent version.
func (s *Service) AdvanceUpdatePlan(ctx context.Context, scope domain.TenantScope, planID domain.ID, actor ops.Actor) error {
	return s.store.WithTx(ctx, func(tx store.Store) error {
		return s.advanceUpdatePlanTx(ctx, tx, scope, planID, actor)
	})
}

func (s *Service) advanceUpdatePlanTx(ctx context.Context, tx store.Store, scope domain.TenantScope, planID domain.ID, actor ops.Actor) error {
	record, err := tx.RemoteLifecycle().Get(ctx, scope, "update_plan", string(planID))
	if err != nil {
		return err
	}
	var state updatePlanState
	if err := json.Unmarshal([]byte(record.Payload), &state); err != nil {
		return domain.NewError(domain.ProblemInternalError, "update plan state invalid")
	}
	if state.Status == "completed" || state.Status == "failed" || state.Status == "aborted" {
		return nil
	}
	now := s.now()
	changed := false
	advancedWave := false
	if state.WaveStartedAt.IsZero() {
		state.WaveStartedAt = now
		changed = true
	}
	// Refresh target statuses from durable tasks.
	for i := range state.Targets {
		t := &state.Targets[i]
		if t.TaskID == "" {
			continue
		}
		taskID, parseErr := domain.ParseID(t.TaskID)
		if parseErr != nil {
			continue
		}
		task, getErr := tx.Tasks().Get(ctx, scope, taskID)
		if getErr != nil {
			continue
		}
		oldStatus := t.Status
		switch task.Status {
		case domain.TaskSucceeded:
			t.Status = "succeeded"
		case domain.TaskFailed, domain.TaskCancelled, domain.TaskRolledBack, domain.TaskFailedRollback:
			t.Status = "failed"
			if task.ErrorCode != nil {
				t.ErrorCode = *task.ErrorCode
			}
		case domain.TaskRunning:
			t.Status = "running"
		default:
			t.Status = "queued"
		}
		if task.Result != nil {
			t.Result = *task.Result
		}
		if t.Status != oldStatus {
			changed = true
		}
	}
	// Halt immediately if any current-wave target failed.
	currentWave := state.CurrentWave
	var current []*UpdatePlanTargetView
	for i := range state.Targets {
		if state.Targets[i].Wave == currentWave {
			current = append(current, &state.Targets[i])
		}
	}
	for _, t := range current {
		if t.Status == "failed" {
			state.Status = "failed"
			state.UpdatedAt = now
			payloadRaw, _ := json.Marshal(state)
			record.Payload, record.Status, record.UpdatedAt = string(payloadRaw), state.Status, now
			if err := tx.RemoteLifecycle().Update(ctx, scope, record); err != nil {
				return err
			}
			_, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: actor.Type, ActorID: actor.ID,
				Action: "update.plan_failed", ResourceType: "update_plan", ResourceID: stringPtr(string(planID)),
				Outcome: domain.AuditFailure, Metadata: metadataJSON(map[string]any{"wave": currentWave, "reason": "wave_target_failed"}),
			})
			return err
		}
	}
	// Enqueue missing tasks for current wave.
	allSucceeded := len(current) > 0
	for _, t := range current {
		if t.TaskID == "" {
			allSucceeded = false
			serverID, parseErr := domain.ParseID(t.ServerID)
			if parseErr != nil {
				return domain.ValidationError("plan", "invalid target server id")
			}
			params, _ := json.Marshal(map[string]any{
				"update_id": state.ArtifactID, "plan_id": string(planID), "version": state.Version,
				"bundle_sha256": state.BundleSHA256, "public_key_hex": state.PublicKeyHex,
			})
			idem := "update:" + string(planID) + ":" + string(serverID)
			task, enqErr := s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
				Type: ops.TaskNodeUpdateApply, TargetType: "server", TargetID: string(serverID), ServerID: &serverID,
				Parameters: string(params), IdempotencyKey: &idem, Actor: actor,
			})
			if enqErr != nil {
				return enqErr
			}
			t.TaskID = string(task.ID)
			t.Status = "queued"
			changed = true
			if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: actor.Type, ActorID: actor.ID,
				Action: "update.task_enqueued", ResourceType: "operation_task", ResourceID: stringPtr(string(task.ID)),
				Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"plan_id": string(planID), "server_id": string(serverID), "wave": currentWave}),
			}); err != nil {
				return err
			}
		} else if t.Status != "succeeded" {
			allSucceeded = false
		}
	}
	if len(current) > 0 && allSucceeded {
		// Target-side outcome verification: each server's Agent heartbeat must
		// report the target version. Task success alone is not sufficient.
		healthy := true
		for _, t := range current {
			serverID, parseErr := domain.ParseID(t.ServerID)
			if parseErr != nil {
				healthy = false
				break
			}
			agent, getErr := tx.LocalAgents().GetAgentByServerID(ctx, scope, serverID)
			if getErr != nil {
				healthy = false
				continue
			}
			if agent.AgentVersion != state.Version {
				healthy = false
				continue
			}
			if t.ObservedVersion != agent.AgentVersion {
				t.ObservedVersion = agent.AgentVersion
				changed = true
			}
		}
		if !healthy {
			if now.Sub(state.WaveStartedAt) >= time.Duration(state.HealthGateSecs)*time.Second {
				state.Status = "failed"
				state.AbortReason = "health_gate_failed"
				state.UpdatedAt = now
				payloadRaw, _ := json.Marshal(state)
				record.Payload, record.Status, record.UpdatedAt = string(payloadRaw), state.Status, now
				if err := tx.RemoteLifecycle().Update(ctx, scope, record); err != nil {
					return err
				}
				_, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: actor.Type, ActorID: actor.ID,
					Action: "update.plan_failed", ResourceType: "update_plan", ResourceID: stringPtr(string(planID)),
					Outcome: domain.AuditFailure, Metadata: metadataJSON(map[string]any{"wave": currentWave, "reason": "health_gate_failed"}),
				})
				return err
			}
			if changed {
				state.UpdatedAt = now
				payloadRaw, _ := json.Marshal(state)
				record.Payload, record.Status, record.UpdatedAt = string(payloadRaw), "running", now
				return tx.RemoteLifecycle().Update(ctx, scope, record)
			}
			return nil
		}
		// Advance to next non-empty wave.
		nextWave := 0
		for _, t := range state.Targets {
			if t.Wave > currentWave && (nextWave == 0 || t.Wave < nextWave) {
				nextWave = t.Wave
			}
		}
		if nextWave == 0 {
			state.Status = "completed"
			state.UpdatedAt = now
			payloadRaw, _ := json.Marshal(state)
			record.Payload, record.Status, record.UpdatedAt = string(payloadRaw), state.Status, now
			if err := tx.RemoteLifecycle().Update(ctx, scope, record); err != nil {
				return err
			}
			_, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: actor.Type, ActorID: actor.ID,
				Action: "update.plan_completed", ResourceType: "update_plan", ResourceID: stringPtr(string(planID)),
				Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"version": state.Version, "targets": len(state.Targets)}),
			})
			return err
		}
		state.CurrentWave = nextWave
		state.WaveStartedAt = now
		state.Status = "running"
		changed = true
		advancedWave = true
	}
	if state.Status == "pending" {
		state.Status = "running"
		changed = true
	}
	if !changed {
		return nil
	}
	state.UpdatedAt = now
	payloadRaw, _ := json.Marshal(state)
	record.Payload = string(payloadRaw)
	record.Status = state.Status
	record.UpdatedAt = now
	if err := tx.RemoteLifecycle().Update(ctx, scope, record); err != nil {
		return err
	}
	if advancedWave {
		return s.advanceUpdatePlanTx(ctx, tx, scope, planID, actor)
	}
	return nil
}

// RunRemoteLifecycleTick advances durable update plans after restarts or
// elapsed health-gate windows. Bounded per invocation.
func (s *Service) RunRemoteLifecycleTick(ctx context.Context, worker string) (int, error) {
	_ = worker
	tenants, err := s.store.Tenants().List(ctx)
	if err != nil {
		return 0, err
	}
	advanced := 0
	for _, tenant := range tenants {
		if tenant.Status != domain.TenantActive {
			continue
		}
		scope, err := domain.NewTenantScope(tenant.ID)
		if err != nil {
			continue
		}
		records, err := s.store.RemoteLifecycle().List(ctx, scope, "update_plan", 50)
		if err != nil {
			continue
		}
		for _, r := range records {
			if r.Status == "completed" || r.Status == "failed" || r.Status == "aborted" {
				continue
			}
			planID, parseErr := domain.ParseID(r.ID)
			if parseErr != nil {
				continue
			}
			actor := ops.Actor{Type: domain.ActorSystem}
			if err := s.AdvanceUpdatePlan(ctx, scope, planID, actor); err == nil {
				advanced++
			}
		}
	}
	return advanced, nil
}

func (s *Service) onRemoteLifecycleTask(ctx context.Context, tx store.Store, scope domain.TenantScope, task domain.OperationTask) error {
	now := s.now()
	ok := task.Status == domain.TaskSucceeded
	switch task.Type {
	case ops.TaskNodeBackupCreate:
		params, err := ops.ParseNodeBackupParams(task.Parameters)
		if err != nil {
			return err
		}
		backupID, parseErr := domain.ParseID(params.BackupID)
		if parseErr != nil {
			return parseErr
		}
		b, getErr := tx.Backups().GetBackup(ctx, scope, backupID)
		if getErr != nil {
			return getErr
		}
		if ok {
			var res struct {
				ArchiveSHA256 string `json:"archive_sha256"`
				SizeBytes     int64  `json:"size_bytes"`
			}
			if task.Result != nil {
				_ = json.Unmarshal([]byte(*task.Result), &res)
			}
			if len(res.ArchiveSHA256) != 64 || res.SizeBytes <= 0 {
				b.Status = "failed"
				reason := "target result did not verify archive"
				b.FailureReason = &reason
			} else {
				b.Status = "completed"
				b.ManifestSHA256 = res.ArchiveSHA256
				b.SizeBytes = res.SizeBytes
				b.FailureReason = nil
				b.VerifiedAt = &now
			}
		} else {
			b.Status = "failed"
			reason := "remote node backup failed"
			if task.ErrorCode != nil && *task.ErrorCode != "" {
				reason = *task.ErrorCode
			}
			b.FailureReason = &reason
		}
		if err := tx.Backups().UpdateBackup(ctx, scope, b); err != nil {
			return err
		}
		action, outcome := "backup.remote_completed", domain.AuditSuccess
		if b.Status == "failed" {
			action, outcome = "backup.remote_failed", domain.AuditFailure
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("operations"),
			Action: action, ResourceType: "backup", ResourceID: stringPtr(string(backupID)),
			Outcome: outcome, Metadata: metadataJSON(map[string]any{"task_id": string(task.ID), "size_bytes": b.SizeBytes}),
		})
		return err
	case ops.TaskNodeBackupVerify:
		return nil
	case ops.TaskNodeBackupRestore:
		params, err := ops.ParseNodeBackupParams(task.Parameters)
		if err != nil {
			return err
		}
		restoreID, parseErr := domain.ParseID(params.RestoreID)
		if parseErr != nil {
			return parseErr
		}
		op, getErr := tx.Backups().GetRestoreOperation(ctx, scope, restoreID)
		if getErr != nil {
			return getErr
		}
		if ok {
			var res map[string]any
			if task.Result != nil {
				_ = json.Unmarshal([]byte(*task.Result), &res)
			}
			if restored, _ := res["restored"].(bool); !restored {
				op.Status = "failed"
				op.Result = metadataJSON(map[string]any{"error": "target did not confirm restore", "integrity_ok": false})
			} else {
				op.Status = "succeeded"
				op.Result = metadataJSON(map[string]any{
					"restored": true, "files": res["files"], "pre_restore_backup_id": res["pre_restore_backup_id"],
					"archive_sha256": res["archive_sha256"], "plaintext_sha256": res["plaintext_sha256"],
					"live_cutover": true, "verified_target_side": true,
				})
			}
		} else {
			op.Status = "failed"
			reason := "remote node restore failed"
			if task.ErrorCode != nil && *task.ErrorCode != "" {
				reason = *task.ErrorCode
			}
			op.Result = metadataJSON(map[string]any{"error": reason, "integrity_ok": false})
		}
		op.CompletedAt = &now
		if err := tx.Backups().UpdateRestoreOperation(ctx, scope, op); err != nil {
			return err
		}
		action, outcome := "backup.remote_restore_completed", domain.AuditSuccess
		if op.Status != "succeeded" {
			action, outcome = "backup.remote_restore_failed", domain.AuditFailure
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("operations"),
			Action: action, ResourceType: "restore_operation", ResourceID: stringPtr(string(restoreID)),
			Outcome: outcome, Metadata: metadataJSON(map[string]any{"task_id": string(task.ID), "backup_id": params.BackupID}),
		})
		return err
	case ops.TaskNodeUpdateApply:
		params, err := ops.ParseNodeUpdateApplyParams(task.Parameters)
		if err != nil {
			return err
		}
		if params.PlanID == "" {
			return nil
		}
		planID, parseErr := domain.ParseID(params.PlanID)
		if parseErr != nil {
			return parseErr
		}
		actor := ops.Actor{Type: domain.ActorSystem}
		return s.advanceUpdatePlanTx(ctx, tx, scope, planID, actor)
	}
	return nil
}
