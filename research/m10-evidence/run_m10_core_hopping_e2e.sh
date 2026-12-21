#!/bin/bash
# Isolated two-namespace real pinned Core hopping E2E.
# No host firewall, interface, route or production service is modified: all
# interfaces and namespaces are created inside an outer `unshare -n`.
set -euo pipefail
if [ "$(id -u)" != "0" ]; then
  echo "run as root (inside WSL2) to create disposable network namespaces" >&2
  exit 1
fi
unshare -n bash -s <<'INNER'
set -euo pipefail
BASE=/mnt/d/Project/hy/implementation
ip link set lo up
mkdir -p /run/netns
cleanup() {
  ip netns del m10srv 2>/dev/null || true
  ip netns del m10cli 2>/dev/null || true
}
trap cleanup EXIT
ip netns add m10srv
ip netns add m10cli
ip link add m10-vs type veth peer name m10-vc
ip link set m10-vs netns m10srv
ip link set m10-vc netns m10cli
ip -n m10srv addr add 10.99.0.1/24 dev m10-vs
ip -n m10cli addr add 10.99.0.2/24 dev m10-vc
ip -n m10srv link set m10-vs up
ip -n m10cli link set m10-vc up
ip -n m10srv link set lo up
ip -n m10cli link set lo up
cd "$BASE"
ip netns exec m10srv env \
  H2MP_M10_ROOT_TESTS=1 \
  H2MP_M10_CLIENT_NETNS=m10cli \
  H2MP_M10_SERVER_IP=10.99.0.1 \
  H2MP_M10_CLIENT_IP=10.99.0.2 \
  H2MP_M5_CORE_BIN="$BASE/dist/hysteria-linux-amd64" \
  ./dist/helper.test -test.v -test.run '^TestM10CoreHoppingE2E$' -test.count=1
INNER
