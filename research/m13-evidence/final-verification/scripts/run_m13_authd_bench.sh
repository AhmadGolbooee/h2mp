#!/usr/bin/env bash
set -euo pipefail
export PATH=/opt/go/bin:/usr/lib/postgresql/16/bin:$PATH
export GOMODCACHE=/mnt/c/Users/X/go/pkg/mod
export GOCACHE=/home/x/.cache/go-build
cd /mnt/d/Project/hy/implementation
go test -run '^$' -bench '^BenchmarkM13AuthdDecisionHMAC$' -benchtime=100000x -count=1 ./internal/authd
