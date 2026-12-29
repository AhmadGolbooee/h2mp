package acme

import "testing"

func TestValidateContactEmailRejectsNonASCIIAndMalformed(t *testing.T) {
	if got, err := ValidateContactEmail("  Ops@Example.COM "); err != nil || got != "ops@example.com" {
		t.Fatalf("valid email: %q %v", got, err)
	}
	for _, bad := range []string{
		"", "no-at.example.com", "a@b", "a@@example.com", "a b@example.com",
		"dirac\u200f@example.com", // hidden RTL mark from RTL keyboard/copy-paste
		"dirac\u200c@example.com", // zero-width non-joiner
		"dirac\u06f7\u06f3@example.com", // Persian digits
		"bad@example..com", ".bad@example.com",
	} {
		if _, err := ValidateContactEmail(bad); err == nil {
			t.Fatalf("invalid ACME contact email accepted: %q", bad)
		}
	}
}
