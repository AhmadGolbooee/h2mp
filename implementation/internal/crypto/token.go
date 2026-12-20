package crypto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	// TokenPepperLabel is the domain-separation label for token/session pepper derivation.
	TokenPepperLabel = "h2mp:token-pepper:v1"
	// CursorKeyLabel is the domain-separation label for signed cursor keys.
	CursorKeyLabel = "h2mp:cursor-key:v1"
)

// DeriveKey derives a domain-separated 32-byte key from the master key using HMAC-SHA-256.
func DeriveKey(master MasterKey, label string) []byte {
	mac := hmac.New(sha256.New, master.key[:])
	_, _ = mac.Write([]byte(label))
	return mac.Sum(nil)
}

// DeriveTokenPepper returns the keyed-hash pepper used for session/API/CSRF token hashes.
func DeriveTokenPepper(master MasterKey) []byte {
	return DeriveKey(master, TokenPepperLabel)
}

// DeriveCursorKey returns the HMAC key for signed pagination cursors.
func DeriveCursorKey(master MasterKey) []byte {
	return DeriveKey(master, CursorKeyLabel)
}

// GenerateToken returns a CSPRNG URL-safe token with the requested entropy bytes.
func GenerateToken(numBytes int) (string, error) {
	if numBytes < 12 || numBytes > 128 {
		return "", fmt.Errorf("token entropy must be between 12 and 128 bytes")
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// GenerateAPIKey returns (prefixForStorage, secretPart, fullKey) using
// h2mp_<hex prefix>_<secret> with a CSPRNG prefix and >=256-bit secret.
// The prefix is hex so it never contains the '_' delimiter; the secret uses
// URL-safe base64 and is parsed as the remainder of the key.
func GenerateAPIKey() (prefix, secret string, fullKey string, err error) {
	prefixBytes := make([]byte, 6)
	if _, err = rand.Read(prefixBytes); err != nil {
		return "", "", "", fmt.Errorf("generate api key prefix: %w", err)
	}
	secretBytes := make([]byte, 32)
	if _, err = rand.Read(secretBytes); err != nil {
		return "", "", "", fmt.Errorf("generate api key secret: %w", err)
	}
	prefixPart := hex.EncodeToString(prefixBytes)
	prefix = "h2mp_" + prefixPart
	secret = base64.RawURLEncoding.EncodeToString(secretBytes)
	fullKey = prefix + "_" + secret
	return prefix, secret, fullKey, nil
}

// ParseAPIKey splits and validates an API key's shape (lookup only; hash is checked by services).
func ParseAPIKey(fullKey string) (prefix, secret string, err error) {
	parts := strings.SplitN(fullKey, "_", 3)
	if len(parts) != 3 || parts[0] != "h2mp" || len(parts[1]) != 12 || len(parts[2]) < 32 {
		return "", "", errors.New("invalid api key format")
	}
	if _, decodeErr := hex.DecodeString(parts[1]); decodeErr != nil {
		return "", "", errors.New("invalid api key format")
	}
	return parts[0] + "_" + parts[1], parts[2], nil
}
