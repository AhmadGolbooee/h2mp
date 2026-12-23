#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
cd /mnt/d/Project/hy/implementation
echo "=== go mod verify ==="
go mod verify
echo "=== go list -m all ==="
go list -m all
