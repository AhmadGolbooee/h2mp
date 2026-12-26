//go:build !linux

package helper

import "context"

func (s *Server) firewall(ctx context.Context, op string, rawParams any) (any, *RPCError) {
	return nil, rpcErr(CodeUnavailable, "firewall operations require Linux")
}

func (s *Server) restoreFirewallOnStartup() {}
