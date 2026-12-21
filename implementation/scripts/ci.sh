#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

echo "== gofmt -l . =="
FMT=$(gofmt -l .)
if [ -n "$FMT" ]; then
  printf '%s\n' "$FMT"
  echo "gofmt found unformatted files" >&2
  exit 1
fi
echo "AC6 format: PASS"

echo "== go vet ./... =="
go vet ./...
echo "AC6 vet: PASS"

echo "== go test -count=1 ./... =="
go test -count=1 ./...
echo "AC6 unit/integration tests: PASS"

echo "== go test -race ./... =="
if ! RACE_OUT=$(CGO_ENABLED=1 go test -race ./... 2>&1); then
  printf '%s\n' "$RACE_OUT"
  case "$RACE_OUT" in
    *"C compiler"*|*"requires cgo"*|*"cgo:"*)
      echo "AC6 race: NOT VERIFIED - C compiler unavailable in this environment"
      ;;
    *)
      echo "go test -race failed" >&2
      exit 1
      ;;
  esac
else
  printf '%s\n' "$RACE_OUT"
  echo "AC6 race: PASS"
fi

echo "== fuzz short seed run =="
go test '-run=^$' -fuzz=FuzzDecodeManifest -fuzztime=2s ./internal/release
go test '-run=^$' -fuzz=FuzzCompileNeverEscapesTypedModel -fuzztime=2s ./internal/network
go test '-run=^$' -fuzz=FuzzM10DomainAndEmailValidators -fuzztime=2s ./internal/domain
echo "AC6 fuzz seed: PASS"

sh ./scripts/static-check.sh
echo "AC6 static/secret/provenance: PASS"
echo "AC7 provenance: PASS"

sh ./scripts/build.sh
sh ./scripts/acceptance-m0.sh --no-build

echo "CI: PASS"
