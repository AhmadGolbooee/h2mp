#!/usr/bin/env bash
set -euo pipefail
umask 077
REPO=/mnt/d/Project/hy
REL=/mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release
WORK=/var/tmp/final-closure-upgrade-rollback
B1="$WORK/b1/h2mp-1.0.0-m13-linux-amd64"
B2="$WORK/b2/h2mp-1.0.0-m13.1-linux-amd64"
PUB="$REL/keys/release-signing.pub"
T1="$REL/build/h2mp-1.0.0-m13-linux-amd64.tar.gz"
T2="$REL/build/h2mp-1.0.0-m13.1-linux-amd64.tar.gz"
section() { echo; echo "===== $* ====="; }
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
reset_host() {
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u); do
    systemctl stop "$u" >/dev/null 2>&1 || true
    systemctl disable "$u" >/dev/null 2>&1 || true
  done
  rm -f /etc/systemd/system/h2mp*.service /etc/systemd/system/multi-user.target.wants/h2mp*.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet h2mp >/dev/null 2>&1 || true
  rm -rf /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd \
         /run/h2mp /run/h2mp-authd /run/h2mp-agent /usr/local/lib/h2mp /usr/local/bin/h2mp \
         "$WORK"
  for u in h2mp-agent h2mp-authd hysteria h2mp; do userdel "$u" >/dev/null 2>&1 || true; done
  for g in h2mp-agent h2mp-authd hysteria h2mp; do groupdel "$g" >/dev/null 2>&1 || true; done
}
cleanup() { set +e; reset_host; }
trap cleanup EXIT
[ "$(id -u)" = "0" ] || { echo "must run as root" >&2; exit 1; }
[ -f "$T1" ] && [ -f "$T2" ] && [ -f "$PUB" ] || { echo "missing bundles" >&2; exit 2; }
section "Prepare clean disposable host and bundles"
reset_host
mkdir -p "$WORK/b1" "$WORK/b2" "$WORK/pub"
chmod 755 "$WORK"
tar -xzf "$T1" -C "$WORK/b1"
tar -xzf "$T2" -C "$WORK/b2"
cp "$PUB" "$WORK/pub/release.pub"; chmod 644 "$WORK/pub/release.pub"
: > "$WORK/admin.secret"; chmod 600 "$WORK/admin.secret"
section "Fresh install 1.0.0-m13"
"$B1/bin/h2mp-helper" install --bundle "$B1" --public-key "$WORK/pub/release.pub" --secret-fd 3 --json > "$WORK/install.json" 3>"$WORK/admin.secret"
python3 - "$WORK/install.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["version"]=="1.0.0-m13" and d["schema_version"]==12 and d["services_started"], d
print("PASS: fresh install 1.0.0-m13 schema=12 services_started=true")
PY
for u in h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; do systemctl is-active --quiet "$u" || fail "$u not active"; done
curl -fsS http://127.0.0.1:8080/healthz >/dev/null || fail "healthz failed"
pass "fresh install systemd units active and healthz ok"
section "Live upgrade 1.0.0-m13 -> 1.0.0-m13.1"
"$B1/bin/h2mp-helper" upgrade --bundle "$B2" --public-key "$WORK/pub/release.pub" --json > "$WORK/upgrade.json"
python3 - "$WORK/upgrade.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d["version"]=="1.0.0-m13.1" and d["upgraded_from"]=="1.0.0-m13" and d["schema_version"]==12, d
assert d.get("pre_upgrade_backup"), d
print("PASS: live upgrade version=1.0.0-m13.1 schema=12 pre_upgrade_backup present")
PY
curl -fsS http://127.0.0.1:8080/healthz >/dev/null || fail "post-upgrade healthz failed"
/usr/local/lib/h2mp/h2mp-helper doctor --json > "$WORK/doctor-after-upgrade.json"
python3 - "$WORK/doctor-after-upgrade.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d.get("checks",[]) if not c.get("ok")]
assert d.get("ok") and not bad, bad
print("PASS: post-upgrade healthz and doctor ok")
PY
SNAP=$(ls -dt /var/lib/h2mp/upgrade-snapshots/pre-* | head -n1)
BACKUP=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["pre_upgrade_backup"])' "$WORK/upgrade.json")
[ -d "$SNAP" ] || fail "snapshot missing"
[ -f "$BACKUP" ] || fail "pre-upgrade backup missing"
section "Explicit live rollback to 1.0.0-m13"
/usr/local/lib/h2mp/h2mp-helper upgrade --rollback --backup "$BACKUP" --snapshot-dir "$SNAP" --confirm --json > "$WORK/rollback.json"
python3 - "$WORK/rollback.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
assert d.get("rolled_back") is True, d
print("PASS: rollback command reported rolled_back=true")
PY
python3 - <<'PY'
import json
d=json.load(open('/var/lib/h2mp/install.json'))
assert d.get('version')=='1.0.0-m13', d
assert d.get('schema_version')==12, d
print('PASS: install metadata restored version=1.0.0-m13 schema=12')
PY
curl -fsS http://127.0.0.1:8080/healthz >/dev/null || fail "post-rollback healthz failed"
/usr/local/lib/h2mp/h2mp-helper doctor --json > "$WORK/doctor-after-rollback.json"
python3 - "$WORK/doctor-after-rollback.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d.get("checks",[]) if not c.get("ok")]
assert d.get("ok") and not bad, bad
print("PASS: post-rollback healthz and doctor ok")
PY
section "Uninstall purge on restored v1"
/usr/local/lib/h2mp/h2mp-helper uninstall --purge-config --purge-data --remove-users --confirm-purge --json > "$WORK/uninstall.json"
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] && [ ! -e /usr/local/lib/h2mp ] || fail "purge left H2MP assets"
pass "purge uninstall removed H2MP assets"
cleanup
echo "UPGRADE/ROLLBACK LIFECYCLE: PASS"
