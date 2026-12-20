package authd

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const (
	caValidity      = 5 * 365 * 24 * time.Hour
	leafValidity    = 90 * 24 * time.Hour
	renewBefore     = 30 * 24 * time.Hour
	caCertFileName  = "ca.crt"
	caKeyFileName   = "ca.key"
	runtimeCAFile   = "ca.pem"
	instanceCertDir = "instances"
)

var safeInstanceFileID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// PKI manages the authd-owned local CA and per-instance loopback server
// certificates. CA private material stays in the private state directory; only
// the CA certificate is published to the runtime directory for Core trust.
type PKI struct {
	stateDir   string
	runtimeDir string
	now        func() time.Time
}

// NewPKI ensures private directories exist and returns a PKI manager.
func NewPKI(stateDir, runtimeDir string, now func() time.Time) (*PKI, error) {
	if now == nil {
		now = time.Now
	}
	if err := ensurePrivateDir(stateDir, 0o700); err != nil {
		return nil, err
	}
	if err := ensureDir(runtimeDir, 0o755); err != nil {
		return nil, err
	}
	pkiDir := filepath.Join(stateDir, "pki")
	if err := ensurePrivateDir(pkiDir, 0o700); err != nil {
		return nil, err
	}
	if err := ensurePrivateDir(filepath.Join(pkiDir, instanceCertDir), 0o700); err != nil {
		return nil, err
	}
	return &PKI{stateDir: stateDir, runtimeDir: runtimeDir, now: now}, nil
}

func ensurePrivateDir(path string, mode os.FileMode) error {
	if err := ensureDir(path, mode); err != nil {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("authd: chmod %s: %w", path, err)
	}
	return nil
}

func ensureDir(path string, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(path, mode); err != nil {
			return fmt.Errorf("authd: create %s: %w", path, err)
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("authd: stat %s: %w", path, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("authd: %s is not a safe directory", path)
	}
	return nil
}

func (p *PKI) pkiDir() string { return filepath.Join(p.stateDir, "pki") }

// EnsureCA loads or creates the local CA, validates its key/usage, and
// publishes only the public CA certificate to runtimeDir/ca.pem (0644).
func (p *PKI) EnsureCA() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPath := filepath.Join(p.pkiDir(), caCertFileName)
	keyPath := filepath.Join(p.pkiDir(), caKeyFileName)
	now := p.now().UTC()
	cert, key, err := loadCA(certPath, keyPath)
	if err != nil || cert == nil || key == nil || !now.Before(cert.NotAfter) || cert.NotAfter.Sub(now) < renewBefore {
		cert, key, err = p.generateCA(now)
		if err != nil {
			return nil, nil, err
		}
		if err := writePEMFile(certPath, "CERTIFICATE", cert.Raw, 0o600); err != nil {
			return nil, nil, err
		}
		keyDER, mErr := x509.MarshalECPrivateKey(key)
		if mErr != nil {
			return nil, nil, errors.New("authd: encode CA key")
		}
		if err := writePEMFile(keyPath, "EC PRIVATE KEY", keyDER, 0o600); err != nil {
			return nil, nil, err
		}
	}
	if err := p.publishCA(cert); err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func (p *PKI) generateCA(now time.Time) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, errors.New("authd: generate CA key")
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "H2MP Authd Local CA", Organization: []string{"H2MP"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, errors.New("authd: create CA certificate")
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, errors.New("authd: parse CA certificate")
	}
	return cert, key, nil
}

func loadCA(certPath, keyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return nil, nil, errors.New("authd: invalid CA certificate PEM")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil || !cert.IsCA || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return nil, nil, errors.New("authd: invalid CA certificate")
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil || keyBlock.Type != "EC PRIVATE KEY" {
		return nil, nil, errors.New("authd: invalid CA key PEM")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, errors.New("authd: invalid CA key")
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.X.Cmp(key.PublicKey.X) != 0 || pub.Y.Cmp(key.PublicKey.Y) != 0 {
		return nil, nil, errors.New("authd: CA key mismatch")
	}
	return cert, key, nil
}

func (p *PKI) publishCA(cert *x509.Certificate) error {
	if err := ensureDir(p.runtimeDir, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(p.runtimeDir, 0o755); err != nil {
		return errors.New("authd: chmod runtime directory")
	}
	path := filepath.Join(p.runtimeDir, runtimeCAFile)
	return writePEMFileAtomic(path, "CERTIFICATE", cert.Raw, 0o644)
}

// EnsureRuntimeCA recreates the public runtime CA certificate if the runtime
// directory was recreated/removed while authd is running.
func (p *PKI) EnsureRuntimeCA() error {
	path := filepath.Join(p.runtimeDir, runtimeCAFile)
	if info, err := os.Lstat(path); err == nil {
		if info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm() == 0o644 {
			return nil
		}
	}
	_, _, err := p.EnsureCA()
	return err
}

// EnsureInstanceCert returns a per-instance leaf certificate trusted by the
// local CA, with IP SAN 127.0.0.1, renewing near expiry.
func (p *PKI) EnsureInstanceCert(instanceID string) (tls.Certificate, error) {
	var zero tls.Certificate
	if !safeInstanceFileID.MatchString(instanceID) {
		return zero, errors.New("authd: invalid instance id for certificate")
	}
	caCert, caKey, err := p.EnsureCA()
	if err != nil {
		return zero, err
	}
	certPath := filepath.Join(p.pkiDir(), instanceCertDir, instanceID+".crt")
	keyPath := filepath.Join(p.pkiDir(), instanceCertDir, instanceID+".key")
	now := p.now().UTC()
	certPEM, certErr := os.ReadFile(certPath)
	keyPEM, keyErr := os.ReadFile(keyPath)
	if certErr == nil && keyErr == nil {
		pair, parseErr := tls.X509KeyPair(certPEM, keyPEM)
		if parseErr == nil && len(pair.Certificate) > 0 {
			leaf, leafErr := x509.ParseCertificate(pair.Certificate[0])
			if leafErr == nil && validLeaf(leaf, caCert, now) {
				return pair, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return zero, errors.New("authd: generate instance TLS key")
	}
	serial, err := randomSerial()
	if err != nil {
		return zero, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "h2mp-authd", Organization: []string{"H2MP"}},
		NotBefore:    now.Add(-1 * time.Minute),
		NotAfter:     now.Add(leafValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return zero, errors.New("authd: create instance certificate")
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return zero, errors.New("authd: encode instance key")
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if certPEM == nil || keyPEM == nil {
		return zero, errors.New("authd: encode instance certificate")
	}
	if err := writeFileAtomic(certPath, certPEM, 0o600); err != nil {
		return zero, err
	}
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return zero, err
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return zero, errors.New("authd: load instance certificate")
	}
	return pair, nil
}

func validLeaf(leaf, ca *x509.Certificate, now time.Time) bool {
	if leaf == nil || ca == nil || !now.Before(leaf.NotAfter) || leaf.NotAfter.Sub(now) < renewBefore {
		return false
	}
	if leaf.NotBefore.After(now) {
		return false
	}
	if err := leaf.CheckSignatureFrom(ca); err != nil {
		return false
	}
	hasIP := false
	for _, ip := range leaf.IPAddresses {
		if ip.Equal(net.ParseIP("127.0.0.1")) {
			hasIP = true
		}
	}
	if !hasIP {
		return false
	}
	for _, usage := range leaf.ExtKeyUsage {
		if usage == x509.ExtKeyUsageServerAuth {
			return true
		}
	}
	return false
}

func randomSerial() (*big.Int, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return nil, errors.New("authd: generate certificate serial")
	}
	buf[0] &= 0x7f
	serial := new(big.Int).SetBytes(buf)
	if serial.Sign() == 0 {
		serial.SetInt64(1)
	}
	return serial, nil
}

func writePEMFile(path, blockType string, der []byte, mode os.FileMode) error {
	data := pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
	if data == nil {
		return errors.New("authd: encode PEM")
	}
	return writeFileAtomic(path, data, mode)
}

func writePEMFileAtomic(path, blockType string, der []byte, mode os.FileMode) error {
	return writePEMFile(path, blockType, der, mode)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := ensureDir(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".authd-tmp-*")
	if err != nil {
		return errors.New("authd: create temp file")
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return errors.New("authd: write temp file")
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return errors.New("authd: chmod temp file")
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return errors.New("authd: sync temp file")
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return errors.New("authd: close temp file")
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return errors.New("authd: replace file")
	}
	return nil
}
