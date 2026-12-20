package crypto

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// PasswordParams holds Argon2id parameters. The baseline defaults are
// documented in docs/identity-api.md; parameters are versioned in the PHC string.
type PasswordParams struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultPasswordParams is the baseline Argon2id configuration (64 MiB, t=2, p=1).
var DefaultPasswordParams = PasswordParams{
	MemoryKiB:   64 * 1024,
	Iterations:  2,
	Parallelism: 1,
	SaltLength:  16,
	KeyLength:   32,
}

const (
	argonVersion     = 19
	minPasswordBytes = 12
	maxPasswordBytes = 1024
)

// ValidatePasswordParams checks parameter bounds before hashing/verifying.
func ValidatePasswordParams(p PasswordParams) error {
	switch {
	case p.MemoryKiB < 8*1024 || p.MemoryKiB > 1024*1024:
		return fmt.Errorf("argon2id memory must be between 8192 and 1048576 KiB")
	case p.Iterations < 1 || p.Iterations > 10:
		return fmt.Errorf("argon2id iterations must be between 1 and 10")
	case p.Parallelism < 1 || p.Parallelism > 16:
		return fmt.Errorf("argon2id parallelism must be between 1 and 16")
	case p.SaltLength < 16 || p.SaltLength > 64:
		return fmt.Errorf("argon2id salt length must be between 16 and 64")
	case p.KeyLength < 16 || p.KeyLength > 64:
		return fmt.Errorf("argon2id key length must be between 16 and 64")
	default:
		return nil
	}
}

// ValidatePasswordPolicy enforces M2 password strength/length bounds.
func ValidatePasswordPolicy(password string) error {
	if len(password) < minPasswordBytes {
		return fmt.Errorf("password must be at least %d bytes", minPasswordBytes)
	}
	if len(password) > maxPasswordBytes {
		return fmt.Errorf("password must be at most %d bytes", maxPasswordBytes)
	}
	if strings.TrimSpace(password) == "" {
		return errors.New("password must not be whitespace only")
	}
	return nil
}

// HashPassword hashes password with Argon2id and returns a PHC-encoded string.
func HashPassword(password string, params PasswordParams) (string, error) {
	if err := ValidatePasswordPolicy(password); err != nil {
		return "", err
	}
	if err := ValidatePasswordParams(params); err != nil {
		return "", err
	}
	salt := make([]byte, params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, params.Iterations, params.MemoryKiB, params.Parallelism, params.KeyLength)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argonVersion, params.MemoryKiB, params.Iterations, params.Parallelism,
		enc.EncodeToString(salt), enc.EncodeToString(hash)), nil
}

// VerifyPassword verifies password against a PHC Argon2id hash in constant time.
// Malformed/unsupported hashes return an error and false (fail closed).
func VerifyPassword(password, encoded string) (bool, error) {
	params, salt, expected, err := parsePasswordHash(encoded)
	if err != nil {
		return false, err
	}
	if len(password) > maxPasswordBytes {
		return false, nil
	}
	actual := argon2.IDKey([]byte(password), salt, params.Iterations, params.MemoryKiB, params.Parallelism, params.KeyLength)
	if len(actual) != len(expected) {
		return false, nil
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

// PasswordHasherParams parses encoded and returns its parameters.
func PasswordHasherParams(encoded string) (PasswordParams, error) {
	params, _, _, err := parsePasswordHash(encoded)
	return params, err
}

// NeedsPasswordRehash reports whether encoded uses different parameters than desired.
func NeedsPasswordRehash(encoded string, desired PasswordParams) bool {
	params, err := PasswordHasherParams(encoded)
	if err != nil {
		return true
	}
	return params != desired
}

func parsePasswordHash(encoded string) (PasswordParams, []byte, []byte, error) {
	var params PasswordParams
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return params, nil, nil, errors.New("invalid argon2id hash format")
	}
	if parts[2] != fmt.Sprintf("v=%d", argonVersion) {
		return params, nil, nil, errors.New("unsupported argon2id version")
	}
	for _, kv := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return params, nil, nil, errors.New("invalid argon2id parameters")
		}
		value, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return params, nil, nil, errors.New("invalid argon2id parameter value")
		}
		switch pair[0] {
		case "m":
			params.MemoryKiB = uint32(value)
		case "t":
			params.Iterations = uint32(value)
		case "p":
			if value > 255 {
				return params, nil, nil, errors.New("invalid argon2id parallelism")
			}
			params.Parallelism = uint8(value)
		default:
			return params, nil, nil, errors.New("unknown argon2id parameter")
		}
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return params, nil, nil, errors.New("invalid argon2id salt encoding")
	}
	hash, err := enc.DecodeString(parts[5])
	if err != nil || len(hash) < 16 || len(hash) > 64 {
		return params, nil, nil, errors.New("invalid argon2id hash encoding")
	}
	params.SaltLength = uint32(len(salt))
	params.KeyLength = uint32(len(hash))
	if err := ValidatePasswordParams(params); err != nil {
		return params, nil, nil, err
	}
	return params, salt, hash, nil
}
