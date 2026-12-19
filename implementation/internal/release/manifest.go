// Package release provides M0 release-manifest signing and verification
// scaffolding using the Go standard library only.
package release

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// CurrentFormatVersion is the M0 placeholder manifest format version.
const CurrentFormatVersion = 1

// MaxManifestBytes bounds decoded manifest input.
const MaxManifestBytes = 64 * 1024

var (
	// ErrUnsupportedFormat indicates an unsupported manifest format_version.
	ErrUnsupportedFormat = errors.New("unsupported manifest format_version")
	// ErrInvalidManifest indicates malformed or incomplete manifest content.
	ErrInvalidManifest = errors.New("invalid manifest")
	// ErrInvalidSignature indicates a missing, malformed, or wrong signature/key.
	ErrInvalidSignature = errors.New("invalid manifest signature")
)

// Manifest is the M0 placeholder release manifest. The schema is versioned by
// FormatVersion and may be extended in M11 without breaking v1 semantics.
type Manifest struct {
	FormatVersion int    `json:"format_version"`
	Artifact      string `json:"artifact"`
	SHA256        string `json:"sha256"`
	Size          int64  `json:"size"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	CreatedAt     string `json:"created_at"`
}

// Validate checks required fields, format version, digest shape, size, and
// RFC3339 timestamp. It fails closed for unsupported format versions.
func (m Manifest) Validate() error {
	if m.FormatVersion != CurrentFormatVersion {
		return fmt.Errorf("%w: got %d, want %d", ErrUnsupportedFormat, m.FormatVersion, CurrentFormatVersion)
	}
	if strings.TrimSpace(m.Artifact) == "" {
		return fmt.Errorf("%w: artifact is empty", ErrInvalidManifest)
	}
	if len(m.SHA256) != 64 {
		return fmt.Errorf("%w: sha256 must be 64 lowercase hex characters", ErrInvalidManifest)
	}
	for _, r := range m.SHA256 {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return fmt.Errorf("%w: sha256 must be 64 lowercase hex characters", ErrInvalidManifest)
		}
	}
	if m.Size < 0 {
		return fmt.Errorf("%w: size must be non-negative", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("%w: version is empty", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.Commit) == "" {
		return fmt.Errorf("%w: commit is empty", ErrInvalidManifest)
	}
	if _, err := time.Parse(time.RFC3339, m.CreatedAt); err != nil {
		return fmt.Errorf("%w: created_at must be RFC3339: %v", ErrInvalidManifest, err)
	}
	return nil
}

// Canonical returns the deterministic canonical JSON encoding of a valid
// manifest. Field order follows the Manifest struct definition.
func Canonical(m Manifest) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("%w: encode canonical manifest: %v", ErrInvalidManifest, err)
	}
	return encoded, nil
}

// DecodeManifest strictly decodes and validates a manifest JSON document.
// Unknown fields, trailing data, oversized input, malformed JSON, and
// unsupported format versions fail closed.
func DecodeManifest(data []byte) (Manifest, error) {
	if len(data) == 0 {
		return Manifest{}, fmt.Errorf("%w: empty input", ErrInvalidManifest)
	}
	if len(data) > MaxManifestBytes {
		return Manifest{}, fmt.Errorf("%w: input exceeds %d bytes", ErrInvalidManifest, MaxManifestBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Manifest{}, fmt.Errorf("%w: trailing data after manifest object", ErrInvalidManifest)
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// Sign validates the manifest, canonicalizes it, and returns a detached
// Ed25519 signature over the canonical bytes.
func Sign(priv ed25519.PrivateKey, m Manifest) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("%w: invalid private key length", ErrInvalidSignature)
	}
	canonical, err := Canonical(m)
	if err != nil {
		return nil, err
	}
	return ed25519.Sign(priv, canonical), nil
}

// Verify validates the manifest and verifies a detached Ed25519 signature over
// its canonical encoding. Unsupported formats and malformed manifests return
// their validation errors; wrong keys/signatures return ErrInvalidSignature.
func Verify(pub ed25519.PublicKey, m Manifest, sig []byte) error {
	if len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%w: invalid public key or signature length", ErrInvalidSignature)
	}
	canonical, err := Canonical(m)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, canonical, sig) {
		return ErrInvalidSignature
	}
	return nil
}
