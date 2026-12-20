//go:build !linux

package agentgw

import (
	"errors"
	"net"
)

func peerCredential(net.Conn) (uint32, uint32, error) {
	return 0, 0, errors.New("peer credentials are only supported on Linux")
}
