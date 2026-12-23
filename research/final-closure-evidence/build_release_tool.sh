#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
cd /mnt/d/Project/hy/implementation
go build -o /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release/m13-release-tool ./scripts/release-tool
chmod 755 /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release/m13-release-tool
chmod +x /mnt/d/Project/hy/research/final-closure-evidence/scripts/m13_standalone_e2e.sh
echo READY
