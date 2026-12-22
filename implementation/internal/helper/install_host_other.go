//go:build !linux

package helper

import (
	"errors"
	"os"
)

// StatOwner is limited to mode/dir inspection on non-Linux platforms.
func StatOwner(path string) (uint32, uint32, os.FileMode, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, 0, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, 0, 0, false, errors.New("helper: symlink not allowed")
	}
	return 0, 0, info.Mode().Perm(), info.IsDir(), nil
}

// DiskFreeBytes is unsupported on non-Linux platforms.
func DiskFreeBytes(path string) (uint64, error) {
	return 0, errors.New("helper: disk check requires Linux")
}

// ProbeTCPBind is unsupported on non-Linux platforms.
func ProbeTCPBind(addr string) error { return errors.New("helper: port probe requires Linux") }

// RemoveFirewallTable is unsupported on non-Linux platforms.
func RemoveFirewallTable() error { return errors.New("helper: nftables cleanup requires Linux") }
