package release

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/testutil"
)

func validManifest() Manifest {
	return Manifest{
		FormatVersion: CurrentFormatVersion,
		Artifact:      "h2mp",
		SHA256:        "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Size:          12345,
		Version:       "0.0.0-m0",
		Commit:        "test",
		CreatedAt:     "2026-12-19T00:00:00Z",
	}
}

func TestCanonicalDeterministic(t *testing.T) {
	m := validManifest()
	first, err := Canonical(m)
	testutil.RequireNoError(t, err, "canonical first")
	second, err := Canonical(m)
	testutil.RequireNoError(t, err, "canonical second")
	if !bytes.Equal(first, second) {
		t.Fatalf("canonical encoding is not deterministic: %q vs %q", first, second)
	}
	if bytes.ContainsAny(first, "\n\r") {
		t.Fatalf("canonical encoding must not contain newlines: %q", first)
	}
	changed := m
	changed.Size++
	other, err := Canonical(changed)
	testutil.RequireNoError(t, err, "canonical changed")
	if bytes.Equal(first, other) {
		t.Fatal("canonical encoding did not change after manifest field change")
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	pub, priv := testutil.EphemeralKeypair(t)
	m := validManifest()
	sig, err := Sign(priv, m)
	testutil.RequireNoError(t, err, "sign")
	testutil.Require(t, len(sig) == ed25519.SignatureSize, "unexpected signature size %d", len(sig))
	testutil.RequireNoError(t, Verify(pub, m, sig), "verify")
}

func TestVerifyRejectsTamperAndWrongKey(t *testing.T) {
	pub, priv := testutil.EphemeralKeypair(t)
	m := validManifest()
	sig, err := Sign(priv, m)
	testutil.RequireNoError(t, err, "sign")

	tampered := m
	tampered.Size++
	if err := Verify(pub, tampered, sig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("tampered manifest: got %v, want ErrInvalidSignature", err)
	}

	wrongPub, _ := testutil.EphemeralKeypair(t)
	if err := Verify(wrongPub, m, sig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("wrong key: got %v, want ErrInvalidSignature", err)
	}

	if err := Verify(pub, m, nil); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("missing signature: got %v, want ErrInvalidSignature", err)
	}
	if err := Verify(pub, m, sig[:len(sig)-1]); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("truncated signature: got %v, want ErrInvalidSignature", err)
	}
	if err := Verify(nil, m, sig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("missing public key: got %v, want ErrInvalidSignature", err)
	}
	if _, err := Sign(ed25519.PrivateKey(nil), m); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("missing private key: got %v, want ErrInvalidSignature", err)
	}
}

func TestValidateAndDecodeFailClosed(t *testing.T) {
	m := validManifest()
	canonical, err := Canonical(m)
	testutil.RequireNoError(t, err, "canonical")

	decoded, err := DecodeManifest(canonical)
	testutil.RequireNoError(t, err, "decode canonical")
	testutil.RequireEqual(t, decoded, m, "decoded manifest")

	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"empty", nil, ErrInvalidManifest},
		{"malformed json", []byte("{not-json"), ErrInvalidManifest},
		{"unknown field", []byte(`{"format_version":1,"artifact":"h2mp","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","size":1,"version":"1","commit":"c","created_at":"2026-12-19T00:00:00Z","extra":true}`), ErrInvalidManifest},
		{"trailing data", append(append([]byte{}, canonical...), []byte(" {}")...), ErrInvalidManifest},
		{"unsupported format", []byte(`{"format_version":2,"artifact":"h2mp","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","size":1,"version":"1","commit":"c","created_at":"2026-12-19T00:00:00Z"}`), ErrUnsupportedFormat},
		{"missing artifact", []byte(`{"format_version":1,"artifact":"","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","size":1,"version":"1","commit":"c","created_at":"2026-12-19T00:00:00Z"}`), ErrInvalidManifest},
		{"bad digest", []byte(`{"format_version":1,"artifact":"h2mp","sha256":"XYZ","size":1,"version":"1","commit":"c","created_at":"2026-12-19T00:00:00Z"}`), ErrInvalidManifest},
		{"negative size", []byte(`{"format_version":1,"artifact":"h2mp","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","size":-1,"version":"1","commit":"c","created_at":"2026-12-19T00:00:00Z"}`), ErrInvalidManifest},
		{"bad timestamp", []byte(`{"format_version":1,"artifact":"h2mp","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","size":1,"version":"1","commit":"c","created_at":"yesterday"}`), ErrInvalidManifest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeManifest(tc.data); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}

	unsupported := m
	unsupported.FormatVersion = 2
	if _, err := Canonical(unsupported); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("canonical unsupported format: got %v, want ErrUnsupportedFormat", err)
	}
	if _, err := Sign(mustKey(t), unsupported); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("sign unsupported format: got %v, want ErrUnsupportedFormat", err)
	}
	if err := Verify(mustPub(t), unsupported, make([]byte, ed25519.SignatureSize)); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("verify unsupported format: got %v, want ErrUnsupportedFormat", err)
	}
}

func mustKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, priv := testutil.EphemeralKeypair(t)
	return priv
}

func mustPub(t *testing.T) ed25519.PublicKey {
	t.Helper()
	pub, _ := testutil.EphemeralKeypair(t)
	return pub
}

// TestPlaceholderArtifactsForBuiltBinary generates placeholder release
// manifest/signature artifacts using an ephemeral test key when explicitly
// requested by the build/CI scripts. It is skipped in normal unit runs.
func TestPlaceholderArtifactsForBuiltBinary(t *testing.T) {
	artifactPath := os.Getenv("H2MP_RELEASE_ARTIFACT")
	if artifactPath == "" {
		t.Skip("H2MP_RELEASE_ARTIFACT not set")
	}
	outDir := os.Getenv("H2MP_RELEASE_OUT")
	if outDir == "" {
		t.Fatal("H2MP_RELEASE_OUT must be set with H2MP_RELEASE_ARTIFACT")
	}
	data, err := os.ReadFile(artifactPath)
	testutil.RequireNoError(t, err, "read artifact")
	pub, priv := testutil.EphemeralKeypair(t)
	sum := testutil.SHA256Hex(data)
	versionLabel := os.Getenv("H2MP_RELEASE_VERSION")
	if versionLabel == "" {
		versionLabel = "0.0.0-m0"
	}
	m := Manifest{
		FormatVersion: CurrentFormatVersion,
		Artifact:      filepath.Base(artifactPath),
		SHA256:        sum,
		Size:          int64(len(data)),
		Version:       versionLabel,
		Commit:        "ephemeral-test",
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	canonical, err := Canonical(m)
	testutil.RequireNoError(t, err, "canonical placeholder")
	sig, err := Sign(priv, m)
	testutil.RequireNoError(t, err, "sign placeholder")
	testutil.RequireNoError(t, Verify(pub, m, sig), "verify placeholder")
	testutil.RequireNoError(t, os.MkdirAll(outDir, 0o755), "mkdir out")
	testutil.RequireNoError(t, os.WriteFile(filepath.Join(outDir, "manifest.json"), canonical, 0o644), "write manifest")
	testutil.RequireNoError(t, os.WriteFile(filepath.Join(outDir, "manifest.sig"), sig, 0o644), "write signature")
	testutil.RequireNoError(t, os.WriteFile(filepath.Join(outDir, "public.key"), []byte(hex.EncodeToString(pub)), 0o644), "write public key")
}

// TestVerifyGeneratedArtifacts verifies manifest artifacts written by
// TestPlaceholderArtifactsForBuiltBinary. It is skipped unless
// H2MP_M0_MANIFEST_DIR is set by the acceptance/manifest-verify scripts.
func TestVerifyGeneratedArtifacts(t *testing.T) {
	dir := os.Getenv("H2MP_M0_MANIFEST_DIR")
	if dir == "" {
		t.Skip("H2MP_M0_MANIFEST_DIR not set")
	}
	manifestBytes, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	testutil.RequireNoError(t, err, "read manifest")
	sig, err := os.ReadFile(filepath.Join(dir, "manifest.sig"))
	testutil.RequireNoError(t, err, "read signature")
	pubHex, err := os.ReadFile(filepath.Join(dir, "public.key"))
	testutil.RequireNoError(t, err, "read public key")
	pubBytes, err := hex.DecodeString(string(bytes.TrimSpace(pubHex)))
	testutil.RequireNoError(t, err, "decode public key")
	m, err := DecodeManifest(manifestBytes)
	testutil.RequireNoError(t, err, "decode manifest")
	testutil.RequireNoError(t, Verify(ed25519.PublicKey(pubBytes), m, sig), "verify generated artifacts")
}
