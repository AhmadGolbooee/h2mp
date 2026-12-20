package app_test

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func decodeTOTPSecret(t *testing.T, encoded string) []byte {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(encoded)
	testutil.RequireNoError(t, err, "decode totp secret")
	return secret
}

func totpCode(t *testing.T, encodedSecret string, now time.Time, offsetSteps int) string {
	t.Helper()
	secret := decodeTOTPSecret(t, encodedSecret)
	counter := uint64(now.UTC().Unix()/30) + uint64(offsetSteps)
	return crypto.TOTPCodeForCounter(secret, counter)
}

func TestTOTPSetupEnableReplayRecoveryAndDisable(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	newPassword := "totp-owner-passphrase"
	first := e.changeBootstrapPassword(e.login("owner", boot.OneTimePassword).SessionToken, boot.OneTimePassword, newPassword)
	principal, err := e.svc.AuthenticateSession(e.ctx, first.SessionToken)
	testutil.RequireNoError(t, err, "authenticate")

	setup, err := e.svc.SetupTOTP(e.ctx, principal)
	testutil.RequireNoError(t, err, "setup totp")
	if setup.SecretBase32 == "" || !strings.HasPrefix(setup.ProvisioningURI, "otpauth://totp/") {
		t.Fatalf("unexpected totp setup: %+v", setup)
	}
	if strings.Contains(setup.ProvisioningURI, setup.SecretBase32) == false {
		t.Fatal("provisioning URI missing secret")
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)
	admin, err := e.st.Administrators().Get(e.ctx, scope, boot.AdministratorID)
	testutil.RequireNoError(t, err, "get admin")
	if admin.TOTPEnabled {
		t.Fatal("TOTP enabled before verification")
	}
	if len(admin.TOTPSecretCiphertext) == 0 || strings.Contains(string(admin.TOTPSecretCiphertext), setup.SecretBase32) {
		t.Fatal("TOTP secret not encrypted at rest")
	}
	rawSecret := decodeTOTPSecret(t, setup.SecretBase32)
	if strings.Contains(string(admin.TOTPSecretCiphertext), string(rawSecret)) {
		t.Fatal("TOTP secret plaintext found in ciphertext")
	}
	aad := app.SecretAAD(admin.TenantID, admin.ID, "totp_secret")
	plain, err := e.svc.DecryptSecret(admin.TOTPSecretCiphertext, aad)
	testutil.RequireNoError(t, err, "decrypt stored TOTP secret")
	if string(plain) != string(rawSecret) {
		t.Fatal("decrypted TOTP secret mismatch")
	}
	wrongAAD := app.SecretAAD(admin.TenantID, mustID(t), "totp_secret")
	if _, err := e.svc.DecryptSecret(admin.TOTPSecretCiphertext, wrongAAD); err == nil {
		t.Fatal("TOTP ciphertext decrypted with wrong record AAD")
	}

	// Wrong code cannot enable.
	if _, err := e.svc.EnableTOTP(e.ctx, principal, "000000"); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("wrong enable code accepted: %v", err)
	}
	code := totpCode(t, setup.SecretBase32, e.clock.Now(), 0)
	recoveryCodes, err := e.svc.EnableTOTP(e.ctx, principal, code)
	testutil.RequireNoError(t, err, "enable totp")
	if len(recoveryCodes) != e.cfg.RecoveryCodeCount {
		t.Fatalf("expected %d recovery codes, got %d", e.cfg.RecoveryCodeCount, len(recoveryCodes))
	}
	seenCodes := map[string]bool{}
	for _, rc := range recoveryCodes {
		if len(rc) < 12 || seenCodes[rc] {
			t.Fatalf("invalid/duplicate recovery code")
		}
		seenCodes[rc] = true
	}
	admin, err = e.st.Administrators().Get(e.ctx, scope, boot.AdministratorID)
	testutil.RequireNoError(t, err, "reload admin")
	if !admin.TOTPEnabled || admin.TOTPLastCounter == nil {
		t.Fatalf("TOTP not enabled/counter missing: %+v", admin)
	}
	rows, err := e.st.DB().QueryContext(e.ctx, `SELECT code_hash FROM admin_recovery_codes WHERE administrator_id = ?`, string(boot.AdministratorID))
	testutil.RequireNoError(t, err, "query recovery codes")
	hashCount := 0
	for rows.Next() {
		var hash string
		testutil.RequireNoError(t, rows.Scan(&hash), "scan recovery hash")
		hashCount++
		for _, rc := range recoveryCodes {
			if strings.EqualFold(hash, rc) || hash == rc {
				t.Fatal("recovery code stored in plaintext")
			}
		}
		if len(hash) != 64 {
			t.Fatalf("recovery hash unexpected length %d", len(hash))
		}
	}
	rows.Close()
	if hashCount != len(recoveryCodes) {
		t.Fatalf("recovery hashes=%d want %d", hashCount, len(recoveryCodes))
	}
	unused, err := e.st.Administrators().CountUnusedRecoveryCodes(e.ctx, scope, boot.AdministratorID)
	testutil.RequireNoError(t, err, "count unused recovery codes")
	testutil.RequireEqual(t, unused, len(recoveryCodes), "unused recovery codes")

	// Advance to the next TOTP step: the enable code's counter is consumed.
	e.clock.Advance(30 * time.Second)
	code = totpCode(t, setup.SecretBase32, e.clock.Now(), 0)

	// Password login now yields a pending challenge, not a session.
	login, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: newPassword})
	testutil.RequireNoError(t, err, "password stage login")
	if !login.RequiresTOTP || login.ChallengeID == "" || login.SessionToken != "" {
		t.Fatalf("expected pending TOTP challenge: %+v", login)
	}
	if _, err := e.svc.VerifyTOTP(e.ctx, login.ChallengeID, "000000", "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("wrong TOTP accepted: %v", err)
	}
	// Replayed/old code from the enable step is rejected by monotonic counter.
	verify, err := e.svc.VerifyTOTP(e.ctx, login.ChallengeID, code, "192.0.2.20", "agent")
	testutil.RequireNoError(t, err, "verify totp")
	if verify.SessionToken == "" || verify.CSRFSecret == "" || !strings.Contains(string(verify.Session.AuthMethod), "totp") {
		t.Fatalf("unexpected TOTP verify result: %+v", verify)
	}
	// Challenge is single-use.
	if _, err := e.svc.VerifyTOTP(e.ctx, login.ChallengeID, code, "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("consumed challenge reused: %v", err)
	}
	// Same TOTP code cannot be replayed in a new login challenge.
	e.clock.Advance(5 * time.Second)
	loginReplay, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: newPassword})
	testutil.RequireNoError(t, err, "login for replay")
	if _, err := e.svc.VerifyTOTP(e.ctx, loginReplay.ChallengeID, code, "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("replayed TOTP code accepted: %v", err)
	}
	// Recovery code completes login exactly once.
	recoveryCode := recoveryCodes[0]
	verifyRecovery, err := e.svc.VerifyTOTP(e.ctx, loginReplay.ChallengeID, strings.ToLower(recoveryCode), "", "")
	testutil.RequireNoError(t, err, "verify recovery code")
	if verifyRecovery.SessionToken == "" {
		t.Fatal("recovery login did not issue session")
	}
	unused, err = e.st.Administrators().CountUnusedRecoveryCodes(e.ctx, scope, boot.AdministratorID)
	testutil.RequireNoError(t, err, "count unused after recovery")
	testutil.RequireEqual(t, unused, len(recoveryCodes)-1, "recovery code consumption")
	loginReuse, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: newPassword})
	testutil.RequireNoError(t, err, "login for recovery reuse")
	if _, err := e.svc.VerifyTOTP(e.ctx, loginReuse.ChallengeID, recoveryCode, "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("reused recovery code accepted: %v", err)
	}
	// Challenge expiry.
	e.clock.Advance(e.cfg.TOTPChallengeTTL + time.Second)
	newCode := totpCode(t, setup.SecretBase32, e.clock.Now(), 0)
	if _, err := e.svc.VerifyTOTP(e.ctx, loginReuse.ChallengeID, newCode, "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("expired challenge accepted: %v", err)
	}

	// Disable requires password + fresh TOTP code (advance past last used counter).
	sessionPrincipal, err := e.svc.AuthenticateSession(e.ctx, verifyRecovery.SessionToken)
	testutil.RequireNoError(t, err, "auth recovery session")
	if err := e.svc.DisableTOTP(e.ctx, sessionPrincipal, "wrong-password-value", newCode); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("disable with wrong password: %v", err)
	}
	if err := e.svc.DisableTOTP(e.ctx, sessionPrincipal, newPassword, newCode); err != nil {
		t.Fatalf("disable totp: %v", err)
	}
	admin, err = e.st.Administrators().Get(e.ctx, scope, boot.AdministratorID)
	testutil.RequireNoError(t, err, "reload disabled admin")
	if admin.TOTPEnabled || admin.TOTPSecretCiphertext != nil || admin.TOTPLastCounter != nil {
		t.Fatalf("TOTP state not cleared: %+v", admin)
	}
	unused, _ = e.st.Administrators().CountUnusedRecoveryCodes(e.ctx, scope, boot.AdministratorID)
	testutil.RequireEqual(t, unused, 0, "recovery codes removed on disable")
	plainLogin, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: newPassword})
	testutil.RequireNoError(t, err, "login after disable")
	if plainLogin.RequiresTOTP || plainLogin.SessionToken == "" {
		t.Fatalf("TOTP still required after disable: %+v", plainLogin)
	}
	events := e.allAuditEvents()
	secrets := append([]string{boot.OneTimePassword, newPassword, setup.SecretBase32, login.ChallengeID, loginReplay.ChallengeID, loginReuse.ChallengeID}, recoveryCodes...)
	assertNoSecretInAudit(t, events, secrets...)
}

func TestTOTPChallengeAttemptsExhausted(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	newPassword := "attempts-owner-passphrase"
	first := e.changeBootstrapPassword(e.login("owner", boot.OneTimePassword).SessionToken, boot.OneTimePassword, newPassword)
	principal, _ := e.svc.AuthenticateSession(e.ctx, first.SessionToken)
	setup, err := e.svc.SetupTOTP(e.ctx, principal)
	testutil.RequireNoError(t, err, "setup totp")
	code := totpCode(t, setup.SecretBase32, e.clock.Now(), 0)
	if _, err := e.svc.EnableTOTP(e.ctx, principal, code); err != nil {
		t.Fatalf("enable totp: %v", err)
	}
	login, err := e.svc.Login(e.ctx, app.LoginInput{Username: "owner", Password: newPassword})
	testutil.RequireNoError(t, err, "login password")
	if !login.RequiresTOTP {
		t.Fatal("expected TOTP challenge")
	}
	for i := 0; i < e.cfg.TOTPChallengeAttempts; i++ {
		if _, err := e.svc.VerifyTOTP(e.ctx, login.ChallengeID, "999999", "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
			t.Fatalf("attempt %d wrong code err=%v", i+1, err)
		}
	}
	// Counter advanced past used enable code; use next step code still valid time-wise.
	e.clock.Advance(30 * time.Second)
	validCode := totpCode(t, setup.SecretBase32, e.clock.Now(), 0)
	if _, err := e.svc.VerifyTOTP(e.ctx, login.ChallengeID, validCode, "", ""); !domain.IsCode(err, domain.ProblemUnauthenticated) {
		t.Fatalf("exhausted challenge accepted correct code: %v", err)
	}
	// Challenges are rate limited per account via audit outcome failure.
	events := e.allAuditEvents()
	failures := 0
	for _, ev := range events {
		if ev.Action == "auth.totp_verify" && ev.Outcome == domain.AuditFailure {
			failures++
		}
	}
	if failures == 0 {
		t.Fatal("TOTP failures were not audited")
	}
}

func TestTOTPSecretRewrapWithNewMasterKey(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	newPassword := "rewrap-owner-passphrase"
	first := e.changeBootstrapPassword(e.login("owner", boot.OneTimePassword).SessionToken, boot.OneTimePassword, newPassword)
	principal, _ := e.svc.AuthenticateSession(e.ctx, first.SessionToken)
	setup, err := e.svc.SetupTOTP(e.ctx, principal)
	testutil.RequireNoError(t, err, "setup totp")
	code := totpCode(t, setup.SecretBase32, e.clock.Now(), 0)
	if _, err := e.svc.EnableTOTP(e.ctx, principal, code); err != nil {
		t.Fatalf("enable totp: %v", err)
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)
	admin, err := e.st.Administrators().Get(e.ctx, scope, boot.AdministratorID)
	testutil.RequireNoError(t, err, "get admin")
	aad := app.SecretAAD(admin.TenantID, admin.ID, "totp_secret")
	newMaster, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "new master")
	rewrapped, err := e.svc.RewrapSecret(admin.TOTPSecretCiphertext, aad, newMaster)
	testutil.RequireNoError(t, err, "rewrap totp secret")
	if string(rewrapped) == string(admin.TOTPSecretCiphertext) {
		t.Fatal("rewrap did not change envelope")
	}
	if _, err := e.svc.DecryptSecret(rewrapped, aad); err == nil {
		t.Fatal("rewrapped blob decrypted with old master key")
	}
	admin.TOTPSecretCiphertext = rewrapped
	admin.UpdatedAt = e.clock.Now().UTC()
	admin.Version++
	testutil.RequireNoError(t, e.st.Administrators().Update(e.ctx, scope, admin), "store rewrapped secret")

	rotated, err := app.New(app.Options{Store: e.st, Clock: e.clock, MasterKey: newMaster, Config: e.cfg, Version: "test"})
	testutil.RequireNoError(t, err, "service with new master")
	e.clock.Advance(30 * time.Second)
	login, err := rotated.Login(e.ctx, app.LoginInput{Username: "owner", Password: newPassword})
	testutil.RequireNoError(t, err, "login with rotated master")
	if !login.RequiresTOTP {
		t.Fatal("expected TOTP challenge after rewrap")
	}
	nextCode := totpCode(t, setup.SecretBase32, e.clock.Now(), 0)
	verify, err := rotated.VerifyTOTP(e.ctx, login.ChallengeID, nextCode, "", "")
	testutil.RequireNoError(t, err, "verify totp with rotated master")
	if verify.SessionToken == "" {
		t.Fatal("rotated service did not issue session")
	}
}
