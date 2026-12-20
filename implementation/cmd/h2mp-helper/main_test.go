package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMainVersionAndInstallSlice(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "0.3.0-m3") {
		t.Fatalf("version code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	base := t.TempDir()
	out.Reset()
	errOut.Reset()
	code := Main([]string{
		"install",
		"--root-dir", filepath.Join(base, "etc"),
		"--state-dir", filepath.Join(base, "state"),
		"--runtime-dir", filepath.Join(base, "run"),
		"--systemd-dir", filepath.Join(base, "systemd"),
		"--binary-dir", filepath.Join(base, "bin"),
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("install code=%d err=%q", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(base, "systemd", "h2mp-helper.service")); err != nil {
		t.Fatalf("helper unit not installed: %v", err)
	}
}
