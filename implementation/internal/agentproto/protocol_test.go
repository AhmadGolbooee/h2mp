package agentproto

import (
	"strings"
	"testing"
)

func TestDecodeStrictRejectsNonObjectsAndMalformedJSON(t *testing.T) {
	type sample struct {
		A int    `json:"a"`
		B string `json:"b,omitempty"`
	}
	valid := []string{`{"a":1}`, `{"a":2,"b":"x"}`}
	for _, raw := range valid {
		var out sample
		if err := DecodeStrict([]byte(raw), &out, 4); err != nil {
			t.Fatalf("valid %s rejected: %v", raw, err)
		}
	}
	invalid := []string{
		`null`, `[]`, `"x"`, `1`, `true`, `{} {}`, `{"a":1} trailing`,
		`{"a":1,"a":2}`, `{"a":1,"unknown":true}`, `{"a":"bad"}`,
		strings.Repeat("[", 20) + strings.Repeat("]", 20),
		string([]byte{0xff, 0xfe}),
		strings.Repeat(" ", MaxBodyBytes+1),
	}
	for _, raw := range invalid {
		var out sample
		if err := DecodeStrict([]byte(raw), &out, 4); err == nil {
			t.Fatalf("invalid JSON accepted: %.80q", raw)
		}
	}
	if !ValidateProtocol("1.0") || !ValidateProtocol("1.9") || ValidateProtocol("2.0") || ValidateProtocol("") {
		t.Fatal("protocol validation mismatch")
	}
	for _, id := range []string{"req-0001", "A_b.c-12", strings.Repeat("a", 128)} {
		if !ValidateRequestID(id) {
			t.Fatalf("valid request id rejected: %q", id)
		}
	}
	for _, id := range []string{"short", "bad id", "bad/id", strings.Repeat("a", 129), ""} {
		if ValidateRequestID(id) {
			t.Fatalf("invalid request id accepted: %q", id)
		}
	}
}

func FuzzDecodeStrict(f *testing.F) {
	f.Add([]byte(`{"a":1}`))
	f.Add([]byte(`{"a":1,"a":2}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"a":1} {}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var out map[string]any
		if err := DecodeStrict(data, &out, 8); err == nil {
			if out == nil {
				t.Fatal("nil object accepted")
			}
		}
	})
}
