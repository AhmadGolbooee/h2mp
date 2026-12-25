package clientconfig

import (
	"net/url"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/domain"
)

func TestRenderAutoManagesPinForSelfSignedAndDropsStalePinForTrusted(t *testing.T) {
	pin := strings.Repeat("ab", 32)
	in := baseInput(domain.SubscriptionFormatURI)
	in.Instances[0].CertificateFingerprint = pin
	in.Template.PinSHA256 = strings.Repeat("cd", 32) // stale manual pin must be replaced
	body, _, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(strings.TrimSpace(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("pinSHA256"); got != pin {
		t.Fatalf("self-signed auto pin=%q want %q", got, pin)
	}

	// Once a trusted certificate is active, stale pins are removed so clients
	// verify normally and certificate renewal does not require profile edits.
	in.Instances[0].CertificateTrusted = true
	body, _, err = Render(in)
	if err != nil {
		t.Fatal(err)
	}
	u, err = url.Parse(strings.TrimSpace(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("pinSHA256"); got != "" {
		t.Fatalf("trusted certificate must not emit stale pin: %q", got)
	}
}
