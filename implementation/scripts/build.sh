#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

VERSION="${H2MP_BUILD_VERSION:-0.0.0-m0}"
COMMIT="${H2MP_BUILD_COMMIT:-unknown}"
DATE="${H2MP_BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
DIRTY="${H2MP_BUILD_DIRTY:-false}"

LDFLAGS="-X h2mp.local/h2mp/internal/version.Version=$VERSION -X h2mp.local/h2mp/internal/version.Commit=$COMMIT -X h2mp.local/h2mp/internal/version.Date=$DATE -X h2mp.local/h2mp/internal/version.Dirty=$DIRTY"

mkdir -p dist
echo "== build native =="
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o dist/h2mp ./cmd/h2mp
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o dist/h2mp-server ./cmd/h2mp-server
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o dist/h2mp-helper ./cmd/h2mp-helper
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o dist/h2mp-agent ./cmd/h2mp-agent
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o dist/h2mp-authd ./cmd/h2mp-authd

echo "== generate placeholder manifest (ephemeral test key only) =="
H2MP_RELEASE_ARTIFACT="$ROOT/dist/h2mp" H2MP_RELEASE_OUT="$ROOT/dist" H2MP_RELEASE_VERSION="$VERSION" \
  go test ./internal/release -run '^TestPlaceholderArtifactsForBuiltBinary$' -count=1 -v

echo "== verify generated placeholder manifest =="
H2MP_M0_MANIFEST_DIR="$ROOT/dist" \
  go test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v

echo "BUILD: PASS"
