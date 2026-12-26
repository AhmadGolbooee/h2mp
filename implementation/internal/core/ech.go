package core

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strings"
)

// ECH (Encrypted Client Hello) key material helpers. The PEM container matches
// Hysteria 2 / sing-box (`ECH KEYS` private block plus `ECH CONFIGS` public
// block) and uses X25519 + HKDF-SHA256 as specified by RFC 9849. The private
// ECH key is write-only secret material and must never be logged or returned
// by API redaction.
const (
	pemBlockECHKeys    = "ECH KEYS"
	pemBlockECHConfigs = "ECH CONFIGS"
	echVersion         = 0xfe0d
	echKEMX25519       = 0x0020
	echKDFHKDFSHA256   = 0x0001
	echMaxKeyPEMBytes  = 16 * 1024
)

// ECHInput configures optional Hysteria 2 Encrypted Client Hello. KeyPEM is
// write-only. When Enabled is true and KeyPEM is empty, ValidateConfigInput
// generates a fresh key and stores it in the encrypted config document.
type ECHInput struct {
	Enabled       bool     `json:"enabled,omitempty"`
	PublicName    string   `json:"public_name,omitempty"`
	ConfigID      *int     `json:"config_id,omitempty"`
	MaxNameLength int      `json:"max_name_length,omitempty"`
	AEADs         []string `json:"aeads,omitempty"`
	KeyPEM        string   `json:"key_pem,omitempty"`
}

func validateECHPublicName(name string) error {
	if len(name) == 0 || len(name) > 253 || net.ParseIP(name) != nil || !strings.Contains(name, ".") {
		return errors.New("ech.public_name must be a DNS name such as public.example.com")
	}
	if strings.HasSuffix(name, ".") || strings.ContainsAny(name, " \t\r\n/:@") {
		return errors.New("ech.public_name must be a DNS name without scheme, port or trailing dot")
	}
	labels := strings.Split(name, ".")
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return errors.New("ech.public_name must not have an entirely numeric final DNS label")
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("invalid DNS label in ech.public_name %q", name)
		}
		for _, c := range label {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
				return errors.New("ech.public_name must contain only DNS labels")
			}
		}
	}
	return nil
}

func normalizeECHAEADs(aeads []string) ([]string, error) {
	if len(aeads) == 0 {
		return []string{"aes-128-gcm"}, nil
	}
	if len(aeads) > 3 {
		return nil, errors.New("ech.aeads accepts at most three AEADs")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(aeads))
	for _, raw := range aeads {
		name := strings.ToLower(strings.TrimSpace(raw))
		switch name {
		case "aes-128-gcm", "aes-256-gcm", "chacha20-poly1305":
		default:
			return nil, errors.New("ech.aeads must be aes-128-gcm, aes-256-gcm or chacha20-poly1305")
		}
		if seen[name] {
			return nil, errors.New("ech.aeads contains a duplicate")
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

func echAEADID(name string) (uint16, error) {
	switch name {
	case "aes-128-gcm":
		return 1, nil
	case "aes-256-gcm":
		return 2, nil
	case "chacha20-poly1305":
		return 3, nil
	default:
		return 0, fmt.Errorf("unsupported ECH AEAD %q", name)
	}
}

func appendECHVector(dst, value []byte) []byte {
	dst = binary.BigEndian.AppendUint16(dst, uint16(len(value)))
	return append(dst, value...)
}

// GenerateECHKeyMaterial creates an X25519 ECH key PEM and the matching public
// base64 ECHConfigList for clients.
func GenerateECHKeyMaterial(publicName string, configID *int, maxNameLength int, aeads []string) (keyPEM, configListBase64 string, err error) {
	if err := validateECHPublicName(publicName); err != nil {
		return "", "", err
	}
	if maxNameLength < 0 || maxNameLength > 255 {
		return "", "", errors.New("ech.max_name_length must be between 0 and 255")
	}
	normalizedAEADs, err := normalizeECHAEADs(aeads)
	if err != nil {
		return "", "", err
	}
	var suites []byte
	for _, name := range normalizedAEADs {
		id, aeadErr := echAEADID(name)
		if aeadErr != nil {
			return "", "", aeadErr
		}
		suites = binary.BigEndian.AppendUint16(suites, echKDFHKDFSHA256)
		suites = binary.BigEndian.AppendUint16(suites, id)
	}
	var id uint8
	if configID != nil {
		if *configID < 0 || *configID > 255 {
			return "", "", errors.New("ech.config_id must be between 0 and 255")
		}
		id = uint8(*configID)
	} else {
		var b [1]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", "", errors.New("core: generate ECH config id")
		}
		id = b[0]
	}
	privateKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", errors.New("core: generate ECH key")
	}
	publicKey := privateKey.PublicKey().Bytes()
	contents := []byte{id}
	contents = binary.BigEndian.AppendUint16(contents, echKEMX25519)
	contents = appendECHVector(contents, publicKey)
	contents = appendECHVector(contents, suites)
	contents = append(contents, uint8(maxNameLength), uint8(len(publicName)))
	contents = append(contents, publicName...)
	contents = binary.BigEndian.AppendUint16(contents, 0) // no extensions
	config := binary.BigEndian.AppendUint16(nil, echVersion)
	config = appendECHVector(config, contents)
	configList := appendECHVector(nil, config)
	keyBlob := appendECHVector(nil, privateKey.Bytes())
	keyBlob = appendECHVector(keyBlob, config)
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: pemBlockECHKeys, Bytes: keyBlob}))
	keyPEM += string(pem.EncodeToMemory(&pem.Block{Type: pemBlockECHConfigs, Bytes: configList}))
	if len(keyPEM) > echMaxKeyPEMBytes {
		return "", "", errors.New("core: generated ECH key exceeds limit")
	}
	return keyPEM, base64.StdEncoding.EncodeToString(configList), nil
}

func findECHPEMBlock(data []byte, blockType string) []byte {
	rest := data
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil
		}
		if block.Type == blockType {
			return block.Bytes
		}
	}
}

func readECHU16Prefixed(data []byte) (payload, rest []byte, err error) {
	if len(data) < 2 {
		return nil, nil, errors.New("truncated length prefix")
	}
	n := int(binary.BigEndian.Uint16(data))
	if len(data) < 2+n {
		return nil, nil, errors.New("length prefix exceeds available data")
	}
	return data[2 : 2+n], data[2+n:], nil
}

func validateECHConfigListBytes(list []byte) error {
	body, rest, err := readECHU16Prefixed(list)
	if err != nil {
		return fmt.Errorf("malformed ECH config list: %w", err)
	}
	if len(rest) != 0 {
		return errors.New("malformed ECH config list: trailing data")
	}
	count := 0
	for len(body) > 0 {
		if len(body) < 4 {
			return errors.New("malformed ECH config list: truncated config header")
		}
		if binary.BigEndian.Uint16(body[:2]) != echVersion {
			return errors.New("malformed ECH config list: unsupported version")
		}
		cfg, next, err := readECHU16Prefixed(body[2:])
		if err != nil {
			return fmt.Errorf("malformed ECH config list: %w", err)
		}
		if len(cfg) < 1+2+2+2+2 {
			return errors.New("malformed ECH config list: config too short")
		}
		body = next
		count++
	}
	if count == 0 {
		return errors.New("ECH config list contains no configs")
	}
	return nil
}

func parseECHKeysBlob(blob []byte) ([]byte, error) {
	var configs []byte
	entries := 0
	for len(blob) > 0 {
		priv, rest, err := readECHU16Prefixed(blob)
		if err != nil || len(priv) == 0 || len(priv) > 128 {
			return nil, errors.New("invalid ECH KEYS block: malformed private key entry")
		}
		config, rest2, err := readECHU16Prefixed(rest)
		if err != nil || len(config) == 0 {
			return nil, errors.New("invalid ECH KEYS block: malformed config entry")
		}
		if err := validateECHConfigListBytes(appendECHVector(nil, config)); err != nil {
			return nil, fmt.Errorf("invalid ECH KEYS block: %w", err)
		}
		configs = append(configs, config...)
		blob = rest2
		entries++
	}
	if entries == 0 {
		return nil, errors.New("invalid ECH KEYS block: no key entries")
	}
	return appendECHVector(nil, configs), nil
}

// ValidateECHKeyPEM validates a Hysteria/sing-box compatible ECH key PEM and
// checks that an optional ECH CONFIGS block matches the derived config list.
func ValidateECHKeyPEM(keyPEM string) error {
	_, err := parseECHKeyPEM(keyPEM)
	return err
}

func parseECHKeyPEM(keyPEM string) ([]byte, error) {
	if len(keyPEM) == 0 || len(keyPEM) > echMaxKeyPEMBytes || strings.ContainsAny(keyPEM, "\x00\r") {
		return nil, errors.New("ech.key_pem missing or exceeds limit")
	}
	blob := findECHPEMBlock([]byte(keyPEM), pemBlockECHKeys)
	if blob == nil {
		return nil, errors.New("ech.key_pem must contain an ECH KEYS PEM block")
	}
	configList, err := parseECHKeysBlob(blob)
	if err != nil {
		return nil, err
	}
	if embedded := findECHPEMBlock([]byte(keyPEM), pemBlockECHConfigs); embedded != nil {
		if err := validateECHConfigListBytes(embedded); err != nil {
			return nil, fmt.Errorf("ech.key_pem ECH CONFIGS block invalid: %w", err)
		}
		if !bytes.Equal(embedded, configList) {
			return nil, errors.New("ech.key_pem ECH CONFIGS block does not match ECH KEYS")
		}
	}
	return configList, nil
}

// ECHConfigListBase64 derives the public client ECHConfigList (base64) from
// validated server ECH key material.
func ECHConfigListBase64(keyPEM string) (string, error) {
	list, err := parseECHKeyPEM(keyPEM)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(list), nil
}

func normalizeECHInput(input *ConfigInput) error {
	if input == nil || input.TLS.ECH == nil {
		return nil
	}
	ech := input.TLS.ECH
	if !ech.Enabled {
		if strings.TrimSpace(ech.PublicName) != "" || strings.TrimSpace(ech.KeyPEM) != "" || len(ech.AEADs) > 0 || ech.MaxNameLength != 0 || ech.ConfigID != nil {
			return errors.New("core: ech options require ech.enabled=true")
		}
		input.TLS.ECH = nil
		return nil
	}
	ech.PublicName = strings.TrimSpace(ech.PublicName)
	aeads, err := normalizeECHAEADs(ech.AEADs)
	if err != nil {
		return err
	}
	ech.AEADs = aeads
	if ech.MaxNameLength < 0 || ech.MaxNameLength > 255 {
		return errors.New("core: ech.max_name_length must be between 0 and 255")
	}
	if ech.ConfigID != nil && (*ech.ConfigID < 0 || *ech.ConfigID > 255) {
		return errors.New("core: ech.config_id must be between 0 and 255")
	}
	if ech.KeyPEM == "[REDACTED]" {
		// Placeholder accepted only so the API update path can resolve the
		// stored key from the previous revision before generating a document.
		if err := validateECHPublicName(ech.PublicName); err != nil && ech.PublicName != "" {
			return err
		}
		return nil
	}
	if strings.TrimSpace(ech.KeyPEM) == "" {
		if err := validateECHPublicName(ech.PublicName); err != nil {
			return err
		}
		keyPEM, _, err := GenerateECHKeyMaterial(ech.PublicName, ech.ConfigID, ech.MaxNameLength, aeads)
		if err != nil {
			return err
		}
		ech.KeyPEM = keyPEM
		if ech.ConfigID == nil {
			// Persist the generated ID implicitly via the key PEM; leave nil so
			// future validation treats the existing key as authoritative.
		}
		return nil
	}
	if err := ValidateECHKeyPEM(ech.KeyPEM); err != nil {
		return err
	}
	return nil
}
