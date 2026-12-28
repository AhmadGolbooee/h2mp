#!/usr/bin/env bash
set -euo pipefail
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

VERSION="${H2MP_RELEASE_VERSION:-1.0.0-m13.8}"
CHANNEL="${H2MP_RELEASE_CHANNEL:-standalone}"
MIN_VERSION="${H2MP_MIN_VERSION:-1.0.0-m10}"
OUT="${H2MP_RELEASE_OUT:-$ROOT/dist/release}"
KEY="${H2MP_RELEASE_SIGNING_KEY_FILE:-}"
CORE="${H2MP_CORE_BINARY:-$ROOT/dist/hysteria-linux-amd64}"
ALLOW_DIRTY="${H2MP_ALLOW_DIRTY:-0}"
SKIP_TAR="${H2MP_SKIP_TAR:-0}"
case "$CHANNEL" in standalone|agent) ;; *) echo "H2MP_RELEASE_CHANNEL must be standalone or agent" >&2; exit 1 ;; esac

if [ -z "$KEY" ] || [ ! -f "$KEY" ]; then
  echo "H2MP_RELEASE_SIGNING_KEY_FILE is required and must exist" >&2
  exit 1
fi
COMMIT=$(git rev-parse HEAD)
if [ -n "$(git status --porcelain -- .)" ] && [ "$ALLOW_DIRTY" != "1" ]; then
  echo "working tree is dirty; commit changes or set H2MP_ALLOW_DIRTY=1" >&2
  exit 1
fi
DIRTY="false"
[ -n "$(git status --porcelain -- .)" ] && DIRTY="true"
BUILD_DATE="${H2MP_BUILD_DATE:-}"
if [ -z "$BUILD_DATE" ]; then
  if [ -n "${SOURCE_DATE_EPOCH:-}" ]; then
    BUILD_DATE=$(date -u -d "@$SOURCE_DATE_EPOCH" +%Y-%m-%dT%H:%M:%SZ)
  else
    BUILD_DATE=$(date -u -d "@$(git show -s --format=%ct "$COMMIT")" +%Y-%m-%dT%H:%M:%SZ)
  fi
fi
if [ ! -f "$CORE" ]; then
  ./scripts/build-core.sh
fi
CORE_SHA=$(sha256sum "$CORE" | awk '{print $1}')
CORE_SIZE=$(stat -c '%s' "$CORE")
if [ "$CORE_SHA" != "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2" ] || [ "$CORE_SIZE" != "25313440" ]; then
  echo "Core hash/size mismatch" >&2; exit 1
fi
if [ "$CHANNEL" = "agent" ]; then
  NAME="h2mp-agent-$VERSION-linux-amd64"
  BINS="h2mp h2mp-agent h2mp-helper h2mp-authd h2mp-wizard"
  UNITS="h2mp-helper.service h2mp-agent.service h2mp-authd.service h2mp-instance@.service"
else
  NAME="h2mp-$VERSION-linux-amd64"
  BINS="h2mp h2mp-server h2mp-agent h2mp-helper h2mp-authd h2mp-wizard"
  UNITS="h2mp-helper.service h2mp-server.service h2mp-agent.service h2mp-authd.service h2mp-instance@.service"
fi
BUNDLE="$OUT/$NAME"
rm -rf "$BUNDLE"
mkdir -p "$BUNDLE"/{bin,core,units,docs}
if [ "$CHANNEL" = "standalone" ]; then mkdir -p "$BUNDLE/website/cloud-panah"; fi
LDFLAGS="-s -w -X h2mp.local/h2mp/internal/version.Version=$VERSION -X h2mp.local/h2mp/internal/version.Commit=$COMMIT -X h2mp.local/h2mp/internal/version.Date=$BUILD_DATE -X h2mp.local/h2mp/internal/version.Dirty=false"
for bin in $BINS; do
  BIN_LDFLAGS="$LDFLAGS"
  if [ "$bin" = "h2mp-wizard" ]; then
    BIN_LDFLAGS="$LDFLAGS -X main.version=$VERSION"
  fi
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOTOOLCHAIN=local go build -trimpath -buildvcs=false -ldflags "$BIN_LDFLAGS" -o "$BUNDLE/bin/$bin" "./cmd/$bin"
done
cp "$CORE" "$BUNDLE/core/hysteria-linux-amd64"
for unit in $UNITS; do cp "internal/helper/units/$unit" "$BUNDLE/units/"; done
if [ "$CHANNEL" = "standalone" ]; then
  REPO_ROOT=$(CDPATH= cd -- "$ROOT/.." && pwd)
  for site_file in index.html styles.css app.js; do
    cp "$REPO_ROOT/cloud-panah/$site_file" "$BUNDLE/website/cloud-panah/$site_file"
  done
fi
cp docs/provenance-and-dependencies.md "$BUNDLE/docs/DEPENDENCY-INVENTORY.md"
if [ -f docs/release-notes-m13.md ]; then cp docs/release-notes-m13.md "$BUNDLE/docs/RELEASE-NOTES.md"; elif [ -f docs/release-notes-m11.md ]; then cp docs/release-notes-m11.md "$BUNDLE/docs/RELEASE-NOTES.md"; else
  printf '# H2MP %s Standalone Release\n\nCommit: %s\nBuild date: %s\nCore: v2.14.1 (%s)\n' "$VERSION" "$COMMIT" "$BUILD_DATE" "$CORE_SHA" > "$BUNDLE/docs/RELEASE-NOTES.md"
fi
{
  echo "version=$VERSION"; echo "commit=$COMMIT"; echo "build_date=$BUILD_DATE"; echo "dirty=$DIRTY"
  echo "core_version=v2.14.1"; echo "core_commit=9e099131c474a699d2c310bab676d0d717c497f0"
  echo "core_sha256=$CORE_SHA"; echo "core_size=$CORE_SIZE"
  for bin in $BINS; do
    echo; echo "[$bin]"; go version -m "$BUNDLE/bin/$bin" | sed "s|$BUNDLE/bin/$bin|bin/$bin|g"
  done
} > "$BUNDLE/docs/BUILD-INFO.txt"
MODULES=$(go list -m all | awk 'NR>0 && $1 !~ /^h2mp\.local\/h2mp/ {printf "%s{\"name\":\"%s\",\"version\":\"%s\"}", sep, $1, $2; sep=","}')
cat > "$BUNDLE/sbom.json" <<EOF
{"schema":"h2mp-sbom-v1","product":"$(if [ "$CHANNEL" = "agent" ]; then echo "H2MP Agent"; else echo "H2MP Standalone"; fi)","version":"$VERSION","commit":"$COMMIT","build_date":"$BUILD_DATE","modules":[$MODULES],"core":{"name":"apernet/hysteria","version":"v2.14.1","commit":"9e099131c474a699d2c310bab676d0d717c497f0","sha256":"$CORE_SHA","size":$CORE_SIZE,"license":"MIT (upstream notices recorded in docs/DEPENDENCY-INVENTORY.md)"}}
EOF
go run ./scripts/release-tool sign --dir "$BUNDLE" --version "$VERSION" --commit "$COMMIT" --build-date "$BUILD_DATE" --min-version "$MIN_VERSION" --channel "$CHANNEL" --key-file "$KEY"
PUB="${KEY%.*}.pub"
if [ ! -f "$PUB" ]; then echo "matching public key not found: $PUB" >&2; exit 1; fi
cp "$PUB" "$BUNDLE/public.key"
go run ./scripts/release-tool verify --dir "$BUNDLE" --public-key "$PUB"
if [ "$SKIP_TAR" != "1" ]; then
  EPOCH=$(date -u -d "$BUILD_DATE" +%s)
  go run ./scripts/release-tool archive --dir "$BUNDLE" --out "$OUT/$NAME.tar.gz" --mtime "$EPOCH"
fi
echo "RELEASE BUILD: PASS"
echo "bundle: $BUNDLE"
echo "version: $VERSION commit: $COMMIT date: $BUILD_DATE dirty: $DIRTY"
echo "manifest_sha256: $(sha256sum "$BUNDLE/manifest.json" | awk '{print $1}')"
if [ -f "$OUT/$NAME.tar.gz" ]; then echo "tar_sha256: $(sha256sum "$OUT/$NAME.tar.gz" | awk '{print $1}')"; fi
