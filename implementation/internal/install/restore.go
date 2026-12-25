package install

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/backup"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

// RestoreResult summarizes an offline restore-to-DB operation.
type RestoreResult struct {
	BackupPath     string `json:"backup_path"`
	DBPath         string `json:"db_path"`
	SchemaVersion  int    `json:"schema_version"`
	IntegrityOK    bool   `json:"integrity_ok"`
	PreviousDBPath string `json:"previous_db_path,omitempty"`
	Note           string `json:"note"`
}

func resolveArchiveKey(opts Options, manifest backup.Manifest) ([]byte, error) {
	switch manifest.KeyMode {
	case "recovery_key":
		if opts.RecoveryKey == "" {
			return nil, errors.New("backup requires the operator recovery key")
		}
		if manifest.KDF != "argon2id" || manifest.SaltB64 == "" {
			return nil, errors.New("backup archive has invalid recovery-key metadata")
		}
		salt, err := base64.RawStdEncoding.DecodeString(manifest.SaltB64)
		if err != nil {
			return nil, errors.New("backup salt is invalid")
		}
		return crypto.DeriveBackupRecoveryKey(opts.RecoveryKey, salt)
	case "automated_master_key":
		master, err := crypto.LoadMasterKeyFile(opts.MasterKeyPath)
		if err != nil {
			return nil, errors.New("master key is required to decrypt the automated backup archive")
		}
		return crypto.DeriveAutomatedBackupKey(master)
	default:
		return nil, errors.New("unsupported backup key mode")
	}
}

func createPreUpgradeBackup(ctx context.Context, opts Options, ids serviceIDs, meta Metadata) (string, error) {
	backupsDir := filepath.Join(opts.StateRoot, "backups")
	if err := mkdirOwned(opts, backupsDir, 0o700, ids.h2mpUID, ids.h2mpGID); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(opts.StateRoot, ".preupgrade-db-*")
	if err != nil {
		return "", fmt.Errorf("pre-upgrade backup temp unavailable: %w", err)
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	st, err := sqlite.Open(ctx, opts.DBPath, store.Options{Version: meta.Version})
	if err != nil {
		return "", fmt.Errorf("pre-upgrade backup open DB: %w", err)
	}
	if err := st.BackupTo(ctx, tmpPath); err != nil {
		_ = st.Close()
		return "", fmt.Errorf("pre-upgrade backup snapshot failed: %w", err)
	}
	schema, err := st.SchemaVersion(ctx)
	_ = st.Close()
	if err != nil {
		return "", err
	}
	plaintext, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("pre-upgrade backup read failed: %w", err)
	}
	defer func() {
		for i := range plaintext {
			plaintext[i] = 0
		}
	}()
	master, err := crypto.LoadMasterKeyFile(opts.MasterKeyPath)
	if err != nil {
		return "", errors.New("pre-upgrade backup requires the master key")
	}
	key, err := crypto.DeriveAutomatedBackupKey(master)
	if err != nil {
		return "", err
	}
	archivePath := filepath.Join(backupsDir, fmt.Sprintf("pre-upgrade-%s-%s.h2mpbak", meta.Version, time.Now().UTC().Format("20060102T150405Z")))
	manifest := backup.Manifest{
		Version: 1, CreatedAt: time.Now().UTC(), Scope: "control_plane", KeyMode: "automated_master_key",
		KDF: "master_hmac_sha256_v1", SchemaVersion: schema, PlatformVersion: meta.Version, Database: "sqlite",
	}
	if _, _, err := backup.Create(archivePath, plaintext, key, manifest); err != nil {
		return "", fmt.Errorf("pre-upgrade backup encryption failed: %w", err)
	}
	if _, _, err := backup.Decrypt(archivePath, key); err != nil {
		_ = os.Remove(archivePath)
		return "", fmt.Errorf("pre-upgrade backup verification failed: %w", err)
	}
	if err := chmodIfNeeded(archivePath, 0o600); err != nil {
		return "", err
	}
	if err := chownIfNeeded(opts, archivePath, ids.h2mpUID, ids.h2mpGID); err != nil {
		return "", err
	}
	return archivePath, nil
}

// restoreArchiveToDB decrypts a verified archive and atomically replaces the
// offline DB file. When migrate is true it applies forward-only migrations to
// the current schema, refusing newer-schema files.
func restoreArchiveToDB(ctx context.Context, opts Options, ids serviceIDs, archivePath string, migrate bool) (RestoreResult, error) {
	var out RestoreResult
	info, err := os.Lstat(archivePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return out, errors.New("backup archive is missing or not a regular non-symlink file")
	}
	manifest, _, _, err := backup.Inspect(archivePath)
	if err != nil {
		return out, errors.New("backup archive is invalid")
	}
	if manifest.Scope != "control_plane" || manifest.Database != "sqlite" {
		return out, errors.New("backup archive is not a Standalone SQLite control-plane backup")
	}
	key, err := resolveArchiveKey(opts, manifest)
	if err != nil {
		return out, err
	}
	plaintext, manifest, err := backup.Decrypt(archivePath, key)
	if err != nil {
		return out, errors.New("backup archive decryption failed (wrong key or tampered archive)")
	}
	defer func() {
		for i := range plaintext {
			plaintext[i] = 0
		}
	}()
	if err := mkdirOwned(opts, filepath.Dir(opts.DBPath), 0o700, ids.h2mpUID, ids.h2mpGID); err != nil {
		return out, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(opts.DBPath), ".restore-db-*")
	if err != nil {
		return out, fmt.Errorf("restore temp file unavailable: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err == nil || !isWindows() {
		if err := tmp.Close(); err != nil {
			return out, err
		}
	} else {
		_ = tmp.Close()
	}
	if err := os.WriteFile(tmpPath, plaintext, 0o600); err != nil {
		return out, fmt.Errorf("restore temp write failed: %w", err)
	}
	// Verify integrity/schema on the isolated temp file before touching the target.
	probe, err := sqlite.Open(ctx, tmpPath, store.Options{Version: manifest.PlatformVersion})
	if err != nil {
		return out, errors.New("restored database is unreadable")
	}
	if err := probe.VerifyIntegrity(ctx); err != nil {
		_ = probe.Close()
		return out, errors.New("restored database integrity check failed")
	}
	schema, err := probe.SchemaVersion(ctx)
	if err != nil {
		_ = probe.Close()
		return out, err
	}
	if migrate {
		schema, err = probe.Migrate(ctx, 0)
		if err != nil {
			_ = probe.Close()
			return out, fmt.Errorf("restored database migration failed: %w", err)
		}
	}
	if err := probe.Close(); err != nil {
		return out, err
	}
	_ = os.Remove(tmpPath + "-wal")
	_ = os.Remove(tmpPath + "-shm")
	if err := chmodIfNeeded(tmpPath, 0o600); err != nil {
		return out, err
	}
	if err := chownIfNeeded(opts, tmpPath, ids.h2mpUID, ids.h2mpGID); err != nil {
		return out, err
	}
	// Preserve any existing DB and remove its WAL/SHM so old WAL frames cannot
	// be applied to the restored database.
	if _, err := os.Stat(opts.DBPath); err == nil {
		prev := opts.DBPath + ".pre-restore-" + time.Now().UTC().Format("20060102T150405")
		if err := os.Rename(opts.DBPath, prev); err != nil {
			return out, fmt.Errorf("preserve previous database: %w", err)
		}
		_ = chmodIfNeeded(prev, 0o600)
		_ = chownIfNeeded(opts, prev, ids.h2mpUID, ids.h2mpGID)
		out.PreviousDBPath = prev
	}
	_ = os.Remove(opts.DBPath + "-wal")
	_ = os.Remove(opts.DBPath + "-shm")
	if err := os.Rename(tmpPath, opts.DBPath); err != nil {
		return out, fmt.Errorf("replace database: %w", err)
	}
	if err := chmodIfNeeded(opts.DBPath, 0o600); err != nil {
		return out, err
	}
	if err := chownIfNeeded(opts, opts.DBPath, ids.h2mpUID, ids.h2mpGID); err != nil {
		return out, err
	}
	return RestoreResult{
		BackupPath: archivePath, DBPath: opts.DBPath, SchemaVersion: schema, IntegrityOK: true,
		PreviousDBPath: out.PreviousDBPath,
		Note:           "Restored into offline database and verified; original master key must be in place to decrypt stored secrets.",
	}, nil
}

func isWindows() bool {
	return os.PathSeparator == '\\'
}

func restoreDatabaseFromArchive(ctx context.Context, opts Options, ids serviceIDs, archivePath string, migrate bool) error {
	_, err := restoreArchiveToDB(ctx, opts, ids, archivePath, migrate)
	return err
}

// RestoreOffline is the break-glass local restore-to-DB workflow. It refuses
// to run while any H2MP service is active and never overwrites a database
// without preserving it under a timestamped pre-restore name.
func RestoreOffline(ctx context.Context, opts Options) (RestoreResult, error) {
	var out RestoreResult
	if err := opts.normalize(); err != nil {
		return out, err
	}
	if err := checkRoot(opts); err != nil {
		return out, err
	}
	if strings.TrimSpace(opts.BackupPath) == "" {
		return out, errors.New("--backup archive path is required")
	}
	if !opts.SkipOwnership {
		for _, unit := range runtimeServiceOrder(opts) {
			active, err := helper.SystemctlActive(unit)
			if err != nil {
				return out, err
			}
			if active {
				return out, fmt.Errorf("refusing offline restore while %s is active; stop H2MP services first", unit)
			}
		}
		if _, err := os.Stat(filepath.Join(opts.RuntimeRoot, "agent.sock")); err == nil {
			return out, errors.New("refusing offline restore while /run/h2mp/agent.sock still exists; stop services first")
		}
	}
	ids, err := resolveServiceIDs(opts)
	if err != nil {
		return out, err
	}
	return restoreArchiveToDB(ctx, opts, ids, opts.BackupPath, true)
}

// RollbackUpgrade restores a specific pre-upgrade encrypted archive and the
// binary/unit snapshot created by Upgrade. It is explicit recovery, not a
// routine downgrade, and requires the installed master key.
func RollbackUpgrade(ctx context.Context, opts Options, snapshotDir string) error {
	if err := opts.normalize(); err != nil {
		return err
	}
	if err := checkRoot(opts); err != nil {
		return err
	}
	if strings.TrimSpace(opts.BackupPath) == "" || strings.TrimSpace(snapshotDir) == "" {
		return errors.New("rollback requires --backup and --snapshot-dir")
	}
	if err := validateAbsPath(snapshotDir); err != nil {
		return err
	}
	ids, err := resolveServiceIDs(opts)
	if err != nil {
		return err
	}
	activeInstances := discoverInstanceUnits(opts)
	for _, unit := range activeInstances {
		_ = helper.Systemctl("stop", unit)
	}
	if meta, metaErr := loadMetadata(opts.MetadataPath); metaErr == nil {
		opts.PanelOnly = meta.PanelOnly
	}
	if err := stopServices(opts); err != nil {
		return err
	}
	restoreErr := restoreDatabaseFromArchive(ctx, opts, ids, opts.BackupPath, false)
	// Restore binaries/units/metadata from snapshot regardless, then report DB error.
	for _, name := range runtimeBinaries(opts) {
		src := filepath.Join(snapshotDir, name)
		if _, statErr := os.Stat(src); statErr == nil {
			_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.BinaryRoot, name), 0o755, 0, 0)
		}
	}
	if !opts.PanelOnly {
		src := filepath.Join(snapshotDir, "hysteria")
		if _, statErr := os.Stat(src); statErr == nil {
			_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.BinaryRoot, "hysteria"), 0o755, 0, 0)
		}
	}
	for _, name := range runtimeUnits(opts) {
		src := filepath.Join(snapshotDir, name)
		if _, statErr := os.Stat(src); statErr == nil {
			_ = copyFileAtomicOwned(opts, src, filepath.Join(opts.SystemdRoot, name), 0o644, 0, 0)
		}
	}
	if _, err := os.Stat(filepath.Join(snapshotDir, "install.json")); err == nil {
		_ = copyFileAtomicOwned(opts, filepath.Join(snapshotDir, "install.json"), opts.MetadataPath, 0o644, 0, 0)
	}
	if opts.Start {
		_ = helper.Systemctl("daemon-reload", "")
		if err := startServices(opts); err != nil && restoreErr == nil {
			restoreErr = err
		}
		for _, unit := range activeInstances {
			if err := helper.Systemctl("start", unit); err != nil && restoreErr == nil {
				restoreErr = err
			}
		}
	}
	if restoreErr != nil {
		return fmt.Errorf("rollback failed restoring database: %w", restoreErr)
	}
	return nil
}
