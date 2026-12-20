#!/usr/bin/env sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
SOURCE_REPO="${1:-$ROOT/../repositories/apernet-hysteria}"
OUT_DIR="${2:-$ROOT/dist}"
PIN_COMMIT=9e099131c474a699d2c310bab676d0d717c497f0
EXPECTED_SHA=a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2
EXPECTED_SIZE=25313440
LIB_VERSION=github.com/apernet/quic-go/v0.65.1-0.20261109005002-2895f039137a

head=$(git -C "$SOURCE_REPO" rev-parse HEAD)
[ "$head" = "$PIN_COMMIT" ] || { echo "core pin mismatch: $head" >&2; exit 1; }
[ -z "$(git -C "$SOURCE_REPO" status --porcelain)" ] || { echo "core source worktree not clean" >&2; exit 1; }

mkdir -p "$OUT_DIR"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
git -C "$SOURCE_REPO" archive "$PIN_COMMIT" | tar -x -C "$TMP"
LDFLAGS="-s -w -X github.com/apernet/hysteria/app/v2/cmd.appVersion=v2.14.1 -X github.com/apernet/hysteria/app/v2/cmd.appDate=2026-12-15T21:57:24Z -X github.com/apernet/hysteria/app/v2/cmd.appType=release -X github.com/apernet/hysteria/app/v2/cmd.appToolchain=go1.27.3 -X github.com/apernet/hysteria/app/v2/cmd.appCommit=$PIN_COMMIT -X github.com/apernet/hysteria/app/v2/cmd.appPlatform=linux -X github.com/apernet/hysteria/app/v2/cmd.appArch=amd64 -X github.com/apernet/hysteria/app/v2/cmd.libVersion=$LIB_VERSION"
OUT="$OUT_DIR/hysteria-linux-amd64"
(cd "$TMP/app" && GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$OUT" .)
sha=$(sha256sum "$OUT" | awk '{print $1}')
size=$(wc -c < "$OUT" | tr -d ' ')
[ "$sha" = "$EXPECTED_SHA" ] && [ "$size" = "$EXPECTED_SIZE" ] || { echo "core artifact mismatch sha=$sha size=$size" >&2; exit 1; }
echo "CORE BUILD: PASS"
echo "source commit: $PIN_COMMIT (v2.14.1)"
echo "artifact: $OUT"
echo "sha256: $sha"
echo "size: $size"
