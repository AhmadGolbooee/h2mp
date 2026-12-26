package domain

import (
	"strings"
	"testing"
)

func TestParsePortSetNormalizationAndValidation(t *testing.T) {
	good := []struct {
		raw  string
		want string
	}{
		{"443", "443"},
		{"8443,2053,2083,2087,2096", "2053,2083,2087,2096,8443"},
		{"443,8443,2053-2096", "443,2053-2096,8443"},
		{"80,80-82,81,8080", "80-82,8080"},
		{"2052,2053-2096", "2052-2096"},
		{" 53 , 123 , 3478 ", "53,123,3478"},
	}
	for _, tc := range good {
		got, err := ParsePortSet(tc.raw)
		if err != nil {
			t.Fatalf("ParsePortSet(%q): %v", tc.raw, err)
		}
		if canonical := FormatPortSet(got); canonical != tc.want {
			t.Fatalf("ParsePortSet(%q)=%q want %q", tc.raw, canonical, tc.want)
		}
	}
	bad := []string{
		"", " ", "0", "65536", "1-0", "80-70", "2096-2053,2052", "80,", ",80", "80,,81",
		"80-81-82", "abc", "1-4097", "1-65535",
	}
	for _, raw := range bad {
		if _, err := ParsePortSet(raw); err == nil {
			t.Fatalf("ParsePortSet(%q) accepted invalid port set", raw)
		}
	}
	// Duplicate-heavy but valid sets are eliminated before the port-count bound.
	dup := strings.TrimSuffix(strings.Repeat("1-4096,", 5), ",")
	if got, err := ParsePortSet(dup); err != nil || FormatPortSet(got) != "1-4096" {
		t.Fatalf("duplicate-heavy port set rejected: %v %v", got, err)
	}
}

func TestPortSetHelpersAndValidation(t *testing.T) {
	intervals, err := ParsePortSet("443,8443,2053-2096")
	if err != nil {
		t.Fatal(err)
	}
	if !PortSetContains(intervals, 443) || !PortSetContains(intervals, 2053) || !PortSetContains(intervals, 2080) || PortSetContains(intervals, 3000) || PortSetContains(intervals, 2097) {
		t.Fatalf("contains mismatch: %+v", intervals)
	}
	without := SubtractPort(intervals, 443)
	if got := FormatPortSet(without); got != "2053-2096,8443" {
		t.Fatalf("subtract base port = %q", got)
	}
	split := SubtractPort([]PortInterval{{Start: 400, End: 500}}, 443)
	if got := FormatPortSet(split); got != "400-442,444-500" {
		t.Fatalf("split range = %q", got)
	}
	fixed := HoppingProfile{Name: "set", PortSet: "8443, 443, 8443-8443", IntervalMode: "fixed", IntervalSeconds: intPtr(30)}
	if err := ValidateHoppingProfile(&fixed); err != nil {
		t.Fatalf("validate port set: %v", err)
	}
	if fixed.PortSet != "443,8443" || fixed.PortStart != 443 || fixed.PortEnd != 8443 {
		t.Fatalf("normalized profile = %+v", fixed)
	}
	// Legacy range input still migrates to PortSet.
	legacy := HoppingProfile{Name: "legacy", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed", IntervalSeconds: intPtr(30)}
	if err := ValidateHoppingProfile(&legacy); err != nil || legacy.PortSet != "20000-20010" {
		t.Fatalf("legacy profile = %+v err=%v", legacy, err)
	}
}
