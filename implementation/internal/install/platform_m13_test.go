package install

import (
	"strings"
	"testing"
)

func TestM13SupportedDistributionMatrix(t *testing.T) {
	accepted := []struct {
		name   string
		fields map[string]string
	}{
		{"ubuntu 22.04", map[string]string{"ID": "ubuntu", "VERSION_ID": "22.04"}},
		{"ubuntu 24.04", map[string]string{"ID": "ubuntu", "VERSION_ID": "24.04"}},
		{"debian 12", map[string]string{"ID": "debian", "VERSION_ID": "12"}},
		{"debian 13", map[string]string{"ID": "debian", "VERSION_ID": "13"}},
		{"rhel 9.4", map[string]string{"ID": "rhel", "VERSION_ID": "9.4"}},
		{"rocky 9", map[string]string{"ID": "rocky", "VERSION_ID": "9.3"}},
		{"almalinux 9", map[string]string{"ID": "almalinux", "VERSION_ID": "9.2"}},
		{"centos 9 stream", map[string]string{"ID": "centos", "VERSION_ID": "9"}},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			if err := supportedDistribution(tc.fields); err != nil {
				t.Fatalf("expected supported %s: %v", tc.name, err)
			}
		})
	}
	rejected := []struct {
		name   string
		fields map[string]string
	}{
		{"ubuntu 20.04", map[string]string{"ID": "ubuntu", "VERSION_ID": "20.04"}},
		{"ubuntu missing version", map[string]string{"ID": "ubuntu"}},
		{"debian 11", map[string]string{"ID": "debian", "VERSION_ID": "11"}},
		{"rhel 8", map[string]string{"ID": "rhel", "VERSION_ID": "8.9"}},
		{"fedora 40", map[string]string{"ID": "fedora", "VERSION_ID": "40"}},
		{"alpine", map[string]string{"ID": "alpine", "VERSION_ID": "3.20"}},
		{"empty", map[string]string{}},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if err := supportedDistribution(tc.fields); err == nil {
				t.Fatalf("expected unsupported %s", tc.name)
			}
		})
	}
}

func TestM13ParseOSReleaseAndSystemdVersion(t *testing.T) {
	fields := parseOSRelease("# comment\nID=ubuntu\nVERSION_ID=\"24.04\"\nPRETTY_NAME='Ubuntu 24.04 LTS'\n")
	if fields["ID"] != "ubuntu" || fields["VERSION_ID"] != "24.04" || fields["PRETTY_NAME"] != "Ubuntu 24.04 LTS" {
		t.Fatalf("parseOSRelease unexpected: %#v", fields)
	}
	for _, version := range []string{
		"systemd 249 (249.11-0ubuntu3.12)",
		"systemd 252 (252.22-1~deb12u1)",
		"systemd 255 (255.4-1ubuntu8.18)",
		"systemd 257 (257.1-1)",
	} {
		if !supportedSystemdVersion(version) {
			t.Fatalf("systemd version %q should be supported", version)
		}
	}
	for _, version := range []string{"systemd 248 (248-1)", "systemd 258 (258-1)", "upstart", "", "systemd unknown"} {
		if supportedSystemdVersion(version) {
			t.Fatalf("systemd version %q should be rejected", version)
		}
	}
	if !strings.Contains(supportedDistribution(map[string]string{"ID": "debian", "VERSION_ID": "11"}).Error(), "Debian") {
		t.Fatal("Debian rejection message should name the distribution")
	}
}
