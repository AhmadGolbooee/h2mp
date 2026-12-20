//go:build !linux

package helper

import "context"

func (s *Server) writeFile(ctx context.Context, op string, params writeParams) (any, *RPCError) {
	return nil, rpcErr(CodeUnavailable, "file operations require Linux")
}
