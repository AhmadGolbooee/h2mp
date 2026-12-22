package cli_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/cli"
	"h2mp.local/h2mp/internal/testutil"
	"h2mp.local/h2mp/internal/version"
)

func run(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestHelp(t *testing.T) {
	for _, flag := range []string{"--help", "-h", "help"} {
		code, stdout, stderr := run(flag)
		testutil.RequireEqual(t, code, 0, "help exit code "+flag)
		testutil.Require(t, strings.Contains(stdout, "version"), "help missing version command")
		testutil.Require(t, strings.Contains(stdout, "help"), "help missing help command")
		testutil.RequireEqual(t, stderr, "", "help stderr "+flag)
		// M8 CLI help documents the implemented command tree and deferred scope.
		for _, command := range []string{"init", "status", "doctor", "auth", "server", "instance", "config", "user", "subscription", "operation", "audit", "apikey", "backup", "restore", "update"} {
			testutil.Require(t, strings.Contains(stdout, command), "help missing M11 command %s", command)
		}
		testutil.Require(t, strings.Contains(stdout, "Deferred"), "help missing deferred scope note")
		for _, deferred := range []string{"cert", "firewall", "job", "notify"} {
			testutil.Require(t, strings.Contains(stdout, deferred), "help missing deferred command %s", deferred)
		}
	}
}

func TestVersionText(t *testing.T) {
	code, stdout, stderr := run("version")
	testutil.RequireEqual(t, code, 0, "version exit code")
	testutil.Require(t, strings.Contains(stdout, "h2mp version"), "version text missing prefix: %s", stdout)
	info := version.Build()
	testutil.Require(t, strings.Contains(stdout, info.Version), "version text missing version: %s", stdout)
	testutil.Require(t, strings.Contains(stdout, info.OS+"/"+info.Arch), "version text missing platform: %s", stdout)
	testutil.RequireEqual(t, stderr, "", "version stderr")
}

func TestVersionJSON(t *testing.T) {
	testutil.SetBuildInfo(t, "1.2.3-test", "abc123", "2026-12-19T00:00:00Z", "false")
	code, stdout, stderr := run("version", "--json")
	testutil.RequireEqual(t, code, 0, "version json exit code")
	testutil.RequireEqual(t, stderr, "", "version json stderr")
	var got map[string]string
	testutil.RequireNoError(t, json.Unmarshal([]byte(stdout), &got), "valid version json")
	expectedKeys := []string{"version", "commit", "date", "dirty", "go_version", "os", "arch"}
	testutil.RequireEqual(t, len(got), len(expectedKeys), "version json field count")
	for _, key := range expectedKeys {
		testutil.Require(t, strings.TrimSpace(got[key]) != "", "version json field %s is empty", key)
	}
	testutil.RequireEqual(t, got["version"], "1.2.3-test", "version")
	testutil.RequireEqual(t, got["commit"], "abc123", "commit")
}

func TestVersionHelp(t *testing.T) {
	code, stdout, stderr := run("version", "--help")
	testutil.RequireEqual(t, code, 0, "version help exit code")
	testutil.Require(t, strings.Contains(stdout, "version"), "version help missing usage")
	testutil.RequireEqual(t, stderr, "", "version help stderr")
}

func TestUnknownCommandAndOptions(t *testing.T) {
	code, stdout, stderr := run("definitely-not-a-command")
	testutil.RequireEqual(t, code, 2, "unknown command exit code")
	testutil.RequireEqual(t, stdout, "", "unknown command stdout")
	testutil.Require(t, strings.Contains(stderr, `unknown command "definitely-not-a-command"`), "unknown command stderr: %s", stderr)
	testutil.Require(t, strings.Contains(stderr, "Usage:"), "unknown command should print usage")

	code, stdout, stderr = run("version", "--bogus")
	testutil.RequireEqual(t, code, 2, "unknown option exit code")
	testutil.RequireEqual(t, stdout, "", "unknown option stdout")
	testutil.Require(t, strings.Contains(stderr, `unknown option "--bogus"`), "unknown option stderr: %s", stderr)

	code, stdout, stderr = run()
	testutil.RequireEqual(t, code, 2, "no args exit code")
	testutil.RequireEqual(t, stdout, "", "no args stdout")
	testutil.Require(t, strings.Contains(stderr, "Usage:"), "no args usage")
}
