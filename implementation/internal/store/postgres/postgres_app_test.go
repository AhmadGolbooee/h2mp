package postgres_test

import (
	"context"
	"encoding/base32"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/testutil"
)

func TestPostgresConcurrentLastOwnerRemovalKeepsAnOwner(t *testing.T) {
	ctx := context.Background()
	_, dsn := createSchema(t)
	clock := testutil.NewFixedClock(fixedNow())
	st, err := postgres.Open(ctx, dsn, store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "pg-test"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	ownerLogin, err := svc.Login(ctx, app.LoginInput{Username: "owner", Password: boot.OneTimePassword})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := svc.AuthenticateSession(ctx, ownerLogin.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := svc.ChangePassword(ctx, owner, boot.OneTimePassword, "pg-owner-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	owner, err = svc.AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := svc.ListRoles(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	var ownerRoleID domain.ID
	for _, role := range roles {
		if role.Role.Name == "Owner" {
			ownerRoleID = role.Role.ID
		}
	}
	if ownerRoleID == "" {
		t.Fatal("Owner role missing")
	}
	secondAdmin, oneTime, err := svc.CreateAdmin(ctx, owner, app.CreateAdminInput{Username: "pg-concurrent-owner", RoleIDs: []domain.ID{ownerRoleID}})
	if err != nil {
		t.Fatal(err)
	}
	secondLogin, err := svc.Login(ctx, app.LoginInput{Username: "pg-concurrent-owner", Password: oneTime})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.AuthenticateSession(ctx, secondLogin.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		results <- svc.DisableAdmin(ctx, owner, secondAdmin.ID)
	}()
	go func() {
		defer wg.Done()
		results <- svc.DisableAdmin(ctx, second, boot.AdministratorID)
	}()
	wg.Wait()
	close(results)
	successes, failures := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			failures++
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("concurrent PG last-owner removal successes=%d failures=%d; want exactly one success and one rejection", successes, failures)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	holders, err := st.Roles().CountRoleHolders(ctx, scope, ownerRoleID)
	if err != nil {
		t.Fatal(err)
	}
	if holders < 1 {
		t.Fatalf("concurrent PG removal left no active Owner (holders=%d)", holders)
	}
}

func TestPostgresTOTPEnvelopeAndRewrapWithAppService(t *testing.T) {
	ctx := context.Background()
	_, dsn := createSchema(t)
	clock := testutil.NewFixedClock(fixedNow())
	st, err := postgres.Open(ctx, dsn, store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	cfg.RecoveryCodeCount = 4
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "pg-test"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: "owner", Password: boot.OneTimePassword})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	const newPassword = "pg-owner-passphrase"
	changed, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, newPassword)
	if err != nil {
		t.Fatal(err)
	}
	principal, err = svc.AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := svc.SetupTOTP(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.SecretBase32)
	if err != nil {
		t.Fatal(err)
	}
	code := crypto.TOTPCodeForCounter(secret, uint64(clock.Now().UTC().Unix()/30))
	recovery, err := svc.EnableTOTP(ctx, principal, code)
	if err != nil || len(recovery) != 4 {
		t.Fatalf("enable TOTP: codes=%d err=%v", len(recovery), err)
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)
	admin, err := st.Administrators().Get(ctx, scope, boot.AdministratorID)
	if err != nil {
		t.Fatal(err)
	}
	if len(admin.TOTPSecretCiphertext) == 0 {
		t.Fatal("TOTP ciphertext not persisted in PostgreSQL")
	}
	aad := app.SecretAAD(admin.TenantID, admin.ID, "totp_secret")
	plain, err := svc.DecryptSecret(admin.TOTPSecretCiphertext, aad)
	if err != nil || string(plain) != string(secret) {
		t.Fatalf("decrypt PostgreSQL TOTP ciphertext: err=%v", err)
	}
	newMaster, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rewrapped, err := svc.RewrapSecret(admin.TOTPSecretCiphertext, aad, newMaster)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DecryptSecret(rewrapped, aad); err == nil {
		t.Fatal("rewrapped PostgreSQL ciphertext decrypted with old master")
	}
	admin.TOTPSecretCiphertext = rewrapped
	admin.UpdatedAt = clock.Now().UTC()
	admin.Version++
	if err := st.Administrators().Update(ctx, scope, admin); err != nil {
		t.Fatal(err)
	}
	rotated, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: newMaster, Config: cfg, Version: "pg-test"})
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(30 * time.Second)
	login2, err := rotated.Login(ctx, app.LoginInput{Username: "owner", Password: newPassword})
	if err != nil || !login2.RequiresTOTP {
		t.Fatalf("login with rotated master: %+v err=%v", login2, err)
	}
	nextCode := crypto.TOTPCodeForCounter(secret, uint64(clock.Now().UTC().Unix()/30))
	verified, err := rotated.VerifyTOTP(ctx, login2.ChallengeID, nextCode, "", "")
	if err != nil || verified.SessionToken == "" {
		t.Fatalf("verify TOTP with rotated master: %v", err)
	}
}
