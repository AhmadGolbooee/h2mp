#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

NO_BUILD=0
if [ "${1:-}" = "--no-build" ]; then
  NO_BUILD=1
fi

if [ "$NO_BUILD" -eq 0 ]; then
  sh ./scripts/build.sh
fi

echo "== AC1: build artifacts =="
test -x dist/h2mp
test -s dist/manifest.json
test -s dist/manifest.sig
test -s dist/public.key
go version -m dist/h2mp | grep -q 'h2mp.local/h2mp'
go version -m dist/h2mp | grep -q 'trimpath'
echo "AC1: PASS"

echo "== AC2: version output =="
OUT=$(dist/h2mp version --json)
echo "$OUT" | grep -q '"version"'
echo "$OUT" | grep -q '"os"'
echo "$OUT" | grep -q '"arch"'
echo "$OUT" | grep -q '"os":"'
echo "$OUT" | grep -q '"version":"0.0.0-m0"'
TEXT=$(dist/h2mp version)
echo "$TEXT" | grep -q 'h2mp version 0.0.0-m0'
echo "AC2: PASS"

echo "== AC3: CLI behavior and no side effects =="
WORK=$(mktemp -d)
trap 'rm -rf "$WORK" "${TAMPER:-}" "${BROKEN:-}"' EXIT
HELP=$(cd "$WORK" && "$ROOT/dist/h2mp" --help)
echo "$HELP" | grep -q 'version'
set +e
UNKNOWN=$(cd "$WORK" && "$ROOT/dist/h2mp" definitely-not-a-command 2>&1)
RC=$?
set -e
test "$RC" -eq 2
echo "$UNKNOWN" | grep -q 'unknown command'
echo "$UNKNOWN" | grep -q 'Usage:'
test -z "$(ls -A "$WORK")"
echo "AC3: PASS"

echo "== AC4: config/redaction and logging tests =="
go test ./internal/config ./internal/logging -count=1 -v
echo "AC4: PASS"

echo "== AC5: manifest verification =="
go test ./internal/release -count=1 -v
H2MP_M0_MANIFEST_DIR="$ROOT/dist" go test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v
TAMPER=$(mktemp -d)
cp dist/manifest.json dist/manifest.sig dist/public.key "$TAMPER/"
python3 - "$TAMPER/manifest.json" <<'PY'
import sys
p = sys.argv[1]
s = open(p, encoding="utf-8").read()
assert '"artifact":"' in s
s = s.replace('"artifact":"', '"artifact":"tampered-', 1)
open(p, "w", encoding="utf-8").write(s)
PY
set +e
H2MP_M0_MANIFEST_DIR="$TAMPER" go test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 >/dev/null 2>&1
TRC=$?
set -e
test "$TRC" -ne 0
echo "AC5 tampered manifest rejected: PASS"
echo "AC5: PASS"

echo "== AC7/AC6 static constraints, secret scan, provenance =="
sh ./scripts/static-check.sh
echo "AC7: PASS"

echo "== AC8: deliberately broken test must fail the gate =="
BROKEN=$(mktemp -d)
cp -R "$ROOT" "$BROKEN/repo"
cat > "$BROKEN/repo/internal/cli/broken_test.go" <<'GO'
package cli_test

import "testing"

func TestDeliberateFailure(t *testing.T) { t.Fatal("intentional failure for M0 gate verification") }
GO
set +e
(cd "$BROKEN/repo" && go test ./internal/cli -run TestDeliberateFailure -count=1) >/dev/null 2>&1
BRC=$?
set -e
test "$BRC" -ne 0
echo "AC8 deliberate failing test rejected: PASS"

echo "M0 ACCEPTANCE: PASS"
