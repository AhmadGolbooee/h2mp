package app

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

// syncPanelTLSFiles refreshes the fixed panel serving certificate files after
// the wizard-issued panel certificate is renewed. The h2mp-server process owns
// these files (the installer/wizard chown the panel-tls directory to the h2mp
// service user) and its reloading TLS provider picks up the new pair without a
// restart. Non-wizard certificates and servers without TLS paths are ignored.
func (s *Service) syncPanelTLSFiles(ctx context.Context, cert domain.Certificate) error {
	if s.cfg.PanelTLSCertPath == "" || s.cfg.PanelTLSKeyPath == "" {
		return nil
	}
	if cert.Origin != domain.CertificateOriginACME || !strings.HasPrefix(cert.Name, wizardPanelCertNamePrefix) {
		return nil
	}
	panelHost := strings.TrimPrefix(cert.Name, wizardPanelCertNamePrefix)
	if panelHost == "" || !certificateCoversHostname(cert.SANs, panelHost) {
		return nil
	}
	keyPEM, err := s.DecryptSecret(cert.KeyCiphertext, certificateKeyAAD(cert.TenantID, cert.ID))
	if err != nil {
		return fmt.Errorf("panel TLS private key is unavailable")
	}
	if _, err := core.ValidateCertificateBundle(cert.CertPEM, string(keyPEM), cert.FingerprintSHA256, nil, s.now()); err != nil {
		return fmt.Errorf("renewed panel certificate failed validation: %s", safeCoreError(err))
	}
	if currentPEM, readErr := os.ReadFile(s.cfg.PanelTLSCertPath); readErr == nil {
		block, _ := pem.Decode(currentPEM)
		if block == nil || block.Type != "CERTIFICATE" {
			return fmt.Errorf("current panel certificate file is invalid")
		}
		currentCert, parseErr := x509.ParseCertificate(block.Bytes)
		if parseErr != nil {
			return fmt.Errorf("current panel certificate file is invalid")
		}
		if !panelCertificateSharesSAN(currentCert, cert.SANs) {
			// This certificate is not the one currently serving the panel
			// (for example an unrelated cert that happens to share the name
			// prefix); leave the panel files untouched.
			return nil
		}
	} else if !os.IsNotExist(readErr) {
		return fmt.Errorf("read current panel certificate: %w", readErr)
	}
	// Write the key first: if the cert write then fails, the reloader keeps
	// serving the previous matching pair instead of a mismatched one.
	if err := writePanelTLSFile(s.cfg.PanelTLSKeyPath, []byte(string(keyPEM))); err != nil {
		return fmt.Errorf("write panel TLS key: %w", err)
	}
	if err := writePanelTLSFile(s.cfg.PanelTLSCertPath, []byte(cert.CertPEM)); err != nil {
		return fmt.Errorf("write panel TLS certificate: %w", err)
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &cert.TenantID, ActorType: domain.ActorSystem,
		Action: "certificate.panel_tls_synced", ResourceType: "certificate", ResourceID: stringPtr(string(cert.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"name": cert.Name, "fingerprint": cert.FingerprintSHA256, "sans": cert.SANs,
		}),
	})
	return nil
}

func certificateCoversHostname(sans []string, host string) bool {
	want := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, raw := range sans {
		if strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), ".")) == want {
			return true
		}
	}
	return false
}

func panelCertificateSharesSAN(current *x509.Certificate, sans []string) bool {
	if current == nil {
		return false
	}
	currentNames := map[string]bool{}
	for _, name := range current.DNSNames {
		if normalized := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), ".")); normalized != "" {
			currentNames[normalized] = true
		}
	}
	for _, ip := range current.IPAddresses {
		currentNames[strings.ToLower(ip.String())] = true
	}
	for _, raw := range sans {
		normalized := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if normalized != "" && currentNames[normalized] {
			return true
		}
	}
	return false
}

func writePanelTLSFile(path string, data []byte) error {
	info, err := os.Lstat(path)
	mode := os.FileMode(0o600)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to overwrite non-regular file %s", filepath.Base(path))
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".panel-tls-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
