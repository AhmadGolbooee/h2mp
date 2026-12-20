//go:build linux

package helper

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/logging"
)

func TestRootHelperLogsDoNotContainSecrets(t *testing.T) {
	requireRootTests(t)
	base := t.TempDir()
	cfg := testServerConfig(t, base, 0)
	var logBuf bytes.Buffer
	logger, err := logging.New(&logBuf, logging.Options{Service: "h2mp-helper-test"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Logger = logger
	_, client := startTestHelper(t, cfg)
	const canary = "HELPER_LOG_CANARY_9a3f"
	content := "secret: " + canary + "\n"
	digest := sha256.Sum256([]byte(content))
	callOK(t, client, OpConfigWrite, map[string]any{
		"path": "instances/log-canary.yaml", "content": content, "sha256": hex.EncodeToString(digest[:]),
	})
	if strings.Contains(logBuf.String(), canary) {
		t.Fatalf("helper logs leaked request content: %s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "helper_request") || !strings.Contains(logBuf.String(), "helper_result") {
		t.Fatalf("expected helper operation logs, got %s", logBuf.String())
	}
	_ = client.Close()
}
