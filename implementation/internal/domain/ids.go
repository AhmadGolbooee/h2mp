package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ID is a UUIDv7 identifier string.
type ID string

// Version is an optimistic-concurrency version counter.
type Version uint64

// Generation is a monotonic configuration/task generation.
type Generation int64

// Clock provides the current UTC time and is injectable for tests.
type Clock interface {
	Now() time.Time
}

// IDGenerator produces new UUIDv7 identifiers.
type IDGenerator interface {
	NewID() (ID, error)
}

// SystemClock is the production clock.
type SystemClock struct{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time { return time.Now().UTC() }

// UUIDv7Generator generates time-ordered UUIDv7 IDs using a Clock.
type UUIDv7Generator struct {
	Clock Clock
	Rand  func([]byte) (int, error)
}

// NewIDGenerator returns a UUIDv7 generator using clock (or SystemClock if nil).
func NewIDGenerator(clock Clock) *UUIDv7Generator {
	if clock == nil {
		clock = SystemClock{}
	}
	return &UUIDv7Generator{Clock: clock, Rand: rand.Read}
}

// NewID generates a UUIDv7 using the system clock and crypto/rand.
func NewID() (ID, error) {
	return NewIDGenerator(SystemClock{}).NewID()
}

// NewID generates a UUIDv7 using the configured clock and entropy source.
func (g *UUIDv7Generator) NewID() (ID, error) {
	clock := g.Clock
	if clock == nil {
		clock = SystemClock{}
	}
	entropySource := g.Rand
	if entropySource == nil {
		entropySource = rand.Read
	}
	var entropy [10]byte
	if _, err := entropySource(entropy[:]); err != nil {
		return "", fmt.Errorf("generate id entropy: %w", err)
	}
	return NewIDAt(clock.Now(), entropy[:])
}

// NewIDAt builds a UUIDv7 from a timestamp and at least 10 bytes of entropy.
func NewIDAt(t time.Time, entropy []byte) (ID, error) {
	if len(entropy) < 10 {
		return "", ValidationError("id", "entropy must be at least 10 bytes")
	}
	ms := t.UTC().UnixMilli()
	if ms < 0 || ms >= (1<<48) {
		return "", ValidationError("id", "timestamp outside UUIDv7 48-bit range")
	}
	var b [16]byte
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	b[6] = 0x70 | (entropy[0] & 0x0f) // version 7 + high 4 bits of rand_a
	b[7] = entropy[1]
	b[8] = 0x80 | (entropy[2] & 0x3f) // RFC 9562 variant 10 + high 6 bits of rand_b
	copy(b[9:], entropy[3:10])

	var buf [36]byte
	hex.Encode(buf[0:8], b[0:4])
	buf[8] = '-'
	hex.Encode(buf[9:13], b[4:6])
	buf[13] = '-'
	hex.Encode(buf[14:18], b[6:8])
	buf[18] = '-'
	hex.Encode(buf[19:23], b[8:10])
	buf[23] = '-'
	hex.Encode(buf[24:36], b[10:16])
	return ID(buf[:]), nil
}

func decodeUUIDv7(id ID) ([16]byte, error) {
	var b [16]byte
	s := string(id)
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return b, fmt.Errorf("not a UUIDv7 string")
	}
	raw := strings.ReplaceAll(s, "-", "")
	if len(raw) != 32 {
		return b, fmt.Errorf("not a UUIDv7 string")
	}
	decoded, err := hex.DecodeString(raw)
	if err != nil || len(decoded) != 16 {
		return b, fmt.Errorf("not a UUIDv7 string")
	}
	copy(b[:], decoded)
	if b[6]>>4 != 7 {
		return b, fmt.Errorf("UUID version is not 7")
	}
	if b[8]>>6 != 0b10 {
		return b, fmt.Errorf("UUID variant is not RFC 9562")
	}
	return b, nil
}

// Valid reports whether id is a syntactically valid UUIDv7.
func (id ID) Valid() bool {
	_, err := decodeUUIDv7(id)
	return err == nil
}

// Validate checks that id is a valid UUIDv7.
func (id ID) Validate(field string) error {
	if _, err := decodeUUIDv7(id); err != nil {
		return ValidationError(field, "invalid UUIDv7: %v", err)
	}
	return nil
}

// ParseID validates and returns a UUIDv7 ID.
func ParseID(value string) (ID, error) {
	id := ID(value)
	if err := id.Validate("id"); err != nil {
		return "", err
	}
	return id, nil
}

// Time returns the timestamp encoded in a UUIDv7 ID.
func (id ID) Time() (time.Time, error) {
	b, err := decodeUUIDv7(id)
	if err != nil {
		return time.Time{}, ValidationError("id", "invalid UUIDv7: %v", err)
	}
	ms := int64(b[0])<<40 | int64(b[1])<<32 | int64(b[2])<<24 | int64(b[3])<<16 | int64(b[4])<<8 | int64(b[5])
	return time.UnixMilli(ms).UTC(), nil
}

// String returns the ID string.
func (id ID) String() string { return string(id) }
