//go:build linux

package helper

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// StatOwner returns POSIX owner/mode/dir metadata for a non-symlink path.
func StatOwner(path string) (uint32, uint32, os.FileMode, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, 0, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, 0, 0, false, errors.New("helper: symlink not allowed")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, 0, false, errors.New("helper: stat metadata unavailable")
	}
	return st.Uid, st.Gid, info.Mode().Perm(), info.IsDir(), nil
}

// DiskFreeBytes returns available bytes for path (bounded check used by the
// privileged installer; no shell).
func DiskFreeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// ProbeTCPBind verifies that a local TCP listen address can currently bind.
// It opens and immediately closes the socket and never accepts traffic.
func ProbeTCPBind(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return ln.Close()
}

// RemoveFirewallTable removes only the H2MP-owned inet h2mp table if present.
// It uses a fixed absolute nft binary and never touches other tables/rules.
func RemoveFirewallTable() error {
	out, err := exec.Command("/usr/sbin/nft", "delete", "table", "inet", "h2mp").CombinedOutput()
	if err == nil {
		return nil
	}
	text := string(out)
	if strings.Contains(text, "No such file or directory") || strings.Contains(text, "does not exist") {
		return nil
	}
	return errors.New("helper: remove inet h2mp table failed")
}
