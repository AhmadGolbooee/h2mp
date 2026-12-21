package helper

import (
	"context"
	"net"
	"strconv"
)

type networkPortCheckParams struct {
	Protocol string `json:"protocol"`
	Ports    []int  `json:"ports"`
}

type networkPortResult struct {
	Port  int    `json:"port"`
	State string `json:"state"`
}

// networkPortCheck performs a bounded local bind probe. A successful bind is
// immediately closed. This is a read-only availability probe from the Helper's
// perspective; it never keeps a listener or changes host configuration.
func (s *Server) networkPortCheck(ctx context.Context, raw any) (any, *RPCError) {
	var p networkPortCheckParams
	if err := decodeParams(raw, &p); err != nil {
		return nil, rpcErr(CodeInvalidParams, "invalid port check params")
	}
	if p.Protocol != "udp" && p.Protocol != "tcp" {
		return nil, rpcErr(CodeInvalidParams, "protocol must be udp or tcp")
	}
	if len(p.Ports) < 1 || len(p.Ports) > 64 {
		return nil, rpcErr(CodeInvalidParams, "ports must contain 1-64 entries")
	}
	seen := map[int]bool{}
	for _, port := range p.Ports {
		if port < 1 || port > 65535 || seen[port] {
			return nil, rpcErr(CodeInvalidParams, "invalid or duplicate port")
		}
		seen[port] = true
	}
	results := make([]networkPortResult, 0, len(p.Ports))
	for _, port := range p.Ports {
		if err := ctx.Err(); err != nil {
			return nil, rpcErr(CodeTimeout, "port check canceled")
		}
		state := "available"
		addr := ":" + strconv.Itoa(port)
		if p.Protocol == "udp" {
			conn, err := net.ListenPacket("udp", addr)
			if err != nil {
				state = "unavailable"
			} else {
				_ = conn.Close()
			}
		} else {
			listener, err := net.Listen("tcp", addr)
			if err != nil {
				state = "unavailable"
			} else {
				_ = listener.Close()
			}
		}
		results = append(results, networkPortResult{Port: port, State: state})
	}
	return map[string]any{"protocol": p.Protocol, "results": results}, nil
}
