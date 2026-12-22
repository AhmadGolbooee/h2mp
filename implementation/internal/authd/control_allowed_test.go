package authd

import (
	"net"
	"testing"
)

func TestControlPeerAllowedSupportsMultipleUIDs(t *testing.T) {
	uid := uint32(200)
	d := &Daemon{
		controlAllowedUIDs: map[uint32]struct{}{100: {}, 200: {}},
		peerCred: func(net.Conn) (uint32, uint32, error) {
			return uid, uid, nil
		},
	}
	if !d.controlPeerAllowed(nil) {
		t.Fatal("allowed second UID was denied")
	}
	uid = 100
	if !d.controlPeerAllowed(nil) {
		t.Fatal("allowed first UID was denied")
	}
	uid = 300
	if d.controlPeerAllowed(nil) {
		t.Fatal("unlisted UID was allowed")
	}
}
