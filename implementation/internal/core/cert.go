package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"strings"
	"time"
)

// CertificateMaterial is the generated self-signed certificate/key and metadata.
// KeyPEM is write-only secret material and must never be returned by APIs/logs.
type CertificateMaterial struct {
	CertPEM           string    `json:"cert_pem"`
	KeyPEM            string    `json:"key_pem"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	Serial            string    `json:"serial"`
	SANs              []string  `json:"sans"`
	NotBefore         time.Time `json:"not_before"`
	NotAfter          time.Time `json:"not_after"`
}

// Public returns public certificate metadata without the private key.
func (c CertificateMaterial) Public() PublicCertificate {
	return PublicCertificate{
		CertPEM: c.CertPEM, FingerprintSHA256: c.FingerprintSHA256, Serial: c.Serial,
		SANs: append([]string(nil), c.SANs...), NotBefore: c.NotBefore, NotAfter: c.NotAfter,
	}
}

// GenerateSelfSigned creates an ECDSA P-256 self-signed server certificate with
// all validated SANs, bounded validity, 0600-modeled key and SHA-256 pin.
func GenerateSelfSigned(rawSANs []string, now time.Time) (CertificateMaterial, error) {
	var out CertificateMaterial
	sans, err := normalizeSANs(rawSANs)
	if err != nil {
		return out, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return out, errors.New("core: generate certificate key")
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil || serial.Sign() <= 0 {
		return out, errors.New("core: generate certificate serial")
	}
	cn := "h2mp-instance"
	var dnsNames []string
	var ips []net.IP
	for _, san := range sans {
		if ip := net.ParseIP(san); ip != nil {
			ips = append(ips, ip)
			continue
		}
		dnsNames = append(dnsNames, san)
		if cn == "h2mp-instance" {
			cn = strings.TrimPrefix(san, "*.")
		}
	}
	notBefore := now.UTC().Add(-5 * time.Minute).Truncate(time.Second)
	notAfter := now.UTC().Add(DefaultSelfSignedDays * 24 * time.Hour).Truncate(time.Second)
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"H2MP"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return out, errors.New("core: create certificate")
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return out, errors.New("core: marshal certificate key")
	}
	out = CertificateMaterial{
		CertPEM:   string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		KeyPEM:    string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})),
		Serial:    serial.Text(16),
		SANs:      sans,
		NotBefore: notBefore, NotAfter: notAfter,
	}
	out.FingerprintSHA256 = SHA256Hex(der)
	if err := ValidateCertificateMaterial(out.CertPEM, out.KeyPEM, out.FingerprintSHA256, now); err != nil {
		return CertificateMaterial{}, err
	}
	return out, nil
}

// ValidateCertificateMaterial parses cert/key PEM, checks key match, SANs,
// validity bounds and expected SHA-256 pin.
func ValidateCertificateMaterial(certPEM, keyPEM, expectedFingerprint string, now time.Time) error {
	if len(certPEM) == 0 || len(certPEM) > 32*1024 || len(keyPEM) == 0 || len(keyPEM) > 16*1024 {
		return errors.New("core: certificate/key material missing or exceeds limit")
	}
	if _, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM)); err != nil {
		return errors.New("core: certificate/key pair invalid")
	}
	block, rest := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" || strings.TrimSpace(string(rest)) != "" {
		return errors.New("core: invalid certificate PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return errors.New("core: parse certificate")
	}
	if expectedFingerprint != "" && SHA256Hex(cert.Raw) != expectedFingerprint {
		return errors.New("core: certificate fingerprint mismatch")
	}
	if len(cert.DNSNames) == 0 && len(cert.IPAddresses) == 0 {
		return errors.New("core: certificate has no SANs")
	}
	if cert.NotAfter.Before(cert.NotBefore) || cert.NotAfter.Sub(cert.NotBefore) > MaxSelfSignedValidityDays*24*time.Hour+10*time.Minute {
		return errors.New("core: certificate validity outside allowed bound")
	}
	if !now.IsZero() && (now.Before(cert.NotBefore) || now.After(cert.NotAfter)) {
		return errors.New("core: certificate is not currently valid")
	}
	return nil
}

// ValidateClientCAPEM validates a bounded public CA certificate PEM bundle.
func ValidateClientCAPEM(pemData string) error {
	trimmed := strings.TrimSpace(pemData)
	if trimmed == "" || len(trimmed) > MaxClientCAPEMBytes {
		return errors.New("core: client CA PEM missing or exceeds limit")
	}
	if strings.Contains(strings.ToUpper(trimmed), "PRIVATE KEY") {
		return errors.New("core: client CA must not contain private key material")
	}
	rest := []byte(trimmed)
	count := 0
	for len(rest) > 0 {
		block, remaining := pem.Decode(rest)
		if block == nil {
			return errors.New("core: invalid client CA PEM")
		}
		if block.Type != "CERTIFICATE" {
			return errors.New("core: client CA must contain only certificates")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA {
			return errors.New("core: client CA certificate is not a CA")
		}
		count++
		rest = remaining
	}
	if count == 0 {
		return errors.New("core: client CA PEM contains no certificates")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(trimmed)) {
		return errors.New("core: client CA PEM could not be loaded")
	}
	return nil
}

// ParseCertificatePEM returns the parsed first certificate and SHA-256 pin.
func ParseCertificatePEM(certPEM string) (*x509.Certificate, string, error) {
	block, rest := pem.Decode([]byte(strings.TrimSpace(certPEM)))
	if block == nil || block.Type != "CERTIFICATE" || strings.TrimSpace(string(rest)) != "" {
		return nil, "", errors.New("core: invalid certificate PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, "", errors.New("core: parse certificate")
	}
	return cert, hex.EncodeToString(sha256Raw(cert.Raw)), nil
}

func sha256Raw(data []byte) []byte {
	sum := sha256Sum(data)
	return sum[:]
}
