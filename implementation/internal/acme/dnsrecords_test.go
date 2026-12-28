package acme

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCheckAddressRecordResolutionManualDNSValidation(t *testing.T) {
	t.Setenv("H2MP_ACME_DNS_FIXTURE", "panel.example.test=203.0.113.10,v6.example.test=2001:db8::10")
	addrs, err := CheckAddressRecordResolution(context.Background(), "panel.example.test", RecordTypeA, "203.0.113.10", true, 200*time.Millisecond)
	if err != nil || len(addrs) != 1 || addrs[0].String() != "203.0.113.10" {
		t.Fatalf("matching A record: addrs=%v err=%v", addrs, err)
	}
	addrs6, err := CheckAddressRecordResolution(context.Background(), "v6.example.test", RecordTypeAAAA, "2001:db8::10", true, 200*time.Millisecond)
	if err != nil || len(addrs6) != 1 || addrs6[0].String() != "2001:db8::10" {
		t.Fatalf("matching AAAA record: addrs=%v err=%v", addrs6, err)
	}
	if _, err := CheckAddressRecordResolution(context.Background(), "panel.example.test", RecordTypeA, "203.0.113.11", true, -time.Second); err == nil || !strings.Contains(err.Error(), "resolves to") {
		t.Fatalf("mismatched A record must fail: %v", err)
	}
	if _, err := CheckAddressRecordResolution(context.Background(), "missing.example.test", RecordTypeA, "203.0.113.10", true, -time.Second); err == nil {
		t.Fatal("missing manual DNS record must fail propagation verification")
	}
	if _, err := CheckAddressRecordResolution(context.Background(), "panel.example.test", RecordTypeAAAA, "2001:db8::10", true, -time.Second); err == nil {
		t.Fatal("family mismatch must fail propagation verification")
	}
}

func TestReplaceAddressRecordUpdatesSingleConflictWhileUpsertFailsClosed(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	var mu sync.Mutex
	updated := false
	var updatedContent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"zone-1","name":"example.com"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/zones/zone-1/dns_records":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"rec-1","name":"example.com","type":"A","content":"198.51.100.1","proxied":false,"ttl":300}]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/zones/zone-1/dns_records/rec-1":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			updated = true
			updatedContent, _ = body["content"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"id": "rec-1", "name": "example.com", "type": "A", "content": updatedContent, "proxied": false, "ttl": 300,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider, err := NewCloudflareProvider("test-token", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Panel-style UpsertAddressRecord keeps fail-closed conflict semantics.
	if _, err := provider.UpsertAddressRecord(context.Background(), "example.com", RecordTypeA, "203.0.113.10", false, 300); err == nil {
		t.Fatalf("UpsertAddressRecord conflict err=%v want ConflictError", err)
	} else if _, ok := err.(*ConflictError); !ok {
		t.Fatalf("UpsertAddressRecord conflict err=%T %v want *ConflictError", err, err)
	}
	if updated {
		t.Fatal("UpsertAddressRecord unexpectedly updated conflicting record")
	}
	// Remote-node ReplaceAddressRecord updates the single conflicting record.
	res, err := provider.ReplaceAddressRecord(context.Background(), "example.com", RecordTypeA, "203.0.113.10", false, 300)
	if err != nil {
		t.Fatalf("ReplaceAddressRecord: %v", err)
	}
	if !res.Updated || res.Created || !updated || updatedContent != "203.0.113.10" || res.Record.Content != "203.0.113.10" {
		t.Fatalf("replace result=%+v updated=%v content=%q", res, updated, updatedContent)
	}
	if !strings.Contains(res.Record.RecordID, "rec-1") {
		t.Fatalf("replace record id=%q", res.Record.RecordID)
	}
}
