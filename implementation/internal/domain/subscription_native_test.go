package domain

import "testing"

func TestNativeSubscriptionFormatsAllowlistAndDefaults(t *testing.T) {
	all := SupportedSubscriptionFormats()
	if len(all) != 7 {
		t.Fatalf("supported formats=%v", all)
	}
	for _, format := range []string{"xray", "singbox-full", "mihomo"} {
		if !ValidSubscriptionFormat(format) || !IsNativeSubscriptionFormat(format) || !ValidDeliveryFormat(format) {
			t.Fatalf("native format %q not recognized", format)
		}
	}
	for _, legacy := range []string{"uri", "clash", "singbox", "json"} {
		if !ValidSubscriptionFormat(legacy) || IsNativeSubscriptionFormat(legacy) || !ValidDeliveryFormat(legacy) {
			t.Fatalf("legacy format %q regression", legacy)
		}
	}
	defaults := DefaultSubscriptionFormats()
	if len(defaults) != 7 {
		t.Fatalf("default formats=%v", defaults)
	}
	for _, native := range NativeSubscriptionFormats() {
		if _, err := SubscriptionFormatsJSON(append([]string{"uri"}, native), true); err != nil {
			t.Fatalf("native format %q rejected: %v", native, err)
		}
	}
	if ValidSubscriptionFormat("unknown") || ValidSubscriptionFormat("singbox_full") || ValidDeliveryFormat("unknown") {
		t.Fatal("unknown format accepted")
	}
	if _, err := ParseSubscriptionFormats(`["uri","uri"]`, true); err == nil {
		t.Fatal("duplicate formats accepted")
	}
}
