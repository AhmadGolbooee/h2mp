//go:build !linux

package agent

import (
	"errors"
	"net"
)

func agentPeerCredential(net.Conn) (uint32, uint32, error) {
	return 0, 0, errors.New("peer credentials unsupported on this platform")
}

func agentCurrentEUID() uint32 { return 0 }
