package authd

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
)

const (
	// SnapshotSigningKeyLabel domain-separates the snapshot signing seed from the master key.
	SnapshotSigningKeyLabel = "h2mp:authd-snapshot-signing:v1"
	// CredentialPepperLabel domain-separates client credential verifier HMAC keys.
	CredentialPepperLabel = "h2mp:authd-credential-pepper:v1"
	// CallbackSecretHashPrefix is the stored callback secret verifier prefix.
	CallbackSecretHashPrefix = "sha256:"
	// HMACVerifierPrefix is the client credential HMAC verifier prefix.
	HMACVerifierPrefix = "hmac-sha256:"
)

// DeriveCredentialPepper derives the client credential HMAC pepper from the
// existing M2 master key. No second master key is introduced.
func DeriveCredentialPepper(master crypto.MasterKey) []byte {
	return crypto.DeriveKey(master, CredentialPepperLabel)
}

// DeriveSnapshotPrivateKey derives the Ed25519 snapshot signing key from the
// existing M2 master key using a domain-separated label.
func DeriveSnapshotPrivateKey(master crypto.MasterKey) ed25519.PrivateKey {
	seed := crypto.DeriveKey(master, SnapshotSigningKeyLabel)
	return ed25519.NewKeyFromSeed(seed)
}

// SnapshotPublicKeyHex returns the hex public key for a private key.
func SnapshotPublicKeyHex(private ed25519.PrivateKey) string {
	pub := private.Public().(ed25519.PublicKey)
	return hex.EncodeToString(pub)
}

// ParseSnapshotPublicKey parses a hex Ed25519 public key.
func ParseSnapshotPublicKey(value string) (ed25519.PublicKey, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(value))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("authd: invalid snapshot public key")
	}
	return ed25519.PublicKey(raw), nil
}

// SignSnapshot serializes payload deterministically and signs the exact bytes.
func SignSnapshot(private ed25519.PrivateKey, payload SnapshotPayload) (SignedSnapshot, error) {
	var out SignedSnapshot
	if len(private) != ed25519.PrivateKeySize {
		return out, errors.New("authd: invalid snapshot signing key")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return out, errors.New("authd: encode snapshot")
	}
	if len(raw) > MaxSnapshotBytes {
		return out, errors.New("authd: snapshot exceeds limit")
	}
	out.Payload = raw
	out.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, raw))
	return out, nil
}

// VerifySnapshot verifies the envelope signature and strictly decodes the
// payload. It does not check instance/version/TTL; SnapshotCache.Apply does.
func VerifySnapshot(public ed25519.PublicKey, envelope SignedSnapshot) (SnapshotPayload, error) {
	var payload SnapshotPayload
	if len(public) != ed25519.PublicKeySize {
		return payload, errors.New("authd: invalid snapshot public key")
	}
	if len(envelope.Payload) == 0 || len(envelope.Payload) > MaxSnapshotBytes {
		return payload, errors.New("authd: snapshot payload missing or exceeds limit")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(envelope.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return payload, errors.New("authd: invalid snapshot signature encoding")
	}
	if !ed25519.Verify(public, envelope.Payload, sig) {
		return payload, errors.New("authd: snapshot signature verification failed")
	}
	if err := decodeStrictJSON(envelope.Payload, &payload, MaxSnapshotBytes, 12); err != nil {
		return payload, errors.New("authd: invalid snapshot payload")
	}
	if err := ValidateSnapshotPayload(payload); err != nil {
		return payload, err
	}
	return payload, nil
}

// ValidateSnapshotPayload checks closed schema/field bounds.
func ValidateSnapshotPayload(p SnapshotPayload) error {
	if p.Format != SnapshotFormat {
		return errors.New("authd: unsupported snapshot format")
	}
	if strings.TrimSpace(p.SnapshotID) == "" || len(p.SnapshotID) > 128 {
		return errors.New("authd: invalid snapshot id")
	}
	if strings.TrimSpace(p.TenantID) == "" || len(p.TenantID) > 64 {
		return errors.New("authd: invalid snapshot tenant")
	}
	if strings.TrimSpace(p.InstanceID) == "" || len(p.InstanceID) > 64 {
		return errors.New("authd: invalid snapshot instance")
	}
	if p.Version <= 0 {
		return errors.New("authd: invalid snapshot version")
	}
	if p.IssuedAt.IsZero() {
		return errors.New("authd: snapshot issued_at missing")
	}
	if p.TTLSeconds < 0 || p.TTLSeconds > 7*24*3600 {
		return errors.New("authd: invalid snapshot ttl")
	}
	if p.TTLSeconds > DefaultTTLSeconds {
		// The approved offline policy caps TTL at 900 seconds for M6.
		return errors.New("authd: snapshot ttl exceeds approved maximum")
	}
	if p.Policy.Mode != "http" {
		return errors.New("authd: snapshot policy mode must be http")
	}
	if !p.Policy.FailClosed {
		return errors.New("authd: snapshot policy must fail closed")
	}
	if p.Policy.OfflineSnapshotTTLSeconds < 0 || p.Policy.OfflineSnapshotTTLSeconds > DefaultTTLSeconds {
		return errors.New("authd: invalid policy ttl")
	}
	if len(p.VerifierPepper) != 64 {
		return errors.New("authd: invalid verifier pepper")
	}
	if _, err := hex.DecodeString(p.VerifierPepper); err != nil {
		return errors.New("authd: invalid verifier pepper")
	}
	if len(p.Users) > 50000 {
		return errors.New("authd: snapshot has too many users")
	}
	seen := make(map[string]bool, len(p.Users))
	for _, u := range p.Users {
		if strings.TrimSpace(u.ID) == "" || len(u.ID) > 64 || strings.TrimSpace(u.Username) == "" || len(u.Username) > 64 {
			return errors.New("authd: invalid snapshot user")
		}
		if seen[u.Username] {
			return errors.New("authd: duplicate snapshot username")
		}
		seen[u.Username] = true
		switch u.Status {
		case "active", "disabled", "expired", "quota_exceeded", "deleted":
		default:
			return errors.New("authd: invalid snapshot user status")
		}
		if u.ReservedBytes < 0 {
			return errors.New("authd: invalid snapshot reserved bytes")
		}
		if len(u.Quotas) > 32 {
			return errors.New("authd: too many snapshot quotas")
		}
		seenQuota := map[string]bool{}
		for _, q := range u.Quotas {
			if strings.TrimSpace(q.ID) == "" || len(q.ID) > 64 || seenQuota[q.ID] {
				return errors.New("authd: invalid snapshot quota id")
			}
			seenQuota[q.ID] = true
			if !domain.QuotaPeriod(q.Period).Valid() || !domain.QuotaAction(q.Action).Valid() {
				return errors.New("authd: invalid snapshot quota enum")
			}
			if q.SubjectType != "user" && q.SubjectType != "access_profile" {
				return errors.New("authd: invalid snapshot quota subject")
			}
			if q.LimitBytes < 0 || q.BaselineUsedBytes < 0 {
				return errors.New("authd: invalid snapshot quota bytes")
			}
			if q.ResetAnchor.IsZero() || q.ResetAnchor.Nanosecond() != 0 {
				return errors.New("authd: invalid snapshot reset anchor")
			}
			if q.Period == "total" {
				if !q.WindowStart.IsZero() || !q.WindowEnd.IsZero() {
					return errors.New("authd: total quota must not carry a window")
				}
			} else if q.WindowStart.IsZero() || q.WindowEnd.IsZero() || !q.WindowEnd.After(q.WindowStart) {
				return errors.New("authd: invalid snapshot quota window")
			}
			if q.WindowStart.Nanosecond() != 0 || q.WindowEnd.Nanosecond() != 0 {
				return errors.New("authd: snapshot quota window must be second precision")
			}
		}
		if u.Credential != nil {
			c := u.Credential
			if c.Kind != "userpass" && c.Kind != "proxy_password" {
				return errors.New("authd: invalid snapshot credential kind")
			}
			if c.Version < 1 || c.Status != "active" {
				return errors.New("authd: invalid snapshot credential")
			}
			switch c.VerifierType {
			case "argon2id":
				if c.Kind != "userpass" || !strings.HasPrefix(c.Verifier, "$argon2id$") || len(c.Verifier) > 512 {
					return errors.New("authd: invalid snapshot argon2id verifier")
				}
			case "hmac-sha256":
				if !strings.HasPrefix(c.Verifier, HMACVerifierPrefix) || len(c.Verifier) != len(HMACVerifierPrefix)+64 {
					return errors.New("authd: invalid snapshot hmac verifier")
				}
				if _, err := hex.DecodeString(strings.TrimPrefix(c.Verifier, HMACVerifierPrefix)); err != nil {
					return errors.New("authd: invalid snapshot hmac verifier")
				}
			default:
				return errors.New("authd: unsupported snapshot verifier type")
			}
		}
	}
	return nil
}

// GenerateCallbackSecret returns a CSPRNG per-instance callback secret (32
// random bytes, URL-safe so it is safe in URL userinfo).
func GenerateCallbackSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("authd: generate callback secret")
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// GenerateCredentialSecret returns a CSPRNG client proxy credential.
func GenerateCredentialSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("authd: generate credential secret")
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashCallbackSecret returns the constant-time-compare verifier for a callback
// secret. The raw secret is never stored in authd state/cache.
func HashCallbackSecret(secret string) string {
	sum := sha256.Sum256([]byte("h2mp:authd-callback-secret:v1|" + secret))
	return CallbackSecretHashPrefix + hex.EncodeToString(sum[:])
}

// VerifyCallbackSecret checks candidate against the stored SHA-256 verifier.
func VerifyCallbackSecret(candidate, stored string) bool {
	if !strings.HasPrefix(stored, CallbackSecretHashPrefix) {
		return false
	}
	expected, err := hex.DecodeString(strings.TrimPrefix(stored, CallbackSecretHashPrefix))
	if err != nil || len(expected) != sha256.Size {
		return false
	}
	sum := sha256.Sum256([]byte("h2mp:authd-callback-secret:v1|" + candidate))
	return subtle.ConstantTimeCompare(sum[:], expected) == 1
}

// CredentialLookupHash computes the stored keyed verifier for a generated
// credential.
//   - userpass: HMAC(pepper, userpass|tenant|user|kind|version|secret)
//   - proxy_password: HMAC(pepper, proxy-lookup|tenant|secret) so authd can
//     resolve a single-string credential without a username.
func CredentialLookupHash(pepper []byte, tenantID, userID string, kind string, version int64, secret string) string {
	var message string
	if kind == "proxy_password" {
		message = "h2mp:proxy-lookup:v1|" + tenantID + "|" + secret
	} else {
		message = "h2mp:userpass:v1|" + tenantID + "|" + userID + "|" + kind + "|" + strconv.FormatInt(version, 10) + "|" + secret
	}
	mac := hmac.New(sha256.New, pepper)
	_, _ = mac.Write([]byte(message))
	return HMACVerifierPrefix + hex.EncodeToString(mac.Sum(nil))
}

// ProxyLookupHash computes the candidate lookup hash for a single-string
// proxy_password credential.
func ProxyLookupHash(pepper []byte, tenantID, candidate string) string {
	return CredentialLookupHash(pepper, tenantID, "", "proxy_password", 0, candidate)
}

// VerifyCredentialLookup performs a constant-time comparison of a candidate
// secret against storedVerifier for the supplied context.
func VerifyCredentialLookup(pepper []byte, tenantID, userID, username, kind string, version int64, candidate, stored string) bool {
	_ = username
	if !strings.HasPrefix(stored, HMACVerifierPrefix) {
		return false
	}
	computed := CredentialLookupHash(pepper, tenantID, userID, kind, version, candidate)
	if len(computed) != len(stored) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(computed), []byte(stored)) == 1
}

// DecodeVerifierPepper parses the snapshot verifier pepper.
func DecodeVerifierPepper(value string) ([]byte, error) {
	raw, err := hex.DecodeString(value)
	if err != nil || len(raw) != 32 {
		return nil, fmt.Errorf("authd: invalid verifier pepper")
	}
	return raw, nil
}
