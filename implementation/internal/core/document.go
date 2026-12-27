package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
)

func sha256Sum(data []byte) [32]byte { return sha256.Sum256(data) }

// ConfigDocument is the complete config revision material stored only in
// encrypted form at rest. It includes write-only secrets and certificate key.
type ConfigDocument struct {
	InstanceName string              `json:"instance_name"`
	Input        ConfigInput         `json:"input"`
	StatsSecret  string              `json:"stats_secret"`
	ConfigYAML   string              `json:"config_yaml"`
	ConfigSHA256 string              `json:"config_sha256"`
	Certificate  CertificateMaterial `json:"certificate"`
	GeneratedAt  time.Time           `json:"generated_at"`
}

// GenerateConfigDocument validates input, generates fresh per-revision stats
// secret and self-signed cert/key, renders YAML and returns the document.
func GenerateConfigDocument(input ConfigInput, instanceName string, now time.Time) (ConfigDocument, error) {
	return GenerateConfigDocumentWithOptions(input, instanceName, now, "", nil)
}

// GenerateConfigDocumentWithOptions generates a config document using an
// existing stats secret and/or verified certificate material. Supplying the
// previous stats secret and a new certificate produces a certificate-only
// revision whose rendered config hash is unchanged (M5 hot-reload path).
func GenerateConfigDocumentWithOptions(input ConfigInput, instanceName string, now time.Time, statsSecret string, certMaterial *CertificateMaterial) (ConfigDocument, error) {
	var out ConfigDocument
	if _, err := PathsForInstance(instanceName); err != nil {
		return out, err
	}
	if err := ValidateConfigInput(&input); err != nil {
		return out, err
	}
	if input.TLS.ECH != nil && input.TLS.ECH.Enabled && input.TLS.ECH.KeyPEM == "[REDACTED]" {
		return out, errors.New("core: ech key placeholder is unresolved")
	}
	if statsSecret == "" {
		secretBytes := make([]byte, MaxStatsSecretHexBytes)
		if _, err := io.ReadFull(rand.Reader, secretBytes); err != nil {
			return out, errors.New("core: generate stats secret")
		}
		statsSecret = hex.EncodeToString(secretBytes)
	}
	if len(statsSecret) != statsSecretHexLength || !isLowerHex(statsSecret) {
		return out, errors.New("core: invalid stats secret")
	}
	requiredSANs := RequiredCertificateSANs(input)
	var cert CertificateMaterial
	if certMaterial == nil {
		generated, err := GenerateSelfSigned(requiredSANs, now)
		if err != nil {
			return out, err
		}
		cert = generated
	} else {
		info, err := ValidateCertificateBundle(certMaterial.CertPEM, certMaterial.KeyPEM, certMaterial.FingerprintSHA256, requiredSANs, now)
		if err != nil {
			return out, err
		}
		cert = CertificateBundleMaterial(info, certMaterial.KeyPEM)
	}
	yamlConfig, err := RenderYAML(input, statsSecret, instanceName)
	if err != nil {
		return out, err
	}
	out = ConfigDocument{
		InstanceName: instanceName, Input: input, StatsSecret: statsSecret,
		ConfigYAML: yamlConfig, ConfigSHA256: SHA256Hex([]byte(yamlConfig)),
		Certificate: cert, GeneratedAt: now.UTC(),
	}
	return out, nil
}

// ParseConfigDocument strictly decodes and validates a stored document.
func ParseConfigDocument(data []byte, now time.Time) (ConfigDocument, error) {
	var doc ConfigDocument
	if len(data) == 0 || len(data) > 128*1024 {
		return doc, errors.New("core: config document missing or exceeds limit")
	}
	if err := agentproto.DecodeStrict(data, &doc, 8); err != nil {
		return doc, errors.New("core: corrupt config document")
	}
	if _, err := PathsForInstance(doc.InstanceName); err != nil {
		return doc, err
	}
	if err := ValidateConfigInput(&doc.Input); err != nil {
		return doc, err
	}
	if len(doc.StatsSecret) != statsSecretHexLength || !isLowerHex(doc.StatsSecret) {
		return doc, errors.New("core: corrupt stats secret")
	}
	yamlConfig, err := RenderYAML(doc.Input, doc.StatsSecret, doc.InstanceName)
	if err != nil {
		return doc, err
	}
	if yamlConfig != doc.ConfigYAML || SHA256Hex([]byte(yamlConfig)) != doc.ConfigSHA256 {
		return doc, errors.New("core: config document integrity mismatch")
	}
	if _, err := ValidateCertificateBundle(doc.Certificate.CertPEM, doc.Certificate.KeyPEM, doc.Certificate.FingerprintSHA256, RequiredCertificateSANs(doc.Input), now); err != nil {
		return doc, err
	}
	return doc, nil
}

// DesiredStateFromDocument builds the bounded Agent desired-state response.
// It contains write-only config/certificate material and is only sent over the
// authenticated local peercred socket.
func DesiredStateFromDocument(instanceID, instanceName string, generation int64, doc ConfigDocument, unitName string) (agentproto.DesiredStateResponse, error) {
	out := agentproto.DesiredStateResponse{
		InstanceID: instanceID, InstanceName: instanceName, Generation: generation,
		UnitName: unitName, ConfigSHA256: doc.ConfigSHA256, ConfigYAML: doc.ConfigYAML,
		Certificate: agentproto.DesiredCertificate{
			CertPEM: doc.Certificate.CertPEM, KeyPEM: doc.Certificate.KeyPEM,
			FingerprintSHA256: doc.Certificate.FingerprintSHA256, Serial: doc.Certificate.Serial,
			SANs: doc.Certificate.SANs, NotBefore: doc.Certificate.NotBefore, NotAfter: doc.Certificate.NotAfter,
		},
		ClientCAPEM: doc.Input.TLS.ClientCAPEM,
	}
	if doc.Input.TLS.ECH != nil && doc.Input.TLS.ECH.Enabled {
		if err := ValidateECHKeyPEM(doc.Input.TLS.ECH.KeyPEM); err != nil {
			return out, errors.New("core: desired state ECH key invalid")
		}
		out.ECHKeyPEM = doc.Input.TLS.ECH.KeyPEM
	}
	if len(out.ClientCAPEM) > MaxClientCAPEMBytes || len(out.Certificate.KeyPEM) > 16*1024 || len(out.ConfigYAML) > MaxConfigYAMLBytes || len(out.ECHKeyPEM) > echMaxKeyPEMBytes {
		return out, fmt.Errorf("core: desired state exceeds bounds")
	}
	return out, nil
}
