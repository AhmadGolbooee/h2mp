package crypto_test

import (
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/testutil"
)

func testPasswordParams() crypto.PasswordParams {
	return crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
}

func TestPasswordArgon2id(t *testing.T) {
	params := testPasswordParams()
	hash, err := crypto.HashPassword("correct horse battery staple", params)
	testutil.RequireNoError(t, err, "hash password")
	testutil.Require(t, strings.HasPrefix(hash, "$argon2id$v=19$m=8192,t=1,p=1$"), "unexpected PHC prefix: %s", hash)
	testutil.Require(t, !strings.Contains(hash, "correct horse"), "hash contains plaintext")
	ok, err := crypto.VerifyPassword("correct horse battery staple", hash)
	testutil.RequireNoError(t, err, "verify correct")
	testutil.Require(t, ok, "correct password rejected")
	ok, err = crypto.VerifyPassword("wrong password value", hash)
	testutil.RequireNoError(t, err, "verify wrong")
	testutil.Require(t, !ok, "wrong password accepted")
	// Distinct salts produce distinct hashes.
	hash2, err := crypto.HashPassword("correct horse battery staple", params)
	testutil.RequireNoError(t, err, "hash second")
	testutil.Require(t, hash != hash2, "salts not random")
	// Rehash detection.
	testutil.Require(t, !crypto.NeedsPasswordRehash(hash, params), "unexpected rehash needed")
	desired := params
	desired.Iterations = 2
	testutil.Require(t, crypto.NeedsPasswordRehash(hash, desired), "rehash not detected on parameter change")
	parsed, err := crypto.PasswordHasherParams(hash)
	testutil.RequireNoError(t, err, "parse params")
	testutil.RequireEqual(t, parsed, params, "parsed params")
}

func TestPasswordPolicyAndMalformedHashes(t *testing.T) {
	params := testPasswordParams()
	for _, weak := range []string{"", "short", "12345678901", strings.Repeat(" ", 20), strings.Repeat("a", 1025)} {
		if _, err := crypto.HashPassword(weak, params); err == nil {
			t.Fatalf("weak/invalid password %q accepted", weak)
		}
	}
	if err := crypto.ValidatePasswordPolicy("long-enough-password"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	hash, err := crypto.HashPassword("long-enough-password", params)
	testutil.RequireNoError(t, err, "hash")
	// Tampered/malformed/unsupported hashes fail closed.
	cases := []string{
		"",
		"plain-text",
		"$argon2i$v=19$m=8192,t=1,p=1$c2FsdHNhbHQ$aGFzaA",
		"$argon2id$v=18$m=8192,t=1,p=1$c2FsdHNhbHQ$aGFzaA",
		"$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHQ$aGFzaA",
		"$argon2id$v=19$m=8192,t=1,p=1$bad!salt$aGFzaA",
		"$argon2id$v=19$m=8192,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$bad!hash",
		"$argon2id$v=19$m=8192,t=1,p=1$c2FsdHNhbHRzYWx0c2FsdA$",
	}
	for _, bad := range cases {
		if ok, err := crypto.VerifyPassword("long-enough-password", bad); ok || err == nil {
			t.Fatalf("malformed hash %q: ok=%v err=%v (want fail closed)", bad, ok, err)
		}
	}
	if ok, _ := crypto.VerifyPassword("long-enough-password", hash[:len(hash)-1]); ok {
		t.Fatal("truncated hash verified")
	}
	// Flip a character in hash segment: verify false or error, never true.
	tampered := hash[:len(hash)-2] + "AA"
	if ok, _ := crypto.VerifyPassword("long-enough-password", tampered); ok {
		t.Fatal("tampered hash verified")
	}
	// Parameter validation errors.
	for _, badParams := range []crypto.PasswordParams{
		{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32},
		{MemoryKiB: 8192, Iterations: 0, Parallelism: 1, SaltLength: 16, KeyLength: 32},
		{MemoryKiB: 8192, Iterations: 1, Parallelism: 0, SaltLength: 16, KeyLength: 32},
		{MemoryKiB: 8192, Iterations: 1, Parallelism: 1, SaltLength: 8, KeyLength: 32},
		{MemoryKiB: 8192, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 8},
	} {
		if _, err := crypto.HashPassword("long-enough-password", badParams); err == nil {
			t.Fatalf("invalid params accepted: %+v", badParams)
		}
	}
}

func TestTokensAPIKeyAndDerivedKeys(t *testing.T) {
	master, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "master key")
	pepper1 := crypto.DeriveTokenPepper(master)
	pepper2 := crypto.DeriveTokenPepper(master)
	testutil.Require(t, len(pepper1) == 32, "pepper length")
	testutil.Require(t, string(pepper1) == string(pepper2), "pepper not deterministic")
	cursorKey := crypto.DeriveCursorKey(master)
	testutil.Require(t, string(cursorKey) != string(pepper1), "derived keys must be domain separated")
	if bytesEqual(cursorKey, master.Bytes()) || bytesEqual(pepper1, master.Bytes()) {
		t.Fatal("derived key equals master key")
	}
	token1, err := crypto.GenerateToken(32)
	testutil.RequireNoError(t, err, "generate token")
	token2, err := crypto.GenerateToken(32)
	testutil.RequireNoError(t, err, "generate token second")
	testutil.Require(t, token1 != token2, "tokens not random")
	testutil.Require(t, len(token1) >= 43, "token too short")
	if _, err := crypto.GenerateToken(8); err == nil {
		t.Fatal("short token entropy accepted")
	}
	prefix, secret, full, err := crypto.GenerateAPIKey()
	testutil.RequireNoError(t, err, "generate api key")
	testutil.Require(t, strings.HasPrefix(full, "h2mp_"), "api key prefix")
	testutil.Require(t, len(secret) >= 43, "api key secret too short")
	parsedPrefix, parsedSecret, err := crypto.ParseAPIKey(full)
	testutil.RequireNoError(t, err, "parse api key")
	testutil.RequireEqual(t, parsedPrefix, prefix, "parsed prefix")
	testutil.RequireEqual(t, parsedSecret, secret, "parsed secret")
	for _, bad := range []string{"", "h2mp_prefix", "bearer_abc_def", "h2mp_short_secret", "h2mp_abcdef_short"} {
		if _, _, err := crypto.ParseAPIKey(bad); err == nil {
			t.Fatalf("malformed api key %q accepted", bad)
		}
	}
	// Keyed hash binding.
	hash := crypto.KeyedHashHex(pepper1, []byte(full))
	testutil.Require(t, crypto.VerifyKeyedHashHex(pepper2, []byte(full), hash), "keyed hash verify")
	testutil.Require(t, !crypto.VerifyKeyedHashHex(pepper1, []byte(full+"x"), hash), "keyed hash tamper accepted")
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTOTPAgainstRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	// RFC 6238 SHA1 test vectors truncated to 6 digits.
	vectors := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}
	for _, v := range vectors {
		got := crypto.TOTPCode(secret, time.Unix(v.unix, 0).UTC())
		testutil.RequireEqual(t, got, v.code, "TOTP vector")
		now := time.Unix(v.unix, 0).UTC()
		counter, ok := crypto.ValidateTOTP(secret, v.code, now, 1, 0)
		testutil.Require(t, ok && counter > 0, "validate TOTP vector")
		// Replay with lastCounter >= matched counter rejected.
		if _, ok := crypto.ValidateTOTP(secret, v.code, now, 1, counter); ok {
			t.Fatal("TOTP replay accepted")
		}
	}
}

func TestTOTPSkewSecretAndFormatting(t *testing.T) {
	secret, err := crypto.GenerateTOTPSecret()
	testutil.RequireNoError(t, err, "generate TOTP secret")
	testutil.RequireEqual(t, len(secret), crypto.TOTPSecretBytes, "secret length")
	now := time.Unix(1700000000, 0).UTC()
	// Code from previous step accepted within skew=1, rejected with skew=0.
	prevCode := crypto.TOTPCodeForCounter(secret, uint64(now.Unix()/30)-1)
	if _, ok := crypto.ValidateTOTP(secret, prevCode, now, 1, 0); !ok {
		t.Fatal("previous-step code rejected with skew=1")
	}
	if _, ok := crypto.ValidateTOTP(secret, prevCode, now, 0, 0); ok {
		t.Fatal("previous-step code accepted with skew=0")
	}
	// Future step +2 rejected even with skew=1.
	futureCode := crypto.TOTPCodeForCounter(secret, uint64(now.Unix()/30)+2)
	if _, ok := crypto.ValidateTOTP(secret, futureCode, now, 1, 0); ok {
		t.Fatal("future +2 code accepted")
	}
	if _, ok := crypto.ValidateTOTP(secret, "abcdef", now, 1, 0); ok {
		t.Fatal("non-numeric code accepted")
	}
	if _, ok := crypto.ValidateTOTP(secret, "12345", now, 1, 0); ok {
		t.Fatal("short code accepted")
	}
	// Replay detection helper.
	currentCode := crypto.TOTPCode(secret, now)
	counter, ok := crypto.ValidateTOTP(secret, currentCode, now, 1, 0)
	testutil.Require(t, ok, "current code valid")
	testutil.Require(t, crypto.TOTPCodeReused(secret, currentCode, now, 1, counter), "reuse not detected")
	// Provisioning URI encodes secret and parameters.
	uri := crypto.TOTPProvisioningURI("H2MP", "admin@example.test", secret)
	testutil.Require(t, strings.HasPrefix(uri, "otpauth://totp/H2MP:admin@example.test?"), "unexpected TOTP URI prefix: %s", uri)
	testutil.Require(t, strings.Contains(uri, "secret="+crypto.TOTPSecretBase32(secret)), "TOTP URI missing secret")
	testutil.Require(t, strings.Contains(uri, "digits=6") && strings.Contains(uri, "period=30"), "TOTP URI missing parameters")
	normalized := crypto.NormalizeTOTPCode(" 123-456 ")
	testutil.RequireEqual(t, normalized, "123456", "normalize TOTP code")
}
