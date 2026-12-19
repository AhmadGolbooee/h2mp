package domain

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	// TimestampFormat is the fixed-width UTC timestamp format used for storage
	// and canonical hashing so lexicographic and chronological order agree.
	TimestampFormat = "2006-01-02T15:04:05.000000000Z"
	MaxIDNameLength = 64
)

// FormatTimestamp formats t in fixed-width UTC RFC3339 form.
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(TimestampFormat)
}

// ParseTimestamp parses a fixed-width or RFC3339 UTC timestamp.
func ParseTimestamp(value string) (time.Time, error) {
	if parsed, err := time.Parse(TimestampFormat, value); err == nil {
		return parsed.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

var (
	usernameRegexp     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,62}[A-Za-z0-9]$`)
	tenantSlugRegexp   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
	instanceNameRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	unitNameRegexp     = regexp.MustCompile(`^h2mp-instance@[a-z0-9][a-z0-9-]{0,31}\.service$`)
	hexRegexp          = regexp.MustCompile(`^[0-9a-f]+$`)
)

// ValidateUsername validates an administrator/username value (3-64 chars).
func ValidateUsername(field, value string) error {
	if !usernameRegexp.MatchString(value) || len(value) < 3 || len(value) > 64 {
		return ValidationError(field, "must be 3-64 characters of letters, digits, '.', '_' or '-', starting and ending alphanumeric")
	}
	return nil
}

// ValidateTenantSlug validates a lowercase tenant slug (3-63 chars).
func ValidateTenantSlug(value string) error {
	if len(value) < 3 || len(value) > 63 || !tenantSlugRegexp.MatchString(value) {
		return ValidationError("slug", "must be 3-63 lowercase alphanumeric/hyphen characters starting and ending alphanumeric")
	}
	return nil
}

// ValidateInstanceName validates a lowercase instance name (1-32 chars).
func ValidateInstanceName(value string) error {
	if len(value) > 32 || !instanceNameRegexp.MatchString(value) {
		return ValidationError("name", "must be 1-32 lowercase alphanumeric/hyphen characters starting alphanumeric")
	}
	return nil
}

// ValidateUnitName validates an H2MP instance systemd unit name.
func ValidateUnitName(value string) error {
	if !unitNameRegexp.MatchString(value) {
		return ValidationError("unit_name", "must match h2mp-instance@<instance>.service with a valid instance name")
	}
	return nil
}

// ValidatePath validates an absolute POSIX path without traversal, NUL, backslash or empty segments.
func ValidatePath(field, value string) error {
	if value == "" || len(value) > 4096 {
		return ValidationError(field, "path must be 1-4096 characters")
	}
	if strings.ContainsRune(value, '\x00') || strings.Contains(value, `\`) {
		return ValidationError(field, "path contains forbidden characters")
	}
	if !strings.HasPrefix(value, "/") {
		return ValidationError(field, "path must be absolute")
	}
	if strings.Contains(value, "//") {
		return ValidationError(field, "path must not contain empty segments")
	}
	cleaned := path.Clean(value)
	if cleaned != value {
		return ValidationError(field, "path must not contain traversal or redundant segments")
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." || segment == "." {
			return ValidationError(field, "path must not contain traversal segments")
		}
	}
	return nil
}

// ValidateSHA256Hex validates a 64-character lowercase SHA-256 hex digest.
func ValidateSHA256Hex(field, value string) error {
	if len(value) != 64 || !hexRegexp.MatchString(value) {
		return ValidationError(field, "must be 64 lowercase hex characters")
	}
	return nil
}

// ValidateNonNegativeBytes validates a >=0 byte count.
func ValidateNonNegativeBytes(field string, value int64) error {
	if value < 0 {
		return ValidationError(field, "must be non-negative")
	}
	return nil
}

// ValidatePositiveBytes validates a >0 byte limit.
func ValidatePositiveBytes(field string, value int64) error {
	if value <= 0 {
		return ValidationError(field, "must be greater than zero")
	}
	return nil
}

// ValidateTimeRange validates non-zero timestamps with end >= start.
func ValidateTimeRange(field string, start, end time.Time) error {
	if start.IsZero() || end.IsZero() {
		return ValidationError(field, "timestamps must be non-zero")
	}
	if end.Before(start) {
		return ValidationError(field, "end must not be before start")
	}
	return nil
}

// ValidatePortRange validates a TCP/UDP port range.
func ValidatePortRange(field string, start, end int) error {
	if start < 1 || end > 65535 || start > end {
		return ValidationError(field, "must satisfy 1 <= start <= end <= 65535")
	}
	return nil
}

// ValidateJSONObject validates that value is a JSON object (or empty string when allowEmpty).
func ValidateJSONObject(field, value string, allowEmpty bool) error {
	if strings.TrimSpace(value) == "" {
		if allowEmpty {
			return nil
		}
		return ValidationError(field, "JSON object must not be empty")
	}
	trimmed := bytes.TrimSpace([]byte(value))
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ValidationError(field, "must be a JSON object")
	}
	var decoded map[string]any
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return ValidationError(field, "invalid JSON: %v", err)
	}
	return nil
}

// TenantScope binds a repository operation to one tenant.
type TenantScope struct {
	TenantID ID
}

// NewTenantScope validates and returns a tenant scope.
func NewTenantScope(tenantID ID) (TenantScope, error) {
	if err := tenantID.Validate("tenant_id"); err != nil {
		return TenantScope{}, err
	}
	return TenantScope{TenantID: tenantID}, nil
}

// Validate checks the scope tenant ID.
func (s TenantScope) Validate() error {
	return s.TenantID.Validate("tenant_id")
}

// Secret wraps plaintext secret bytes so accidental formatting/serialization is redacted.
// It is not a storage format; encrypted fields use ciphertext bytes.
type Secret []byte

// String redacts the secret.
func (s Secret) String() string { return "[REDACTED]" }

// GoString redacts the secret.
func (s Secret) GoString() string { return "[REDACTED]" }

// MarshalJSON redacts the secret.
func (s Secret) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

// Bytes returns a copy of the secret bytes.
func (s Secret) Bytes() []byte {
	if len(s) == 0 {
		return nil
	}
	out := make([]byte, len(s))
	copy(out, s)
	return out
}

// Len returns the secret length without exposing content.
func (s Secret) Len() int { return len(s) }

// DecodeHex decodes a lowercase/uppercase hex string and returns the bytes.
func DecodeHex(value string) ([]byte, error) {
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return nil, err
	}
	return decoded, nil
}
