package config_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/config"
	"h2mp.local/h2mp/internal/testutil"
)

func TestResolvePrecedence(t *testing.T) {
	flagVal := "from-flag"
	env := map[string]string{"H2MP_TEST_VALUE": "from-env"}
	lookup := func(name string) (string, bool) {
		value, ok := env[name]
		return value, ok
	}
	file := map[string]string{"log_level": "from-file"}

	got := config.Resolve(config.ResolveOptions{
		Key: "log_level", Default: "info", FlagValue: &flagVal,
		EnvName: "H2MP_TEST_VALUE", LookupEnv: lookup, File: file,
	})
	testutil.RequireEqual(t, got.Value, "from-flag", "flag precedence")
	testutil.RequireEqual(t, got.Source, config.SourceFlag, "flag source")
	testutil.Require(t, got.Set, "flag should be set")

	got = config.Resolve(config.ResolveOptions{
		Key: "log_level", Default: "info",
		EnvName: "H2MP_TEST_VALUE", LookupEnv: lookup, File: file,
	})
	testutil.RequireEqual(t, got.Value, "from-env", "env precedence")
	testutil.RequireEqual(t, got.Source, config.SourceEnv, "env source")

	got = config.Resolve(config.ResolveOptions{
		Key: "log_level", Default: "info",
		EnvName: "H2MP_MISSING_VALUE", LookupEnv: lookup, File: file,
	})
	testutil.RequireEqual(t, got.Value, "from-file", "file precedence")
	testutil.RequireEqual(t, got.Source, config.SourceFile, "file source")

	got = config.Resolve(config.ResolveOptions{
		Key: "log_level", Default: "info",
		EnvName: "H2MP_MISSING_VALUE", LookupEnv: lookup,
	})
	testutil.RequireEqual(t, got.Value, "info", "default value")
	testutil.RequireEqual(t, got.Source, config.SourceDefault, "default source")
	testutil.Require(t, got.Set, "non-empty default should be set")

	got = config.Resolve(config.ResolveOptions{Key: "missing"})
	testutil.RequireEqual(t, got.Value, "", "empty default value")
	testutil.Require(t, !got.Set, "empty default should not be set")
}

func TestResolveEmptyEnvIsPresent(t *testing.T) {
	lookup := func(string) (string, bool) { return "", true }
	got := config.Resolve(config.ResolveOptions{
		Key: "value", Default: "fallback", EnvName: "H2MP_EMPTY", LookupEnv: lookup,
		File: map[string]string{"value": "file"},
	})
	testutil.RequireEqual(t, got.Value, "", "present empty env overrides file")
	testutil.RequireEqual(t, got.Source, config.SourceEnv, "source env")
	testutil.Require(t, got.Set, "present env is set")
}

func TestJSONFileLoader(t *testing.T) {
	dir := testutil.TempDir(t)
	valid := testutil.WriteFile(t, dir, "valid.json", []byte(`{"log_level":"debug","service":"h2mp"}`))
	loader := config.JSONFileLoader{}
	values, err := loader.Load(context.Background(), valid)
	testutil.RequireNoError(t, err, "load valid")
	testutil.RequireEqual(t, values["log_level"], "debug", "log_level")
	testutil.RequireEqual(t, values["service"], "h2mp", "service")

	nonString := testutil.WriteFile(t, dir, "nonstring.json", []byte(`{"port":8080}`))
	if _, err := loader.Load(context.Background(), nonString); err == nil {
		t.Fatal("expected error for non-string config value")
	}

	trailing := testutil.WriteFile(t, dir, "trailing.json", []byte(`{"a":"b"} {"c":"d"}`))
	if _, err := loader.Load(context.Background(), trailing); err == nil {
		t.Fatal("expected error for trailing JSON")
	}

	array := testutil.WriteFile(t, dir, "array.json", []byte(`["a"]`))
	if _, err := loader.Load(context.Background(), array); err == nil {
		t.Fatal("expected error for JSON array")
	}

	nullFile := testutil.WriteFile(t, dir, "null.json", []byte(`null`))
	if _, err := loader.Load(context.Background(), nullFile); err == nil {
		t.Fatal("expected error for null config")
	}

	if _, err := loader.Load(context.Background(), filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected error for missing file")
	}
	if _, err := loader.Load(context.Background(), ""); err == nil {
		t.Fatal("expected error for empty path")
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := loader.Load(canceled, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	oversized := filepath.Join(dir, "oversized.json")
	big := `{"a":"` + strings.Repeat("x", config.MaxFileBytes) + `"}`
	testutil.RequireNoError(t, os.WriteFile(oversized, []byte(big), 0o600), "write oversized")
	if _, err := loader.Load(context.Background(), oversized); err == nil {
		t.Fatal("expected error for oversized config file")
	}
}

func TestPatternRedactor(t *testing.T) {
	redactor := config.NewRedactor()
	cases := []struct {
		name     string
		input    string
		secret   string
		expected string
	}{
		{"password", "login password=canary-secret-alpha", "canary-secret-alpha", "password=[REDACTED]"},
		{"token", "token: canary-token-beta", "canary-token-beta", "token: [REDACTED]"},
		{"bearer", "Authorization: Bearer canary.bearer-gamma", "canary.bearer-gamma", "Authorization: [REDACTED]"},
		{"api key", "api_key=canary-api-delta", "canary-api-delta", "api_key=[REDACTED]"},
		{"plain", "service started normally", "", "service started normally"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactor.Redact(tc.input)
			if tc.secret != "" && strings.Contains(got, tc.secret) {
				t.Fatalf("redacted output still contains secret %q: %q", tc.secret, got)
			}
			if !strings.Contains(got, tc.expected) {
				t.Fatalf("expected %q in %q", tc.expected, got)
			}
		})
	}
}
