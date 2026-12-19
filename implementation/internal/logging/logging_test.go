package logging_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/config"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/testutil"
)

func TestLoggerRedactsSecretsAndHasFields(t *testing.T) {
	var buf bytes.Buffer
	logger, err := logging.New(&buf, logging.Options{
		Level: "info", Service: "h2mp", Version: "1.2.3-test", Redactor: config.NewRedactor(),
	})
	testutil.RequireNoError(t, err, "new logger")
	logger.Info("login password=canary-msg-secret", "token", "canary-attr-token", "user", "alice")
	logger.Error("failed Bearer canary.bearer-token", "secret", "canary-attr-secret")

	output := buf.String()
	for _, secret := range []string{"canary-msg-secret", "canary-attr-token", "canary-attr-secret", "canary.bearer-token"} {
		testutil.Require(t, !strings.Contains(output, secret), "output leaked %q: %s", secret, output)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	testutil.RequireEqual(t, len(lines), 2, "log line count")
	for _, line := range lines {
		var record map[string]any
		testutil.RequireNoError(t, json.Unmarshal([]byte(line), &record), "valid json log")
		testutil.RequireEqual(t, record["service"], "h2mp", "service field")
		testutil.RequireEqual(t, record["version"], "1.2.3-test", "version field")
		testutil.Require(t, record["time"] != nil && record["level"] != nil && record["msg"] != nil, "missing base fields")
	}
}

func TestLoggerWithAndAttrRedaction(t *testing.T) {
	var buf bytes.Buffer
	logger, err := logging.New(&buf, logging.Options{Level: "debug", Service: "h2mp", Version: "test"})
	testutil.RequireNoError(t, err, "new logger")
	child := logger.With("component", "cli", "password", "canary-bound-secret")
	child.Info("child password=canary-inline-secret", slog.String("api_key", "canary-slog-key"), slog.String("note", "token=canary-note"))

	output := buf.String()
	for _, secret := range []string{"canary-bound-secret", "canary-inline-secret", "canary-slog-key", "canary-note"} {
		testutil.Require(t, !strings.Contains(output, secret), "output leaked %q: %s", secret, output)
	}
	var record map[string]any
	testutil.RequireNoError(t, json.Unmarshal([]byte(strings.TrimSpace(output)), &record), "valid json log")
	testutil.RequireEqual(t, record["component"], "cli", "component")
	testutil.RequireEqual(t, record["password"], "[REDACTED]", "bound password redacted")
	testutil.RequireEqual(t, record["api_key"], "[REDACTED]", "slog attr api_key redacted")
}

func TestLoggerConfigurationErrors(t *testing.T) {
	var buf bytes.Buffer
	if _, err := logging.New(nil, logging.Options{}); err == nil {
		t.Fatal("expected error for nil writer")
	}
	if _, err := logging.New(&buf, logging.Options{Level: "verbose"}); err == nil {
		t.Fatal("expected error for invalid level")
	}
	for _, level := range []string{"", "debug", "info", "warn", "warning", "error"} {
		if _, err := logging.New(&buf, logging.Options{Level: level}); err != nil {
			t.Fatalf("level %q should be accepted: %v", level, err)
		}
	}
}
