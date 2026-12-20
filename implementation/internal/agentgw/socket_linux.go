//go:build linux

package agentgw

import (
	"fmt"
	"os"
)

func verifySocketDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("agent socket directory is not a safe directory")
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("agent socket directory is group/world writable")
	}
	return nil
}
