package version_test

import (
	"encoding/json"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/testutil"
	"h2mp.local/h2mp/internal/version"
)

func TestBuildNonEmpty(t *testing.T) {
	info := version.Build()
	for name, value := range map[string]string{
		"version": info.Version, "commit": info.Commit, "date": info.Date, "dirty": info.Dirty,
		"go_version": info.GoVersion, "os": info.OS, "arch": info.Arch,
	} {
		testutil.Require(t, strings.TrimSpace(value) != "", "build field %s is empty", name)
	}
	text := info.String()
	testutil.Require(t, strings.Contains(text, info.Version), "string missing version: %s", text)
	testutil.Require(t, strings.Contains(text, info.OS+"/"+info.Arch), "string missing platform: %s", text)
}

func TestBuildInfoJSONAndInjection(t *testing.T) {
	testutil.SetBuildInfo(t, "9.9.9-test", "deadbeef", "2026-12-19T00:00:00Z", "true")
	info := version.Build()
	testutil.RequireEqual(t, info.Version, "9.9.9-test", "version injection")
	testutil.RequireEqual(t, info.Commit, "deadbeef", "commit injection")
	testutil.RequireEqual(t, info.Date, "2026-12-19T00:00:00Z", "date injection")
	testutil.RequireEqual(t, info.Dirty, "true", "dirty injection")

	raw, err := json.Marshal(info)
	testutil.RequireNoError(t, err, "marshal info")
	var fields map[string]string
	testutil.RequireNoError(t, json.Unmarshal(raw, &fields), "unmarshal info")
	expectedKeys := []string{"version", "commit", "date", "dirty", "go_version", "os", "arch"}
	testutil.RequireEqual(t, len(fields), len(expectedKeys), "json field count")
	for _, key := range expectedKeys {
		testutil.Require(t, fields[key] != "", "json field %s is empty", key)
	}
	wantJSON := `{"version":"9.9.9-test","commit":"deadbeef","date":"2026-12-19T00:00:00Z","dirty":"true"`
	testutil.Require(t, strings.HasPrefix(string(raw), wantJSON), "unexpected json prefix: %s", raw)
}
