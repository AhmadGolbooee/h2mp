// Command e2e-server is a test-only fixture that starts a real H2MP control
// plane with SQLite and embedded SPA for Playwright end-to-end tests. It is not
// a production entrypoint.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/server"
)

func main() {
	addr := os.Getenv("H2MP_E2E_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18080"
	}
	password := os.Getenv("H2MP_E2E_PASSWORD")
	if password == "" {
		password = "e2e-owner-passphrase-123"
	}
	dir, err := os.MkdirTemp("", "h2mp-e2e-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)
	masterPath := filepath.Join(dir, "master.key")
	if _, err := crypto.GenerateMasterKeyFile(masterPath); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: master key: %v\n", err)
		os.Exit(1)
	}
	// Use random bootstrap secret internally and change it immediately to the
	// documented test-only password before the server accepts traffic.
	bootstrapBytes := make([]byte, 24)
	_, _ = rand.Read(bootstrapBytes)
	bootstrapPassword := hex.EncodeToString(bootstrapBytes)

	logBuffer := logging.NewBuffer(500)
	logger, err := logging.New(os.Stderr, logging.Options{Level: "error", Service: "h2mp-e2e", Version: "0.9.0-m9"})
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: logger: %v\n", err)
		os.Exit(1)
	}
	appCfg := app.DefaultConfig()
	appCfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	appCfg.BootstrapTTL = 15 * time.Minute
	appCfg.SessionIdleTimeout = time.Hour
	appCfg.SessionAbsoluteTimeout = 12 * time.Hour
	appCfg.BackupDir = filepath.Join(dir, "backups")
	appCfg.RestoreDir = filepath.Join(dir, "restore-workspace")
	cfg := server.DefaultConfig()
	cfg.ListenAddr = addr
	cfg.DBPath = filepath.Join(dir, "h2mp.db")
	cfg.MasterKeyPath = masterPath
	cfg.Logger = logger
	cfg.LogBuffer = logBuffer
	cfg.AppConfig = appCfg
	cfg.Version = "0.9.0-m9"
	ctx := context.Background()
	srv, err := server.New(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: new: %v\n", err)
		os.Exit(1)
	}
	svc := srv.Service()
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{TenantSlug: "default", TenantName: "E2E Tenant", AdminUsername: "owner", AdminDisplayName: "E2E Owner"})
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: bootstrap: %v\n", err)
		os.Exit(1)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: "owner", Password: boot.OneTimePassword})
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: login bootstrap: %v\n", err)
		os.Exit(1)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: authenticate bootstrap session: %v\n", err)
		os.Exit(1)
	}
	if _, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, password); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: change bootstrap password: %v\n", err)
		os.Exit(1)
	}
	if _, err := svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.9.0-m9", "linux", "amd64", ops.Capabilities()); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: ensure local agent: %v\n", err)
		os.Exit(1)
	}
	configInput, err := core.ParseConfigInput([]byte(`{
		"listen": ":24443",
		"tls": {"sni_guard": "strict", "sans": ["vpn.example.com"]},
		"auth": {"type": "password", "password": "e2e-core-password"},
		"traffic_stats_port": 29001
	}`))
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: parse instance config: %v\n", err)
		os.Exit(1)
	}
	instance, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{Name: "e2e-node", Config: configInput})
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: seed instance: %v\n", err)
		os.Exit(1)
	}
	if _, err := svc.CreateAccessProfile(ctx, principal, app.AccessProfileInput{
		Name: "E2E Default", Description: "E2E access profile",
		ClientTemplate:      `{"name":"e2e","server":"vpn.example.com","alpn":["h3"]}`,
		SubscriptionFormats: []string{"uri", "clash", "singbox", "json", "xray", "singbox-full", "mihomo"},
		InstanceIDs:         []string{string(instance.Instance.ID)}, IsDefault: true,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: seed access profile: %v\n", err)
		os.Exit(1)
	}
	if err := svc.InitializeTenantAutomation(ctx, boot.TenantID); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-server: automation: %v\n", err)
		os.Exit(1)
	}
	_ = bootstrapPassword
	fmt.Fprintf(os.Stderr, "e2e-server listening on %s\n", addr)
	if err := srv.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "e2e-server: run: %v\n", err)
		os.Exit(1)
	}
}
