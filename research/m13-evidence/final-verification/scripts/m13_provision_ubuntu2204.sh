#!/bin/bash
# Provision the disposable WSL2 Ubuntu 22.04 rootfs for M13 distro-matrix testing.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
if [ ! -w /etc/apt/sources.list ] && [ ! -w /etc/apt/sources.list.d ]; then echo "must run as root" >&2; exit 1; fi
cat > /etc/wsl.conf <<'EOF'
[boot]
systemd=true
EOF
apt-get update
apt-get install -y --no-install-recommends \
  systemd systemd-sysv dbus dbus-user-session nftables iproute2 ca-certificates curl openssl python3 \
  passwd util-linux procps coreutils bash iputils-ping sudo
systemctl --version | head -1
nft --version
cat /etc/os-release | grep -E '^(ID|VERSION_ID|PRETTY_NAME)='
