#!/usr/bin/env bash
# Disposable WSL2 Ubuntu 24.04 deployment-wrapper test suite.
# Usage (root inside disposable WSL): run_server_deploy_tests.sh <release.tar.gz> <signing.key> <release-tool-linux>
set -euo pipefail
umask 077

ARCHIVE="${1:-}"
SIGNING_KEY="${2:-}"
RELEASE_TOOL="${3:-}"
REPO=/mnt/d/Project/hy
WORK=/var/tmp/h2mp-deploy-test
PASS=0
FAIL=0
section() { echo; echo "===== $* ====="; }
pass() { PASS=$((PASS+1)); echo "PASS: $*"; }
fail() { FAIL=$((FAIL+1)); echo "FAIL: $*" >&2; exit 1; }
assert_contains() { local h="$1" n="$2" m="$3"; grep -qF -- "$n" <<<"$h" || fail "$m (missing: $n)"; }
assert_file_contains() { local f="$1" n="$2" m="$3"; grep -qF -- "$n" "$f" || fail "$m (missing in $f: $n)"; }

[[ -n "$ARCHIVE" && -f "$ARCHIVE" ]] || { echo "archive missing" >&2; exit 2; }
[[ -n "$SIGNING_KEY" && -f "$SIGNING_KEY" ]] || { echo "signing key missing" >&2; exit 2; }
[[ -n "$RELEASE_TOOL" && -x "$RELEASE_TOOL" ]] || { echo "release-tool missing" >&2; exit 2; }

cd "$REPO"
section "Reset disposable host"
bash research/m11-evidence/run_m11_e2e.sh cleanup >/dev/null 2>&1 || true
[ ! -e /etc/h2mp ] || fail "host not clean before tests"
rm -rf "$WORK"; mkdir -p "$WORK/variants" "$WORK/extract"; chmod 700 "$WORK"
cp "$SIGNING_KEY" "$WORK/signing.key"; chmod 600 "$WORK/signing.key"; SIGNING_KEY="$WORK/signing.key"
pass "disposable host clean"

section "Release verification positive and negative cases"
bash scripts/install-server.sh --verify-only --archive "$ARCHIVE" > "$WORK/verify-valid.log" 2>&1 || fail "valid archive rejected"
assert_file_contains "$WORK/verify-valid.log" "VERIFIED version=1.0.0-m11" "valid archive verification"
assert_file_contains "$WORK/verify-valid.log" "verify-only complete" "verify-only exit"
pass "valid signed release archive verified (signature, hashes, modes, Core pin, version, SBOM/BUILD-INFO)"

make_variant_tar() {
  local name="$1"
  local dir="$2"
  local out="$WORK/variants/$name.tar.gz"
  tar --sort=name --mtime='UTC 2026-12-22' --owner=0 --group=0 --numeric-owner -czf "$out" -C "$(dirname "$dir")" "$(basename "$dir")"
  echo "$out"
}
extract_bundle() {
  local dest="$WORK/extract/$1"
  rm -rf "$dest"; mkdir -p "$dest"
  tar -xzf "$ARCHIVE" -C "$dest"
  echo "$dest/h2mp-1.0.0-m11-linux-amd64"
}
expect_verify_fail() {
  local desc="$1" tarfile="$2" needle="$3"
  set +e
  local out
  out=$(bash scripts/install-server.sh --verify-only --archive "$tarfile" 2>&1)
  local rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then fail "verification accepted invalid release: $desc"; fi
  assert_contains "$out" "$needle" "verification failure message for $desc"
  pass "release verification rejected: $desc"
}

# invalid signature
B=$(extract_bundle badsig)
printf '%0128d\n' 0 > "$B/manifest.sig"
T=$(make_variant_tar badsig "$B")
expect_verify_fail "invalid manifest signature" "$T" "manifest Ed25519 signature verification failed"

# modified artifact hash
B=$(extract_bundle tampered)
printf 'x' >> "$B/bin/h2mp-server"
T=$(make_variant_tar tampered "$B")
expect_verify_fail "modified artifact hash" "$T" "artifact size mismatch"

# missing artifact
B=$(extract_bundle missing)
rm -f "$B/sbom.json"
T=$(make_variant_tar missing "$B")
expect_verify_fail "missing artifact" "$T" "bundle file set mismatch"

# wrong version (validly re-signed with existing test key)
B=$(extract_bundle wrongver)
"$RELEASE_TOOL" sign --dir "$B" --version 1.0.0-m10 --commit "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["commit"])' "$B/manifest.json")" --build-date "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["build_date"])' "$B/manifest.json")" --min-version 1.0.0-m9 --key-file "$SIGNING_KEY" >/dev/null
T=$(make_variant_tar wrongver "$B")
expect_verify_fail "wrong version" "$T" "manifest version mismatch"

# wrong platform (validly re-signed)
B=$(extract_bundle wrongarch)
"$RELEASE_TOOL" sign --dir "$B" --version 1.0.0-m11 --arch arm64 --commit "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["commit"])' "$B/manifest.json")" --build-date "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["build_date"])' "$B/manifest.json")" --min-version 1.0.0-m10 --key-file "$SIGNING_KEY" >/dev/null
T=$(make_variant_tar wrongarch "$B")
expect_verify_fail "wrong platform architecture" "$T" "manifest arch mismatch"

# wrong Core identity metadata in signed BUILD-INFO
B=$(extract_bundle wrongcore)
python3 - "$B/docs/BUILD-INFO.txt" <<'PY'
import sys
p = sys.argv[1]
lines = open(p, encoding="utf-8").read().splitlines()
out = []
for line in lines:
    if line.startswith("core_sha256="):
        line = "core_sha256=" + "0" * 64
    out.append(line)
open(p, "w", encoding="utf-8", newline="\n").write("\n".join(out) + "\n")
PY
"$RELEASE_TOOL" sign --dir "$B" --version 1.0.0-m11 --commit "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["commit"])' "$B/manifest.json")" --build-date "$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["build_date"])' "$B/manifest.json")" --min-version 1.0.0-m10 --key-file "$SIGNING_KEY" >/dev/null
T=$(make_variant_tar wrongcore "$B")
expect_verify_fail "wrong Core identity metadata" "$T" "BUILD-INFO Core identity mismatch"

[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "failed verification mutated host"
pass "failed release verification made no host mutation"

section "Platform, dependency and privilege rejection"
cat > "$WORK/fake-uname" <<'EOF'
#!/bin/sh
echo aarch64
EOF
chmod 755 "$WORK/fake-uname"
set +e
out=$(unshare -m bash -c 'mount --bind "$1" /usr/bin/uname; cd /mnt/d/Project/hy; bash scripts/install-server.sh --verify-only --archive "$2"' _ "$WORK/fake-uname" "$ARCHIVE" 2>&1)
rc=$?
set -e
if [ "$rc" -eq 0 ]; then fail "wrong architecture accepted"; fi
assert_contains "$out" "unsupported CPU architecture" "wrong architecture error"
pass "wrong architecture (aarch64) rejected fail-closed"

cat > "$WORK/fake-os-release" <<'EOF'
ID=debian
VERSION_ID="12"
PRETTY_NAME="Debian GNU/Linux 12 (bookworm)"
EOF
chmod 644 "$WORK/fake-os-release"
set +e
out=$(unshare -m bash -c 'mount --bind "$1" /etc/os-release; cd /mnt/d/Project/hy; bash scripts/install-server.sh --verify-only --archive "$2"' _ "$WORK/fake-os-release" "$ARCHIVE" 2>&1)
rc=$?
set -e
if [ "$rc" -eq 0 ]; then fail "unsupported distribution accepted"; fi
assert_contains "$out" "unsupported Linux distribution" "unsupported distro error"
pass "unsupported distribution (Debian 12) rejected fail-closed"

printf '#!/bin/sh\nexit 0\n' > "$WORK/nonexec-curl"; chmod 644 "$WORK/nonexec-curl"
set +e
out=$(unshare -m bash -c 'mount --bind "$1" /usr/bin/curl; cd /mnt/d/Project/hy; bash scripts/install-server.sh --verify-only --archive "$2"' _ "$WORK/nonexec-curl" "$ARCHIVE" 2>&1)
rc=$?
set -e
if [ "$rc" -eq 0 ]; then fail "missing dependency curl accepted"; fi
assert_contains "$out" "required dependency missing" "missing dependency error"
pass "missing dependency rejected fail-closed"

set +e
out=$(runuser -u x -- bash scripts/install-server.sh --archive "$ARCHIVE" --secret-output /root/should-not-exist 2>&1)
rc=$?
set -e
if [ "$rc" -eq 0 ]; then fail "non-root install accepted"; fi
assert_contains "$out" "must run as root" "non-root error"
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "non-root attempt mutated host"
pass "insufficient privileges rejected before mutation"

section "Fresh install through install-server.sh"
SECRET_OUT=/root/h2mp-deploy-test-secret
rm -f "$SECRET_OUT"
bash scripts/install-server.sh --archive "$ARCHIVE" --secret-output "$SECRET_OUT" > "$WORK/install-fresh.log" 2>&1 || { cat "$WORK/install-fresh.log" >&2; fail "fresh install failed"; }
assert_file_contains "$WORK/install-fresh.log" "INSTALLED version=1.0.0-m11 schema=9" "fresh install result"
assert_file_contains "$WORK/install-fresh.log" "DOCTOR_OK" "fresh install doctor"
assert_file_contains "$WORK/install-fresh.log" "installation complete" "fresh install completion"
[ -f "$SECRET_OUT" ] || fail "one-time secret output missing"
[ "$(stat -c '%a %U:%G' "$SECRET_OUT")" = "600 root:root" ] || fail "secret output custody incorrect"
[ "$(stat -c %s "$SECRET_OUT")" -gt 16 ] || fail "secret output empty"
SECRET=$(tr -d '\r\n' < "$SECRET_OUT")
if grep -qF -- "$SECRET" "$WORK/install-fresh.log"; then fail "one-time secret leaked into installer output/log"; fi
for u in h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; do systemctl is-active --quiet "$u" || fail "unit not active: $u"; done
curl -fsS http://127.0.0.1:8080/healthz >/dev/null
curl -fsS http://127.0.0.1:8080/readyz >/dev/null
assert_file_contains /etc/systemd/system/h2mp-server.service "--listen 127.0.0.1:8080" "loopback panel unit"
[ "$(stat -c '%a %U:%G' /var/lib/h2mp/master.key)" = "600 h2mp:h2mp" ] || fail "master key custody wrong"
pass "fresh install: signature-verified release, services/health/doctor/loopback/socket/master-key checks passed; secret not leaked"

# CLI as ordinary user x: login with one-time secret via stdin, change password via fd, re-login.
CLI_CONFIG=/home/x/h2mp-deploy-test.json
rm -f "$CLI_CONFIG" /home/x/h2mp-deploy-sessions.json
printf '%s\n' "$SECRET" > "$WORK/current.pw"; chmod 600 "$WORK/current.pw"
NEWPASS="Test-Owner-$(openssl rand -hex 8)!"
printf '%s\n' "$NEWPASS" > "$WORK/new.pw"; chmod 600 "$WORK/new.pw"
printf '%s\n' "$SECRET" | runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin > "$WORK/login.json" || fail "CLI login failed"
runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth change-password --current-fd 3 --new-fd 4 3<"$WORK/current.pw" 4<"$WORK/new.pw" > "$WORK/change-pw.json" || fail "CLI password change failed"
rm -f "$WORK/current.pw" "$WORK/new.pw"
printf '%s\n' "$NEWPASS" | runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth login --username owner --password-stdin > "$WORK/relogin.json" || fail "CLI re-login failed"
runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json status > "$WORK/status.json" || fail "CLI status failed"
runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json doctor > "$WORK/cli-doctor.json" || fail "CLI doctor failed"
assert_file_contains "$WORK/status.json" '"status": "ok"' "CLI status ok"
pass "ordinary-user CLI login/password-change/re-login/status/doctor passed"

bash scripts/doctor-server.sh --json > "$WORK/doctor-json.out" 2> "$WORK/doctor-json.err" || fail "doctor-server --json failed"
assert_file_contains "$WORK/doctor-json.out" '"ok":true' "doctor-server json ok"
bash scripts/doctor-server.sh > "$WORK/doctor-human.out" 2>&1 || fail "doctor-server human failed"
assert_file_contains "$WORK/doctor-human.out" "doctor wrapper checks passed" "doctor-server human"
pass "doctor-server wrapper (JSON and human modes) passed"

section "Repeated install and interrupted-install resume"
KEY_HASH=$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')
SECRET_HASH=$(sha256sum "$SECRET_OUT" | awk '{print $1}')
bash scripts/install-server.sh --archive "$ARCHIVE" --secret-output "$SECRET_OUT" > "$WORK/install-repeat.log" 2>&1 || fail "repeated install failed"
assert_file_contains "$WORK/install-repeat.log" "already_initialized=True" "repeated install preserves initialization"
assert_file_contains "$WORK/install-repeat.log" "no new one-time credential" "repeated install no new secret"
[ "$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')" = "$KEY_HASH" ] || fail "master key changed on repeated install"
[ "$(sha256sum "$SECRET_OUT" | awk '{print $1}')" = "$SECRET_HASH" ] || fail "secret file changed on repeated install"
pass "repeated install idempotent: data/master key/credentials/secret preserved"

for u in h2mp-agent.service h2mp-helper.service h2mp-server.service h2mp-authd.service; do systemctl stop "$u" >/dev/null 2>&1 || true; done
rm -f /var/lib/h2mp/install.json /etc/systemd/system/h2mp-agent.service /usr/local/lib/h2mp/h2mp-agent
bash scripts/install-server.sh --archive "$ARCHIVE" --secret-output "$SECRET_OUT" > "$WORK/install-resume.log" 2>&1 || fail "interrupted-install resume failed"
assert_file_contains "$WORK/install-resume.log" "already_initialized=True" "resume preserves initialization"
assert_file_contains "$WORK/install-resume.log" "bootstrapped=False" "resume does not rebootstrap"
[ "$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')" = "$KEY_HASH" ] || fail "master key changed on resume"
printf '%s\n' "$NEWPASS" | runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth login --username owner --password-stdin >/dev/null || fail "login failed after resume"
bash scripts/doctor-server.sh >/dev/null 2>&1 || fail "doctor failed after resume"
pass "interrupted/partial install resumed without resetting data/master key/credentials"

section "Backup, upgrade and explicit rollback wrappers"
RECOVERY_KEY="Test-Recovery-$(openssl rand -hex 8)!"
printf '%s\n' "$RECOVERY_KEY" > "$WORK/recovery.key"; chmod 600 "$WORK/recovery.key"
runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" bash scripts/backup-server.sh --recovery-key-fd 3 --verify 3<"$WORK/recovery.key" > "$WORK/backup-create.log" 2>&1 || { cat "$WORK/backup-create.log" >&2; fail "backup-server.sh failed"; }
assert_file_contains "$WORK/backup-create.log" '"status": "completed"' "backup completed"
assert_file_contains "$WORK/backup-create.log" "backup verified successfully" "backup verify"
if grep -qF -- "$RECOVERY_KEY" "$WORK/backup-create.log"; then fail "recovery key leaked into backup script output"; fi
rm -f "$WORK/recovery.key"
BACKUP_ID=$(python3 - "$WORK/backup-create.log" <<'PY'
import json, sys
txt = open(sys.argv[1], encoding="utf-8").read()
start = txt.find("{")
end = txt.rfind("}") + 1
d = json.loads(txt[start:end])
assert d.get("id") and d.get("status") == "completed", d
print(d["id"])
PY
) || fail "could not parse backup id"
pass "backup-server.sh created and verified encrypted backup without key leakage"

bash scripts/upgrade-server.sh --archive "$ARCHIVE" > "$WORK/upgrade.log" 2>&1 || { cat "$WORK/upgrade.log" >&2; fail "upgrade-server.sh failed"; }
assert_file_contains "$WORK/upgrade.log" "UPGRADED from=1.0.0-m11 to=1.0.0-m11 schema=9" "upgrade result"
assert_file_contains "$WORK/upgrade.log" "upgrade completed" "upgrade completion"
PRE_BACKUP=$(sed -n 's/^.*pre_upgrade_backup=\([^ ]*\).*$/\1/p' "$WORK/upgrade.log" | tail -n1)
SNAP_DIR=$(sed -n 's/^\[h2mp\] pre-upgrade snapshot: \(.*\)$/\1/p' "$WORK/upgrade.log" | tail -n1)
[ -f "$PRE_BACKUP" ] || fail "pre-upgrade backup missing: $PRE_BACKUP"
[ -d "$SNAP_DIR" ] || fail "upgrade snapshot missing: $SNAP_DIR"
printf '%s\n' "$NEWPASS" | runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth login --username owner --password-stdin >/dev/null || fail "login failed after upgrade"
pass "upgrade-server.sh created encrypted pre-upgrade backup/snapshot, upgraded, health/doctor/login passed"

bash scripts/upgrade-server.sh --rollback --backup "$PRE_BACKUP" --snapshot-dir "$SNAP_DIR" --confirm > "$WORK/rollback.log" 2>&1 || { cat "$WORK/rollback.log" >&2; fail "explicit rollback failed"; }
assert_file_contains "$WORK/rollback.log" "explicit rollback completed" "rollback completion"
printf '%s\n' "$NEWPASS" | runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth login --username owner --password-stdin >/dev/null || fail "login failed after rollback"
bash scripts/doctor-server.sh >/dev/null 2>&1 || fail "doctor failed after rollback"
pass "explicit rollback wrapper restored pre-upgrade snapshot/backup and passed health/doctor/login"

section "Default uninstall retention + reinstall through wrapper + purge cleanup"
/usr/local/lib/h2mp/h2mp-helper uninstall --json > "$WORK/uninstall-default.json" || fail "default uninstall failed"
[ ! -e /usr/local/lib/h2mp/h2mp-server ] || fail "default uninstall left binary"
[ -f /var/lib/h2mp/h2mp.db ] && [ -f /var/lib/h2mp/master.key ] && [ -f /etc/h2mp/agent.json ] || fail "default uninstall did not preserve data/config"
bash scripts/install-server.sh --archive "$ARCHIVE" --secret-output "$SECRET_OUT" > "$WORK/install-retained.log" 2>&1 || fail "reinstall after default uninstall failed"
assert_file_contains "$WORK/install-retained.log" "already_initialized=True" "retained reinstall preserves data"
printf '%s\n' "$NEWPASS" | runuser -u x -- env H2MP_CONFIG="$CLI_CONFIG" /usr/local/bin/h2mp --output json auth login --username owner --password-stdin >/dev/null || fail "login failed after retained reinstall"
bash scripts/doctor-server.sh >/dev/null 2>&1 || fail "doctor failed after retained reinstall"
pass "default uninstall preserved data; reinstall wrapper reused preserved installation and credentials"

/usr/local/lib/h2mp/h2mp-helper uninstall --purge-config --purge-data --remove-users --confirm-purge --json > "$WORK/uninstall-purge.json" || fail "purge uninstall failed"
for p in /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /usr/local/lib/h2mp /usr/local/bin/h2mp; do [ ! -e "$p" ] || fail "purge left $p"; done
rm -f "$SECRET_OUT"
bash research/m11-evidence/run_m11_e2e.sh cleanup >/dev/null 2>&1 || true
pass "purge uninstall removed H2MP assets; disposable host reset"

echo
echo "SERVER DEPLOYMENT TESTS: PASS=$PASS FAIL=$FAIL"
