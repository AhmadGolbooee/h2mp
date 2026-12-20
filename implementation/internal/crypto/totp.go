package crypto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// TOTPSecretBytes is the CSPRNG secret size (160 bits).
	TOTPSecretBytes = 20
	// TOTPDigits is the standard TOTP code length.
	TOTPDigits = 6
	// TOTPPeriodSeconds is the standard TOTP time step.
	TOTPPeriodSeconds = 30
	// TOTPSkewSteps is the default +/-1 step validation window.
	TOTPSkewSteps = 1
)

var totpBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret returns a random 20-byte TOTP secret.
func GenerateTOTPSecret() ([]byte, error) {
	secret := make([]byte, TOTPSecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate totp secret: %w", err)
	}
	return secret, nil
}

// TOTPSecretBase32 encodes a secret for provisioning URIs.
func TOTPSecretBase32(secret []byte) string {
	return totpBase32.EncodeToString(secret)
}

// TOTPProvisioningURI builds an otpauth:// URI for an administrator.
func TOTPProvisioningURI(issuer, account string, secret []byte) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", TOTPSecretBase32(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprintf("%d", TOTPDigits))
	q.Set("period", fmt.Sprintf("%d", TOTPPeriodSeconds))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// TOTPCode computes the 6-digit TOTP code for counter.
func TOTPCodeForCounter(secret []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (int(sum[offset])&0x7f)<<24 |
		int(sum[offset+1])<<16 |
		int(sum[offset+2])<<8 |
		int(sum[offset+3])
	return fmt.Sprintf("%06d", value%1000000)
}

// TOTPCode computes the 6-digit TOTP code at time t.
func TOTPCode(secret []byte, t time.Time) string {
	return TOTPCodeForCounter(secret, uint64(t.UTC().Unix()/TOTPPeriodSeconds))
}

// ValidateTOTP checks code within +/- skew steps and requires counter > lastCounter
// (monotonic replay protection). It returns the matched counter when valid.
func ValidateTOTP(secret []byte, code string, now time.Time, skewSteps int, lastCounter int64) (int64, bool) {
	if len(secret) == 0 || len(code) != TOTPDigits || skewSteps < 0 || skewSteps > 2 {
		return 0, false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	baseCounter := now.UTC().Unix() / TOTPPeriodSeconds
	for delta := -skewSteps; delta <= skewSteps; delta++ {
		counter := baseCounter + int64(delta)
		if counter < 1 || counter <= lastCounter {
			continue
		}
		expected := TOTPCodeForCounter(secret, uint64(counter))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return counter, true
		}
	}
	return 0, false
}

// TOTPCodeReused reports whether code matches a counter <= lastCounter (replay detection for tests).
func TOTPCodeReused(secret []byte, code string, now time.Time, skewSteps int, lastCounter int64) bool {
	if len(secret) == 0 || len(code) != TOTPDigits {
		return false
	}
	baseCounter := now.UTC().Unix() / TOTPPeriodSeconds
	for delta := -skewSteps; delta <= skewSteps; delta++ {
		counter := baseCounter + int64(delta)
		if counter < 1 || counter > lastCounter {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(TOTPCodeForCounter(secret, uint64(counter))), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// NormalizeTOTPCode trims spaces/hyphens from user-entered codes.
func NormalizeTOTPCode(code string) string {
	return strings.ReplaceAll(strings.TrimSpace(code), "-", "")
}
