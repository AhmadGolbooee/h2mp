package crypto_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/testutil"
)

func TestMasterKeySaveLoadAndGenerate(t *testing.T) {
	dir := testutil.TempDir(t)
	path := filepath.Join(dir, "state", "master.key")
	key, err := crypto.GenerateMasterKeyFile(path)
	testutil.RequireNoError(t, err, "generate master key file")
	loaded, err := crypto.LoadMasterKeyFile(path)
	testutil.RequireNoError(t, err, "load master key file")
	testutil.Require(t, bytes.Equal(key.Bytes(), loaded.Bytes()), "loaded key differs")
	info, err := os.Stat(path)
	testutil.RequireNoError(t, err, "stat master key")
	testutil.RequireEqual(t, info.Size(), int64(crypto.MasterKeySize), "master key size")
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(filepath.Dir(path))
		testutil.RequireNoError(t, err, "stat master key dir")
		testutil.RequireEqual(t, info.Mode().Perm(), os.FileMode(0o600), "master key file mode")
		testutil.RequireEqual(t, dirInfo.Mode().Perm(), os.FileMode(0o700), "master key dir mode")
	}
	// Key redaction.
	if key.String() != "[REDACTED]" || key.GoString() != "[REDACTED]" {
		t.Fatal("master key not redacted in formatting")
	}
	rawJSON, err := key.MarshalJSON()
	testutil.RequireNoError(t, err, "marshal redacted key")
	testutil.RequireEqual(t, string(rawJSON), `"[REDACTED]"`, "master key json redaction")

	// Missing, wrong-size, and directory paths fail closed.
	if _, err := crypto.LoadMasterKeyFile(filepath.Join(dir, "missing.key")); err == nil {
		t.Fatal("missing master key accepted")
	}
	short := filepath.Join(dir, "short.key")
	testutil.RequireNoError(t, os.WriteFile(short, []byte("short"), 0o600), "write short key")
	if _, err := crypto.LoadMasterKeyFile(short); err == nil {
		t.Fatal("wrong-size master key accepted")
	}
	if _, err := crypto.LoadMasterKeyFile(dir); err == nil {
		t.Fatal("directory accepted as master key")
	}
	if _, err := crypto.LoadMasterKeyFile(""); err == nil {
		t.Fatal("empty master key path accepted")
	}
	if _, err := crypto.NewMasterKeyFromBytes([]byte{1, 2, 3}); err == nil {
		t.Fatal("short key bytes accepted")
	}
}

func TestMasterKeyLoosePermissionsRejectedOnPOSIX(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode enforcement not available on Windows; run Linux test binary for mode evidence")
	}
	dir := testutil.TempDir(t)
	path := filepath.Join(dir, "loose.key")
	key, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "generate key")
	testutil.RequireNoError(t, os.WriteFile(path, key.Bytes(), 0o600), "write key")
	testutil.RequireNoError(t, os.Chmod(path, 0o644), "chmod loose")
	if _, err := crypto.LoadMasterKeyFile(path); err == nil || !strings.Contains(err.Error(), "permissions") {
		t.Fatalf("loose key permissions error=%v, want permissions rejection", err)
	}
}

func TestEnvelopeEncryptDecrypt(t *testing.T) {
	master, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "generate master")
	cipher := crypto.NewEnvelopeCipher(master)
	aad := []byte("tenant:1|table:users|id:42|field:secret")
	plaintext := []byte("canary-secret-plaintext-123")
	blob1, err := cipher.Encrypt(plaintext, aad)
	testutil.RequireNoError(t, err, "encrypt")
	if bytes.Contains(blob1, plaintext) {
		t.Fatal("ciphertext contains plaintext")
	}
	if bytes.Contains(blob1, master.Bytes()) {
		t.Fatal("ciphertext contains master key")
	}
	got, err := cipher.Decrypt(blob1, aad)
	testutil.RequireNoError(t, err, "decrypt")
	testutil.Require(t, bytes.Equal(got, plaintext), "decrypted plaintext mismatch")
	blob2, err := cipher.Encrypt(plaintext, aad)
	testutil.RequireNoError(t, err, "encrypt second")
	if bytes.Equal(blob1, blob2) {
		t.Fatal("two encryptions produced identical ciphertext (nonce/DEK reuse)")
	}
	// Empty plaintext round-trip.
	emptyBlob, err := cipher.Encrypt(nil, aad)
	testutil.RequireNoError(t, err, "encrypt empty")
	emptyGot, err := cipher.Decrypt(emptyBlob, aad)
	testutil.RequireNoError(t, err, "decrypt empty")
	testutil.Require(t, len(emptyGot) == 0, "empty plaintext mismatch")

	// Wrong AAD fails closed.
	if _, err := cipher.Decrypt(blob1, []byte("other-aad")); err == nil {
		t.Fatal("decrypt with wrong AAD succeeded")
	}
	// Wrong master key fails closed.
	otherMaster, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "generate other master")
	if _, err := crypto.NewEnvelopeCipher(otherMaster).Decrypt(blob1, aad); err == nil {
		t.Fatal("decrypt with wrong master key succeeded")
	}
	// Tampering ciphertext, wrapped DEK, nonce, version, truncation all fail closed.
	for _, tc := range []struct {
		name string
		edit func([]byte) []byte
	}{
		{"ciphertext", func(b []byte) []byte { c := append([]byte(nil), b...); c[len(c)-1] ^= 0x01; return c }},
		{"wrapped-dek", func(b []byte) []byte { c := append([]byte(nil), b...); c[1+12+5] ^= 0x01; return c }},
		{"nonce-wrap", func(b []byte) []byte { c := append([]byte(nil), b...); c[1] ^= 0x01; return c }},
		{"nonce-payload", func(b []byte) []byte { c := append([]byte(nil), b...); c[1+12+48] ^= 0x01; return c }},
		{"version", func(b []byte) []byte { c := append([]byte(nil), b...); c[0] = 2; return c }},
		{"truncated", func(b []byte) []byte { return b[:len(b)-20] }},
		{"empty", func(b []byte) []byte { return nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := cipher.Decrypt(tc.edit(blob1), aad); err == nil {
				t.Fatalf("tampered envelope (%s) decrypted", tc.name)
			}
		})
	}
}

func TestEnvelopeRewrapMasterKeyRotation(t *testing.T) {
	oldMaster, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "generate old master")
	newMaster, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "generate new master")
	aad := []byte("row:1")
	plaintext := []byte("rotate-me-secret")
	oldCipher := crypto.NewEnvelopeCipher(oldMaster)
	blob, err := oldCipher.Encrypt(plaintext, aad)
	testutil.RequireNoError(t, err, "encrypt old")
	rewrapped, err := oldCipher.Rewrap(blob, aad, newMaster)
	testutil.RequireNoError(t, err, "rewrap")
	// Payload nonce+ciphertext (after 1+12+48 header) must be unchanged.
	header := 1 + 12 + 48
	if !bytes.Equal(blob[header:], rewrapped[header:]) {
		t.Fatal("rewrap changed payload nonce/ciphertext")
	}
	if _, err := oldCipher.Decrypt(rewrapped, aad); err == nil {
		t.Fatal("old master decrypted rewrapped blob")
	}
	newCipher := crypto.NewEnvelopeCipher(newMaster)
	got, err := newCipher.Decrypt(rewrapped, aad)
	testutil.RequireNoError(t, err, "decrypt rewrapped")
	testutil.Require(t, bytes.Equal(got, plaintext), "rewrapped plaintext mismatch")
	// Rewrap with wrong AAD fails closed.
	if _, err := oldCipher.Rewrap(blob, []byte("wrong-aad"), newMaster); err == nil {
		t.Fatal("rewrap with wrong AAD succeeded")
	}
}

func TestKeyedHash(t *testing.T) {
	pepper := []byte("test-pepper-not-a-production-secret")
	data := []byte("token-value")
	hash := crypto.KeyedHashHex(pepper, data)
	testutil.RequireEqual(t, len(hash), 64, "keyed hash length")
	testutil.Require(t, crypto.VerifyKeyedHashHex(pepper, data, hash), "verify keyed hash")
	if crypto.VerifyKeyedHashHex(pepper, []byte("other"), hash) {
		t.Fatal("wrong data verified")
	}
	if crypto.VerifyKeyedHashHex([]byte("other-pepper"), data, hash) {
		t.Fatal("wrong pepper verified")
	}
	if crypto.VerifyKeyedHashHex(pepper, data, "not-hex") {
		t.Fatal("invalid hex verified")
	}
	if crypto.KeyedHashHex(pepper, data) == crypto.KeyedHashHex(pepper, []byte("token-value2")) {
		t.Fatal("different data produced same hash")
	}
}
