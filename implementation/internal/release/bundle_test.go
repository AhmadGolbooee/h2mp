package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testBundleManifest(artifacts []BundleArtifact) BundleManifest {
	return BundleManifest{
		FormatVersion: BundleFormatVersion,
		Version:       "1.0.0-m11", Commit: "abcdef0123456789", BuildDate: "2026-12-22T00:00:00Z",
		Channel: "standalone", OS: "linux", Arch: "amd64", MinVersion: "1.0.0-m10",
		CoreVersion: "v2.14.1", CoreCommit: "9e099131c474a699d2c310bab676d0d717c497f0",
		CoreSHA256: "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2",
		CoreSize:   25313440, CreatedAt: "2026-12-22T00:00:00Z", Artifacts: artifacts,
	}
}

func TestBundleManifestSignVerifyAndTamper(t *testing.T) {
	pub, priv, err := GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	m := testBundleManifest([]BundleArtifact{
		{Path: "units/h2mp-server.service", SHA256: strings.Repeat("b", 64), Size: 10, Mode: "0644"},
		{Path: "bin/h2mp", SHA256: strings.Repeat("a", 64), Size: 20, Mode: "0755"},
	})
	canonical, err := BundleCanonical(m)
	if err != nil {
		t.Fatal(err)
	}
	// Artifacts are canonicalized by path regardless of input order.
	reordered := m
	reordered.Artifacts = []BundleArtifact{m.Artifacts[1], m.Artifacts[0]}
	canonical2, err := BundleCanonical(reordered)
	if err != nil || string(canonical) != string(canonical2) {
		t.Fatalf("canonical ordering mismatch: %s vs %s (%v)", canonical, canonical2, err)
	}
	sig, err := SignBundle(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyBundle(pub, m, sig); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := VerifyBundle(pub, reordered, sig); err != nil {
		t.Fatalf("verify reordered: %v", err)
	}
	tampered := m
	tampered.Version = "1.0.0-m12"
	if err := VerifyBundle(pub, tampered, sig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("tampered version: %v", err)
	}
	otherPub, _ := testKeyPair(t)
	if err := VerifyBundle(otherPub, m, sig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("wrong key: %v", err)
	}
	decoded, err := DecodeBundleManifest(canonical)
	if err != nil || decoded.Version != m.Version || len(decoded.Artifacts) != 2 {
		t.Fatalf("decode: %+v %v", decoded, err)
	}
	// Unknown fields/format/invalid entries fail closed.
	for name, raw := range map[string]string{
		"unknown field": `{"format_version":1,"version":"1.0.0","extra":true}`,
		"bad format":    strings.Replace(string(canonical), `"format_version":1`, `"format_version":2`, 1),
		"traversal":     strings.Replace(string(canonical), `"units/h2mp-server.service"`, `"../escape"`, 1),
	} {
		if _, err := DecodeBundleManifest([]byte(raw)); err == nil {
			t.Fatalf("invalid manifest accepted: %s", name)
		}
	}
	for name, mutate := range map[string]func(*BundleManifest){
		"channel":         func(x *BundleManifest) { x.Channel = "central" },
		"core sha":        func(x *BundleManifest) { x.CoreSHA256 = "bad" },
		"core size":       func(x *BundleManifest) { x.CoreSize = 0 },
		"created at":      func(x *BundleManifest) { x.CreatedAt = "today" },
		"empty artifacts": func(x *BundleManifest) { x.Artifacts = nil },
		"duplicate":       func(x *BundleManifest) { x.Artifacts = append(x.Artifacts, x.Artifacts[0]) },
		"bad mode":        func(x *BundleManifest) { x.Artifacts[0].Mode = "999" },
		"bad artifact sha": func(x *BundleManifest) {
			x.Artifacts[0].SHA256 = "XYZ"
		},
		"bad min version": func(x *BundleManifest) { x.MinVersion = "not-a-version" },
	} {
		bad := testBundleManifest([]BundleArtifact{{Path: "bin/h2mp", SHA256: strings.Repeat("a", 64), Size: 1, Mode: "0755"}})
		mutate(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid bundle manifest accepted: %s", name)
		}
	}
}

func testKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestBundleDirectoryVerifyRejectsTamperExtraAndSymlink(t *testing.T) {
	pub, priv := testKeyPair(t)
	dir := t.TempDir()
	write := func(rel, content string, mode os.FileMode) BundleArtifact {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(full, mode); err != nil {
				t.Fatal(err)
			}
		}
		sum := sha256.Sum256([]byte(content))
		return BundleArtifact{Path: rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Mode: fmt.Sprintf("%04o", mode)}
	}
	artifacts := []BundleArtifact{
		write("bin/h2mp", "bin", 0o755),
		write("units/h2mp-server.service", "unit", 0o644),
	}
	write("core/hysteria-linux-amd64", "core", 0o755)
	// Manifest must declare all runtime files.
	m := testBundleManifest(artifacts)
	m.CoreVersion, m.CoreCommit = "v2.14.1", "9e099131c474a699d2c310bab676d0d717c497f0"
	// Core hash/size fields are metadata here; directory verification checks declared artifacts only.
	canonical, err := BundleCanonical(m)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := SignBundle(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), canonical, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.sig"), []byte(hex.EncodeToString(sig)), 0o644); err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(t.TempDir(), "release.pub")
	if err := WritePublicKeyFile(pubPath, pub); err != nil {
		t.Fatal(err)
	}
	// Undeclared core file is rejected until declared.
	if _, err := VerifyBundleDirectory(dir, pubPath); err == nil {
		t.Fatal("undeclared core artifact accepted")
	}
	coreArt := write("core/hysteria-linux-amd64", "core", 0o755)
	m.Artifacts = append(m.Artifacts, coreArt)
	canonical, _ = BundleCanonical(m)
	sig, _ = SignBundle(priv, m)
	_ = os.WriteFile(filepath.Join(dir, "manifest.json"), canonical, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "manifest.sig"), []byte(hex.EncodeToString(sig)), 0o644)
	verified, err := VerifyBundleDirectory(dir, pubPath)
	if err != nil || verified.Manifest.Version != "1.0.0-m11" || len(verified.Artifacts) != 3 {
		t.Fatalf("verify bundle: %+v %v", verified, err)
	}
	// Tampered artifact.
	_ = os.WriteFile(filepath.Join(dir, "bin", "h2mp"), []byte("evil"), 0o755)
	if _, err := VerifyBundleDirectory(dir, pubPath); err == nil {
		t.Fatal("tampered artifact accepted")
	}
	// Restore and test undeclared extra runtime file.
	_ = os.WriteFile(filepath.Join(dir, "bin", "h2mp"), []byte("bin"), 0o755)
	if runtime.GOOS != "windows" {
		_ = os.Chmod(filepath.Join(dir, "bin", "h2mp"), 0o755)
	}
	_ = os.WriteFile(filepath.Join(dir, "bin", "extra"), []byte("x"), 0o755)
	if _, err := VerifyBundleDirectory(dir, pubPath); err == nil {
		t.Fatal("undeclared runtime file accepted")
	}
	_ = os.Remove(filepath.Join(dir, "bin", "extra"))
	// Wrong public key.
	otherPub, _ := testKeyPair(t)
	otherPath := filepath.Join(t.TempDir(), "other.pub")
	_ = WritePublicKeyFile(otherPath, otherPub)
	if _, err := VerifyBundleDirectory(dir, otherPath); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("wrong key error: %v", err)
	}
	// Symlink replacement rejected.
	if runtime.GOOS != "windows" {
		_ = os.Remove(filepath.Join(dir, "bin", "h2mp"))
		if err := os.Symlink(filepath.Join(dir, "units", "h2mp-server.service"), filepath.Join(dir, "bin", "h2mp")); err != nil {
			t.Fatal(err)
		}
		if _, err := VerifyBundleDirectory(dir, pubPath); err == nil {
			t.Fatal("symlink artifact accepted")
		}
	}
}

func TestSigningKeyFileModesAndCompareVersions(t *testing.T) {
	pub, priv, err := GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "release.key")
	if err := WriteSigningKeyFile(keyPath, priv); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(keyPath)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("key mode=%o", info.Mode().Perm())
		}
	}
	if err := WriteSigningKeyFile(keyPath, priv); err == nil {
		t.Fatal("key overwrite accepted")
	}
	loaded, err := LoadSigningKeyFile(keyPath)
	if err != nil || string(loaded.Seed()) != string(priv.Seed()) {
		t.Fatalf("load key: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(keyPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSigningKeyFile(keyPath); err == nil {
			t.Fatal("loose key mode accepted")
		}
	}
	pubPath := filepath.Join(dir, "release.pub")
	if err := WritePublicKeyFile(pubPath, pub); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadPublicKeyFile(pubPath); err != nil || string(got) != string(pub) {
		t.Fatalf("load pub: %v", err)
	}
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0.0-m11", "1.0.0-m10", 1},
		{"1.0.0-m10", "1.0.0-m11", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-rc.2", "1.0.0-rc.10", -1},
		{"1.2.3", "1.2.4", -1},
		{"v2.0.0", "1.9.9", 1},
	} {
		got, err := CompareVersions(c.a, c.b)
		if err != nil || got != c.want {
			t.Fatalf("compare %s %s = %d (%v), want %d", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := CompareVersions("bad", "1.0.0"); err == nil {
		t.Fatal("invalid version accepted")
	}
	if _, err := BundleCanonical(testBundleManifest([]BundleArtifact{{Path: "bin/h2mp", SHA256: strings.Repeat("a", 64), Size: 1, Mode: "0755"}})); err != nil {
		t.Fatal(err)
	}
}
