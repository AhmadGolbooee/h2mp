#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
export GOBIN=/tmp/m13-govulncheck-bin
mkdir -p "$GOBIN"
if [ ! -x "$GOBIN/govulncheck" ]; then
  timeout 180 go install golang.org/x/vuln/cmd/govulncheck@latest
fi
cd /mnt/d/Project/hy/implementation
"$GOBIN/govulncheck" -format text ./...
