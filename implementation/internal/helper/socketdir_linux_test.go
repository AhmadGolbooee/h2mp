//go:build linux

package helper

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func statGID(t *testing.T, path string) uint32 {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat %s: unexpected sys type %T", path, info.Sys())
	}
	return st.Gid
}

// TestEnsureSocketDirectoryPreservesExistingGroup guards the live regression
// where the helper retagged the shared /run/h2mp runtime directory with the
// helper socket group (h2mp-agent), making /run/h2mp/authd.sock unreachable to
// h2mp-authd and forcing limited subscriptions into offline fail-closed auth.
func TestEnsureSocketDirectoryPreservesExistingGroup(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to chown test directory groups")
	}
	base := t.TempDir()
	existing := filepath.Join(base, "shared")
	if err := os.Mkdir(existing, 0o750); err != nil {
		t.Fatal(err)
	}
	const originalGID, helperGID = 12345, 54321
	if err := os.Chown(existing, 0, originalGID); err != nil {
		t.Fatal(err)
	}
	if err := ensureSocketDirectory(existing, 0o750, ptrInt(helperGID)); err != nil {
		t.Fatalf("ensure existing socket directory: %v", err)
	}
	if got := statGID(t, existing); got != originalGID {
		t.Fatalf("existing socket directory gid=%d, want preserved %d", got, originalGID)
	}

	created := filepath.Join(base, "created")
	if err := ensureSocketDirectory(created, 0o750, ptrInt(helperGID)); err != nil {
		t.Fatalf("create socket directory: %v", err)
	}
	if got := statGID(t, created); got != helperGID {
		t.Fatalf("created socket directory gid=%d, want %d", got, helperGID)
	}
}

func ptrInt(v int) *int { return &v }
