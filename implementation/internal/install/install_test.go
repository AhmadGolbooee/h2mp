package install

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/backup"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/release"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

func writeTestBundle(t *testing.T, dir string, mutate func(*release.BundleManifest)) (release.BundleManifest, string, string) {
	t.Helper()
	write := func(rel, content string) release.BundleArtifact {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		fileMode := os.FileMode(0o644)
		modeText := "0644"
		if strings.HasPrefix(rel, "bin/") || strings.HasPrefix(rel, "core/") {
			fileMode = 0o755
			modeText = "0755"
		}
		if err := os.WriteFile(full, []byte(content), fileMode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, fileMode); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(content))
		return release.BundleArtifact{Path: rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Mode: modeText}
	}
	var artifacts []release.BundleArtifact
	for _, name := range requiredBinaries {
		artifacts = append(artifacts, write("bin/"+name, "binary "+name))
	}
	artifacts = append(artifacts, write("bin/h2mp-wizard", "binary h2mp-wizard"))
	artifacts = append(artifacts, write("core/hysteria-linux-amd64", "core"))
	for _, name := range requiredUnits {
		content := "NoNewPrivileges=yes\nProtectSystem=strict\nProtectHome=yes\nPrivateTmp=yes\nRestrictAddressFamilies=AF_UNIX\nUMask=0077\n"
		if name == "h2mp-instance@.service" {
			content += "--disable-update-check\nHYSTERIA_DISABLE_UPDATE_CHECK=1\nSSL_CERT_FILE=/run/h2mp-authd/ca.pem\n"
		}
		if name == "h2mp-server.service" {
			// Match the real release unit contract (G-1 TLS wiring): optional
			// EnvironmentFile plus the loopback-default ExecStart prefix.
			content += "EnvironmentFile=-/etc/h2mp/server-flags.env\nExecStart=/usr/local/lib/h2mp/h2mp-server serve --listen 127.0.0.1:8080\n"
		}
		artifacts = append(artifacts, write("units/"+name, content))
	}
	pin := core.Pinned()
	m := release.BundleManifest{
		FormatVersion: release.BundleFormatVersion, Version: "1.0.0-m11", Commit: "abc123",
		BuildDate: "2026-12-22T00:00:00Z", Channel: "standalone", OS: "linux", Arch: "amd64",
		MinVersion: "1.0.0-m10", CoreVersion: pin.Version, CoreCommit: pin.Commit,
		CoreSHA256: pin.SHA256, CoreSize: pin.Size, CreatedAt: "2026-12-22T00:00:00Z", Artifacts: artifacts,
	}
	if mutate != nil {
		mutate(&m)
	}
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := release.BundleCanonical(m)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := release.SignBundle(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), canonical, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.sig"), []byte(hex.EncodeToString(sig)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(t.TempDir(), "release.pub")
	if err := release.WritePublicKeyFile(pubPath, pub); err != nil {
		t.Fatal(err)
	}
	return m, pubPath, filepath.Join(t.TempDir(), "release.key")
}

func TestVerifyBundleLayoutAndUnitValidation(t *testing.T) {
	dir := t.TempDir()
	_, pubPath, _ := writeTestBundle(t, dir, nil)
	v, err := VerifyBundle(dir, pubPath)
	if err != nil || v.Manifest.Version != "1.0.0-m11" {
		t.Fatalf("verify bundle: %+v %v", v, err)
	}
	// Tamper manifest after signing.
	manifestPath := filepath.Join(dir, "manifest.json")
	raw, _ := os.ReadFile(manifestPath)
	if err := os.WriteFile(manifestPath, []byte(strings.Replace(string(raw), "1.0.0-m11", "1.0.0-m12", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBundle(dir, pubPath); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	// Wrong platform, missing unit and wrong Core pin are rejected after valid signature verification.
	for name, mutate := range map[string]func(*release.BundleManifest){
		"wrong arch":   func(m *release.BundleManifest) { m.Arch = "arm64" },
		"missing unit": func(m *release.BundleManifest) { m.Artifacts = m.Artifacts[:len(m.Artifacts)-1] },
		"wrong core":   func(m *release.BundleManifest) { m.CoreSHA256 = strings.Repeat("0", 64) },
	} {
		badDir := t.TempDir()
		_, pub, _ := writeTestBundle(t, badDir, mutate)
		if _, err := VerifyBundle(badDir, pub); err == nil {
			t.Fatalf("invalid bundle layout accepted: %s", name)
		}
	}
	if err := validateUnitContent("h2mp-instance@.service", []byte("ExecStart=/bin/true\n")); err == nil {
		t.Fatal("unhardened unit accepted")
	}
	if err := validateUnitContent("h2mp-server.service", []byte("NoNewPrivileges=yes\nProtectSystem=strict\nProtectHome=yes\nPrivateTmp=yes\nRestrictAddressFamilies=AF_INET\nUMask=0077\nExecStart=/x --listen 0.0.0.0:8080\n")); err == nil {
		t.Fatal("public plain HTTP server unit accepted")
	}
}

func TestOfflineRestoreManualAndAutomatedBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	srcDB := filepath.Join(dir, "src.db")
	st, err := sqlite.Open(ctx, srcDB, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	schema, _ := st.SchemaVersion(ctx)
	snapshot := filepath.Join(dir, "snapshot.db")
	if err := st.BackupTo(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	plaintext, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	masterPath := filepath.Join(dir, "master.key")
	if _, err := crypto.GenerateMasterKeyFile(masterPath); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.LoadMasterKeyFile(masterPath)
	if err != nil {
		t.Fatal(err)
	}
	// Manual recovery-key archive.
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key, err := crypto.DeriveBackupRecoveryKey("test-recovery-key-123", salt)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "manual.h2mpbak")
	manifest := backup.Manifest{
		Version: 1, CreatedAt: time.Now().UTC(), Scope: "control_plane", KeyMode: "recovery_key",
		KDF: "argon2id", SaltB64: base64.RawStdEncoding.EncodeToString(salt),
		KDFParams:     backup.FormatKDFParams(crypto.BackupKDFParams.MemoryKiB, crypto.BackupKDFParams.Iterations, crypto.BackupKDFParams.Parallelism, crypto.BackupKDFParams.KeyLength),
		SchemaVersion: schema, PlatformVersion: "1.0.0-m10", Database: "sqlite",
	}
	if _, _, err := backup.Create(archive, plaintext, key, manifest); err != nil {
		t.Fatal(err)
	}
	targetDB := filepath.Join(dir, "target.db")
	opts := DefaultOptions()
	opts.SkipOwnership = true
	opts.DBPath = targetDB
	opts.MasterKeyPath = masterPath
	opts.BackupPath = archive
	opts.RecoveryKey = "test-recovery-key-123"
	res, err := RestoreOffline(ctx, opts)
	if err != nil || !res.IntegrityOK || res.SchemaVersion != schema {
		t.Fatalf("restore manual: %+v %v", res, err)
	}
	if _, err := os.Stat(targetDB); err != nil {
		t.Fatalf("restored DB missing: %v", err)
	}
	// Wrong key fails closed and does not touch target.
	opts.RecoveryKey = "wrong-recovery-key-123"
	if _, err := RestoreOffline(ctx, opts); err == nil {
		t.Fatal("wrong recovery key accepted")
	}
	// Tampered archive fails closed.
	tampered := filepath.Join(dir, "tampered.h2mpbak")
	raw, _ := os.ReadFile(archive)
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(tampered, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	opts.RecoveryKey = "test-recovery-key-123"
	opts.BackupPath = tampered
	if _, err := RestoreOffline(ctx, opts); err == nil {
		t.Fatal("tampered archive accepted")
	}
	// Automated master-key archive works without recovery key.
	autoKey, err := crypto.DeriveAutomatedBackupKey(master)
	if err != nil {
		t.Fatal(err)
	}
	autoArchive := filepath.Join(dir, "auto.h2mpbak")
	autoManifest := backup.Manifest{
		Version: 1, CreatedAt: time.Now().UTC(), Scope: "control_plane", KeyMode: "automated_master_key",
		KDF: "master_hmac_sha256_v1", SchemaVersion: schema, PlatformVersion: "1.0.0-m10", Database: "sqlite",
	}
	if _, _, err := backup.Create(autoArchive, plaintext, autoKey, autoManifest); err != nil {
		t.Fatal(err)
	}
	opts.RecoveryKey = ""
	opts.BackupPath = autoArchive
	res, err = RestoreOffline(ctx, opts)
	if err != nil || res.IntegrityOK == false {
		t.Fatalf("restore automated: %+v %v", res, err)
	}
	if res.PreviousDBPath == "" {
		t.Fatal("previous database was not preserved")
	}
}

func TestUninstallPreservesDataByDefaultAndRequiresConfirmation(t *testing.T) {
	base := t.TempDir()
	opts := DefaultOptions()
	opts.SkipOwnership = true
	opts.ConfigRoot = filepath.Join(base, "etc-h2mp")
	opts.AgentConfigPath = filepath.Join(opts.ConfigRoot, "agent.json")
	opts.AuthdRoot = filepath.Join(base, "etc-authd")
	opts.AuthdConfigPath = filepath.Join(opts.AuthdRoot, "authd.json")
	opts.StateRoot = filepath.Join(base, "state")
	opts.AgentStateRoot = filepath.Join(base, "agent-state")
	opts.DBPath = filepath.Join(opts.StateRoot, "h2mp.db")
	opts.MasterKeyPath = filepath.Join(opts.StateRoot, "master.key")
	opts.AuthdStateRoot = filepath.Join(base, "authd-state")
	opts.RuntimeRoot = filepath.Join(base, "run")
	opts.AuthdRuntimeRoot = filepath.Join(base, "run-authd")
	opts.AgentRuntimeRoot = filepath.Join(base, "run-agent")
	opts.SystemdRoot = filepath.Join(base, "systemd")
	opts.BinaryRoot = filepath.Join(base, "bin")
	opts.CLIBinDir = filepath.Join(base, "clibin")
	opts.MetadataPath = filepath.Join(opts.StateRoot, "install.json")
	for _, dir := range []string{opts.ConfigRoot, opts.AuthdRoot, opts.StateRoot, opts.AgentStateRoot, opts.AuthdStateRoot, opts.RuntimeRoot, opts.AuthdRuntimeRoot, opts.AgentRuntimeRoot, opts.SystemdRoot, opts.BinaryRoot, opts.CLIBinDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{filepath.Join("bin", "h2mp"), filepath.Join("bin", "h2mp-server"), filepath.Join("bin", "h2mp-agent"), filepath.Join("bin", "h2mp-helper"), filepath.Join("bin", "h2mp-authd"), filepath.Join("bin", "hysteria")} {
		if err := os.WriteFile(filepath.Join(opts.BinaryRoot, filepath.Base(rel)), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, unit := range requiredUnits {
		if err := os.WriteFile(filepath.Join(opts.SystemdRoot, unit), []byte("unit"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		opts.AgentConfigPath: "{}", opts.AuthdConfigPath: "{}", opts.DBPath: "db", opts.MasterKeyPath: "key", opts.MetadataPath: "{}",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Destructive purge without confirmation rejected before deleting anything.
	bad := opts
	bad.PurgeData = true
	if err := Uninstall(bad); err == nil {
		t.Fatal("purge without confirmation accepted")
	}
	if _, err := os.Stat(opts.DBPath); err != nil {
		t.Fatal("DB deleted on rejected purge")
	}
	// Default uninstall removes application but preserves config/data/master key.
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(opts.BinaryRoot, "h2mp-server")); !os.IsNotExist(err) {
		t.Fatal("binary not removed")
	}
	if _, err := os.Stat(filepath.Join(opts.SystemdRoot, "h2mp-server.service")); !os.IsNotExist(err) {
		t.Fatal("unit not removed")
	}
	if _, err := os.Stat(opts.DBPath); err != nil {
		t.Fatalf("default uninstall deleted DB: %v", err)
	}
	if _, err := os.Stat(opts.MasterKeyPath); err != nil {
		t.Fatalf("default uninstall deleted master key: %v", err)
	}
	// Explicit purge removes only requested config/data.
	purge := opts
	purge.PurgeConfig = true
	purge.PurgeData = true
	purge.ConfirmPurge = true
	if err := Uninstall(purge); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(opts.ConfigRoot); !os.IsNotExist(err) {
		t.Fatal("config root not purged")
	}
	if _, err := os.Stat(opts.StateRoot); !os.IsNotExist(err) {
		t.Fatal("state root not purged")
	}
}

func prepareUpgradeFixture(t *testing.T, start bool, bundleVersion string) (Options, string, func(context.Context) int64) {
	t.Helper()
	return prepareUpgradeFixtureWithSchema(t, start, bundleVersion, 0)
}

func prepareUpgradeFixtureWithSchema(t *testing.T, start bool, bundleVersion string, targetSchema int) (Options, string, func(context.Context) int64) {
	t.Helper()
	base := t.TempDir()
	opts := DefaultOptions()
	opts.SkipOwnership = true
	opts.AllowUnsupportedPlatform = true
	opts.Start = start
	opts.ConfigRoot = filepath.Join(base, "etc-h2mp")
	opts.AgentConfigPath = filepath.Join(opts.ConfigRoot, "agent.json")
	opts.AuthdRoot = filepath.Join(base, "etc-authd")
	opts.AuthdConfigPath = filepath.Join(opts.AuthdRoot, "authd.json")
	opts.StateRoot = filepath.Join(base, "state")
	opts.AgentStateRoot = filepath.Join(base, "agent-state")
	opts.DBPath = filepath.Join(opts.StateRoot, "h2mp.db")
	opts.MasterKeyPath = filepath.Join(opts.StateRoot, "master.key")
	opts.AuthdStateRoot = filepath.Join(base, "authd-state")
	opts.RuntimeRoot = filepath.Join(base, "run")
	opts.AuthdRuntimeRoot = filepath.Join(base, "run-authd")
	opts.AgentRuntimeRoot = filepath.Join(base, "run-agent")
	opts.SystemdRoot = filepath.Join(base, "systemd")
	opts.BinaryRoot = filepath.Join(base, "bin")
	opts.CLIBinDir = filepath.Join(base, "clibin")
	opts.MetadataPath = filepath.Join(opts.StateRoot, "install.json")
	for _, dir := range []string{
		opts.ConfigRoot, filepath.Join(opts.ConfigRoot, "instances"), filepath.Join(opts.ConfigRoot, "certs"),
		opts.AuthdRoot, opts.StateRoot, opts.AgentStateRoot, opts.AuthdStateRoot,
		opts.RuntimeRoot, opts.AuthdRuntimeRoot, opts.AgentRuntimeRoot,
		opts.SystemdRoot, opts.BinaryRoot, opts.CLIBinDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range append(append([]string{}, requiredBinaries...), "hysteria") {
		if err := os.WriteFile(filepath.Join(opts.BinaryRoot, name), []byte("old-binary-"+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range requiredUnits {
		if err := os.WriteFile(filepath.Join(opts.SystemdRoot, name), []byte("old-unit-"+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	st, err := sqlite.Open(ctx, opts.DBPath, store.Options{Version: "1.0.0-m10"})
	if err != nil {
		t.Fatal(err)
	}
	SchemaVersion, err := st.Migrate(ctx, targetSchema)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `CREATE TABLE upgrade_sentinel (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO upgrade_sentinel (id, value) VALUES (1, 'preserved')`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := crypto.GenerateMasterKeyFile(opts.MasterKeyPath); err != nil {
		t.Fatal(err)
	}
	pin := core.Pinned()
	meta := Metadata{
		Version: "1.0.0-m10", Commit: "oldcommit", BuildDate: "2026-12-21T00:00:00Z", Channel: "standalone",
		OS: "linux", Arch: "amd64", MinVersion: "1.0.0-m9", SchemaVersion: SchemaVersion, ManifestSHA256: strings.Repeat("a", 64),
		CoreVersion: pin.Version, CoreCommit: pin.Commit, CoreSHA256: pin.SHA256, CoreSize: pin.Size,
		InstalledAt: "2026-12-21T00:00:00Z", UpdatedAt: "2026-12-21T00:00:00Z",
	}
	if err := writeMetadata(opts, meta); err != nil {
		t.Fatal(err)
	}
	bundleDir := filepath.Join(base, "bundle")
	_, pubPath, _ := writeTestBundle(t, bundleDir, func(m *release.BundleManifest) {
		m.Version = bundleVersion
		m.Commit = "newcommit"
		m.BuildDate = "2026-12-22T00:00:00Z"
		m.MinVersion = "1.0.0-m10"
	})
	sentinel := func(ctx context.Context) int64 {
		st, err := sqlite.Open(ctx, opts.DBPath, store.Options{})
		if err != nil {
			t.Fatalf("open restored DB: %v", err)
		}
		defer st.Close()
		var n int64
		if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM upgrade_sentinel WHERE value='preserved'`).Scan(&n); err != nil {
			t.Fatalf("read sentinel: %v", err)
		}
		return n
	}
	return opts, pubPath, sentinel
}

func TestUpgradeRollbackOnMigrationAndHealthFailure(t *testing.T) {
	origMigrate, origStart, origStop := migrateDatabaseForInstall, startServicesForInstall, stopServicesForInstall
	t.Cleanup(func() {
		migrateDatabaseForInstall, startServicesForInstall, stopServicesForInstall = origMigrate, origStart, origStop
	})
	stopServicesForInstall = func(Options) error { return nil }
	for _, tc := range []struct {
		name       string
		start      bool
		migrateErr bool
		startErr   bool
	}{
		{name: "migration failure", start: false, migrateErr: true},
		{name: "post-upgrade health failure", start: true, startErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, pubPath, sentinel := prepareUpgradeFixture(t, tc.start, "1.0.0-m11")
			opts.PublicKeyPath = pubPath
			opts.BundleDir = filepath.Join(filepath.Dir(opts.ConfigRoot), "bundle")
			migrateDatabaseForInstall = func(ctx context.Context, o Options, ids serviceIDs, version string) (int, error) {
				if tc.migrateErr {
					return 0, errors.New("injected migration failure")
				}
				return origMigrate(ctx, o, ids, version)
			}
			startServicesForInstall = func(o Options) error {
				if tc.startErr {
					return errors.New("injected health failure")
				}
				return nil
			}
			result, err := Upgrade(context.Background(), opts)
			if err == nil || !strings.Contains(err.Error(), "rolled back") {
				t.Fatalf("expected rolled-back error, got result=%+v err=%v", result, err)
			}
			// Binaries, units, metadata and DB are restored to the old release.
			raw, readErr := os.ReadFile(filepath.Join(opts.BinaryRoot, "h2mp-server"))
			if readErr != nil || string(raw) != "old-binary-h2mp-server" {
				t.Fatalf("binary not rolled back: %q %v", raw, readErr)
			}
			meta, metaErr := loadMetadata(opts.MetadataPath)
			if metaErr != nil || meta.Version != "1.0.0-m10" {
				t.Fatalf("metadata not rolled back: %+v %v", meta, metaErr)
			}
			if n := sentinel(context.Background()); n != 1 {
				t.Fatalf("database sentinel lost after rollback: %d", n)
			}
		})
	}
}

func TestUpgradeSuccessPreservesDataAndPreUpgradeBackup(t *testing.T) {
	origStart, origStop := startServicesForInstall, stopServicesForInstall
	t.Cleanup(func() { startServicesForInstall, stopServicesForInstall = origStart, origStop })
	stopServicesForInstall = func(Options) error { return nil }
	opts, pubPath, sentinel := prepareUpgradeFixture(t, false, "1.0.0-m11")
	opts.PublicKeyPath = pubPath
	opts.BundleDir = filepath.Join(filepath.Dir(opts.ConfigRoot), "bundle")
	result, err := Upgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("upgrade: %+v %v", result, err)
	}
	if result.Version != "1.0.0-m11" || result.UpgradedFrom != "1.0.0-m10" || result.PreUpgradeBackup == "" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if _, err := os.Stat(result.PreUpgradeBackup); err != nil {
		t.Fatalf("pre-upgrade backup missing: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(opts.BinaryRoot, "h2mp-server"))
	if string(raw) != "binary h2mp-server" {
		t.Fatalf("new binary not installed: %q", raw)
	}
	if n := sentinel(context.Background()); n != 1 {
		t.Fatalf("database data lost after upgrade: %d", n)
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil || meta.Version != "1.0.0-m11" || meta.Commit != "newcommit" {
		t.Fatalf("new metadata not written: %+v %v", meta, err)
	}
}

func TestUpgradeUpdatesInstallationSchemaMetadata(t *testing.T) {
	origStart, origStop := startServicesForInstall, stopServicesForInstall
	t.Cleanup(func() { startServicesForInstall, stopServicesForInstall = origStart, origStop })
	stopServicesForInstall = func(Options) error { return nil }
	opts, pubPath, _ := prepareUpgradeFixture(t, false, "1.0.0-m11")
	opts.PublicKeyPath = pubPath
	opts.BundleDir = filepath.Join(filepath.Dir(opts.ConfigRoot), "bundle")
	ctx := context.Background()
	st, err := sqlite.Open(ctx, opts.DBPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	installationID, idErr := domain.NewID()
	if idErr != nil {
		_ = st.Close()
		t.Fatal(idErr)
	}
	seed := domain.Installation{
		ID: installationID, Profile: domain.ProfileStandalone, InstanceName: "upgrade-fixture",
		ProductVersion: "1.0.0-m10", SchemaVersion: 10, Timezone: "UTC", Settings: "{}",
		CreatedAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
	}
	if err := st.Installation().Create(ctx, seed); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	_ = st.Close()
	result, err := Upgrade(ctx, opts)
	if err != nil {
		t.Fatalf("upgrade: %+v %v", result, err)
	}
	st, err = sqlite.Open(ctx, opts.DBPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	installation, err := st.Installation().Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if installation.SchemaVersion != 20 || installation.ProductVersion != "1.0.0-m11" {
		t.Fatalf("installation metadata not updated: schema=%d product=%q", installation.SchemaVersion, installation.ProductVersion)
	}
}

func TestUpgradeMigratesSchemaV8ToV9AndPreservesData(t *testing.T) {
	origStart, origStop := startServicesForInstall, stopServicesForInstall
	t.Cleanup(func() { startServicesForInstall, stopServicesForInstall = origStart, origStop })
	stopServicesForInstall = func(Options) error { return nil }
	opts, pubPath, sentinel := prepareUpgradeFixtureWithSchema(t, false, "1.0.0-m11", 8)
	opts.PublicKeyPath = pubPath
	opts.BundleDir = filepath.Join(filepath.Dir(opts.ConfigRoot), "bundle")
	result, err := Upgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("upgrade v8->v9: %+v %v", result, err)
	}
	if result.SchemaVersion != 20 {
		t.Fatalf("upgrade schema=%d want 20", result.SchemaVersion)
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil || meta.SchemaVersion != 20 || meta.Version != "1.0.0-m11" {
		t.Fatalf("metadata after v8->v9: %+v %v", meta, err)
	}
	if n := sentinel(context.Background()); n != 1 {
		t.Fatalf("v8 data lost during v9 migration: %d", n)
	}
	ctx := context.Background()
	st, err := sqlite.Open(ctx, opts.DBPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if schema, err := st.SchemaVersion(ctx); err != nil || schema != 20 {
		t.Fatalf("db schema=%d err=%v", schema, err)
	}
	var table string
	if err := st.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='hopping_profiles'`).Scan(&table); err != nil || table != "hopping_profiles" {
		t.Fatalf("migration 0009 table missing: %q %v", table, err)
	}
}

func TestCheckNoForeignFiles(t *testing.T) {
	base := t.TempDir()
	opts := DefaultOptions()
	opts.SkipOwnership = true
	opts.ConfigRoot = filepath.Join(base, "etc")
	opts.AgentConfigPath = filepath.Join(opts.ConfigRoot, "agent.json")
	opts.AuthdRoot = filepath.Join(base, "authd")
	opts.AuthdConfigPath = filepath.Join(opts.AuthdRoot, "authd.json")
	opts.StateRoot = filepath.Join(base, "state")
	opts.AgentStateRoot = filepath.Join(base, "agent-state")
	opts.AuthdStateRoot = filepath.Join(base, "authd-state")
	if err := os.MkdirAll(opts.ConfigRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(opts.ConfigRoot, "agent.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Runtime artifacts created by H2MP itself (agent accounting targets,
	// atomic temp files and pre-restore database copies) must not look foreign.
	for _, path := range []string{
		filepath.Join(opts.StateRoot, "h2mp.db.pre-restore-20260101T000000"),
		filepath.Join(opts.StateRoot, ".h2mp-install-tmp"),
		filepath.Join(opts.AgentStateRoot, "accounting-targets.json"),
		filepath.Join(opts.AgentStateRoot, ".tmp-123"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkNoForeignFiles(opts); err != nil {
		t.Fatalf("known files rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(opts.ConfigRoot, "foreign.conf"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkNoForeignFiles(opts); err == nil {
		t.Fatal("foreign file accepted")
	}
}

func TestHealthProbesIncludeTLSListenerFromServerFlags(t *testing.T) {
	base := t.TempDir()
	opts := DefaultOptions()
	opts.ConfigRoot = filepath.Join(base, "etc")
	if err := os.MkdirAll(opts.ConfigRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	flags := "H2MP_SERVE_LISTEN=0.0.0.0:443\nH2MP_SERVE_TLS_CERT=/etc/h2mp/panel-tls/panel.crt\nH2MP_SERVE_TLS_KEY=/etc/h2mp/panel-tls/panel.key\nH2MP_SERVE_HTTP_REDIRECT=0.0.0.0:80\n"
	if err := os.WriteFile(filepath.Join(opts.ConfigRoot, "server-flags.env"), []byte(flags), 0o600); err != nil {
		t.Fatal(err)
	}
	probes := healthProbes(opts)
	foundHTTPS := false
	for _, p := range probes {
		if p.url == "https://127.0.0.1:443/healthz" {
			foundHTTPS = true
			if p.client.Transport == nil {
				t.Fatal("TLS health probe has no TLS transport")
			}
		}
	}
	if !foundHTTPS {
		t.Fatalf("TLS health probe missing from %+v", probes)
	}
	opts.ConfigRoot = filepath.Join(base, "empty")
	plain := healthProbes(opts)
	if len(plain) != 1 || plain[0].url != "http://"+opts.PanelListen+"/healthz" {
		t.Fatalf("plain probes mismatch: %+v", plain)
	}
}

func TestInstallWebsiteEnsuresTraversableParentDirectory(t *testing.T) {
	base := t.TempDir()
	opts := DefaultOptions()
	opts.SkipOwnership = true
	opts.WebsiteRoot = filepath.Join(base, "usr", "local", "share", "h2mp", "cloud-panah")
	parent := filepath.Dir(opts.WebsiteRoot)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bundleDir := filepath.Join(base, "bundle")
	siteSrc := filepath.Join(bundleDir, "website", "cloud-panah")
	if err := os.MkdirAll(siteSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteSrc, "index.html"), []byte("<!doctype html>ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := release.VerifiedBundle{
		Dir: bundleDir,
		Artifacts: map[string]release.BundleArtifact{
			"website/cloud-panah/index.html": {Path: "website/cloud-panah/index.html"},
		},
	}
	if err := installWebsite(opts, v); err != nil {
		t.Fatalf("installWebsite: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(opts.WebsiteRoot, "index.html")); err != nil || string(data) != "<!doctype html>ok" {
		t.Fatalf("installed website index: %q %v", data, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(parent)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("website parent mode=%o want 0755 (h2mp user must traverse it)", info.Mode().Perm())
		}
		rootInfo, err := os.Stat(opts.WebsiteRoot)
		if err != nil {
			t.Fatal(err)
		}
		if rootInfo.Mode().Perm() != 0o755 {
			t.Fatalf("website root mode=%o want 0755", rootInfo.Mode().Perm())
		}
	}
}
