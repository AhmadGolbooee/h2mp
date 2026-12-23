#!/bin/bash
# Convert Rocky 9 OCI container image archive into a plain WSL rootfs tar.gz.
set -euo pipefail
cd /mnt/c/Users/X/AppData/Local/Temp/opencode/m13-wsl
rm -rf rocky-oci rocky-extract
mkdir -p rocky-oci rocky-extract
tar -xf rocky9-rootfs.tar.xz -C rocky-oci
cat rocky-oci/index.json
MANIFEST=$(python3 - <<'PY'
import json
idx=json.load(open('/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-wsl/rocky-oci/index.json'))
mh=idx['manifests'][0]['digest'].split(':',1)[1]
m=json.load(open(f'/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-wsl/rocky-oci/blobs/sha256/{mh}'))
print(m['layers'][0]['digest'].split(':',1)[1])
PY
)
echo "layer=$MANIFEST"
LAYER=rocky-oci/blobs/sha256/$MANIFEST
file "$LAYER" || true
if tar -tf "$LAYER" >/dev/null 2>&1; then
  tar -xf "$LAYER" -C rocky-extract --exclude='dev/*' --exclude='proc/*' --exclude='sys/*' --exclude='.dockerenv' 2>/dev/null || tar -xf "$LAYER" -C rocky-extract
else
  tar -xzf "$LAYER" -C rocky-extract --exclude='dev/*' --exclude='proc/*' --exclude='sys/*' --exclude='.dockerenv' 2>/dev/null || tar -xzf "$LAYER" -C rocky-extract
fi
ls rocky-extract | head
cat rocky-extract/etc/os-release
# Remove OCI/docker-specific bits that confuse WSL/import.
rm -rf rocky-extract/.dockerenv rocky-extract/dev rocky-extract/proc rocky-extract/sys
mkdir -p rocky-extract/dev rocky-extract/proc rocky-extract/sys
tar -C rocky-extract -czf rocky9-rootfs-real.tar.gz .
ls -lh rocky9-rootfs-real.tar.gz
