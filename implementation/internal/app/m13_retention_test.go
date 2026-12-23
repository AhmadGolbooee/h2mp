package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func m13Owner(t *testing.T) (*testEnv, *app.Principal, domain.TenantScope) {
	t.Helper()
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "M13-Retention-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	return e, principal, scope
}

func TestM13RetentionJobExpiresBackupsAndPreservesUnexpired(t *testing.T) {
	e, owner, scope := m13Owner(t)
	const recoveryKey = "m13-retention-recovery-key-2026"
	oldBackup, err := e.svc.CreateBackup(e.ctx, owner, app.BackupCreateInput{Scope: "control_plane", RecoveryKey: recoveryKey})
	if err != nil {
		t.Fatalf("create old backup: %v", err)
	}
	oldPath := filepath.Join(e.cfg.BackupDir, string(oldBackup.ID)+".h2mpbak")
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("old backup archive missing: %v", err)
	}
	// Advance 20 days and create a newer backup that must survive the job.
	e.clock.Advance(20 * 24 * time.Hour)
	newBackup, err := e.svc.CreateBackup(e.ctx, owner, app.BackupCreateInput{Scope: "control_plane", RecoveryKey: recoveryKey})
	if err != nil {
		t.Fatalf("create newer backup: %v", err)
	}
	newPath := filepath.Join(e.cfg.BackupDir, string(newBackup.ID)+".h2mpbak")
	if err := e.svc.EnsureDefaultScheduledJobs(e.ctx, e.boot.TenantID); err != nil {
		t.Fatalf("ensure default jobs: %v", err)
	}
	job, err := e.st.Jobs().GetScheduledJobByName(e.ctx, scope, "retention")
	if err != nil {
		t.Fatalf("get retention job: %v", err)
	}
	// Day 31: old backup expired (day 30), newer backup still valid.
	e.clock.Advance(11 * 24 * time.Hour)
	updated, err := e.svc.RunScheduledJobNow(e.ctx, owner, job.ID, false)
	if err != nil {
		t.Fatalf("run retention job: %v", err)
	}
	if updated.LastStatus == nil || *updated.LastStatus != "succeeded" {
		t.Fatalf("retention job status=%v want succeeded", updated.LastStatus)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expired backup archive still present: %v", err)
	}
	if _, err := os.Stat(newPath); err != nil {
		t.Fatalf("unexpired backup archive removed: %v", err)
	}
	oldRow, err := e.st.Backups().GetBackup(e.ctx, scope, oldBackup.ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldRow.Status != "deleted" {
		t.Fatalf("expired backup status=%q want deleted", oldRow.Status)
	}
	newRow, err := e.st.Backups().GetBackup(e.ctx, scope, newBackup.ID)
	if err != nil {
		t.Fatal(err)
	}
	if newRow.Status == "deleted" {
		t.Fatal("unexpired backup was wrongly marked deleted")
	}
	action := "backup.expired"
	events, err := e.st.Audit().Query(e.ctx, scope, store.AuditFilter{Action: &action, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.ResourceID != nil && *ev.ResourceID == string(oldBackup.ID) && ev.Outcome == domain.AuditSuccess {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected backup.expired audit event for %s, got %+v", oldBackup.ID, events)
	}
}

func TestM13RetentionJobDoesNotMarkBackupDeletedWhenArchiveRemovalFails(t *testing.T) {
	e, owner, scope := m13Owner(t)
	const recoveryKey = "m13-retention-recovery-key-2026"
	backupRow, err := e.svc.CreateBackup(e.ctx, owner, app.BackupCreateInput{Scope: "control_plane", RecoveryKey: recoveryKey})
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	archivePath := filepath.Join(e.cfg.BackupDir, string(backupRow.ID)+".h2mpbak")
	// Replace the archive with a non-empty directory so os.Remove fails.
	if err := os.Remove(archivePath); err != nil {
		t.Fatalf("remove archive: %v", err)
	}
	if err := os.Mkdir(archivePath, 0o700); err != nil {
		t.Fatalf("mkdir blocker: %v", err)
	}
	if err := os.WriteFile(filepath.Join(archivePath, "keep"), []byte("blocker"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if err := e.svc.EnsureDefaultScheduledJobs(e.ctx, e.boot.TenantID); err != nil {
		t.Fatal(err)
	}
	job, err := e.st.Jobs().GetScheduledJobByName(e.ctx, scope, "retention")
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(31 * 24 * time.Hour)
	updated, err := e.svc.RunScheduledJobNow(e.ctx, owner, job.ID, false)
	if err == nil {
		t.Fatal("retention job unexpectedly succeeded despite archive removal failure")
	}
	if updated.LastStatus == nil || *updated.LastStatus != "failed" {
		t.Fatalf("retention job last_status=%v want failed", updated.LastStatus)
	}
	row, err := e.st.Backups().GetBackup(e.ctx, scope, backupRow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status == "deleted" {
		t.Fatal("backup was marked deleted although archive removal failed")
	}
}
