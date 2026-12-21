package logging

import (
	"strings"
	"testing"
	"time"
)

func TestBufferBoundedNewestFirstFilterAndRedaction(t *testing.T) {
	buffer := NewBuffer(3)
	if _, err := buffer.Write([]byte(`{"level":"INFO","msg":"hello","password":"hunter2","safe":"yes"}`)); err != nil {
		t.Fatal(err)
	}
	buffer.Add("warn", "login token=super-secret-token", map[string]any{
		"authorization": "Bearer abc.def", "note": "keep me", "nested": map[string]any{"secret": "password=inline-secret"},
	})
	buffer.Add("error", "disk failure", nil)
	buffer.Add("info", "fourth entry", nil)
	entries, total := buffer.Entries(Filter{})
	if total != 3 || len(entries) != 3 {
		t.Fatalf("bounded ring total=%d len=%d", total, len(entries))
	}
	if entries[0].Message != "fourth entry" || entries[2].Level != "warn" {
		t.Fatalf("newest-first order wrong: %+v", entries)
	}
	raw := entries[0].Message + entries[1].Message + entries[2].Message
	for _, secret := range []string{"hunter2", "super-secret-token", "abc.def", "inline-secret"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("log buffer leaked %q: %s", secret, raw)
		}
	}
	filtered, filteredTotal := buffer.Entries(Filter{Level: "warn"})
	if filteredTotal != 1 || len(filtered) != 1 || filtered[0].Level != "warn" {
		t.Fatalf("level filter: %d %+v", filteredTotal, filtered)
	}
	if !strings.Contains(filtered[0].Fields["authorization"].(string), "[REDACTED]") || filtered[0].Fields["note"] != "keep me" {
		t.Fatalf("field redaction: %+v", filtered[0].Fields)
	}
	nested := filtered[0].Fields["nested"].(map[string]any)
	if !strings.Contains(nested["secret"].(string), "[REDACTED]") {
		t.Fatalf("nested redaction: %+v", nested)
	}
	if got, _ := buffer.Entries(Filter{Query: "FOURTH"}); len(got) != 1 || got[0].Message != "fourth entry" {
		t.Fatalf("query filter: %+v", got)
	}
	if got, _ := buffer.Entries(Filter{Limit: 1, Offset: 1}); len(got) != 1 || got[0].Message != "disk failure" {
		t.Fatalf("limit/offset filter: %+v", got)
	}
	future := time.Now().UTC().Add(time.Minute)
	if got, _ := buffer.Entries(Filter{From: &future}); len(got) != 0 {
		t.Fatalf("future from filter should exclude older entries: %+v", got)
	}
	past := time.Now().UTC().Add(-time.Hour)
	if got, _ := buffer.Entries(Filter{From: &past}); len(got) == 0 {
		t.Fatal("past from filter excluded recent entries")
	}
	var nilBuffer *Buffer
	if got, total := nilBuffer.Entries(Filter{}); len(got) != 0 || total != 0 {
		t.Fatal("nil buffer should return empty results")
	}
}
