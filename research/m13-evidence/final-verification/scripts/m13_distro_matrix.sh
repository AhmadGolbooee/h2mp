#!/bin/bash
# M13 distro/systemd/arch matrix harness for disposable WSL2 distros.
# Usage: m13_distro_matrix.sh <label> <part1|post|cleanup> <bundle-v1.tar.gz> <bundle-v2.tar.gz> <trusted.pub>
set -euo pipefail
umask 077

LABEL="${1:-}"
STAGE="${2:-}"
BUNDLE_TGZ="${3:-}"
BUNDLE2_TGZ="${4:-}"
PUB="${5:-}"
REPO=/mnt/d/Project/hy
EVID="$REPO/research/m13-evidence/final-verification"
WORK="/var/tmp/m13-distro-$LABEL"
API_E2E="$REPO/research/m13-evidence/final-verification/scripts/m13_api_e2e.py"
FIXED="h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service"
INSTANCE_NAME="matrixnode"
INSTANCE_UNIT="h2mp-instance@${INSTANCE_NAME}.service"
OWNER_PASSWORD='M13-Matrix-Owner-Pass-2026!'

if [ -z "$LABEL" ] || [ -z "$STAGE" ]; then echo "usage: $0 label part1|post|cleanup v1.tar.gz v2.tar.gz pub" >&2; exit 2; fi
if [ "$STAGE" = "part1" ] && { [ -z "$BUNDLE_TGZ" ] || [ -z "$BUNDLE2_TGZ" ] || [ -z "$PUB" ]; }; then echo "missing arguments" >&2; exit 2; fi

mkdir -p "$EVID"
LOG="$EVID/distro-$LABEL-$STAGE.log"
exec > >(tee "$LOG") 2>&1

section() { echo; echo "===== [$LABEL] $* ====="; }
pass() { echo "PASS: [$LABEL] $*"; }
fail() { echo "FAIL: [$LABEL] $*" >&2; exit 1; }
assert_contains() { local hay="$1" needle="$2" msg="$3"; if ! grep -qF -- "$needle" <<<"$hay"; then fail "$msg (missing: $needle)"; fi; }
assert_file_contains() { local path="$1" needle="$2" msg="$3"; if ! grep -qF -- "$needle" "$path"; then fail "$msg (missing in $path: $needle)"; fi; }
assert_owner_mode() { local path="$1" want="$2" line; line=$(stat -c '%a %U:%G' "$path" 2>/dev/null || true); [ "$line" = "$want" ] || fail "custody $path got '$line' want '$want'"; }
wait_units_active() {
  local deadline=$((SECONDS+45)) u ok
  while [ $SECONDS -lt $deadline ]; do
    ok=1
    for u in $FIXED; do systemctl is-active --quiet "$u" || { ok=0; break; }; done
    [ $ok -eq 1 ] && return 0
    sleep 0.5
  done
  for u in $FIXED; do echo "$u=$(systemctl is-active "$u" 2>/dev/null || true)"; done
  return 1
}
wait_health_ok() {
  local deadline=$((SECONDS+50)) out
  while [ $SECONDS -lt $deadline ]; do
    if out=$(/usr/local/bin/h2mp --output json status 2>/dev/null); then
      if python3 -c 'import json,sys
d=json.loads(sys.stdin.read()); x=d.get("dependencies") or {}
sys.exit(0 if d.get("status")=="ok" and x.get("database")=="ok" and x.get("authd")=="ok" and x.get("local_agent")=="online" else 1)' <<<"$out"; then return 0; fi
    fi
    sleep 1
  done
  echo "last status: ${out:-none}" >&2
  return 1
}
wait_unit_active() {
  local unit="$1" deadline=$((SECONDS+45))
  while [ $SECONDS -lt $deadline ]; do systemctl is-active --quiet "$unit" && return 0; sleep 0.5; done
  return 1
}
stop_all_units() {
  local u
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u); do
    systemctl stop "$u" >/dev/null 2>&1 || true
  done
}
reset_host() {
  local u g p
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u); do
    systemctl stop "$u" >/dev/null 2>&1 || true
    systemctl disable "$u" >/dev/null 2>&1 || true
  done
  rm -f /etc/systemd/system/h2mp*.service /etc/systemd/system/multi-user.target.wants/h2mp*.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl reset-failed >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet h2mp >/dev/null 2>&1 || true
  /usr/sbin/nft delete table ip m13_unrelated >/dev/null 2>&1 || true
  /usr/sbin/nft delete table ip6 m13_unrelated >/dev/null 2>&1 || true
  rm -rf /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd \
         /run/h2mp /run/h2mp-authd /run/h2mp-agent /usr/local/lib/h2mp /usr/local/bin/h2mp
  rm -rf /var/lib/systemd/*/h2mp* 2>/dev/null || true
  for u in h2mp-agent h2mp-authd hysteria h2mp; do userdel "$u" >/dev/null 2>&1 || true; done
  for g in h2mp-agent h2mp-authd hysteria h2mp; do groupdel "$g" >/dev/null 2>&1 || true; done
}

if [ "$STAGE" = "cleanup" ]; then
  reset_host
  rm -rf "$WORK" /var/tmp/m13-matrix-* 2>/dev/null || true
  echo "M13 distro cleanup complete: $LABEL"
  exit 0
fi

if [ "$(id -u)" != "0" ]; then fail "must run as root"; fi
if [ ! -d /run/systemd/system ]; then fail "systemd is not running"; fi
if [ "$STAGE" = "part1" ]; then
  section "Environment"
  . /etc/os-release
  echo "os=${PRETTY_NAME:-$NAME} id=${ID:-} version=${VERSION_ID:-}"
  echo "kernel=$(uname -r) arch=$(uname -m)"
  echo "systemd=$(systemctl --version | head -1)"
  echo "nftables=$(/usr/sbin/nft --version)"
  [ "$(uname -m)" = "x86_64" ] || fail "matrix harness expects amd64"

  section "Reset disposable distro"
  reset_host
  rm -rf "$WORK"; mkdir -p "$WORK/bundle1" "$WORK/bundle2"
  chmod 755 "$WORK"
  [ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "leftover H2MP state before install"
  pass "clean disposable host baseline"

  section "Verify signed bundles"
  cp "$PUB" "$WORK/release.pub"; chmod 644 "$WORK/release.pub"
  tar -xzf "$BUNDLE_TGZ" -C "$WORK/bundle1"
  tar -xzf "$BUNDLE2_TGZ" -C "$WORK/bundle2"
  BDIR=$(find "$WORK/bundle1" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
  BDIR2=$(find "$WORK/bundle2" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
  [ -n "$BDIR" ] && [ -n "$BDIR2" ] || fail "bundle dirs missing"
  "$BDIR/bin/h2mp" --output json update verify --bundle "$BDIR" --public-key "$WORK/release.pub" > "$WORK/verify1.json"
  "$BDIR2/bin/h2mp" --output json update verify --bundle "$BDIR2" --public-key "$WORK/release.pub" > "$WORK/verify2.json"
  (cd "$BDIR" && sha256sum -c SHA256SUMS >/dev/null) || fail "v1 SHA256SUMS failed"
  (cd "$BDIR2" && sha256sum -c SHA256SUMS >/dev/null) || fail "v2 SHA256SUMS failed"
  [ "$(sha256sum "$BDIR/core/hysteria-linux-amd64" | awk '{print $1}')" = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2" ] || fail "Core v1 sha mismatch"
  [ "$(sha256sum "$BDIR2/core/hysteria-linux-amd64" | awk '{print $1}')" = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2" ] || fail "Core v2 sha mismatch"
  pass "v1/v2 signed bundle signature, manifest, SHA256SUMS and Core pin verified"

  section "Fresh install"
  : > "$WORK/admin.secret"; chmod 600 "$WORK/admin.secret"
  "$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json > "$WORK/install1.json" 3>"$WORK/admin.secret"
  chmod 600 "$WORK/admin.secret"
  python3 - "$WORK/install1.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["version"]=="1.0.0-m13" and d["schema_version"]==11 and d["bootstrapped"] is True and d["services_started"] is True, d
assert d["core_installed_sha256"]=="a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2", d
print("PASS: install JSON version=1.0.0-m13 schema=11 bootstrapped=true services_started=true")
PY
  ADMIN_SECRET=$(tr -d '\r\n' < "$WORK/admin.secret")
  [ "${#ADMIN_SECRET}" -ge 20 ] || fail "bootstrap secret missing/short"
  HELPER=/usr/local/lib/h2mp/h2mp-helper
  H2MP=/usr/local/bin/h2mp
  wait_units_active || fail "fixed units not active after install"
  for u in $FIXED; do systemctl is-enabled --quiet "$u" || fail "$u not enabled"; done
  curl -fsS http://127.0.0.1:8080/healthz >/dev/null || fail "healthz failed"
  curl -fsS http://127.0.0.1:8080/readyz >/dev/null || fail "readyz failed"
  pass "four fixed units active/enabled; healthz/readyz HTTP 200"

  section "Custody, users, units, listeners"
  assert_owner_mode /etc/h2mp "751 root:root"
  assert_owner_mode /etc/h2mp/instances "750 root:hysteria"
  assert_owner_mode /etc/h2mp/certs "700 root:root"
  assert_owner_mode /etc/h2mp/agent.json "600 h2mp-agent:h2mp-agent"
  assert_owner_mode /etc/h2mp-authd "750 h2mp-authd:h2mp"
  assert_owner_mode /etc/h2mp-authd/authd.json "600 h2mp-authd:h2mp"
  assert_owner_mode /var/lib/h2mp "700 h2mp:h2mp"
  assert_owner_mode /var/lib/h2mp/master.key "600 h2mp:h2mp"
  assert_owner_mode /var/lib/h2mp/h2mp.db "600 h2mp:h2mp"
  assert_owner_mode /var/lib/h2mp/helper "700 root:root"
  assert_owner_mode /var/lib/h2mp-agent "700 h2mp-agent:h2mp-agent"
  assert_owner_mode /var/lib/h2mp-authd "700 h2mp-authd:h2mp"
  assert_owner_mode /usr/local/lib/h2mp "755 root:root"
  assert_owner_mode /usr/local/bin/h2mp "755 root:root"
  for b in h2mp h2mp-server h2mp-agent h2mp-helper h2mp-authd hysteria; do assert_owner_mode "/usr/local/lib/h2mp/$b" "755 root:root"; done
  for u in h2mp-helper.service h2mp-server.service h2mp-agent.service h2mp-authd.service h2mp-instance@.service; do
    assert_owner_mode "/etc/systemd/system/$u" "644 root:root"
    assert_file_contains "/etc/systemd/system/$u" "NoNewPrivileges=yes" "unit hardening $u"
    assert_file_contains "/etc/systemd/system/$u" "ProtectSystem=strict" "unit hardening $u"
    assert_file_contains "/etc/systemd/system/$u" "UMask=0077" "unit hardening $u"
  done
  assert_file_contains /etc/systemd/system/h2mp-instance@.service "--disable-update-check" "core update check disabled arg"
  assert_file_contains /etc/systemd/system/h2mp-instance@.service "HYSTERIA_DISABLE_UPDATE_CHECK=1" "core update check disabled env"
  [ "$(stat -c %s /var/lib/h2mp/master.key)" = "32" ] || fail "master key size != 32"
  for sock in /run/h2mp/helper.sock /run/h2mp/agent.sock /run/h2mp/authd.sock /run/h2mp-authd/control.sock /run/h2mp-agent/accounting.sock; do
    [ -S "$sock" ] || fail "missing Unix socket $sock"
    [ "$(stat -c %a "$sock")" = "660" ] || fail "socket $sock mode $(stat -c %a "$sock") != 660"
  done
  for u in h2mp h2mp-agent h2mp-authd hysteria; do
    id "$u" >/dev/null || fail "service user $u missing"
    shell=$(getent passwd "$u" | cut -d: -f7)
    [ "$shell" = "/usr/sbin/nologin" ] || fail "service user $u shell $shell"
  done
  LISTEN=$(ss -lntup 2>/dev/null || true)
  H2MP_LISTEN=$(echo "$LISTEN" | grep -E 'h2mp|hysteria' || true)
  assert_contains "$H2MP_LISTEN" "127.0.0.1:8080" "panel loopback listener"
  if echo "$H2MP_LISTEN" | awk 'NF>=5 {print $5}' | grep -Ev '^(127\.0\.0\.1:|\[::1\]:)' | grep -q .; then
    echo "$H2MP_LISTEN"; fail "H2MP exposed non-loopback/wildcard listener"
  fi
  pass "custody/users/sockets/listeners verified (loopback-only panel)"

  section "Doctor and systemd hardening"
  "$HELPER" doctor --json > "$WORK/doctor.json"
  python3 - "$WORK/doctor.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: helper doctor checks=%d all ok" % len(d["checks"]))
PY
  systemd-analyze verify /etc/systemd/system/h2mp-server.service /etc/systemd/system/h2mp-agent.service /etc/systemd/system/h2mp-authd.service /etc/systemd/system/h2mp-helper.service /etc/systemd/system/h2mp-instance@.service > "$WORK/systemd-verify.txt" 2>&1 || { cat "$WORK/systemd-verify.txt"; fail "systemd-analyze verify failed"; }
  : > "$WORK/systemd-security.txt"
  for u in $FIXED; do
    echo "--- $u" >> "$WORK/systemd-security.txt"
    systemd-analyze security "$u" --no-pager 2>/dev/null | grep -E 'Overall exposure level|PASS|FAIL' >> "$WORK/systemd-security.txt" || true
  done
  cat "$WORK/systemd-security.txt"
  pass "systemd-analyze verify clean; security summary recorded"

  section "Socket peer permissions"
  if setpriv --reuid=65534 --regid=65534 --clear-groups python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect("/run/h2mp/helper.sock")' >/dev/null 2>&1; then fail "nobody connected to helper socket"; fi
  if setpriv --reuid=65534 --regid=65534 --clear-groups python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect("/run/h2mp-authd/control.sock")' >/dev/null 2>&1; then fail "nobody connected to authd control socket"; fi
  AGENT_UID=$(id -u h2mp-agent); AGENT_GID=$(id -g h2mp-agent); H2MP_GID=$(id -g h2mp)
  setpriv --reuid="$AGENT_UID" --regid="$AGENT_GID" --groups "$AGENT_GID,$H2MP_GID" python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect("/run/h2mp/helper.sock")' >/dev/null 2>&1 || fail "h2mp-agent could not connect to helper socket"
  pass "cross-UID peercred enforced (nobody denied; h2mp-agent allowed)"

  section "CLI first-run and instance/Core/firewall E2E"
  export H2MP_CONFIG="$WORK/cli.json"
  printf '%s' "$ADMIN_SECRET" | "$H2MP" --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin > "$WORK/login.json"
  export H2MP_CURRENT_PASSWORD="$ADMIN_SECRET" H2MP_NEW_PASSWORD="$OWNER_PASSWORD"
  "$H2MP" --output json auth change-password --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD > "$WORK/change.json"
  printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
  wait_health_ok || fail "health dependencies not ok"
  DIR="$WORK/fixture"; mkdir -p "$DIR"
  cat > "$DIR/instance.yaml" <<'YAML'
listen: "127.0.0.1:24443"
tls:
  sni_guard: strict
  sans: ["vpn.example.com"]
auth:
  type: http
traffic_stats_port: 29001
YAML
  cat > "$DIR/instance.json" <<'JSON'
{"listen":"127.0.0.1:24443","tls":{"sni_guard":"strict","sans":["vpn.example.com"]},"auth":{"type":"http"},"traffic_stats_port":29001}
JSON
  cat > "$DIR/template.json" <<'JSON'
{"name":"edge","server":"127.0.0.1","alpn":["h3"]}
JSON
  # Seed unrelated IPv4/IPv6 nftables state before managed firewall operations.
  /usr/sbin/nft add table ip m13_unrelated
  /usr/sbin/nft add chain ip m13_unrelated m13chain '{ type filter hook input priority 0; policy accept; }'
  /usr/sbin/nft add rule ip m13_unrelated m13chain tcp dport 59999 accept
  /usr/sbin/nft add table ip6 m13_unrelated
  /usr/sbin/nft add chain ip6 m13_unrelated m13chain '{ type filter hook input priority 0; policy accept; }'
  /usr/sbin/nft add rule ip6 m13_unrelated m13chain tcp dport 59998 accept
  /usr/sbin/nft list table ip m13_unrelated > "$WORK/nft-unrelated-v4.before"
  /usr/sbin/nft list table ip6 m13_unrelated > "$WORK/nft-unrelated-v6.before"

  INST_JSON=$("$H2MP" --output json instance create --name "$INSTANCE_NAME" --config-file "$DIR/instance.yaml")
  INST_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["instance"]["id"])' <<<"$INST_JSON")
  "$H2MP" --output json config apply --instance "$INST_ID" --generation 1 --yes --wait > "$DIR/config-apply.json"
  wait_unit_active "$INSTANCE_UNIT" || fail "instance unit did not become active"
  [ -f "/etc/h2mp/instances/$INSTANCE_NAME/config.yaml" ] || fail "instance config missing"
  [ -f "/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem" ] || fail "instance cert missing"
  PROF_JSON=$("$H2MP" --output json profile create --name "M13 Profile" --template-file "$DIR/template.json" --formats uri,clash,singbox,json --instance-ids "$INST_ID" --default)
  PROF_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' <<<"$PROF_JSON")
  "$H2MP" --output json user create --username alice --display-name Alice --profile-id "$PROF_ID" --secret-fd 3 > "$DIR/user.json" 3> "$DIR/alice.secret"
  chmod 600 "$DIR/alice.secret"
  USER_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["user"]["id"])' < "$DIR/user.json")
  "$H2MP" --output json subscription create --user-id "$USER_ID" --secret-fd 3 > "$DIR/sub.json" 3> "$DIR/sub.token"
  chmod 600 "$DIR/sub.token"
  SUB_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["subscription"]["id"])' < "$DIR/sub.json")
  echo "$OWNER_PASSWORD" > "$WORK/owner-password"; chmod 600 "$WORK/owner-password"
  export H2MP_M11_WORKDIR="$WORK/api-e2e"
  python3 "$API_E2E" http://127.0.0.1:8080 "$INST_ID" "$INSTANCE_NAME" "$USER_ID" "$DIR/alice.secret" "/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem" "$WORK/owner-password" || fail "M11 API/Core E2E failed on $LABEL"
  /usr/sbin/nft list table ip m13_unrelated > "$WORK/nft-unrelated-v4.after"
  /usr/sbin/nft list table ip6 m13_unrelated > "$WORK/nft-unrelated-v6.after"
  diff -u "$WORK/nft-unrelated-v4.before" "$WORK/nft-unrelated-v4.after" >/dev/null || fail "IPv4 unrelated nft table changed"
  diff -u "$WORK/nft-unrelated-v6.before" "$WORK/nft-unrelated-v6.after" >/dev/null || fail "IPv6 unrelated nft table changed"
  pass "real Core client echo, accounting, cert hot reload, firewall/hopping/ports, unrelated IPv4/IPv6 nft preservation"

  section "Upgrade v1 -> v2 and downgrade rejection"
  "$HELPER" upgrade --bundle "$BDIR2" --public-key "$WORK/release.pub" --json > "$WORK/upgrade.json"
  PRE_BACKUP=$(python3 - "$WORK/upgrade.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["version"]=="1.0.0-m13.1" and d["upgraded_from"]=="1.0.0-m13" and d["schema_version"]==11 and d["services_started"] is True, d
assert d.get("pre_upgrade_backup"), d
print(d["pre_upgrade_backup"])
PY
)
  [ -f "$PRE_BACKUP" ] || fail "pre-upgrade backup missing"
  assert_owner_mode "$PRE_BACKUP" "600 h2mp:h2mp"
  wait_units_active || fail "units not active after upgrade"
  wait_health_ok || fail "health not ok after upgrade"
  wait_unit_active "$INSTANCE_UNIT" || fail "instance unit not active after upgrade"
  "$H2MP" --output json user list > "$WORK/users-after-upgrade.json"
  assert_file_contains "$WORK/users-after-upgrade.json" '"alice"' "data preserved after upgrade"
  "$HELPER" doctor --json > "$WORK/doctor-upgrade.json"
  python3 - "$WORK/doctor-upgrade.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after upgrade")
PY
  python3 "$API_E2E" echo-only "$DIR/alice.secret" "/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem" "post-upgrade-$LABEL" "$WORK/api-e2e" || fail "Core echo failed after upgrade"
  set +e
  out=$("$HELPER" upgrade --bundle "$BDIR" --public-key "$WORK/release.pub" --json 2>&1); rc=$?
  set -e
  if [ $rc -eq 0 ]; then fail "downgrade unexpectedly accepted"; fi
  assert_contains "$out" "refusing downgrade" "downgrade rejection message"
  wait_units_active || fail "services down after rejected downgrade"
  pass "upgrade v1->v2 preserved data/secrets/Core echo; downgrade refused without outage"

  section "Leave installed for reboot persistence check"
  systemctl is-enabled "$INSTANCE_UNIT" >/dev/null 2>&1 || fail "instance unit not enabled for reboot"
  echo "M13 MATRIX PART1: PASS [$LABEL]"
  exit 0
fi

if [ "$STAGE" = "post" ]; then
  section "Post-reboot persistence"
  echo "boot_id=$(cat /proc/sys/kernel/random/boot_id) uptime=$(cut -d' ' -f1 /proc/uptime)"
  for u in $FIXED "$INSTANCE_UNIT"; do
    systemctl is-active --quiet "$u" || fail "post-reboot unit not active: $u"
    systemctl is-enabled --quiet "$u" || fail "post-reboot unit not enabled: $u"
  done
  [ -f "/etc/h2mp/instances/$INSTANCE_NAME/config.yaml" ] || fail "post-reboot instance config missing"
  export H2MP_CONFIG="$WORK/cli.json"
  printf '%s' "$OWNER_PASSWORD" | /usr/local/bin/h2mp --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin >/dev/null
  wait_health_ok || fail "post-reboot health not ok"
  python3 "$API_E2E" echo-only "$WORK/fixture/alice.secret" "/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem" "reboot-$LABEL" "$WORK/api-e2e" || fail "post-reboot Core echo failed"
  /usr/local/lib/h2mp/h2mp-helper doctor --json > "$WORK/doctor-post.json"
  python3 - "$WORK/doctor-post.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: post-reboot doctor ok")
PY
  pass "reboot persistence: fixed + instance units active/enabled, health ok, Core echo ok"

  section "Purge uninstall cleanup"
  # Re-seed unrelated nftables tables in this boot (some distros' nftables
  # service flushes/restores rules on boot), then verify purge preserves them.
  /usr/sbin/nft delete table ip m13_unrelated >/dev/null 2>&1 || true
  /usr/sbin/nft delete table ip6 m13_unrelated >/dev/null 2>&1 || true
  /usr/sbin/nft add table ip m13_unrelated
  /usr/sbin/nft add chain ip m13_unrelated m13chain '{ type filter hook input priority 0; policy accept; }'
  /usr/sbin/nft add rule ip m13_unrelated m13chain tcp dport 59999 accept
  /usr/sbin/nft add table ip6 m13_unrelated
  /usr/sbin/nft add chain ip6 m13_unrelated m13chain '{ type filter hook input priority 0; policy accept; }'
  /usr/sbin/nft add rule ip6 m13_unrelated m13chain tcp dport 59998 accept
  /usr/local/lib/h2mp/h2mp-helper uninstall --purge-config --purge-data --remove-users --confirm-purge --json > "$WORK/uninstall.json"
  for p in /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /usr/local/lib/h2mp /usr/local/bin/h2mp; do [ ! -e "$p" ] || fail "purge left $p"; done
  for u in $FIXED; do [ ! -e "/etc/systemd/system/$u" ] || fail "purge left unit $u"; done
  for u in h2mp h2mp-agent h2mp-authd hysteria; do if id "$u" >/dev/null 2>&1; then fail "purge left user $u"; fi; done
  if /usr/sbin/nft list table inet h2mp >/dev/null 2>&1; then fail "purge left inet h2mp"; fi
  /usr/sbin/nft list table ip m13_unrelated >/dev/null || fail "purge removed unrelated IPv4 table"
  /usr/sbin/nft list table ip6 m13_unrelated >/dev/null || fail "purge removed unrelated IPv6 table"
  pass "purge uninstall removed only H2MP assets/users/table; unrelated nft tables intact"
  reset_host
  rm -rf "$WORK" /var/tmp/m13-matrix-* 2>/dev/null || true
  echo "M13 MATRIX POST: PASS [$LABEL]"
  exit 0
fi

fail "unknown stage $STAGE"
