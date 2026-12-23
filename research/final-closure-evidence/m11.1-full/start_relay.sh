#!/usr/bin/env bash
set -euo pipefail
pkill -f wsl_tcp_relay.py 2>/dev/null || true
nohup python3 /mnt/d/Project/hy/research/m11-evidence/wsl_tcp_relay.py 0.0.0.0 18080 127.0.0.1 8080 >/var/tmp/m11-relay.log 2>&1 &
echo $! > /var/tmp/m11-relay.pid
sleep 1
cat /var/tmp/m11-relay.log
curl -fsS http://127.0.0.1:18080/healthz >/dev/null
echo RELAY_OK
