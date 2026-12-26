package server

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/core"
)

func writeTestPair(t *testing.T, certPath, keyPath string, sans []string) string {
	t.Helper()
	material, err := core.GenerateSelfSigned(sans, time.Now())
	if err != nil {
		t.Fatalf("generate self-signed: %v", err)
	}
	if err := os.WriteFile(certPath, []byte(material.CertPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte(material.KeyPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	return material.FingerprintSHA256
}

func servedFingerprint(t *testing.T, cert *tls.Certificate) string {
	t.Helper()
	if cert == nil || len(cert.Certificate) == 0 {
		t.Fatal("empty certificate")
	}
	if _, err := x509.ParseCertificate(cert.Certificate[0]); err != nil {
		t.Fatalf("parse served certificate: %v", err)
	}
	sum := sha256.Sum256(cert.Certificate[0])
	return hex.EncodeToString(sum[:])
}

func TestCertificateReloaderPicksUpAtomicReplacement(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "panel.crt")
	keyPath := filepath.Join(dir, "panel.key")
	first := writeTestPair(t, certPath, keyPath, []string{"panel.example.com"})
	reloader, err := newCertificateReloader(certPath, keyPath)
	if err != nil {
		t.Fatalf("new reloader: %v", err)
	}
	cert, err := reloader.GetCertificate(nil)
	if err != nil {
		t.Fatalf("get first certificate: %v", err)
	}
	if got := servedFingerprint(t, cert); got != first {
		t.Fatalf("served fingerprint=%s want %s", got, first)
	}

	second := writeTestPair(t, certPath, keyPath, []string{"panel.example.com", "panel2.example.com"})
	cert, err = reloader.GetCertificate(nil)
	if err != nil {
		t.Fatalf("get second certificate: %v", err)
	}
	if got := servedFingerprint(t, cert); got != second {
		t.Fatalf("served fingerprint=%s want renewed %s", got, second)
	}

	// A broken replacement must not drop the last good certificate.
	if err := os.WriteFile(certPath, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	cert, err = reloader.GetCertificate(nil)
	if err != nil {
		t.Fatalf("broken reload dropped working certificate: %v", err)
	}
	if got := servedFingerprint(t, cert); got != second {
		t.Fatalf("fallback fingerprint=%s want last good %s", got, second)
	}
}
