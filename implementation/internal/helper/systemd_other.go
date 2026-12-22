//go:build !linux

package helper

import (
	"context"
	"errors"
)

func (s *Server) service(ctx context.Context, op, instance string) (any, *RPCError) {
	return nil, rpcErr(CodeUnavailable, "systemd operations require Linux")
}

func executablePath(path string) bool { return false }

// Systemctl is unsupported on non-Linux platforms.
func Systemctl(action, unit string) error {
	return errors.New("helper: systemd operations require Linux")
}

// SystemctlActive is unsupported on non-Linux platforms.
func SystemctlActive(unit string) (bool, error) {
	return false, errors.New("helper: systemd operations require Linux")
}

// SystemctlVersion is unsupported on non-Linux platforms.
func SystemctlVersion() (string, error) {
	return "", errors.New("helper: systemd version check requires Linux")
}
