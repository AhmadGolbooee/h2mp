package server

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentSocketDisabledByDefaultAndConfigValidation(t *testing.T) {
	ctx := context.Background()
	cfg, _ := testServerConfig(t)
	srv, err := New(ctx, cfg)
	if err != nil {
		t.Fatalf("default server: %v", err)
	}
	if srv.AgentServer() != nil {
		t.Fatal("agent socket must be disabled by default")
	}
	_ = srv.Close()

	// Enabling the socket without an allowed peer UID fails closed.
	bad := cfg
	bad.DBPath = filepath.Join(t.TempDir(), "bad.db")
	bad.AgentSocketPath = filepath.Join(t.TempDir(), "agent.sock")
	if _, err := New(ctx, bad); err == nil || !strings.Contains(err.Error(), "allowed peer UID") {
		t.Fatalf("agent socket without allowed UID accepted: %v", err)
	}
	// With allowed UID the adapter is constructed (socket binding happens on Serve/Start).
	good := bad
	good.DBPath = filepath.Join(t.TempDir(), "good.db")
	uid := uint32(65534)
	good.AgentAllowedUID = &uid
	goodSrv, err := New(ctx, good)
	if err != nil {
		t.Fatalf("agent socket server: %v", err)
	}
	defer goodSrv.Close()
	if goodSrv.AgentServer() == nil || goodSrv.AgentServer().SocketPath() != good.AgentSocketPath {
		t.Fatalf("agent server not configured: %+v", goodSrv.AgentServer())
	}
}
