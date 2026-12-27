//go:build linux

package helper

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/core"
)

// TestOnboardingRealCoreHandshakeMatrix runs the unmodified pinned Hysteria
// Core server and client on generated H2MP config documents. It proves real
// ECH, Salamander, Gecko, BBR profiles, Reno and directional Brutal handshakes
// and negative fail-closed checks (wrong ECH config, wrong SNI, wrong obfs
// password). It needs no root and is opt-in via H2MP_CORE_INTEGRATION=1.
func TestOnboardingRealCoreHandshakeMatrix(t *testing.T) {
	if os.Getenv("H2MP_CORE_INTEGRATION") != "1" {
		t.Skip("H2MP_CORE_INTEGRATION not set; real pinned Core integration is opt-in")
	}
	coreBin := strings.TrimSpace(os.Getenv("H2MP_CORE_INTEGRATION_BIN"))
	if coreBin == "" {
		coreBin = strings.TrimSpace(os.Getenv("H2MP_M5_CORE_BIN"))
	}
	if coreBin == "" {
		coreBin = filepath.Join("..", "..", "dist", "hysteria-linux-amd64")
	}
	if _, err := os.Stat(coreBin); err != nil {
		t.Skipf("pinned core binary unavailable at %s: %v", coreBin, err)
	}

	echKey, echList, err := core.GenerateECHKeyMaterial("public.example.com", nil, 32, []string{"aes-128-gcm", "chacha20-poly1305"})
	if err != nil {
		t.Fatalf("generate ECH key material: %v", err)
	}
	_, wrongECHList, err := core.GenerateECHKeyMaterial("public.example.com", nil, 32, []string{"aes-128-gcm"})
	if err != nil {
		t.Fatalf("generate wrong ECH key material: %v", err)
	}

	scenarios := []struct {
		name       string
		input      core.ConfigInput
		clientOver func(*clientYAML)
		wantFail   bool
	}{
		{
			name: "ech-salamander-bbr-aggressive",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
					ECH: &core.ECHInput{Enabled: true, PublicName: "public.example.com", KeyPEM: echKey},
				},
				Auth:       core.AuthInput{Type: "password", Password: "real-core-password-1"},
				Obfs:       &core.ObfsInput{Type: "salamander", Password: "salamander-secret-1"},
				Congestion: &core.CongestionInput{Type: "bbr", BBRProfile: "aggressive"},
			},
			clientOver: func(c *clientYAML) {},
		},
		{
			name: "gecko-reno",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
				},
				Auth:       core.AuthInput{Type: "password", Password: "real-core-password-2"},
				Obfs:       &core.ObfsInput{Type: "gecko", Password: "gecko-secret-2", MinPacketSize: 600, MaxPacketSize: 900},
				Congestion: &core.CongestionInput{Type: "reno"},
			},
			clientOver: func(c *clientYAML) {},
		},
		{
			name: "brutal-directional-bbr-standard",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
				},
				Auth:       core.AuthInput{Type: "password", Password: "real-core-password-3"},
				Congestion: &core.CongestionInput{Type: "bbr", BBRProfile: "standard"},
				Bandwidth:  &core.BandwidthInput{UpMbps: 20, DownMbps: 10},
			},
			clientOver: func(c *clientYAML) {
				// Server upload=20 (client download), server download=10 (client upload).
				c.bandwidthUp = "10 mbps"
				c.bandwidthDown = "20 mbps"
			},
		},
		{
			name: "ignore-client-bandwidth-falls-back-to-bbr",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
				},
				Auth:                  core.AuthInput{Type: "password", Password: "real-core-password-4"},
				Congestion:            &core.CongestionInput{Type: "bbr", BBRProfile: "conservative"},
				Bandwidth:             &core.BandwidthInput{UpMbps: 20, DownMbps: 10},
				IgnoreClientBandwidth: true,
			},
			clientOver: func(c *clientYAML) {
				// Client hints differ; server ignores them and uses configured BBR.
				c.bandwidthUp = "100 mbps"
				c.bandwidthDown = "100 mbps"
			},
		},
		{
			name: "ech-wrong-config-rejected",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
					ECH: &core.ECHInput{Enabled: true, PublicName: "public.example.com", KeyPEM: echKey},
				},
				Auth: core.AuthInput{Type: "password", Password: "real-core-password-5"},
			},
			clientOver: func(c *clientYAML) {
				c.ech = wrongECHList
			},
			wantFail: true,
		},
		{
			name: "strict-sni-wrong-sni-rejected",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
				},
				Auth: core.AuthInput{Type: "password", Password: "real-core-password-6"},
			},
			clientOver: func(c *clientYAML) {
				c.sni = "wrong.example.com"
			},
			wantFail: true,
		},
		{
			name: "wrong-obfs-password-rejected",
			input: core.ConfigInput{
				Listen: "127.0.0.1:0",
				TLS: core.TLSInput{
					SNIGuard: "strict", SANs: []string{"vpn.example.com"},
				},
				Auth: core.AuthInput{Type: "password", Password: "real-core-password-7"},
				Obfs: &core.ObfsInput{Type: "gecko", Password: "correct-gecko-secret-7", MinPacketSize: 512, MaxPacketSize: 1200},
			},
			clientOver: func(c *clientYAML) {
				c.obfsPassword = "wrong-gecko-secret-7"
			},
			wantFail: true,
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			runRealCoreScenario(t, coreBin, sc.input, echList, sc.clientOver, sc.wantFail)
		})
	}
}

type clientYAML struct {
	server        string
	auth          string
	sni           string
	caPath        string
	ech           string
	obfsType      string
	obfsPassword  string
	obfsMin       int
	obfsMax       int
	congestion    string
	bbrProfile    string
	bandwidthUp   string
	bandwidthDown string
	forwardListen string
	forwardRemote string
}

func (c clientYAML) render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "server: %s\nauth: %s\ntls:\n  sni: %s\n  ca: %s\n", yamlQuote(c.server), yamlQuote(c.auth), yamlQuote(c.sni), yamlQuote(c.caPath))
	if c.ech != "" {
		fmt.Fprintf(&b, "  ech: %s\n", yamlQuote(c.ech))
	}
	if c.obfsType == "salamander" {
		fmt.Fprintf(&b, "obfs:\n  type: salamander\n  salamander:\n    password: %s\n", yamlQuote(c.obfsPassword))
	} else if c.obfsType == "gecko" {
		fmt.Fprintf(&b, "obfs:\n  type: gecko\n  gecko:\n    password: %s\n    minPacketSize: %d\n    maxPacketSize: %d\n",
			yamlQuote(c.obfsPassword), c.obfsMin, c.obfsMax)
	}
	if c.congestion != "" {
		fmt.Fprintf(&b, "congestion:\n  type: %s\n", yamlQuote(c.congestion))
		if c.congestion == "bbr" && c.bbrProfile != "" {
			fmt.Fprintf(&b, "  bbrProfile: %s\n", yamlQuote(c.bbrProfile))
		}
	}
	if c.bandwidthUp != "" || c.bandwidthDown != "" {
		b.WriteString("bandwidth:\n")
		if c.bandwidthUp != "" {
			fmt.Fprintf(&b, "  up: %s\n", yamlQuote(c.bandwidthUp))
		}
		if c.bandwidthDown != "" {
			fmt.Fprintf(&b, "  down: %s\n", yamlQuote(c.bandwidthDown))
		}
	}
	fmt.Fprintf(&b, "tcpForwarding:\n  - listen: %s\n    remote: %s\n", yamlQuote(c.forwardListen), yamlQuote(c.forwardRemote))
	return b.String()
}

func yamlQuote(v string) string {
	return strconv.Quote(v)
}

func runRealCoreScenario(t *testing.T, coreBin string, input core.ConfigInput, echList string,
	clientOver func(*clientYAML), wantFail bool) {
	t.Helper()
	now := time.Now().UTC()
	port := reserveUDPPortForCore(t)
	input.Listen = "127.0.0.1:" + strconv.Itoa(port)
	statsPort := reserveTCPPortForCore(t)
	input.TrafficStatsPort = statsPort
	if input.Auth.Type == "http" {
		t.Fatal("scenario must use static auth")
	}
	doc, err := core.GenerateConfigDocument(input, "real-core-edge", now)
	if err != nil {
		t.Fatalf("generate H2MP config document: %v", err)
	}
	dir := t.TempDir()
	tlsDir := filepath.Join(dir, "tls")
	if err := os.MkdirAll(tlsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(tlsDir, "fullchain.pem")
	keyPath := filepath.Join(tlsDir, "privkey.pem")
	if err := os.WriteFile(certPath, []byte(doc.Certificate.CertPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte(doc.Certificate.KeyPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if input.TLS.ECH != nil && input.TLS.ECH.Enabled {
		if err := os.WriteFile(filepath.Join(tlsDir, "ech-keys.pem"), []byte(doc.Input.TLS.ECH.KeyPEM), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	basePrefix := "/etc/h2mp/instances/real-core-edge"
	yamlConfig := strings.ReplaceAll(doc.ConfigYAML, basePrefix, dir)
	serverCfgPath := filepath.Join(dir, "server.yaml")
	if err := os.WriteFile(serverCfgPath, []byte(yamlConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	// Verify the server YAML actually encodes the feature under test.
	if input.Obfs != nil && !strings.Contains(yamlConfig, "obfs:") {
		t.Fatalf("server YAML missing obfs:\n%s", yamlConfig)
	}
	if input.Congestion != nil && !strings.Contains(yamlConfig, "congestion:") {
		t.Fatalf("server YAML missing congestion:\n%s", yamlConfig)
	}

	serverLog := &bytes.Buffer{}
	serverCmd := exec.Command(coreBin, "--disable-update-check", "server", "-c", serverCfgPath)
	serverCmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
	serverCmd.Stdout = serverLog
	serverCmd.Stderr = serverLog
	if err := serverCmd.Start(); err != nil {
		t.Fatalf("start pinned Core server: %v", err)
	}
	serverExited := make(chan struct{})
	var serverExitErr error
	go func() { serverExitErr = serverCmd.Wait(); close(serverExited) }()
	defer func() {
		if serverCmd.Process != nil {
			select {
			case <-serverExited:
			default:
				_ = serverCmd.Process.Kill()
				<-serverExited
			}
		}
	}()
	waitCoreServer(t, port, serverExited, &serverExitErr, serverLog, 8*time.Second)

	echoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echoLn.Close()
	go func() {
		for {
			conn, err := echoLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()
	echoAddr := echoLn.Addr().String()
	forwardPort := reserveTCPPortForCore(t)
	forwardAddr := "127.0.0.1:" + strconv.Itoa(forwardPort)

	client := clientYAML{
		server:        "127.0.0.1:" + strconv.Itoa(port),
		auth:          input.Auth.Password,
		sni:           "vpn.example.com",
		caPath:        certPath,
		obfsType:      "",
		congestion:    "",
		forwardListen: forwardAddr,
		forwardRemote: echoAddr,
	}
	if input.Obfs != nil {
		client.obfsType = input.Obfs.Type
		client.obfsPassword = input.Obfs.Password
		client.obfsMin = input.Obfs.MinPacketSize
		client.obfsMax = input.Obfs.MaxPacketSize
	}
	if input.TLS.ECH != nil && input.TLS.ECH.Enabled {
		client.ech = echList
	}
	if input.Congestion != nil {
		client.congestion = input.Congestion.Type
		client.bbrProfile = input.Congestion.BBRProfile
	}
	if input.Bandwidth != nil {
		// Directional mirror: server upload -> client download; server
		// download -> client upload.
		if input.Bandwidth.DownMbps > 0 {
			client.bandwidthUp = fmt.Sprintf("%d mbps", input.Bandwidth.DownMbps)
		}
		if input.Bandwidth.UpMbps > 0 {
			client.bandwidthDown = fmt.Sprintf("%d mbps", input.Bandwidth.UpMbps)
		}
	}
	if clientOver != nil {
		clientOver(&client)
	}
	clientCfgPath := filepath.Join(dir, "client.yaml")
	if err := os.WriteFile(clientCfgPath, []byte(client.render()), 0o600); err != nil {
		t.Fatal(err)
	}
	clientLog := &bytes.Buffer{}
	clientCmd := exec.Command(coreBin, "--disable-update-check", "client", "-c", clientCfgPath)
	clientCmd.Env = append(os.Environ(), "HYSTERIA_DISABLE_UPDATE_CHECK=1")
	clientCmd.Stdout = clientLog
	clientCmd.Stderr = clientLog
	if err := clientCmd.Start(); err != nil {
		t.Fatalf("start pinned Core client: %v", err)
	}
	clientExited := make(chan struct{})
	var clientExitErr error
	go func() { clientExitErr = clientCmd.Wait(); close(clientExited) }()
	defer func() {
		if clientCmd.Process != nil {
			select {
			case <-clientExited:
			default:
				_ = clientCmd.Process.Kill()
				<-clientExited
			}
		}
	}()

	if wantFail {
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-clientExited:
				if clientExitErr == nil {
					t.Fatalf("negative scenario unexpectedly exited cleanly; log:\n%s", clientLog.String())
				}
				return
			default:
			}
			// If forwarding listener appears, the invalid handshake was wrongly accepted.
			if conn, err := net.DialTimeout("tcp", forwardAddr, 150*time.Millisecond); err == nil {
				_ = conn.Close()
				t.Fatalf("negative scenario accepted traffic; client log:\n%s\nserver log:\n%s", clientLog.String(), serverLog.String())
			}
			time.Sleep(100 * time.Millisecond)
		}
		// Still retrying without accepting traffic is a fail-closed rejection;
		// require at least one error in the client log as evidence it reached
		// the server and was rejected rather than never starting.
		if !strings.Contains(strings.ToLower(clientLog.String()), "error") {
			t.Fatalf("negative scenario produced no rejection evidence; client log:\n%s\nserver log:\n%s", clientLog.String(), serverLog.String())
		}
		return
	}

	// Positive scenario: wait for the local tcpForwarding listener, then echo.
	deadline := time.Now().Add(10 * time.Second)
	var dialErr error
	for time.Now().Before(deadline) {
		select {
		case <-clientExited:
			t.Fatalf("client exited early: %v\nclient log:\n%s\nserver log:\n%s", clientExitErr, clientLog.String(), serverLog.String())
		default:
		}
		conn, err := net.DialTimeout("tcp", forwardAddr, 300*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			dialErr = nil
			break
		}
		dialErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if dialErr != nil {
		t.Fatalf("forwarder did not become ready: %v\nclient log:\n%s\nserver log:\n%s", dialErr, clientLog.String(), serverLog.String())
	}
	echo := func(payload string) {
		t.Helper()
		conn, err := net.DialTimeout("tcp", forwardAddr, 2*time.Second)
		if err != nil {
			t.Fatalf("dial forwarder: %v", err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
		if _, err := conn.Write([]byte(payload)); err != nil {
			t.Fatalf("write payload: %v", err)
		}
		buf := make([]byte, len(payload))
		if _, err := io.ReadFull(conn, buf); err != nil {
			t.Fatalf("read echo: %v\nclient log:\n%s\nserver log:\n%s", err, clientLog.String(), serverLog.String())
		}
		if string(buf) != payload {
			t.Fatalf("echo mismatch: got %q want %q", buf, payload)
		}
	}
	echo("h2mp-onboarding-real-core-" + strconv.Itoa(port))
	// Larger bidirectional transfer exercises flow control/bandwidth paths.
	big := strings.Repeat("0123456789abcdef", 4096) // 64 KiB
	echo(big)
}

func reserveUDPPortForCore(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	_ = pc.Close()
	return port
}

func reserveTCPPortForCore(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func waitCoreServer(t *testing.T, port int, exited <-chan struct{}, exitErr *error, log *bytes.Buffer, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	hexPort := fmt.Sprintf(":%04X", port)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatalf("Core server exited early: %v\nlog:\n%s", *exitErr, log.String())
		default:
		}
		data, err := os.ReadFile("/proc/net/udp")
		if err == nil && strings.Contains(string(data), hexPort) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("Core server did not bind UDP port %d\nlog:\n%s", port, log.String())
}
