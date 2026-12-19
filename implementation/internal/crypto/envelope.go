package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

const (
	envelopeVersion    byte = 1
	dekSize                 = 32
	gcmNonceSize            = 12
	gcmTagSize              = 16
	wrappedDEKSize          = dekSize + gcmTagSize
	envelopeHeaderSize      = 1 + gcmNonceSize + wrappedDEKSize + gcmNonceSize
)

var envelopeDEKAAD = []byte("h2mp:envelope:v1:dek")

// EnvelopeCipher encrypts each value with a random DEK and wraps the DEK with
// the master key using AES-256-GCM. Record AAD binds ciphertext to its row/field.
type EnvelopeCipher struct {
	master MasterKey
}

// NewEnvelopeCipher creates an envelope cipher for master.
func NewEnvelopeCipher(master MasterKey) *EnvelopeCipher {
	return &EnvelopeCipher{master: master}
}

// Encrypt encrypts plaintext with a fresh random DEK and nonce, binding aad to
// the payload ciphertext. The returned blob is versioned and self-contained.
func (c *EnvelopeCipher) Encrypt(plaintext, aad []byte) ([]byte, error) {
	if c == nil {
		return nil, errors.New("envelope cipher is nil")
	}
	dek := make([]byte, dekSize)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return nil, fmt.Errorf("generate data key: %w", err)
	}
	defer wipe(dek)

	masterAEAD, err := newGCM(c.master.key[:])
	if err != nil {
		return nil, err
	}
	nonceWrap := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonceWrap); err != nil {
		return nil, fmt.Errorf("generate wrap nonce: %w", err)
	}
	wrappedDEK := masterAEAD.Seal(nil, nonceWrap, dek, envelopeDEKAAD)

	payloadAEAD, err := newGCM(dek)
	if err != nil {
		return nil, err
	}
	noncePayload := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, noncePayload); err != nil {
		return nil, fmt.Errorf("generate payload nonce: %w", err)
	}
	ciphertext := payloadAEAD.Seal(nil, noncePayload, plaintext, aad)

	blob := make([]byte, 0, envelopeHeaderSize+len(ciphertext))
	blob = append(blob, envelopeVersion)
	blob = append(blob, nonceWrap...)
	blob = append(blob, wrappedDEK...)
	blob = append(blob, noncePayload...)
	blob = append(blob, ciphertext...)
	return blob, nil
}

// Decrypt authenticates and decrypts blob with aad. Any failure returns an
// error and never returns partial plaintext/ciphertext.
func (c *EnvelopeCipher) Decrypt(blob, aad []byte) ([]byte, error) {
	if c == nil {
		return nil, errors.New("envelope cipher is nil")
	}
	parts, err := parseEnvelope(blob)
	if err != nil {
		return nil, err
	}
	masterAEAD, err := newGCM(c.master.key[:])
	if err != nil {
		return nil, err
	}
	dek, err := masterAEAD.Open(nil, parts.nonceWrap, parts.wrappedDEK, envelopeDEKAAD)
	if err != nil {
		return nil, fmt.Errorf("unwrap data key: %w", err)
	}
	defer wipe(dek)
	payloadAEAD, err := newGCM(dek)
	if err != nil {
		return nil, err
	}
	plaintext, err := payloadAEAD.Open(nil, parts.noncePayload, parts.ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("decrypt payload: %w", err)
	}
	return plaintext, nil
}

// Rewrap decrypts/validates blob under the current master key and returns a
// new blob whose DEK is wrapped under newMaster. Payload ciphertext/nonce are
// preserved unchanged.
func (c *EnvelopeCipher) Rewrap(blob, aad []byte, newMaster MasterKey) ([]byte, error) {
	if c == nil {
		return nil, errors.New("envelope cipher is nil")
	}
	parts, err := parseEnvelope(blob)
	if err != nil {
		return nil, err
	}
	masterAEAD, err := newGCM(c.master.key[:])
	if err != nil {
		return nil, err
	}
	dek, err := masterAEAD.Open(nil, parts.nonceWrap, parts.wrappedDEK, envelopeDEKAAD)
	if err != nil {
		return nil, fmt.Errorf("unwrap data key: %w", err)
	}
	defer wipe(dek)
	payloadAEAD, err := newGCM(dek)
	if err != nil {
		return nil, err
	}
	if _, err := payloadAEAD.Open(nil, parts.noncePayload, parts.ciphertext, aad); err != nil {
		return nil, fmt.Errorf("validate payload before rewrap: %w", err)
	}
	newAEAD, err := newGCM(newMaster.key[:])
	if err != nil {
		return nil, err
	}
	newNonceWrap := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, newNonceWrap); err != nil {
		return nil, fmt.Errorf("generate new wrap nonce: %w", err)
	}
	newWrappedDEK := newAEAD.Seal(nil, newNonceWrap, dek, envelopeDEKAAD)
	out := make([]byte, 0, len(blob))
	out = append(out, envelopeVersion)
	out = append(out, newNonceWrap...)
	out = append(out, newWrappedDEK...)
	out = append(out, parts.noncePayload...)
	out = append(out, parts.ciphertext...)
	return out, nil
}

type envelopeParts struct {
	nonceWrap    []byte
	wrappedDEK   []byte
	noncePayload []byte
	ciphertext   []byte
}

func parseEnvelope(blob []byte) (envelopeParts, error) {
	var parts envelopeParts
	if len(blob) < envelopeHeaderSize+gcmTagSize {
		return parts, errors.New("envelope is truncated")
	}
	if blob[0] != envelopeVersion {
		return parts, fmt.Errorf("unsupported envelope version %d", blob[0])
	}
	offset := 1
	parts.nonceWrap = blob[offset : offset+gcmNonceSize]
	offset += gcmNonceSize
	parts.wrappedDEK = blob[offset : offset+wrappedDEKSize]
	offset += wrappedDEKSize
	parts.noncePayload = blob[offset : offset+gcmNonceSize]
	offset += gcmNonceSize
	parts.ciphertext = blob[offset:]
	return parts, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	return aead, nil
}

func wipe(buf []byte) {
	for i := range buf {
		buf[i] = 0
	}
}

// KeyedHashHex returns lowercase hex HMAC-SHA-256(pepper, data).
func KeyedHashHex(pepper, data []byte) string {
	mac := hmac.New(sha256.New, pepper)
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyKeyedHashHex verifies expectedHex using constant-time comparison.
func VerifyKeyedHashHex(pepper, data []byte, expectedHex string) bool {
	expected, err := hex.DecodeString(expectedHex)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, pepper)
	_, _ = mac.Write(data)
	return hmac.Equal(mac.Sum(nil), expected)
}
