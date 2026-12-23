#!/bin/bash
# Build a disposable Debian 12 rootfs with systemd/nftables for WSL2 import.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
if [ "$(id -u)" != "0" ]; then echo "must run as root" >&2; exit 1; fi
if ! command -v debootstrap >/dev/null 2>&1; then
  apt-get update
  apt-get install -y --no-install-recommends debootstrap ca-certificates
fi
ROOT=/var/lib/m13-rootfs/debian12
if [ -d "$ROOT" ] && [ -f "$ROOT/etc/os-release" ]; then
  echo "existing debian12 rootfs present"
else
  rm -rf "$ROOT"
  mkdir -p /var/lib/m13-rootfs
  debootstrap --variant=minbase --arch=amd64 \
    --include=systemd,systemd-sysv,dbus,nftables,iproute2,ca-certificates,curl,openssl,python3,passwd,util-linux,procps,coreutils,bash,iputils-ping,sudo \
    bookworm "$ROOT" http://deb.debian.org/debian
fi
cat > "$ROOT/etc/wsl.conf" <<'EOF'
[boot]
systemd=true
EOF
# Ensure root can log in via WSL and hostname/resolv basics work.
ln -sf /usr/share/zoneinfo/UTC "$ROOT/etc/localtime" 2>/dev/null || true
OUT=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-wsl/debian12-rootfs.tar.gz
tar -C "$ROOT" -czf "$OUT" .
ls -lh "$OUT"
