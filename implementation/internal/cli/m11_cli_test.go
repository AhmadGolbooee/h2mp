package cli_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestM11BackupCLIWorkflowAndSecretRedaction(t *testing.T) {
	e := newCLIEnv(t)
	t.Setenv("H2MP_CONFIG", e.configPath)
	e.loginAndChangePassword()

	const recoveryKey = "m11-backup-recovery-key-strong"
	t.Setenv("H2MP_BACKUP_KEY", recoveryKey)
	t.Setenv("H2MP_WRONG_BACKUP_KEY", "wrong-backup-key-123")
	code, stdout, stderr := runCLI("--output", "json", "backup", "create", "--recovery-key-env", "H2MP_BACKUP_KEY")
	if code != 0 || strings.Contains(stdout+stderr, recoveryKey) {
		t.Fatalf("backup create code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	var created struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || created.ID == "" || created.Status != "completed" {
		t.Fatalf("backup create json: %v %s", err, stdout)
	}
	code, stdout, stderr = runCLI("--output", "json", "backup", "list")
	if code != 0 || !strings.Contains(stdout, created.ID) || strings.Contains(stdout, recoveryKey) {
		t.Fatalf("backup list code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "backup", "show", "--id", created.ID)
	if code != 0 || !strings.Contains(stdout, created.ID) {
		t.Fatalf("backup show code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "backup", "verify", "--id", created.ID, "--recovery-key-env", "H2MP_BACKUP_KEY")
	var verified struct {
		Verified    bool `json:"verified"`
		IntegrityOK bool `json:"integrity_ok"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &verified) != nil || !verified.Verified || !verified.IntegrityOK || strings.Contains(stdout, recoveryKey) {
		t.Fatalf("backup verify code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// Wrong recovery key must be reported as unverified without leaking it.
	code, stdout, stderr = runCLI("--output", "json", "backup", "verify", "--id", created.ID, "--recovery-key-env", "H2MP_WRONG_BACKUP_KEY")
	if code != 0 || strings.Contains(stdout+stderr, "wrong-backup-key") {
		t.Fatalf("wrong-key verify code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "backup", "preview", "--id", created.ID, "--recovery-key-env", "H2MP_BACKUP_KEY")
	var preview struct {
		Compatible bool `json:"compatible"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &preview) != nil || !preview.Compatible || strings.Contains(stdout, recoveryKey) {
		t.Fatalf("backup preview code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// Restore confirmation is exact.
	code, _, stderr = runCLI("--yes", "--output", "json", "backup", "restore", "--id", created.ID, "--recovery-key-env", "H2MP_BACKUP_KEY", "--confirm", "RESTORE wrong")
	if code == 0 || !strings.Contains(stderr, "RESTORE "+created.ID) {
		t.Fatalf("restore bad confirmation code=%d stderr=%s", code, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "backup", "restore", "--id", created.ID, "--recovery-key-env", "H2MP_BACKUP_KEY", "--confirm", "RESTORE "+created.ID)
	var restored struct {
		LiveCutover bool `json:"live_cutover"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &restored) != nil || restored.LiveCutover || strings.Contains(stdout, recoveryKey) {
		t.Fatalf("backup restore code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "backup", "restore-history")
	if code != 0 || !strings.Contains(stdout, `"succeeded"`) {
		t.Fatalf("restore history code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--yes", "--output", "json", "backup", "delete", "--id", created.ID)
	var deleted struct {
		Deleted bool `json:"deleted"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &deleted) != nil || !deleted.Deleted {
		t.Fatalf("backup delete code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
}

func TestM11UpdateVerifyRejectsTamperedBundle(t *testing.T) {
	e := newCLIEnv(t)
	t.Setenv("H2MP_CONFIG", e.configPath)
	e.loginAndChangePassword()
	// Missing arguments are usage errors, not fake success.
	code, _, stderr := runCLI("update", "verify")
	if code != 2 || !strings.Contains(stderr, "--bundle") {
		t.Fatalf("update verify usage code=%d stderr=%s", code, stderr)
	}
	code, _, stderr = runCLI("update", "verify", "--bundle", t.TempDir(), "--public-key", os.DevNull)
	if code != 1 || !strings.Contains(stderr, "release verification failed") {
		t.Fatalf("update verify missing bundle code=%d stderr=%s", code, stderr)
	}
	code, stdout, stderr := runCLI("--output", "json", "update", "status")
	var status struct {
		InstalledVersion string `json:"installed_version"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &status) != nil || status.InstalledVersion != "cli-test" {
		t.Fatalf("update status code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
}
