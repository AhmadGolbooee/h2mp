//go:build linux

package agent

import (
	"fmt"
	"os"
)

func checkConfigFileMode(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("config: stat: %w", err)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("config: file must not be group/world writable")
	}
	return nil
}

func verifyStateDirMode(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("state: stat: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("state: %s is not a safe directory", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("state: directory must have mode 0700")
	}
	return nil
}
