#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
cd /mnt/d/Project/hy/implementation
mkdir -p /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-pg
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-pg/h2mp-server ./cmd/h2mp-server
chmod 755 /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-pg/h2mp-server
ls -l /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-pg/h2mp-server
