//go:build !linux

package authd

import (
	"errors"
	"net"
)

func peerCredential(net.Conn) (uint32, uint32, error) {
	return 0, 0, errors.New("peer credentials unsupported on this platform")
}

func currentEUID() uint32 { return 0 }
