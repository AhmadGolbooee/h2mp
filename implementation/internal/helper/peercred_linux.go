//go:build linux

package helper

import (
	"fmt"
	"net"
	"time"

	"golang.org/x/sys/unix"
)

// PeerCred is the kernel-provided peer identity for a Unix socket.
type PeerCred struct {
	PID int32
	UID uint32
	GID uint32
}

func peerCredential(conn *net.UnixConn) (PeerCred, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return PeerCred{}, err
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return PeerCred{}, err
	}
	if credErr != nil {
		return PeerCred{}, credErr
	}
	if cred == nil {
		return PeerCred{}, fmt.Errorf("empty peer credentials")
	}
	return PeerCred{PID: cred.Pid, UID: cred.Uid, GID: cred.Gid}, nil
}

func liveSocket(path string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
