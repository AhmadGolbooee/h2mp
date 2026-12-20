//go:build !linux

package agent

import (
	"fmt"
	"os"
)

func checkConfigFileMode(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return fmt.Errorf("config: stat: %w", err)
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
	return nil
}
