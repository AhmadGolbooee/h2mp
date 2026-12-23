#!/bin/bash
# Provision the disposable WSL2 Rocky Linux 9 rootfs for M13 distro-matrix testing.
set -euo pipefail
if [ "$(id -u)" != "0" ]; then echo "must run as root" >&2; exit 1; fi
cat > /etc/wsl.conf <<'EOF'
[boot]
systemd=true
EOF
microdnf install -y systemd nftables iproute ca-certificates curl openssl python3 sudo passwd util-linux procps-ng iputils tar gzip diffutils
microdnf clean all || true
systemctl --version | head -1
nft --version
cat /etc/os-release | grep -E '^(ID|VERSION_ID|PRETTY_NAME)='
