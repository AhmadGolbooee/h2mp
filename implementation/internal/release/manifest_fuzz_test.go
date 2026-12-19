package release

import "testing"

func FuzzDecodeManifest(f *testing.F) {
	valid := `{"format_version":1,"artifact":"h2mp","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","size":123,"version":"0.0.0-m0","commit":"test","created_at":"2026-12-19T00:00:00Z"}`
	f.Add([]byte(valid))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"format_version":2}`))
	f.Add([]byte(`not json`))
	f.Add([]byte(``))

	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := DecodeManifest(data)
		if err != nil {
			return
		}
		if err := m.Validate(); err != nil {
			t.Fatalf("decoded manifest failed validation: %v", err)
		}
		if _, err := Canonical(m); err != nil {
			t.Fatalf("decoded manifest failed canonicalization: %v", err)
		}
	})
}
