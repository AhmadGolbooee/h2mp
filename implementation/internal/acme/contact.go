package acme

import (
	"errors"
	"strings"
)

// ValidateContactEmail validates the ACME account contact email. ACME CAs
// (Let's Encrypt) require printable ASCII addresses; non-ASCII or hidden
// bidirectional/zero-width characters are rejected explicitly instead of
// failing later during account registration.
func ValidateContactEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", errors.New("ACME contact email is required")
	}
	if len(email) > 254 {
		return "", errors.New("ACME contact email is too long")
	}
	for i := 0; i < len(email); i++ {
		if email[i] < 0x21 || email[i] > 0x7e {
			return "", errors.New("ACME contact email must contain only ASCII characters")
		}
	}
	if strings.ContainsAny(email, " <>()[]\\,;:\"") {
		return "", errors.New("ACME contact email contains invalid characters")
	}
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 || strings.Contains(email[:at], "@") {
		return "", errors.New("ACME contact email is invalid")
	}
	localPart := email[:at]
	if strings.HasPrefix(localPart, ".") || strings.HasSuffix(localPart, ".") || strings.Contains(localPart, "..") {
		return "", errors.New("ACME contact email local part is invalid")
	}
	domainPart := email[at+1:]
	if strings.HasPrefix(domainPart, ".") || strings.HasSuffix(domainPart, ".") || strings.Contains(domainPart, "..") || !strings.Contains(domainPart, ".") {
		return "", errors.New("ACME contact email domain is invalid")
	}
	return email, nil
}
