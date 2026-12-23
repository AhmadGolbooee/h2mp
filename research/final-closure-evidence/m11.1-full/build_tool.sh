#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
cd /mnt/d/Project/hy/implementation
mkdir -p /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-m11
go build -trimpath -buildvcs=false -o /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-m11/release-tool ./scripts/release-tool
chmod 755 /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-m11/release-tool
ls -l /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-m11/release-tool
