#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
export CGO_ENABLED=1
cd /mnt/d/Project/hy/implementation
echo "go=$(go version)"
echo "gcc=$(gcc --version | head -1)"
go test -race -count=1 -p 4 ./...
echo "RACE_RC=$?"
