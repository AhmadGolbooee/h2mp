//go:build !linux

package helper

import "context"

func (s *Server) service(ctx context.Context, op, instance string) (any, *RPCError) {
	return nil, rpcErr(CodeUnavailable, "systemd operations require Linux")
}

func executablePath(path string) bool { return false }
