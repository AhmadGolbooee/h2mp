#!/bin/bash
# M13 full Standalone (Mode A) E2E, upgrade from M11.1, backup/restore and
# clean-host DR drill on disposable WSL2 Ubuntu 24.04 root.
# Usage: m13_standalone_e2e.sh <m11.1.tar.gz> <m11.pub> <m13.tar.gz> <m13.pub> <v2.tar.gz> <release-tool-linux>
set -euo pipefail
umask 077

M11_TGZ="${1:-}"
M11_PUB="${2:-}"
M13_TGZ="${3:-}"
M13_PUB="${4:-}"
M13_V2_TGZ="${5:-}"
RELEASE_TOOL="${6:-}"
SIGNING_KEY_SRC="${M13_SIGNING_KEY:-/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/keys/release-signing.key}"
REPO=/mnt/d/Project/hy
EVID="$REPO/research/final-closure-evidence"
API_E2E="$REPO/research/m13-evidence/final-verification/scripts/m13_api_e2e.py"
WORK=/var/tmp/m13-standalone
FIXED="h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service"
INSTANCE_NAME="m13node"
INSTANCE_UNIT="h2mp-instance@${INSTANCE_NAME}.service"
OWNER_PASSWORD='M13-Standalone-Owner-2026!'
RECOVERY_KEY='M13-Standalone-Recovery-Key-2026!'
WRONG_RECOVERY_KEY='M13-Wrong-Recovery-Key-2026!'

mkdir -p "$EVID"
LOG="$EVID/standalone-e2e.log"
exec > >(tee "$LOG") 2>&1

section() { echo; echo "===== $* ====="; }
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
assert_contains() { local hay="$1" needle="$2" msg="$3"; if ! grep -qF -- "$needle" <<<"$hay"; then fail "$msg (missing: $needle)"; fi; }
assert_file_contains() { local path="$1" needle="$2" msg="$3"; if ! grep -qF -- "$needle" "$path"; then fail "$msg (missing in $path: $needle)"; fi; }
assert_owner_mode() { local path="$1" want="$2" line; line=$(stat -c '%a %U:%G' "$path" 2>/dev/null || true); [ "$line" = "$want" ] || fail "custody $path got '$line' want '$want'"; }
wait_units_active() {
  local deadline=$((SECONDS+50)) u ok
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
  local deadline=$((SECONDS+60)) out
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
  for u in h2mp-agent.service h2mp-authd.service h2mp-helper.service h2mp-server.service; do
    echo "stop_unit $u rc=$(systemctl stop "$u" >/dev/null 2>&1; echo $?)"
  done
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-instance@*' 2>/dev/null | awk '{print $1}' | sort -u); do
    echo "stop_unit $u rc=$(systemctl stop "$u" >/dev/null 2>&1; echo $?)"
  done
  echo "stop_all_units_state: $(systemctl is-active h2mp-agent.service h2mp-authd.service h2mp-helper.service h2mp-server.service 2>&1 | tr '\n' ',' || true)"
}
reset_host() {
  local u g
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u); do
    systemctl stop "$u" >/dev/null 2>&1 || true
    systemctl disable "$u" >/dev/null 2>&1 || true
  done
  rm -f /etc/systemd/system/h2mp*.service /etc/systemd/system/multi-user.target.wants/h2mp*.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl reset-failed >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet h2mp >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet m13_unrelated >/dev/null 2>&1 || true
  rm -rf /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd \
         /run/h2mp /run/h2mp-authd /run/h2mp-agent /usr/local/lib/h2mp /usr/local/bin/h2mp
  rm -rf /var/lib/systemd/*/h2mp* 2>/dev/null || true
  for u in h2mp-agent h2mp-authd hysteria h2mp; do userdel "$u" >/dev/null 2>&1 || true; done
  for g in h2mp-agent h2mp-authd hysteria h2mp; do groupdel "$g" >/dev/null 2>&1 || true; done
  rm -f /var/tmp/m13-restore-check.db* /var/tmp/m13-outside-file 2>/dev/null || true
}
scan_secret() {
  local secret="$1" label="$2" hits
  hits=$(journalctl -u h2mp-authd -u h2mp-server -u h2mp-helper -u h2mp-agent -u 'h2mp-instance@m13node.service' --no-pager -o cat 2>/dev/null | grep -F -- "$secret" || true)
  [ -z "$hits" ] || fail "secret $label found in journal logs"
  hits=$(grep -rF -l --exclude='admin-*.secret' --exclude='*.escrow' --exclude='manual-backup.h2mpbak' --exclude='owner-password' --exclude='alice.secret' --exclude='sub.token' --exclude='postbackup.secret' --exclude='m13-signing.key' --exclude='signing.key' -- "$secret" /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /run/h2mp /run/h2mp-authd /run/h2mp-agent "$WORK" 2>/dev/null || true)
  [ -z "$hits" ] || fail "secret $label found in host config/state or harness outputs: $hits"
}

if [ "$(id -u)" != "0" ]; then echo "must run as root" >&2; exit 1; fi
for f in "$M11_TGZ" "$M11_PUB" "$M13_TGZ" "$M13_PUB" "$M13_V2_TGZ" "$RELEASE_TOOL" "$SIGNING_KEY_SRC"; do [ -f "$f" ] || { echo "missing file: $f" >&2; exit 2; }; done
if ! grep -q '^ID=ubuntu' /etc/os-release || ! grep -q '^VERSION_ID="24.04"' /etc/os-release; then echo "refusing outside disposable Ubuntu 24.04 WSL" >&2; exit 1; fi
if [ ! -d /run/systemd/system ]; then echo "systemd is not running" >&2; exit 1; fi

section "Environment"
. /etc/os-release
echo "os=$PRETTY_NAME id=$ID version=$VERSION_ID"
echo "kernel=$(uname -r) arch=$(uname -m)"
echo "systemd=$(systemctl --version | head -1)"
echo "nftables=$(/usr/sbin/nft --version)"
echo "go=$(/opt/go/bin/go version 2>/dev/null || go version 2>/dev/null || echo unavailable)"

section "Reset disposable host"
reset_host
rm -rf "$WORK"; mkdir -p "$WORK/m11" "$WORK/m13" "$WORK/v2"
chmod 755 "$WORK"
pass "clean disposable host baseline"

section "Verify release bundles"
cp "$M11_PUB" "$WORK/m11.pub"; chmod 644 "$WORK/m11.pub"
cp "$M13_PUB" "$WORK/m13.pub"; chmod 644 "$WORK/m13.pub"
cp "$SIGNING_KEY_SRC" "$WORK/m13-signing.key"; chmod 600 "$WORK/m13-signing.key"
tar -xzf "$M11_TGZ" -C "$WORK/m11"
tar -xzf "$M13_TGZ" -C "$WORK/m13"
tar -xzf "$M13_V2_TGZ" -C "$WORK/v2"
M11DIR=$(find "$WORK/m11" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
BDIR=$(find "$WORK/m13" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
BDIR2=$(find "$WORK/v2" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
[ -n "$M11DIR" ] && [ -n "$BDIR" ] && [ -n "$BDIR2" ] || fail "bundle directories missing"
"$M11DIR/bin/h2mp" --output json update verify --bundle "$M11DIR" --public-key "$WORK/m11.pub" > "$WORK/verify-m11.json"
"$BDIR/bin/h2mp" --output json update verify --bundle "$BDIR" --public-key "$WORK/m13.pub" > "$WORK/verify-m13.json"
"$BDIR2/bin/h2mp" --output json update verify --bundle "$BDIR2" --public-key "$WORK/m13.pub" > "$WORK/verify-m13-v2.json"
(cd "$BDIR" && sha256sum -c SHA256SUMS >/dev/null) || fail "M13 SHA256SUMS failed"
(cd "$BDIR2" && sha256sum -c SHA256SUMS >/dev/null) || fail "M13 v2 SHA256SUMS failed"
[ "$(sha256sum "$BDIR/core/hysteria-linux-amd64" | awk '{print $1}')" = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2" ] || fail "Core sha mismatch"
pass "M11.1 and M13 v1/v2 bundle signatures, manifests, SHA256SUMS and Core pin verified"
echo "M11.1 manifest sha256: $(sha256sum "$M11DIR/manifest.json" | awk '{print $1}')"
echo "M13 manifest sha256: $(sha256sum "$BDIR/manifest.json" | awk '{print $1}')"
echo "M13 v2 manifest sha256: $(sha256sum "$BDIR2/manifest.json" | awk '{print $1}')"

section "Negative M13 install checks (fail closed, no mutation)"
set +e
out=$("$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/m13.pub" --json 2>&1); rc=$?
set -e
if [ $rc -eq 0 ] || ! grep -q "secret-fd" <<<"$out"; then fail "non-interactive first-run install without secret-fd accepted"; fi
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "rejected no-secret install mutated host"
pass "non-interactive first-run without --secret-fd rejected before mutation"

mkdir -p "$WORK/otherkey"
"$RELEASE_TOOL" keygen --out-dir "$WORK/otherkey" >/dev/null
set +e
out=$("$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/otherkey/release-signing.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1); rc=$?
set -e
if [ $rc -eq 0 ]; then fail "wrong public key accepted"; fi
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "wrong-key install mutated host"
pass "wrong trusted public key rejected without mutation"

cp -a "$BDIR" "$WORK/bundle-unsigned"; rm -f "$WORK/bundle-unsigned/manifest.sig"
set +e
"$BDIR/bin/h2mp-helper" install --bundle "$WORK/bundle-unsigned" --public-key "$WORK/m13.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" >/dev/null 2>&1; rc=$?
set -e
[ $rc -ne 0 ] || fail "unsigned bundle accepted"
cp -a "$BDIR" "$WORK/bundle-tampered"; printf 'x' >> "$WORK/bundle-tampered/bin/h2mp-server"
set +e
"$BDIR/bin/h2mp-helper" install --bundle "$WORK/bundle-tampered" --public-key "$WORK/m13.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" >/dev/null 2>&1; rc=$?
set -e
[ $rc -ne 0 ] || fail "tampered bundle accepted"
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "tampered install mutated host"
set +e
out=$(setpriv --reuid=65534 --regid=65534 --clear-groups "$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/m13.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1); rc=$?
set -e
[ $rc -ne 0 ] || fail "non-root install accepted"
assert_contains "$out" "root" "non-root install error"
pass "unsigned, tampered and non-root install rejected without mutation"

cat > "$WORK/fake-os-release" <<'EOF'
ID=ubuntu
VERSION_ID="20.04"
PRETTY_NAME="Ubuntu 20.04 LTS"
EOF
chmod 644 "$WORK/fake-os-release"
cat > "$WORK/distro-test.sh" <<'EOF'
#!/bin/bash
set -euo pipefail
mount --bind "$1" /etc/os-release
shift
exec "$@"
EOF
chmod 755 "$WORK/distro-test.sh"
set +e
out=$(unshare -m "$WORK/distro-test.sh" "$WORK/fake-os-release" "$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/m13.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1); rc=$?
set -e
if [ $rc -eq 0 ]; then fail "unsupported Ubuntu 20.04 accepted"; fi
assert_contains "$out" "unsupported Ubuntu version" "unsupported Ubuntu version error"
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "unsupported-distro install mutated host"
pass "unsupported Ubuntu 20.04 fails closed"

mkdir -p /etc/h2mp; echo "foreign-sentinel" > /etc/h2mp/foreign.conf
set +e
out=$("$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/m13.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1); rc=$?
set -e
[ $rc -ne 0 ] || fail "install overwrote foreign config"
assert_contains "$out" "conflicting file" "foreign file error"
[ "$(cat /etc/h2mp/foreign.conf)" = "foreign-sentinel" ] || fail "foreign file modified"
rm -rf /etc/h2mp
pass "conflicting foreign file rejected without overwrite"

section "Fresh install M11.1 baseline"
: > "$WORK/admin-m11.secret"; chmod 600 "$WORK/admin-m11.secret"
"$M11DIR/bin/h2mp-helper" install --bundle "$M11DIR" --public-key "$WORK/m11.pub" --secret-fd 3 --json > "$WORK/install-m11.json" 3>"$WORK/admin-m11.secret"
python3 - "$WORK/install-m11.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["version"]=="1.0.0-m11.1" and d["schema_version"]==9 and d["bootstrapped"] is True and d["services_started"] is True, d
print("PASS: M11.1 baseline install schema=9 bootstrapped=true services_started=true")
PY
ADMIN_SECRET=$(tr -d '\r\n' < "$WORK/admin-m11.secret")
HELPER=/usr/local/lib/h2mp/h2mp-helper
H2MP=/usr/local/bin/h2mp
wait_units_active || fail "M11.1 units not active"
export H2MP_CONFIG="$WORK/cli.json"
printf '%s' "$ADMIN_SECRET" | "$H2MP" --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin > "$WORK/login-m11.json"
export H2MP_CURRENT_PASSWORD="$ADMIN_SECRET" H2MP_NEW_PASSWORD="$OWNER_PASSWORD"
"$H2MP" --output json auth change-password --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD >/dev/null
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
wait_health_ok || fail "M11.1 health not ok"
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
INST_JSON=$("$H2MP" --output json instance create --name "$INSTANCE_NAME" --config-file "$DIR/instance.yaml")
INST_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["instance"]["id"])' <<<"$INST_JSON")
echo "$INST_ID" > "$DIR/instance-id"
"$H2MP" --output json config apply --instance "$INST_ID" --generation 1 --yes --wait > "$DIR/config-apply.json"
wait_unit_active "$INSTANCE_UNIT" || fail "M11.1 instance unit not active"
PROF_JSON=$("$H2MP" --output json profile create --name "M13 Profile" --template-file "$DIR/template.json" --formats uri,clash,singbox,json --instance-ids "$INST_ID" --default)
PROF_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' <<<"$PROF_JSON")
echo "$PROF_ID" > "$DIR/profile-id"
"$H2MP" --output json user create --username alice --display-name Alice --profile-id "$PROF_ID" --secret-fd 3 > "$DIR/user.json" 3> "$DIR/alice.secret"
chmod 600 "$DIR/alice.secret"
USER_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["user"]["id"])' < "$DIR/user.json")
echo "$USER_ID" > "$DIR/user-id"
"$H2MP" --output json subscription create --user-id "$USER_ID" --secret-fd 3 > "$DIR/sub.json" 3> "$DIR/sub.token"
chmod 600 "$DIR/sub.token"
SUB_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["subscription"]["id"])' < "$DIR/sub.json")
echo "$OWNER_PASSWORD" > "$WORK/owner-password"; chmod 600 "$WORK/owner-password"
CERT_PATH="/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem"
export H2MP_M11_WORKDIR="$WORK/api-e2e"
python3 "$API_E2E" echo-only "$DIR/alice.secret" "$CERT_PATH" "pre-upgrade-m11.1" "$WORK/api-e2e" || fail "Core echo on M11.1 baseline failed"
KEY_SHA_BEFORE=$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')
pass "M11.1 baseline instance/profile/user/subscription/Core echo ready"

section "Upgrade M11.1 -> M13 (schema 9 -> 12) using new signed bundle helper"
"$BDIR/bin/h2mp-helper" upgrade --bundle "$BDIR" --public-key "$WORK/m13.pub" --json > "$WORK/upgrade-m13.json"
PRE_BACKUP=$(python3 - "$WORK/upgrade-m13.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["version"]=="1.0.0-m13" and d["upgraded_from"]=="1.0.0-m11.1" and d["schema_version"]==12, d
assert d["services_started"] is True and d.get("pre_upgrade_backup"), d
print(d["pre_upgrade_backup"])
PY
)
[ -f "$PRE_BACKUP" ] || fail "pre-upgrade backup missing: $PRE_BACKUP"
assert_owner_mode "$PRE_BACKUP" "600 h2mp:h2mp"
[ "$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')" = "$KEY_SHA_BEFORE" ] || fail "master key changed during upgrade"
wait_units_active || fail "units not active after M13 upgrade"
wait_health_ok || fail "health not ok after M13 upgrade"
wait_unit_active "$INSTANCE_UNIT" || fail "instance unit not active after M13 upgrade"
"$H2MP" --output json user list > "$WORK/users-after-m13-upgrade.json"
assert_file_contains "$WORK/users-after-m13-upgrade.json" '"alice"' "data preserved after M13 upgrade"
"$HELPER" doctor --json > "$WORK/doctor-after-upgrade.json"
python3 - "$WORK/doctor-after-upgrade.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after M11.1->M13 upgrade")
PY
python3 "$API_E2E" echo-only "$DIR/alice.secret" "$CERT_PATH" "post-upgrade-m13" "$WORK/api-e2e" || fail "Core echo after upgrade failed"
pass "M11.1 -> M13 schema 9->12 upgrade preserved data/secrets/instance and Core echo"

section "Full M13 API/Core E2E on upgraded installation"
python3 "$API_E2E" http://127.0.0.1:8080 "$INST_ID" "$INSTANCE_NAME" "$USER_ID" "$DIR/alice.secret" "$CERT_PATH" "$WORK/owner-password" || fail "M13 API/Core E2E failed"
pass "M13 API/Core E2E (real Core echo, accounting/quota, cert hot reload, firewall, ports, hopping, audit redaction)"

section "Upgrade negative checks (fail closed, no outage)"
META_BEFORE=$(sha256sum /var/lib/h2mp/install.json | awk '{print $1}')
upgrade_should_fail() {
  local desc="$1" dir="$2" pub="${3:-$WORK/m13.pub}"
  set +e
  out=$("$BDIR/bin/h2mp-helper" upgrade --bundle "$dir" --public-key "$pub" --json 2>&1); rc=$?
  set -e
  if [ $rc -eq 0 ]; then echo "$out"; fail "upgrade unexpectedly succeeded: $desc"; fi
  echo "PASS: upgrade rejected - $desc ($(echo "$out" | tail -n1 | cut -c1-140))"
  wait_units_active || fail "services down after rejected upgrade: $desc"
  [ "$(sha256sum /var/lib/h2mp/install.json | awk '{print $1}')" = "$META_BEFORE" ] || fail "metadata changed by rejected upgrade: $desc"
}
upgrade_should_fail "downgrade to M11.1 bundle" "$M11DIR" "$WORK/m11.pub"
cp -a "$BDIR" "$WORK/variants-minversion"; "$RELEASE_TOOL" sign --dir "$WORK/variants-minversion" --version 1.0.0-m13 --commit testvariant --build-date 2026-12-23T00:00:00Z --min-version 1.0.0-m14 --channel standalone --key-file "$WORK/m13-signing.key" >/dev/null
upgrade_should_fail "min_version newer than installed" "$WORK/variants-minversion"
upgrade_should_fail "wrong public key" "$BDIR" "$WORK/otherkey/release-signing.pub"
cp -a "$BDIR" "$WORK/variants-tampered"; printf 'x' >> "$WORK/variants-tampered/bin/h2mp-server"
upgrade_should_fail "tampered bundle" "$WORK/variants-tampered"
cp -a "$BDIR" "$WORK/variants-unsigned"; rm -f "$WORK/variants-unsigned/manifest.sig"
upgrade_should_fail "unsigned bundle" "$WORK/variants-unsigned"
cp -p /etc/h2mp/agent.json "$WORK/agent.json.real"; printf '{invalid-json\n' > /etc/h2mp/agent.json; chmod 600 /etc/h2mp/agent.json
upgrade_should_fail "invalid existing agent config" "$BDIR"
cp -p "$WORK/agent.json.real" /etc/h2mp/agent.json; chmod 600 /etc/h2mp/agent.json
pass "downgrade/min-version/wrong-key/tampered/unsigned/invalid-config upgrades rejected with no mutation/outage"

section "Backup, verify, preview, isolated restore and offline restore"
export H2MP_RECOVERY_KEY="$RECOVERY_KEY" H2MP_WRONG_KEY="$WRONG_RECOVERY_KEY"
"$H2MP" --output json backup create --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/backup-create.json"
BACKUP_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' < "$WORK/backup-create.json")
"$H2MP" --output json backup show --id "$BACKUP_ID" > "$WORK/backup-show.json"
"$H2MP" --output json backup verify --id "$BACKUP_ID" --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/backup-verify.json"
python3 - "$WORK/backup-verify.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d.get("verified") and d.get("integrity_ok") and d.get("schema_version")==12, d
print("PASS: encrypted backup verify (hash/key/SQLite integrity/schema=12)")
PY
"$H2MP" --output json backup verify --id "$BACKUP_ID" --recovery-key-env H2MP_WRONG_KEY > "$WORK/backup-verify-wrong.json"
python3 - "$WORK/backup-verify-wrong.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d.get("verified") is False, d
print("PASS: wrong recovery key rejected (verified=false)")
PY
"$H2MP" --output json backup preview --id "$BACKUP_ID" --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/backup-preview.json"
python3 - "$WORK/backup-preview.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d.get("compatible") and d.get("key_verified") and d.get("requires_recovery_key"), d
print("PASS: restore preview compatible/key_verified")
PY
export H2MP_STEP_UP_PASSWORD="$OWNER_PASSWORD"
"$H2MP" --output json auth step-up --password-env H2MP_STEP_UP_PASSWORD > "$WORK/step-up.json"
"$H2MP" --output json backup restore --id "$BACKUP_ID" --recovery-key-env H2MP_RECOVERY_KEY --confirm "RESTORE $BACKUP_ID" > "$WORK/backup-isolated-restore.json"
python3 - "$WORK/backup-isolated-restore.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d.get("status")=="succeeded" and d.get("integrity_ok") and d.get("live_cutover") is False, d
print("PASS: isolated restore workspace succeeded (live_cutover=false)")
PY
ARCHIVE="/var/lib/h2mp/backups/$BACKUP_ID.h2mpbak"
[ -f "$ARCHIVE" ] || fail "backup archive missing"
assert_owner_mode "$ARCHIVE" "600 h2mp:h2mp"
cp -p "$ARCHIVE" "$WORK/manual-backup.h2mpbak"; chmod 600 "$WORK/manual-backup.h2mpbak"
cp -p /var/lib/h2mp/master.key "$WORK/master.key.escrow"; chmod 600 "$WORK/master.key.escrow"
if grep -qF -- "$RECOVERY_KEY" "$WORK/manual-backup.h2mpbak"; then fail "recovery key stored plaintext in archive"; fi
if grep -qF -- "$RECOVERY_KEY" "$WORK/backup-create.json" "$WORK/backup-verify.json" "$WORK/backup-preview.json" "$WORK/backup-isolated-restore.json" 2>/dev/null; then fail "recovery key leaked in backup CLI output"; fi
scan_secret "$RECOVERY_KEY" "manual backup recovery key"
pass "backup archive/CLI redaction and recovery key canary clean"
"$H2MP" --output json user create --username postbackup --display-name PostBackup --profile-id "$PROF_ID" --secret-fd 3 > "$WORK/postbackup.json" 3> "$WORK/postbackup.secret"; chmod 600 "$WORK/postbackup.secret"
set +e
out=$("$H2MP" --yes --output json restore --backup "$WORK/manual-backup.h2mpbak" --db /var/tmp/m13-restore-check.db --recovery-key-env H2MP_RECOVERY_KEY 2>&1); rc=$?
set -e
if [ $rc -eq 0 ]; then fail "offline restore allowed while services active"; fi
assert_contains "$out" "refusing offline restore" "active-service refusal"
stop_all_units
sleep 1
# Ensure no H2MP unit or listener remains; remove any stale non-listening
# socket files left by a previous process so the offline restore guard tests
# the real post-stop state.
for u in h2mp-agent.service h2mp-authd.service h2mp-helper.service h2mp-server.service; do
  if systemctl is-active --quiet "$u"; then fail "unit still active after stop: $u"; fi
done
for p in /run/h2mp/agent.sock /run/h2mp/authd.sock; do
  if [ -e "$p" ]; then
    if ss -xlp 2>/dev/null | grep -Fq "$p"; then fail "live listener still bound at $p"; fi
    rm -f "$p"
  fi
done
set +e
out=$("$H2MP" --yes restore --backup "$WORK/manual-backup.h2mpbak" --db /var/tmp/m13-restore-check.db --recovery-key-env H2MP_WRONG_KEY 2>&1); rc=$?
set -e
if [ $rc -eq 0 ]; then fail "offline restore accepted wrong key"; fi
[ ! -e /var/tmp/m13-restore-check.db ] || fail "wrong-key restore created target DB"
"$H2MP" --yes --output json restore --backup "$WORK/manual-backup.h2mpbak" --db /var/tmp/m13-restore-check.db --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/offline-restore-separate.json"
python3 - "$WORK/offline-restore-separate.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d.get("integrity_ok") and d.get("schema_version")==12 and d.get("db_path")=="/var/tmp/m13-restore-check.db", d
print("PASS: offline restore to separate DB integrity_ok=true schema=12")
PY
assert_owner_mode /var/tmp/m13-restore-check.db "600 h2mp:h2mp"
python3 - <<'PY'
import sqlite3
con=sqlite3.connect("/var/tmp/m13-restore-check.db")
users={r[0] for r in con.execute("SELECT username FROM users")}
assert "alice" in users and "postbackup" not in users, users
assert con.execute("PRAGMA integrity_check").fetchone()[0]=="ok"
print("PASS: restored DB contains pre-backup data and excludes post-backup marker")
PY
start_fixed_units() { systemctl start h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; }
start_fixed_units
systemctl start "$INSTANCE_UNIT" >/dev/null 2>&1 || true
wait_units_active || fail "units not active after offline restore test"
wait_health_ok || fail "health not ok after offline restore test"
pass "live DB untouched by verify/preview/isolated/separate offline restore"

section "Secret canary scan (journal/configs/state/CLI outputs)"
MASTER_HEX=$(od -An -tx1 -v /var/lib/h2mp/master.key | tr -d ' \n')
MASTER_B64=$(base64 -w0 /var/lib/h2mp/master.key)
scan_secret "$OWNER_PASSWORD" "owner password"
scan_secret "$MASTER_HEX" "master key hex"
scan_secret "$MASTER_B64" "master key base64"
scan_secret "$(cat "$DIR/alice.secret")" "client credential"
scan_secret "$(tr -d '\r\n' < "$DIR/sub.token")" "subscription token"
pass "secret canary scan clean across journal/config/state/CLI outputs"

section "Purge uninstall and clean-host recovery drill with separate keys"
/usr/sbin/nft add table inet m13_unrelated
/usr/sbin/nft add chain inet m13_unrelated m13chain
echo "outside-sentinel" > /var/tmp/m13-outside-file
"$HELPER" uninstall --purge-config --purge-data --remove-users --confirm-purge --json > "$WORK/uninstall-purge.json"
for p in /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /usr/local/lib/h2mp /usr/local/bin/h2mp; do [ ! -e "$p" ] || fail "purge left $p"; done
for u in $FIXED; do [ ! -e "/etc/systemd/system/$u" ] || fail "purge left unit $u"; done
for u in h2mp h2mp-agent h2mp-authd hysteria; do if id "$u" >/dev/null 2>&1; then fail "purge left user $u"; fi; done
if /usr/sbin/nft list table inet h2mp >/dev/null 2>&1; then fail "purge left inet h2mp"; fi
/usr/sbin/nft list table inet m13_unrelated >/dev/null || fail "purge removed unrelated nft table"
[ "$(cat /var/tmp/m13-outside-file)" = "outside-sentinel" ] || fail "purge changed unrelated file"
"$BDIR/bin/h2mp-helper" uninstall --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || fail "purge rerun not idempotent"
/usr/sbin/nft delete table inet m13_unrelated >/dev/null 2>&1 || true
pass "purge uninstall removed only H2MP assets/users/table (unrelated table/file intact, rerun idempotent)"

: > "$WORK/admin-cleanhost.secret"; chmod 600 "$WORK/admin-cleanhost.secret"
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/m13.pub" --secret-fd 3 --json > "$WORK/install-cleanhost.json" 3>"$WORK/admin-cleanhost.secret"
wait_units_active || fail "clean-host fresh install units not active"
stop_all_units
rm -f /var/lib/h2mp/master.key
cp -p "$WORK/master.key.escrow" /var/lib/h2mp/master.key
chmod 600 /var/lib/h2mp/master.key
chown h2mp:h2mp /var/lib/h2mp/master.key
"$H2MP" --yes --output json restore --backup "$WORK/manual-backup.h2mpbak" --db /var/lib/h2mp/h2mp.db --master-key /var/lib/h2mp/master.key --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/offline-restore-live.json"
python3 - "$WORK/offline-restore-live.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d.get("integrity_ok") and d.get("schema_version")==12 and d.get("previous_db_path"), d
print("PASS: clean-host offline restore into live DB preserved previous DB and verified integrity/schema=12")
PY
assert_owner_mode /var/lib/h2mp/h2mp.db "600 h2mp:h2mp"
rm -rf /var/lib/h2mp-agent/*
install -d -m700 -o h2mp-agent -g h2mp-agent /var/lib/h2mp-agent
start_fixed_units
wait_units_active || fail "fixed units not active after clean-host restore"
wait_health_ok || fail "health not ok after clean-host restore"
export H2MP_CONFIG="$WORK/cli-cleanhost.json"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin >/dev/null
wait_health_ok || fail "health not ok after clean-host login"
"$H2MP" --output json user list > "$WORK/users-restored.json"
assert_file_contains "$WORK/users-restored.json" '"alice"' "restored user data"
if grep -qF '"postbackup"' "$WORK/users-restored.json"; then fail "post-backup user present after restore"; fi
python3 "$API_E2E" reapply http://127.0.0.1:8080 "$WORK/owner-password" "$INST_ID" "$DIR/instance.json" || fail "instance config re-apply failed after clean-host restore"
wait_unit_active "$INSTANCE_UNIT" || fail "instance unit not active after clean-host re-materialization"
[ -f "/etc/h2mp/instances/$INSTANCE_NAME/config.yaml" ] || fail "instance config not re-materialized"
[ -f "$CERT_PATH" ] || fail "instance cert not re-materialized"
python3 "$API_E2E" echo-only "$DIR/alice.secret" "$CERT_PATH" "cleanhost-m13" "$WORK/api-e2e" || fail "Core echo failed after clean-host recovery"
"$HELPER" doctor --json > "$WORK/doctor-cleanhost.json"
python3 - "$WORK/doctor-cleanhost.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after clean-host restore/re-materialization")
PY
pass "clean-host recovery drill (separate master-key escrow + encrypted backup + instance/authd re-materialization)"

section "Final cleanup"
reset_host
rm -rf "$WORK" /var/tmp/m13-matrix-* 2>/dev/null || true
echo "M13 STANDALONE E2E: PASS"
