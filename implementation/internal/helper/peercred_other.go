//go:build !linux

package helper

import (
	"fmt"
	"net"
	"time"
)

// PeerCred is only available on Linux; the helper is a Linux production service.
type PeerCred struct {
	PID int32
	UID uint32
	GID uint32
}

func peerCredential(conn *net.UnixConn) (PeerCred, error) {
	return PeerCred{}, fmt.Errorf("peer credentials are not supported on this platform")
}

func liveSocket(path string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
