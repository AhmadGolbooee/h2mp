package postgres_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/server"
	"h2mp.local/h2mp/internal/store/migrations"
)

func TestPostgresCentralizedServerProfileAndRemoteEnrollmentToken(t *testing.T) {
	ctx := context.Background()
	_, dsn := createSchema(t)
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	if _, err := crypto.GenerateMasterKeyFile(keyPath); err != nil {
		t.Fatal(err)
	}
	cfg := server.DefaultConfig()
	cfg.ListenAddr = "127.0.0.1:18080"
	cfg.DBDriver = "postgres"
	cfg.PostgresDSN = dsn
	cfg.MasterKeyPath = keyPath
	cfg.AppConfig = app.DefaultConfig()
	cfg.AppConfig.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	cfg.AppConfig.BackupDir = filepath.Join(dir, "backups")
	cfg.AppConfig.RestoreDir = filepath.Join(dir, "restore")
	srv, err := server.New(ctx, cfg)
	if err != nil {
		t.Fatalf("new postgres server: %v", err)
	}
	defer func() { _ = srv.Close() }()
	if srv.DataStore().Dialect() != migrations.DialectPostgres {
		t.Fatalf("dialect=%s want postgres", srv.DataStore().Dialect())
	}
	if version, err := srv.DataStore().SchemaVersion(ctx); err != nil || version != 10 {
		t.Fatalf("schema version=%d err=%v want 10", version, err)
	}
	boot, err := srv.Service().Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatalf("bootstrap postgres: %v", err)
	}
	login, err := srv.Service().Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := srv.Service().AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := srv.Service().ChangePassword(ctx, principal, boot.OneTimePassword, "Postgres-Owner-Pass-2026!")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = srv.Service().AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	view, err := srv.Service().CreateRemoteServer(ctx, principal, app.CreateRemoteServerInput{Name: "pg-edge"})
	if err != nil {
		t.Fatalf("create remote server over postgres: %v", err)
	}
	token, err := srv.Service().CreateEnrollmentToken(ctx, principal, domain.ID(view.ServerID), time.Minute)
	if err != nil || token.Token == "" {
		t.Fatalf("create enrollment token over postgres: %+v err=%v", token, err)
	}
	// Persisted node/token are visible through the PostgreSQL-backed store.
	scope, _ := domain.NewTenantScope(boot.TenantID)
	servers, err := srv.DataStore().Servers().List(ctx, scope, 100)
	if err != nil || len(servers) != 1 || servers[0].Kind != "remote" {
		t.Fatalf("postgres server list: %+v err=%v", servers, err)
	}
	creds, err := srv.DataStore().AgentCredentials().ListByServer(ctx, scope, servers[0].ID)
	if err != nil || len(creds) != 1 || creds[0].Kind != "enrollment_token" || creds[0].TokenHash == nil {
		t.Fatalf("postgres credentials: %+v err=%v", creds, err)
	}
}
