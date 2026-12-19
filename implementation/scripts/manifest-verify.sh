#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

MANIFEST_DIR="${1:-}"
if [ -n "$MANIFEST_DIR" ]; then
  H2MP_M0_MANIFEST_DIR="$MANIFEST_DIR" go test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v
else
  go test ./internal/release -count=1 -v
fi
echo "MANIFEST-VERIFY: PASS"
