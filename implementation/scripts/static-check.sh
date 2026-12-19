#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

echo "== M0 static constraints / secret / provenance / layout =="
go test ./internal/testutil -run 'TestM[01](RequiredLayout|StaticConstraints|SecretScan|Provenance)$' -count=1 -v
echo "STATIC: PASS"
