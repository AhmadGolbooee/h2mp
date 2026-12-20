package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// CursorPayload is the opaque keyset pagination cursor payload.
type CursorPayload struct {
	Endpoint    string `json:"endpoint"`
	PrincipalID string `json:"principal_id"`
	TenantID    string `json:"tenant_id"`
	LastTS      string `json:"last_ts"`
	LastID      string `json:"last_id"`
	ExpiresAt   int64  `json:"expires_at"`
}

// CursorCodec signs/verifies pagination cursors bound to endpoint/principal/tenant.
type CursorCodec struct {
	key   []byte
	clock domain.Clock
	ttl   time.Duration
}

// Encode signs and encodes a cursor payload.
func (c *CursorCodec) Encode(payload CursorPayload) (string, error) {
	if payload.ExpiresAt == 0 {
		payload.ExpiresAt = c.clock.Now().UTC().Add(c.ttl).Unix()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, c.key)
	_, _ = mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

// Decode verifies a cursor token and returns its payload.
func (c *CursorCodec) Decode(token string) (CursorPayload, error) {
	var out CursorPayload
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return out, domain.ValidationError("cursor", "invalid cursor")
	}
	mac := hmac.New(sha256.New, c.key)
	_, _ = mac.Write([]byte(parts[0]))
	expected := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(expected, got) {
		return out, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return out, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
	}
	if out.ExpiresAt == 0 || c.clock.Now().UTC().Unix() > out.ExpiresAt {
		return out, domain.NewError(domain.ProblemInvalidCursor, "cursor expired")
	}
	return out, nil
}

// Cursor returns the service's cursor codec.
func (s *Service) Cursor() *CursorCodec { return s.cursor() }
