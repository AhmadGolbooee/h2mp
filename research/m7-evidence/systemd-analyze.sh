#!/usr/bin/env bash
set -u
D=$(mktemp -d /tmp/h2mp-m6-analysis-XXXX)
trap 'rm -rf "$D"' EXIT
cp /mnt/d/Project/hy/implementation/internal/helper/units/*.service "$D"/
chmod 0644 "$D"/*.service
for f in "$D"/*.service; do
  echo "=== $(basename "$f") ==="
  systemd-analyze security --offline=yes "$f" 2>&1 | tail -6
done
