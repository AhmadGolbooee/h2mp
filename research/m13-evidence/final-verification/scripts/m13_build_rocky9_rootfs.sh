#!/bin/bash
# Prepare a disposable Rocky Linux 9 rootfs archive for WSL2 import.
set -euo pipefail
cd /mnt/c/Users/X/AppData/Local/Temp/opencode/m13-wsl
if [ ! -f rocky9-rootfs.tar.gz ]; then
  timeout 180 curl -fL --retry 2 -o rocky9-rootfs.tar.xz https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-Container-Minimal.latest.x86_64.tar.xz
  xz -dc rocky9-rootfs.tar.xz | gzip -1 > rocky9-rootfs.tar.gz
fi
ls -lh rocky9-rootfs.tar.gz
