#!/bin/bash
set -euo pipefail
pkill -f m13_wsl_tcp_relay.py 2>/dev/null || true
nohup python3 /mnt/d/Project/hy/research/m13-evidence/final-verification/scripts/m13_wsl_tcp_relay.py 0.0.0.0 18080 127.0.0.1 8080 >/var/tmp/m13-relay.log 2>&1 &
sleep 1
cat /var/tmp/m13-relay.log
