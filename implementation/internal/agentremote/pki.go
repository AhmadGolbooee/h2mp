// Package agentremote implements Mode B remote Agent enrollment, per-Agent
// mTLS authentication, certificate rotation/revocation checks and the outbound
// HTTPS long-poll Agent gateway. It is intentionally independent of the local
// Mode A SO_PEERCRED transport while reusing the same /agent/v1 DTOs and
// operations engine.
package agentremote

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

const (
	DefaultCertificateTTL  = 30 * 24 * time.Hour
	DefaultRotationOverlap = 24 * time.Hour
	MaxCertificateTTL      = 90 * 24 * time.Hour
	caCertFile             = "agent-ca.crt"
	caKeyFile              = "agent-ca.key"
)

// CA is the separate Agent client-certificate authority. Its private key is
// kept outside the database in a 0600 file under a 0700 directory.
type CA struct {
	Cert    *x509.Certificate
	CertPEM []byte
	Key     *ecdsa.PrivateKey
	Dir     string
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// LoadOrCreateCA loads a persistent Agent CA from dir or creates a new P-256
// CA. The key file is always written atomically with mode 0600.
func LoadOrCreateCA(dir string) (*CA, error) {
	if strings.TrimSpace(dir) == "" || !filepath.IsAbs(dir) {
		return nil, errors.New("agentremote: CA directory must be absolute")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("agentremote: create CA directory: %w", err)
	}
	certPath := filepath.Join(dir, caCertFile)
	keyPath := filepath.Join(dir, caKeyFile)
	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	if errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist) {
		return createCA(dir, certPath, keyPath)
	}
	if certErr != nil || keyErr != nil {
		return nil, errors.New("agentremote: incomplete Agent CA files")
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("agentremote: read CA key: %w", err)
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return nil, errors.New("agentremote: invalid CA key PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("agentremote: invalid CA private key")
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok || ecKey.Curve != elliptic.P256() {
		return nil, errors.New("agentremote: CA key must be ECDSA P-256")
	}
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("agentremote: read CA certificate: %w", err)
	}
	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return nil, errors.New("agentremote: invalid CA certificate PEM")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, errors.New("agentremote: invalid CA certificate")
	}
	if !cert.IsCA {
		return nil, errors.New("agentremote: certificate is not a CA")
	}
	return &CA{Cert: cert, CertPEM: certPEM, Key: ecKey, Dir: dir}, nil
}

func createCA(dir, certPath, keyPath string) (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("agentremote: generate CA key: %w", err)
	}
	now := time.Now().UTC()
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "H2MP Agent CA"},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("agentremote: create CA certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("agentremote: write CA key: %w", err)
	}
	if err := writeFileAtomic(certPath, certPEM, 0o644); err != nil {
		return nil, fmt.Errorf("agentremote: write CA certificate: %w", err)
	}
	return &CA{Cert: cert, CertPEM: certPEM, Key: key, Dir: dir}, nil
}

func randomSerial() (*big.Int, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	buf[0] &= 0x7f
	if buf[0] == 0 {
		buf[0] = 1
	}
	return new(big.Int).SetBytes(buf), nil
}

// GenerateKeyAndCSR creates a new ECDSA P-256 private key and CSR. The private
// key is returned as PKCS#8 PEM and must be stored with mode 0600 by the caller.
func GenerateKeyAndCSR() (keyPEM, csrPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	tmpl := &x509.CertificateRequest{Subject: pkix.Name{CommonName: "h2mp-agent"}}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, tmpl, key)
	if err != nil {
		return nil, nil, err
	}
	csrPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})
	return keyPEM, csrPEM, nil
}

// ParseCSR validates the PEM CSR and its self-signature.
func ParseCSR(raw string) (*x509.CertificateRequest, []byte, error) {
	block, rest := pem.Decode([]byte(raw))
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(strings.TrimSpace(string(rest))) != 0 {
		return nil, nil, errors.New("invalid CSR PEM")
	}
	if len(block.Bytes) > 16*1024 {
		return nil, nil, errors.New("CSR exceeds limit")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, nil, errors.New("invalid CSR")
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, nil, errors.New("CSR signature invalid")
	}
	return csr, block.Bytes, nil
}

func bindingSubject(agentID, serverID, tenantID domain.ID) pkix.Name {
	return pkix.Name{
		CommonName:         "agent:" + string(agentID),
		Organization:       []string{"H2MP", "server:" + string(serverID)},
		OrganizationalUnit: []string{"tenant:" + string(tenantID)},
	}
}

// IssueClientCert signs a short-lived clientAuth certificate bound to exactly
// one tenant, server and Agent identity.
func (ca *CA) IssueClientCert(csr *x509.CertificateRequest, agentID, serverID, tenantID domain.ID, now time.Time, ttl time.Duration) (certPEM []byte, serialHex, fingerprintHex string, notBefore, notAfter time.Time, err error) {
	if ca == nil || ca.Cert == nil || ca.Key == nil {
		return nil, "", "", time.Time{}, time.Time{}, errors.New("CA is required")
	}
	if csr == nil || len(csr.Raw) == 0 {
		return nil, "", "", time.Time{}, time.Time{}, errors.New("CSR is required")
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, "", "", time.Time{}, time.Time{}, errors.New("CSR signature invalid")
	}
	if ttl <= 0 {
		ttl = DefaultCertificateTTL
	}
	if ttl > MaxCertificateTTL {
		ttl = MaxCertificateTTL
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, "", "", time.Time{}, time.Time{}, err
	}
	notBefore = now.UTC().Add(-1 * time.Minute)
	notAfter = now.UTC().Add(ttl)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               bindingSubject(agentID, serverID, tenantID),
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, csr.PublicKey, ca.Key)
	if err != nil {
		return nil, "", "", time.Time{}, time.Time{}, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	sum := sha256.Sum256(der)
	return certPEM, serial.Text(16), hex.EncodeToString(sum[:]), notBefore, notAfter, nil
}

// CertificateBinding is the identity extracted from an issued client cert.
type CertificateBinding struct {
	TenantID domain.ID
	ServerID domain.ID
	AgentID  domain.ID
}

// ParseCertificateBinding strictly parses the encoded Agent identity.
func ParseCertificateBinding(cert *x509.Certificate) (CertificateBinding, error) {
	var out CertificateBinding
	if cert == nil {
		return out, errors.New("certificate is required")
	}
	if !strings.HasPrefix(cert.Subject.CommonName, "agent:") {
		return out, errors.New("certificate agent binding missing")
	}
	agentID, err := domain.ParseID(strings.TrimPrefix(cert.Subject.CommonName, "agent:"))
	if err != nil {
		return out, errors.New("certificate agent binding invalid")
	}
	var serverID, tenantID domain.ID
	for _, org := range cert.Subject.Organization {
		if strings.HasPrefix(org, "server:") {
			serverID, err = domain.ParseID(strings.TrimPrefix(org, "server:"))
			if err != nil {
				return out, errors.New("certificate server binding invalid")
			}
		}
	}
	for _, ou := range cert.Subject.OrganizationalUnit {
		if strings.HasPrefix(ou, "tenant:") {
			tenantID, err = domain.ParseID(strings.TrimPrefix(ou, "tenant:"))
			if err != nil {
				return out, errors.New("certificate tenant binding invalid")
			}
		}
	}
	if serverID == "" || tenantID == "" {
		return out, errors.New("certificate server/tenant binding missing")
	}
	out = CertificateBinding{TenantID: tenantID, ServerID: serverID, AgentID: agentID}
	return out, nil
}

// VerifyClientCertificate verifies CA signature, validity, EKU and binding.
func (ca *CA) VerifyClientCertificate(cert *x509.Certificate, now time.Time) (CertificateBinding, error) {
	var binding CertificateBinding
	if ca == nil || ca.Cert == nil {
		return binding, errors.New("CA is required")
	}
	if cert == nil {
		return binding, errors.New("client certificate missing")
	}
	if cert.IsCA {
		return binding, errors.New("client certificate must not be a CA")
	}
	if err := cert.CheckSignatureFrom(ca.Cert); err != nil {
		return binding, errors.New("client certificate not signed by Agent CA")
	}
	now = now.UTC()
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return binding, errors.New("client certificate expired or not yet valid")
	}
	hasClientAuth := false
	for _, usage := range cert.ExtKeyUsage {
		if usage == x509.ExtKeyUsageClientAuth {
			hasClientAuth = true
			break
		}
	}
	if !hasClientAuth {
		return binding, errors.New("client certificate lacks clientAuth usage")
	}
	return ParseCertificateBinding(cert)
}

// FingerprintSHA256 returns lowercase SHA-256 hex of the DER certificate.
func FingerprintSHA256(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// WritePEMFile writes a public certificate/key file atomically with a fixed mode.
func WritePEMFile(ctx context.Context, path string, data []byte, mode os.FileMode) error {
	if ctx != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	return writeFileAtomic(path, data, mode)
}
