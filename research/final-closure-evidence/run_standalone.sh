#!/usr/bin/env bash
set -euo pipefail
REPO=/mnt/d/Project/hy
REL=/mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release
export M13_SIGNING_KEY="$REL/keys/release-signing.key"
exec /mnt/d/Project/hy/research/final-closure-evidence/scripts/m13_standalone_e2e.sh \
  "$REPO/implementation/dist/release/h2mp-1.0.0-m11.1-linux-amd64.tar.gz" \
  "$REPO/research/m11-evidence/release/public.key" \
  "$REL/build/h2mp-1.0.0-m13-linux-amd64.tar.gz" \
  "$REL/keys/release-signing.pub" \
  "$REL/build/h2mp-1.0.0-m13.1-linux-amd64.tar.gz" \
  /mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release/m13-release-tool
