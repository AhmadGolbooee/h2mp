package server

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestCentralizedServerStartsRemoteAgentGatewayAndEnrollsAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, dir := testServerConfig(t)
	cfg.Clock = domain.SystemClock{}
	certPath, keyPath := writeSelfSignedCert(t, dir)
	cfg.TLSCertFile = certPath
	cfg.TLSKeyFile = keyPath
	cfg.AgentListenAddr = "127.0.0.1:" + itoa(freeTCPPort(t))
	cfg.AgentCADir = filepath.Join(dir, "agent-ca")
	cfg.AgentCertificateTTL = time.Hour
	cfg.AgentRotationOverlap = time.Hour
	srv, err := New(ctx, cfg)
	if err != nil {
		t.Fatalf("new centralized server: %v", err)
	}
	defer func() { _ = srv.Close() }()
	boot, err := srv.Service().Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := srv.Service().Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := srv.Service().AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := srv.Service().ChangePassword(ctx, principal, boot.OneTimePassword, "M12-Server-Owner-Pass-2026!")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = srv.Service().AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	view, err := srv.Service().CreateRemoteServer(ctx, principal, app.CreateRemoteServerInput{Name: "server-wiring"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := srv.Service().CreateEnrollmentToken(ctx, principal, domain.ID(view.ServerID), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	mainLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveCtx, stop := context.WithCancel(ctx)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(serveCtx, mainLn) }()
	agentAddr := cfg.AgentListenAddr
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, dialErr := net.DialTimeout("tcp", agentAddr, 200*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("remote Agent listener not ready: %v", dialErr)
		}
		time.Sleep(25 * time.Millisecond)
	}
	agentDir := t.TempDir()
	tokenPath := filepath.Join(agentDir, "enroll.token")
	if err := os.WriteFile(tokenPath, []byte(token.Token), 0o600); err != nil {
		t.Fatal(err)
	}
	agentCfg := agent.Config{
		Mode: "remote", ControlPlaneURL: "https://" + agentAddr,
		TLSCAFile: certPath, TLSCertFile: filepath.Join(agentDir, "agent.crt"), TLSKeyFile: filepath.Join(agentDir, "agent.key"),
		EnrollmentTokenFile: tokenPath, HelperSocket: filepath.Join(agentDir, "helper.sock"), StateDir: filepath.Join(agentDir, "state"),
		RequestTimeoutSeconds: 5, HelperTimeoutSeconds: 5, HeartbeatIntervalSeconds: 15, PollWaitSeconds: 0, MaxBackoffSeconds: 10, LogLevel: "info",
	}
	if _, err := agent.EnrollRemote(ctx, agentCfg); err != nil {
		t.Fatalf("enroll against real server listener: %v", err)
	}
	client, err := agent.NewRemoteHTTPClient(agentCfg, 5*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	hb, err := client.Heartbeat(ctx, "", agentproto.HeartbeatRequest{Sequence: 1, AgentVersion: "m12-test", ProtocolVersion: agentproto.ProtocolVersion, Capabilities: ops.Capabilities()})
	if err != nil || hb.AgentID == "" || hb.ServerID != view.ServerID {
		t.Fatalf("heartbeat through real server listener: %+v err=%v", hb, err)
	}
	stop()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("server serve exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
