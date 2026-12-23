package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/backup"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type sqliteBackuper interface {
	BackupTo(ctx context.Context, destPath string) error
}

type databaseFileVerifier interface {
	VerifyDatabaseFile(ctx context.Context, path string) (int, error)
}

type BackupVerifyView struct {
	BackupID      string           `json:"backup_id"`
	Verified      bool             `json:"verified"`
	ArchiveHashOK bool             `json:"archive_hash_ok"`
	Decrypted     bool             `json:"decrypted"`
	IntegrityOK   bool             `json:"integrity_ok"`
	KeyMode       string           `json:"key_mode"`
	SchemaVersion int              `json:"schema_version"`
	SizeBytes     int64            `json:"size_bytes"`
	Message       string           `json:"message"`
	Manifest      *backup.Manifest `json:"manifest,omitempty"`
}

type BackupCreateInput struct {
	Scope       string
	RecoveryKey string
}

func (s *Service) backupRoot() string {
	if strings.TrimSpace(s.cfg.BackupDir) != "" {
		return filepath.Clean(s.cfg.BackupDir)
	}
	return filepath.Join(os.TempDir(), "h2mp-backups")
}

func (s *Service) restoreRoot() string {
	if strings.TrimSpace(s.cfg.RestoreDir) != "" {
		return filepath.Clean(s.cfg.RestoreDir)
	}
	return filepath.Join(os.TempDir(), "h2mp-restore-workspace")
}

func (s *Service) backupFilePath(b domain.Backup) (string, error) {
	name := filepath.Base(strings.TrimSpace(b.Location))
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return "", domain.NewError(domain.ProblemInternalError, "backup location is invalid")
	}
	return filepath.Join(s.backupRoot(), name), nil
}

func (s *Service) backupRetentionDays(ctx context.Context, tenantID domain.ID) int {
	tenant, err := s.store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return 30
	}
	return s.tenantSystemSettings(tenant).BackupRetentionDays
}

func (s *Service) createBackupInternal(ctx context.Context, tenantID domain.ID, actorType domain.AuditActorType, actorID *string, scope, recoveryKey string, automated bool) (domain.Backup, error) {
	var zero domain.Backup
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "control_plane"
	}
	if err := backup.ValidateManifestScope(scope); err != nil {
		return zero, domain.ConflictError(err.Error())
	}
	snapshotter, ok := s.store.(sqliteBackuper)
	if !ok {
		return zero, domain.ConflictError("M9 local backup supports the SQLite standalone control plane only; PostgreSQL backup is deferred")
	}
	now := s.now()
	id, err := s.nextID()
	if err != nil {
		return zero, err
	}
	var archiveKey []byte
	var keyMode string
	var salt []byte
	if automated {
		archiveKey, err = crypto.DeriveAutomatedBackupKey(s.master)
		if err != nil {
			return zero, domain.NewError(domain.ProblemInternalError, "automated backup key unavailable")
		}
		keyMode = "automated_master_key"
	} else {
		if len(recoveryKey) < 12 || len(recoveryKey) > 1024 {
			return zero, domain.ValidationError("recovery_key", "recovery key must be 12-1024 characters")
		}
		salt = make([]byte, crypto.BackupKDFParams.SaltLength)
		if _, err := rand.Read(salt); err != nil {
			return zero, domain.NewError(domain.ProblemInternalError, "backup salt generation failed")
		}
		archiveKey, err = crypto.DeriveBackupRecoveryKey(recoveryKey, salt)
		if err != nil {
			return zero, domain.ValidationError("recovery_key", "invalid recovery key")
		}
		keyMode = "recovery_key"
	}
	keyFingerprint := crypto.BackupKeyFingerprint(archiveKey)
	schemaVersion, err := s.store.SchemaVersion(ctx)
	if err != nil {
		return zero, err
	}
	expires := now.AddDate(0, 0, s.backupRetentionDays(ctx, tenantID))
	backupRow := domain.Backup{
		ID: id, TenantID: tenantID, Scope: scope, Status: "creating", Storage: "local_cp", Location: string(id) + ".h2mpbak",
		Encryption: "aes-256-gcm", KeyFingerprint: keyFingerprint, ManifestSHA256: "", SizeBytes: 0,
		SchemaVersion: schemaVersion, PlatformVersion: s.version, CreatedBy: actorID, CreatedAt: now, ExpiresAt: &expires,
	}
	scopeObj, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return zero, err
	}
	if err := s.store.Backups().CreateBackup(ctx, scopeObj, backupRow); err != nil {
		return zero, err
	}
	fail := func(reason string) (domain.Backup, error) {
		backupRow.Status = "failed"
		backupRow.FailureReason = &reason
		_ = s.store.Backups().UpdateBackup(ctx, scopeObj, backupRow)
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &tenantID, ActorType: actorType, ActorID: actorID,
			Action: "backup.failed", ResourceType: "backup", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditFailure, Metadata: metadataJSON(map[string]any{"scope": scope, "reason": reason}),
		})
		return domain.Backup{}, domain.NewError(domain.ProblemInternalError, "backup creation failed")
	}
	if err := os.MkdirAll(s.backupRoot(), 0o700); err != nil {
		return fail("backup directory unavailable")
	}
	tmp, err := os.CreateTemp(s.backupRoot(), ".snapshot-*")
	if err != nil {
		return fail("backup snapshot temp file unavailable")
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	if err := snapshotter.BackupTo(ctx, tmpPath); err != nil {
		return fail("control-plane snapshot failed")
	}
	plaintext, err := os.ReadFile(tmpPath)
	if err != nil {
		return fail("backup snapshot read failed")
	}
	defer func() {
		for i := range plaintext {
			plaintext[i] = 0
		}
	}()
	archivePath := filepath.Join(s.backupRoot(), string(id)+".h2mpbak")
	manifest := backup.Manifest{
		Version: 1, CreatedAt: now, Scope: scope, KeyMode: keyMode, PlaintextSize: int64(len(plaintext)),
		SchemaVersion: schemaVersion, PlatformVersion: s.version, Database: "sqlite",
	}
	if keyMode == "recovery_key" {
		manifest.KDF = "argon2id"
		manifest.SaltB64 = base64.RawStdEncoding.EncodeToString(salt)
		manifest.KDFParams = backup.FormatKDFParams(crypto.BackupKDFParams.MemoryKiB, crypto.BackupKDFParams.Iterations, crypto.BackupKDFParams.Parallelism, crypto.BackupKDFParams.KeyLength)
	} else {
		manifest.KDF = "master_hmac_sha256_v1"
	}
	hash, size, err := backup.Create(archivePath, plaintext, archiveKey, manifest)
	if err != nil {
		_ = os.Remove(archivePath)
		return fail("backup encryption failed")
	}
	backupRow.Status = "completed"
	backupRow.ManifestSHA256 = hash
	backupRow.SizeBytes = size
	backupRow.Location = filepath.Base(archivePath)
	if err := s.store.Backups().UpdateBackup(ctx, scopeObj, backupRow); err != nil {
		_ = os.Remove(archivePath)
		return zero, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &tenantID, ActorType: actorType, ActorID: actorID,
		Action: "backup.created", ResourceType: "backup", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{
			"scope": scope, "size_bytes": size, "schema_version": schemaVersion, "key_mode": keyMode,
			"key_fingerprint": keyFingerprint, "expires_at": expires.Format(time.RFC3339Nano), "automated": automated,
		}),
	})
	return backupRow, nil
}

func (s *Service) CreateBackup(ctx context.Context, principal *Principal, input BackupCreateInput) (domain.Backup, error) {
	if err := s.Authorize(ctx, principal, "backup:create"); err != nil {
		return domain.Backup{}, err
	}
	actor := ""
	if principal.ActorID() != nil {
		actor = *principal.ActorID()
	}
	return s.createBackupInternal(ctx, principal.TenantID, principal.ActorType, &actor, input.Scope, input.RecoveryKey, false)
}

func (s *Service) ListBackups(ctx context.Context, principal *Principal, status, scope string, limit int) ([]domain.Backup, error) {
	if err := s.Authorize(ctx, principal, "backup:read"); err != nil {
		return nil, err
	}
	scopeObj, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Backups().ListBackups(ctx, scopeObj, store.BackupFilter{Status: strings.TrimSpace(status), Scope: strings.TrimSpace(scope), Limit: limit})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.Backup{}
	}
	return items, nil
}

func (s *Service) GetBackup(ctx context.Context, principal *Principal, id domain.ID) (domain.Backup, error) {
	if err := s.Authorize(ctx, principal, "backup:read"); err != nil {
		return domain.Backup{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Backup{}, err
	}
	return s.store.Backups().GetBackup(ctx, scope, id)
}

func (s *Service) DeleteBackup(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "backup:delete"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		b, err := tx.Backups().GetBackup(ctx, scope, id)
		if err != nil {
			return err
		}
		if b.Status != "deleted" {
			path, err := s.backupFilePath(b)
			if err != nil {
				return err
			}
			if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
				return domain.NewError(domain.ProblemInternalError, "backup archive removal failed")
			}
			b.Status = "deleted"
			if err := tx.Backups().UpdateBackup(ctx, scope, b); err != nil {
				return err
			}
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "backup.deleted", ResourceType: "backup", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

func (s *Service) resolveArchiveKey(manifest backup.Manifest, recoveryKey string) ([]byte, error) {
	switch manifest.KeyMode {
	case "automated_master_key":
		return crypto.DeriveAutomatedBackupKey(s.master)
	case "recovery_key":
		if strings.TrimSpace(recoveryKey) == "" {
			return nil, domain.ValidationError("recovery_key", "recovery key is required for this backup")
		}
		salt, err := base64.RawStdEncoding.DecodeString(manifest.SaltB64)
		if err != nil || len(salt) == 0 {
			return nil, domain.NewError(domain.ProblemInternalError, "backup manifest salt invalid")
		}
		return crypto.DeriveBackupRecoveryKey(recoveryKey, salt)
	default:
		return nil, domain.NewError(domain.ProblemInternalError, "unsupported backup key mode")
	}
}

func (s *Service) VerifyBackup(ctx context.Context, principal *Principal, id domain.ID, recoveryKey string) (BackupVerifyView, error) {
	var view BackupVerifyView
	if err := s.Authorize(ctx, principal, "backup:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	b, err := s.store.Backups().GetBackup(ctx, scope, id)
	if err != nil {
		return view, err
	}
	view.BackupID = string(id)
	view.SizeBytes = b.SizeBytes
	if b.Status == "deleted" {
		return view, domain.NotFoundError("backup not found")
	}
	path, err := s.backupFilePath(b)
	if err != nil {
		return view, err
	}
	manifest, hash, size, err := backup.Inspect(path)
	if err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "backup archive is invalid")
	}
	view.Manifest = &manifest
	view.KeyMode = manifest.KeyMode
	view.SchemaVersion = manifest.SchemaVersion
	view.SizeBytes = size
	view.ArchiveHashOK = b.ManifestSHA256 != "" && hash == b.ManifestSHA256
	if !view.ArchiveHashOK {
		view.Message = "archive checksum does not match backup metadata"
		return view, nil
	}
	view.Verified = true
	view.Message = "archive manifest and checksum verified"
	if manifest.KeyMode == "automated_master_key" || strings.TrimSpace(recoveryKey) != "" {
		key, err := s.resolveArchiveKey(manifest, recoveryKey)
		if err != nil {
			return view, err
		}
		plaintext, _, err := backup.Decrypt(path, key)
		if err != nil {
			view.Verified = false
			view.Message = "backup decryption failed (wrong key or tampered archive)"
			return view, nil
		}
		view.Decrypted = true
		if verifier, ok := s.store.(databaseFileVerifier); ok {
			restoreID, err := s.nextID()
			if err == nil {
				tmpPath := filepath.Join(s.restoreRoot(), "verify-"+string(restoreID)+".db")
				if err := backup.WriteRestoredFile(tmpPath, plaintext); err == nil {
					schemaVersion, verifyErr := verifier.VerifyDatabaseFile(ctx, tmpPath)
					if verifyErr != nil {
						view.Verified = false
						view.Message = "decrypted backup failed SQLite integrity/schema verification"
					} else {
						view.IntegrityOK = true
						view.SchemaVersion = schemaVersion
					}
					_ = os.Remove(tmpPath)
				}
			}
		}
		if view.IntegrityOK {
			view.Message = "archive, key and SQLite integrity verified"
		}
	}
	now := s.now()
	if view.Verified {
		b.Status = "verified"
		b.VerifiedAt = &now
		_ = s.store.Backups().UpdateBackup(ctx, scope, b)
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "backup.verified", ResourceType: "backup", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"verified": view.Verified, "decrypted": view.Decrypted, "integrity_ok": view.IntegrityOK}),
	})
	return view, nil
}

type RestorePreviewView struct {
	BackupID      string           `json:"backup_id"`
	Scope         string           `json:"scope"`
	SchemaVersion int              `json:"schema_version"`
	CurrentSchema int              `json:"current_schema_version"`
	Compatible    bool             `json:"compatible"`
	RequiresKey   bool             `json:"requires_recovery_key"`
	KeyVerified   bool             `json:"key_verified"`
	ArchiveHashOK bool             `json:"archive_hash_ok"`
	SizeBytes     int64            `json:"size_bytes"`
	ExpiresAt     *time.Time       `json:"expires_at,omitempty"`
	Impact        string           `json:"impact"`
	Manifest      *backup.Manifest `json:"manifest,omitempty"`
}

func (s *Service) PreviewRestore(ctx context.Context, principal *Principal, id domain.ID, recoveryKey string) (RestorePreviewView, error) {
	var view RestorePreviewView
	if err := s.Authorize(ctx, principal, "backup:restore"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	b, err := s.store.Backups().GetBackup(ctx, scope, id)
	if err != nil {
		return view, err
	}
	path, err := s.backupFilePath(b)
	if err != nil {
		return view, err
	}
	manifest, hash, size, err := backup.Inspect(path)
	if err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "backup archive is invalid")
	}
	currentSchema, err := s.store.SchemaVersion(ctx)
	if err != nil {
		return view, err
	}
	view = RestorePreviewView{
		BackupID: string(id), Scope: manifest.Scope, SchemaVersion: manifest.SchemaVersion, CurrentSchema: currentSchema,
		Compatible: manifest.SchemaVersion <= currentSchema, RequiresKey: manifest.KeyMode == "recovery_key",
		ArchiveHashOK: b.ManifestSHA256 != "" && hash == b.ManifestSHA256, SizeBytes: size, ExpiresAt: b.ExpiresAt, Manifest: &manifest,
		Impact: "Restores the selected encrypted control-plane backup into an isolated server-managed restore workspace and verifies SQLite integrity/schema. It does not overwrite the live database in-process; live cutover/restart remains an operator/M11 DR procedure.",
	}
	if strings.TrimSpace(recoveryKey) != "" || manifest.KeyMode == "automated_master_key" {
		key, err := s.resolveArchiveKey(manifest, recoveryKey)
		if err != nil {
			return view, err
		}
		if _, _, err := backup.Decrypt(path, key); err != nil {
			view.KeyVerified = false
		} else {
			view.KeyVerified = true
		}
	}
	if !view.ArchiveHashOK {
		view.Impact = "Backup archive checksum is invalid; restore is blocked."
	}
	return view, nil
}

type RestoreResultView struct {
	RestoreID     string    `json:"restore_id"`
	BackupID      string    `json:"backup_id"`
	Status        string    `json:"status"`
	SchemaVersion int       `json:"schema_version"`
	IntegrityOK   bool      `json:"integrity_ok"`
	WorkspaceFile string    `json:"workspace_file,omitempty"`
	LiveCutover   bool      `json:"live_cutover"`
	Note          string    `json:"note"`
	CompletedAt   time.Time `json:"completed_at"`
}

func (s *Service) RestoreBackup(ctx context.Context, principal *Principal, id domain.ID, recoveryKey, confirmation string) (RestoreResultView, error) {
	var result RestoreResultView
	if err := s.Authorize(ctx, principal, "backup:restore"); err != nil {
		return result, err
	}
	if strings.TrimSpace(confirmation) != "RESTORE "+string(id) {
		return result, domain.ValidationError("confirmation", "type RESTORE <backup-id> to confirm restore")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	b, err := s.store.Backups().GetBackup(ctx, scope, id)
	if err != nil {
		return result, err
	}
	path, err := s.backupFilePath(b)
	if err != nil {
		return result, err
	}
	manifest, hash, _, err := backup.Inspect(path)
	if err != nil {
		return result, domain.NewError(domain.ProblemInternalError, "backup archive is invalid")
	}
	if b.ManifestSHA256 == "" || hash != b.ManifestSHA256 {
		return result, domain.ConflictError("backup archive checksum mismatch")
	}
	currentSchema, err := s.store.SchemaVersion(ctx)
	if err != nil {
		return result, err
	}
	if manifest.SchemaVersion > currentSchema {
		return result, domain.ConflictError("backup schema is newer than the current control plane schema")
	}
	key, err := s.resolveArchiveKey(manifest, recoveryKey)
	if err != nil {
		return result, err
	}
	restoreID, err := s.nextID()
	if err != nil {
		return result, err
	}
	now := s.now()
	restore := domain.RestoreOperation{
		ID: restoreID, TenantID: principal.TenantID, BackupID: id, TargetServerID: "", Status: "validating",
		Plan:   metadataJSON(map[string]any{"backup_id": string(id), "schema_version": manifest.SchemaVersion, "current_schema": currentSchema}),
		Result: "{}", StartedAt: &now,
	}
	if actor := principal.ActorID(); actor != nil {
		restore.PerformedBy = actor
	}
	// target_server_id is NOT NULL in the existing schema; use the backup's
	// origin (server/instance) when present, otherwise the local server identity.
	if b.ServerID != nil {
		restore.TargetServerID = *b.ServerID
	} else if local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
		restore.TargetServerID = local.ServerID
	} else {
		return result, domain.ConflictError("local server identity is not established")
	}
	if err := s.store.Backups().CreateRestoreOperation(ctx, scope, restore); err != nil {
		return result, err
	}
	failRestore := func(reason string) (RestoreResultView, error) {
		restore.Status = "failed"
		restore.Result = metadataJSON(map[string]any{"error": reason, "integrity_ok": false})
		completed := s.now()
		restore.CompletedAt = &completed
		_ = s.store.Backups().UpdateRestoreOperation(ctx, scope, restore)
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "backup.restore.failed", ResourceType: "restore_operation", ResourceID: stringPtr(string(restoreID)),
			Outcome: domain.AuditFailure, Metadata: metadataJSON(map[string]any{"backup_id": string(id), "reason": reason}),
		})
		return RestoreResultView{RestoreID: string(restoreID), BackupID: string(id), Status: "failed", Note: reason, CompletedAt: completed}, nil
	}
	plaintext, _, err := backup.Decrypt(path, key)
	if err != nil {
		return failRestore("backup decryption failed")
	}
	workspacePath := filepath.Join(s.restoreRoot(), string(restoreID)+".db")
	if err := backup.WriteRestoredFile(workspacePath, plaintext); err != nil {
		return failRestore("restore workspace write failed")
	}
	verifier, ok := s.store.(databaseFileVerifier)
	if !ok {
		_ = os.Remove(workspacePath)
		return failRestore("restore verification unavailable for this store")
	}
	schemaVersion, err := verifier.VerifyDatabaseFile(ctx, workspacePath)
	if err != nil {
		_ = os.Remove(workspacePath)
		return failRestore("restored database integrity check failed")
	}
	completed := s.now()
	restore.Status = "succeeded"
	restore.Result = metadataJSON(map[string]any{
		"schema_version": schemaVersion, "integrity_ok": true, "workspace_file": filepath.Base(workspacePath),
		"live_cutover": false, "note": "restored into isolated workspace; live cutover/restart is an operator/M11 DR procedure",
	})
	restore.CompletedAt = &completed
	if err := s.store.Backups().UpdateRestoreOperation(ctx, scope, restore); err != nil {
		return result, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "backup.restore.completed", ResourceType: "restore_operation", ResourceID: stringPtr(string(restoreID)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"backup_id": string(id), "schema_version": schemaVersion, "integrity_ok": true, "live_cutover": false}),
	})
	result = RestoreResultView{
		RestoreID: string(restoreID), BackupID: string(id), Status: "succeeded", SchemaVersion: schemaVersion, IntegrityOK: true,
		WorkspaceFile: filepath.Base(workspacePath), LiveCutover: false,
		Note:        "Backup decrypted and restored into an isolated workspace with SQLite integrity/schema verification; the live database was not overwritten.",
		CompletedAt: completed,
	}
	return result, nil
}

func (s *Service) ListRestoreOperations(ctx context.Context, principal *Principal, status string, limit int) ([]domain.RestoreOperation, error) {
	if err := s.Authorize(ctx, principal, "backup:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Backups().ListRestoreOperations(ctx, scope, store.RestoreFilter{Status: strings.TrimSpace(status), Limit: limit})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.RestoreOperation{}
	}
	return items, nil
}

func (s *Service) GetRestoreOperation(ctx context.Context, principal *Principal, id domain.ID) (domain.RestoreOperation, error) {
	if err := s.Authorize(ctx, principal, "backup:read"); err != nil {
		return domain.RestoreOperation{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.RestoreOperation{}, err
	}
	return s.store.Backups().GetRestoreOperation(ctx, scope, id)
}

func (s *Service) runScheduledBackup(ctx context.Context, tenantID domain.ID) error {
	actor := "scheduled"
	_, err := s.createBackupInternal(ctx, tenantID, domain.ActorSystem, &actor, "control_plane", "", true)
	return err
}

func (s *Service) cleanupExpiredBackups(ctx context.Context, scope domain.TenantScope, now time.Time) error {
	items, err := s.store.Backups().ListBackups(ctx, scope, store.BackupFilter{Limit: 200})
	if err != nil {
		return err
	}
	var errs []error
	for _, b := range items {
		if b.ExpiresAt == nil || now.Before(*b.ExpiresAt) || b.Status == "deleted" {
			continue
		}
		path, pathErr := s.backupFilePath(b)
		if pathErr != nil {
			errs = append(errs, pathErr)
			continue
		}
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			errs = append(errs, removeErr)
			continue
		}
		b.Status = "deleted"
		if updateErr := s.store.Backups().UpdateBackup(ctx, scope, b); updateErr != nil {
			errs = append(errs, updateErr)
			continue
		}
		if _, auditErr := s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: nil,
			Action: "backup.expired", ResourceType: "backup", ResourceID: stringPtr(string(b.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"expires_at": b.ExpiresAt.UTC().Format(time.RFC3339)}),
		}); auditErr != nil {
			errs = append(errs, auditErr)
		}
	}
	return errors.Join(errs...)
}

var _ = errors.Is
