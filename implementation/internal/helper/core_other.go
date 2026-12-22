//go:build !linux

package helper

import (
	"context"
	"errors"

	"h2mp.local/h2mp/internal/core"
)

func prepareCoreRootDirs(string, *int) error { return nil }

func (s *Server) verifyCoreBinary(ctx context.Context) (any, *RPCError) {
	return nil, rpcErr(CodeUnavailable, "core binary verification requires Linux")
}

// VerifyCoreBinary is unsupported on non-Linux platforms.
func VerifyCoreBinary(path string) (core.BinaryIdentity, error) {
	return core.BinaryIdentity{}, errors.New("helper: core verification requires Linux")
}

// InstallCore is unsupported on non-Linux platforms.
func InstallCore(string, string) (core.BinaryIdentity, error) {
	return core.BinaryIdentity{}, errors.New("helper: core install requires Linux")
}
