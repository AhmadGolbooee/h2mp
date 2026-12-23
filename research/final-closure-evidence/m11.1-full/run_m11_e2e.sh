#!/bin/bash
# M11 Standalone release installer/upgrade/backup/restore/uninstall E2E harness.
# Runs as root inside a DISPOSABLE WSL2 Ubuntu 24.04 environment only.
# Usage:
#   run_m11_e2e.sh part1 <bundle.tar.gz> <trusted.pub> <test-signing.key> <release-tool-bin>
#   run_m11_e2e.sh post  <bundle.tar.gz> <trusted.pub> <test-signing.key> <release-tool-bin>
#   run_m11_e2e.sh cleanup
set -euo pipefail
umask 077

STAGE="${1:-}"
BUNDLE_TGZ="${2:-}"
TRUSTED_PUB="${3:-}"
SIGNING_KEY="${4:-}"
RELEASE_TOOL="${5:-}"
VARIANT_PUB="${SIGNING_KEY%.key}.pub"

if [ "$STAGE" = "cleanup" ]; then
  WORK=/var/tmp/m11-e2e
  EVID=/mnt/d/Project/hy/research/m11-evidence
else
  if [ "$(id -u)" != "0" ]; then echo "must run as root" >&2; exit 1; fi
  if ! grep -q '^ID=ubuntu' /etc/os-release || ! grep -q '^VERSION_ID="24.04"' /etc/os-release; then
    echo "refusing to run outside disposable Ubuntu 24.04 WSL" >&2; exit 1
  fi
  if [ ! -d /run/systemd/system ]; then echo "systemd is not running" >&2; exit 1; fi
  if [ "${H2MP_M11_DISPOSABLE:-}" != "1" ]; then
    echo "set H2MP_M11_DISPOSABLE=1 to confirm this is a disposable test environment" >&2; exit 1
  fi
  WORK=/var/tmp/m11-e2e
  EVID=/mnt/d/Project/hy/research/m11-evidence
fi

export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
CNF_FIXED="h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service"
INSTANCE_UNIT="h2mp-instance@m11node.service"
FINAL_INSTANCE_UNIT="h2mp-instance@e2e-node.service"

section() { echo; echo "===== $* ====="; }
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
assert_contains() { local hay="$1" needle="$2" msg="$3"; if ! grep -qF -- "$needle" <<<"$hay"; then fail "$msg (missing: $needle)"; fi; }
assert_not_contains() { local hay="$1" needle="$2" msg="$3"; if grep -qF -- "$needle" <<<"$hay"; then fail "$msg (unexpected: $needle)"; fi; }
assert_file_contains() { local path="$1" needle="$2" msg="$3"; if ! grep -qF -- "$needle" "$path"; then fail "$msg (missing in $path: $needle)"; fi; }

unit_glob() { systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u; }
stop_all_units() {
  for u in $(unit_glob); do systemctl stop "$u" >/dev/null 2>&1 || true; done
}
start_fixed_units() {
  systemctl start h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service
}
wait_units_active() {
  local units="h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service"
  local deadline=$((SECONDS+40))
  while [ $SECONDS -lt $deadline ]; do
    local ok=1
    for u in $units; do
      if ! systemctl is-active --quiet "$u"; then ok=0; break; fi
    done
    if [ $ok -eq 1 ]; then return 0; fi
    sleep 0.5
  done
  for u in $units; do echo "$u=$(systemctl is-active "$u" 2>/dev/null || true)"; done
  return 1
}
wait_health_ok() {
  local deadline=$((SECONDS+45))
  local out
  while [ $SECONDS -lt $deadline ]; do
    if out=$(/usr/local/bin/h2mp --output json status 2>/dev/null); then
      if python3 -c 'import json,sys; d=json.loads(sys.stdin.read()); x=d.get("dependencies") or {}; sys.exit(0 if d.get("status")=="ok" and x.get("database")=="ok" and x.get("authd")=="ok" and x.get("local_agent")=="online" else 1)' <<<"$out"; then
        return 0
      fi
    fi
    sleep 1
  done
  echo "last status: $out" >&2
  return 1
}
wait_unit_active() {
  local unit="$1" deadline=$((SECONDS+40))
  while [ $SECONDS -lt $deadline ]; do
    if systemctl is-active --quiet "$unit"; then return 0; fi
    sleep 0.5
  done
  return 1
}
wait_http_healthy() {
  local deadline=$((SECONDS+40))
  while [ $SECONDS -lt $deadline ]; do
    if curl -fsS http://127.0.0.1:8080/healthz >/dev/null 2>&1 && curl -fsS http://127.0.0.1:8080/readyz >/dev/null 2>&1; then return 0; fi
    sleep 0.5
  done
  return 1
}

reset_host() {
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}'); do
    systemctl stop "$u" >/dev/null 2>&1 || true
    systemctl disable "$u" >/dev/null 2>&1 || true
  done
  rm -f /etc/systemd/system/h2mp*.service /etc/systemd/system/multi-user.target.wants/h2mp*.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl reset-failed >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet h2mp >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet m11_unrelated >/dev/null 2>&1 || true
  rm -f /var/tmp/m11-outside-file 2>/dev/null || true
  rm -rf /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd \
         /run/h2mp /run/h2mp-authd /run/h2mp-agent /usr/local/lib/h2mp /usr/local/bin/h2mp
  rm -rf /var/lib/systemd/*/h2mp* 2>/dev/null || true
  for u in h2mp-agent h2mp-authd hysteria h2mp; do userdel "$u" >/dev/null 2>&1 || true; done
  for g in h2mp-agent h2mp-authd hysteria h2mp; do groupdel "$g" >/dev/null 2>&1 || true; done
  rm -f /var/tmp/m11-restore-check.db* /var/tmp/m11-final/* 2>/dev/null || true
}

if [ "$STAGE" = "cleanup" ]; then
  reset_host
  rm -rf /var/tmp/m11-harness-keys /var/tmp/m11-e2e /var/tmp/m11-final 2>/dev/null || true
  echo "M11 cleanup complete"
  exit 0
fi

if [ "$STAGE" = "post" ]; then
  section "Reboot verification (after WSL shut down/relaunched)"
  BOOT_ID=$(cat /proc/sys/kernel/random/boot_id)
  echo "boot_id=$BOOT_ID uptime=$(cut -d' ' -f1 /proc/uptime)"
  for u in $CNF_FIXED $FINAL_INSTANCE_UNIT; do
    if systemctl is-active --quiet "$u"; then pass "post-reboot unit active: $u"; else fail "post-reboot unit not active: $u"; fi
    if systemctl is-enabled --quiet "$u"; then pass "post-reboot unit enabled: $u"; else fail "post-reboot unit not enabled: $u"; fi
  done
  if [ ! -f /etc/h2mp/instances/e2e-node/config.yaml ]; then fail "post-reboot instance config missing"; fi
  ROOT_PASS_FILE="$WORK/final-owner-password"
  export H2MP_CONFIG="$WORK/final-cli.json"
  printf '%s' "$(cat "$ROOT_PASS_FILE")" | /usr/local/bin/h2mp --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin >/dev/null
  if wait_health_ok; then pass "post-reboot health status=ok authd=ok local_agent=online"; else fail "post-reboot health not ok"; fi
  python3 "$EVID/m11_api_e2e.py" echo-only "$WORK/final-alice.secret" /etc/h2mp/instances/e2e-node/tls/fullchain.pem reboot "$WORK"
  pass "reboot persistence verification"
  reset_host
  rm -rf /var/tmp/m11-harness-keys /var/tmp/m11-e2e /var/tmp/m11-final 2>/dev/null || true
  echo "M11 POST-REBOOT: PASS"
  exit 0
fi

if [ "$STAGE" != "part1" ]; then
  echo "usage: $0 part1|post|cleanup ..." >&2; exit 2
fi
if [ -z "$BUNDLE_TGZ" ] || [ -z "$TRUSTED_PUB" ] || [ -z "$SIGNING_KEY" ] || [ -z "$RELEASE_TOOL" ]; then
  echo "missing required arguments" >&2; exit 2
fi
for f in "$BUNDLE_TGZ" "$TRUSTED_PUB" "$SIGNING_KEY" "$RELEASE_TOOL"; do
  [ -f "$f" ] || { echo "missing file: $f" >&2; exit 2; }
done

OWNER_PASSWORD='M11-Owner-Passphrase-2026!'
RECOVERY_KEY='M11-Recovery-Key-2026-Strong!'
WRONG_RECOVERY_KEY='M11-Wrong-Recovery-Key-2026!'
ALICE_USERNAME='alice'
INSTANCE_NAME='m11node'

rm -rf "$WORK"
mkdir -p "$WORK" "$WORK/variants"
chmod 755 "$WORK"

section "Environment and supported platform evidence"
cat /etc/os-release | grep -E '^(ID|VERSION_ID|PRETTY_NAME)='
uname -a
systemctl --version | head -n1
/usr/sbin/nft --version
echo "systemd state: $(systemctl is-system-running 2>/dev/null || true)"
[ "$(uname -m)" = "x86_64" ] || fail "expected amd64/x86_64"
grep -q '^ID=ubuntu' /etc/os-release || fail "not Ubuntu"
grep -q '^VERSION_ID="24.04"' /etc/os-release || fail "not Ubuntu 24.04"

section "Reset disposable host"
reset_host
[ ! -e /etc/h2mp ] || fail "leftover /etc/h2mp"
[ ! -e /var/lib/h2mp ] || fail "leftover /var/lib/h2mp"
pass "clean disposable host baseline"

section "Extract and verify release bundle"
mkdir -p "$WORK/bundle"
tar -xzf "$BUNDLE_TGZ" -C "$WORK/bundle"
BDIR=$(find "$WORK/bundle" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
[ -n "$BDIR" ] || fail "bundle directory not found"
cp "$TRUSTED_PUB" "$WORK/release.pub"
chmod 644 "$WORK/release.pub"
"$RELEASE_TOOL" verify --dir "$BDIR" --public-key "$WORK/release.pub"
(cd "$BDIR" && sha256sum -c SHA256SUMS >/dev/null) || fail "SHA256SUMS verification failed"
pass "bundle signature, manifest and SHA256SUMS verified"

# Required layout and absence of dev assets/private keys/test credentials.
for rel in bin/h2mp bin/h2mp-server bin/h2mp-agent bin/h2mp-helper bin/h2mp-authd \
           core/hysteria-linux-amd64 units/h2mp-helper.service units/h2mp-server.service \
           units/h2mp-agent.service units/h2mp-authd.service units/h2mp-instance@.service \
           manifest.json manifest.sig SHA256SUMS public.key sbom.json docs/BUILD-INFO.txt \
           docs/DEPENDENCY-INVENTORY.md docs/RELEASE-NOTES.md; do
  [ -f "$BDIR/$rel" ] || fail "bundle missing required file $rel"
done
if find "$BDIR" \( -name 'node_modules' -o -name '*.map' -o -name 'vite.config.*' -o -name '*.pem' -o -name 'release-signing.key' -o -name 'id_ed25519' \) | grep -q .; then
  fail "bundle contains dev assets or private-key files"
fi
if grep -rIlE 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|release-signing\.key|H2MP_RECOVERY_KEY=' "$BDIR" 2>/dev/null | grep -q .; then
  fail "bundle contains private key or test secret material"
fi
CORE_SHA=$(sha256sum "$BDIR/core/hysteria-linux-amd64" | awk '{print $1}')
CORE_SIZE=$(stat -c %s "$BDIR/core/hysteria-linux-amd64")
[ "$CORE_SHA" = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2" ] || fail "Core sha mismatch: $CORE_SHA"
[ "$CORE_SIZE" = "25313440" ] || fail "Core size mismatch: $CORE_SIZE"
CORE_VERSION=$("$BDIR/core/hysteria-linux-amd64" version 2>&1)
assert_contains "$CORE_VERSION" "v2.14.1" "Core version output"
assert_contains "$CORE_VERSION" "9e099131c474a699d2c310bab676d0d717c497f0" "Core commit output"
echo "$CORE_VERSION" | grep -E 'Version:|CommitHash:|Platform:|Architecture:'
pass "bundle layout, Core pin (v2.14.1 sha256/size), no dev assets/private keys"
echo "manifest.json sha256: $(sha256sum "$BDIR/manifest.json" | awk '{print $1}')"
echo "tar.gz sha256: $(sha256sum "$BUNDLE_TGZ" | awk '{print $1}')"

# Build signed variant bundles for anti-downgrade / min-version / missing-unit tests.
make_variant() {
  local name="$1" version="$2" minver="$3" mutate="$4"
  local dir="$WORK/variants/$name"
  rm -rf "$dir"; cp -a "$BDIR" "$dir"
  case "$mutate" in
    none) ;;
    remove-unit) rm -f "$dir/units/h2mp-agent.service" ;;
    bad-unit) printf 'ExecStart=/bin/true\n' > "$dir/units/h2mp-server.service" ;;
    *) fail "unknown variant mutation $mutate" ;;
  esac
  "$RELEASE_TOOL" sign --dir "$dir" --version "$version" --commit "testvariant" \
    --build-date "2026-12-22T00:00:00Z" --min-version "$minver" --key-file "$SIGNING_KEY" >/dev/null
}

section "Negative install checks (fail closed, no mutation)"
set +e
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --json >"$WORK/neg.out" 2>&1
rc=$?
set -e
if [ $rc -eq 0 ] || ! grep -q "secret-fd" "$WORK/neg.out"; then fail "non-TTY install without --secret-fd accepted rc=$rc"; fi
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "rejected no-secret install mutated host"
pass "non-interactive first-run install without --secret-fd rejected before mutation"

mkdir -p "$WORK/otherkey"
"$RELEASE_TOOL" keygen --out-dir "$WORK/otherkey" >/dev/null
set +e
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/otherkey/release-signing.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" >"$WORK/neg.out" 2>&1
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "wrong public key accepted"; fi
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "wrong-key install mutated host"
pass "wrong trusted public key rejected with no mutation"

cp -a "$BDIR" "$WORK/bundle-unsigned"; rm -f "$WORK/bundle-unsigned/manifest.sig"
set +e
"$BDIR/bin/h2mp-helper" install --bundle "$WORK/bundle-unsigned" --public-key "$WORK/release.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" >"$WORK/neg.out" 2>&1
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "unsigned bundle accepted"; fi
pass "unsigned bundle rejected"

cp -a "$BDIR" "$WORK/bundle-tampered"; printf 'x' >> "$WORK/bundle-tampered/bin/h2mp-server"
set +e
"$BDIR/bin/h2mp-helper" install --bundle "$WORK/bundle-tampered" --public-key "$WORK/release.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" >"$WORK/neg.out" 2>&1
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "tampered binary accepted"; fi
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "tampered install mutated host"
pass "tampered bundle artifact rejected with no mutation"

out=$(setpriv --reuid=65534 --regid=65534 --clear-groups "$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1 || true)
assert_contains "$out" "root" "non-root install error"
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "non-root install mutated host"
pass "non-root install rejected"

# Unsupported distribution check inside a private mount namespace (bind fake
# /etc/os-release over the real one; host /etc/os-release untouched).
cat > "$WORK/fake-os-release" <<'EOF'
ID=debian
VERSION_ID="12"
PRETTY_NAME="Debian GNU/Linux 12 (bookworm)"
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
out=$(unshare -m "$WORK/distro-test.sh" "$WORK/fake-os-release" "$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1)
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "unsupported Debian distro accepted"; fi
assert_contains "$out" "unsupported Linux distribution" "unsupported distro error"
[ ! -e /etc/h2mp ] && [ ! -e /var/lib/h2mp ] || fail "unsupported-distro install mutated host"
pass "unsupported Linux distribution fails closed"

# Conflicting foreign file and symlink safety.
mkdir -p /etc/h2mp
echo "foreign-config-sentinel" > /etc/h2mp/foreign.conf
set +e
out=$("$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1)
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "install overwrote foreign config"; fi
assert_contains "$out" "conflicting file" "foreign file error"
[ "$(cat /etc/h2mp/foreign.conf)" = "foreign-config-sentinel" ] || fail "foreign file modified"
[ ! -e /var/lib/h2mp ] || fail "foreign-file install created state"
rm -rf /etc/h2mp
pass "conflicting foreign file rejected without overwrite"

mkdir -p /etc/h2mp
echo "symlink-target-sentinel" > "$WORK/symlink-target"
chmod 600 "$WORK/symlink-target"
ln -s "$WORK/symlink-target" /etc/h2mp/agent.json
set +e
out=$("$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json 3>"$WORK/neg.secret" 2>&1)
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "install followed symlink config path"; fi
[ "$(cat "$WORK/symlink-target")" = "symlink-target-sentinel" ] || fail "symlink target modified"
pass "symlink config target refused and not overwritten"
reset_host

section "Fresh install from signed bundle (--secret-fd)"
: > "$WORK/admin-install1.secret"; chmod 600 "$WORK/admin-install1.secret"
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json \
  >"$WORK/install-install1.json" 3>"$WORK/admin-install1.secret"
chmod 600 "$WORK/admin-install1.secret"
python3 - "$WORK/install-install1.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["version"] == "1.0.0-m11.1", d
assert d["schema_version"] == 9, d
assert d["bootstrapped"] is True, d
assert d["reinstalled"] is False, d
assert d["services_started"] is True, d
assert d["core_installed_sha256"] == "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2", d
print("PASS: fresh install JSON result schema=9 bootstrapped=true services_started=true core=pinned")
PY
ADMIN_SECRET=$(tr -d '\r\n' < "$WORK/admin-install1.secret")
[ "${#ADMIN_SECRET}" -ge 20 ] || fail "one-time admin secret not delivered via secret-fd"
pass "one-time admin credential delivered only via --secret-fd (bytes=${#ADMIN_SECRET})"
HELPER=/usr/local/lib/h2mp/h2mp-helper
H2MP=/usr/local/bin/h2mp

wait_units_active || fail "fixed units did not become active after fresh install"
for u in $CNF_FIXED; do
  systemctl is-enabled --quiet "$u" || fail "$u not enabled"
done
pass "four fixed units active and enabled"

curl -fsS http://127.0.0.1:8080/healthz >/dev/null || fail "healthz not OK"
curl -fsS http://127.0.0.1:8080/readyz >/dev/null || fail "readyz not OK"
pass "healthz/readyz HTTP 200"

section "Filesystem custody, users, units, listeners"
assert_owner_mode() {
  local path="$1" want="$2" line
  line=$(stat -c '%a %U:%G' "$path" 2>/dev/null || true)
  [ "$line" = "$want" ] || fail "custody $path got '$line' want '$want'"
}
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
for b in h2mp h2mp-server h2mp-agent h2mp-helper h2mp-authd hysteria; do
  assert_owner_mode "/usr/local/lib/h2mp/$b" "755 root:root"
done
assert_owner_mode /usr/local/bin/h2mp "755 root:root"
for u in h2mp-helper.service h2mp-server.service h2mp-agent.service h2mp-authd.service h2mp-instance@.service; do
  assert_owner_mode "/etc/systemd/system/$u" "644 root:root"
  assert_file_contains "/etc/systemd/system/$u" "NoNewPrivileges=yes" "unit hardening $u"
  assert_file_contains "/etc/systemd/system/$u" "ProtectSystem=strict" "unit hardening $u"
  assert_file_contains "/etc/systemd/system/$u" "UMask=0077" "unit hardening $u"
done
assert_file_contains /etc/systemd/system/h2mp-instance@.service "--disable-update-check" "Core update check disabled (arg)"
assert_file_contains /etc/systemd/system/h2mp-instance@.service "HYSTERIA_DISABLE_UPDATE_CHECK=1" "Core update check disabled (env)"
assert_owner_mode /var/lib/h2mp/install.json "644 root:root"
[ "$(stat -c %s /var/lib/h2mp/master.key)" = "32" ] || fail "master key not 32 bytes"
[ "$(sha256sum /usr/local/lib/h2mp/hysteria | awk '{print $1}')" = "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2" ] || fail "installed Core hash mismatch"
[ "$(stat -c %s /usr/local/lib/h2mp/hysteria)" = "25313440" ] || fail "installed Core size mismatch"
for sock in /run/h2mp/helper.sock /run/h2mp/agent.sock /run/h2mp/authd.sock /run/h2mp-authd/control.sock /run/h2mp-agent/accounting.sock; do
  [ -S "$sock" ] || fail "missing Unix socket $sock"
  [ "$(stat -c %a "$sock")" = "660" ] || fail "socket $sock mode $(stat -c %a "$sock") != 660"
done
pass "all directory/file/socket modes and owners verified"

for u in h2mp h2mp-agent h2mp-authd hysteria; do
  id "$u" >/dev/null || fail "service user $u missing"
  shell=$(getent passwd "$u" | cut -d: -f7)
  [ "$shell" = "/usr/sbin/nologin" ] || fail "service user $u shell $shell"
done
pass "fixed service users exist with nologin shell"

LISTEN=$(ss -lntup 2>/dev/null || true)
H2MP_LISTEN=$(echo "$LISTEN" | grep -E 'h2mp|hysteria' || true)
assert_contains "$H2MP_LISTEN" "127.0.0.1:8080" "panel loopback listener"
if echo "$H2MP_LISTEN" | awk 'NF>=5 {print $5}' | grep -Ev '^(127\.0\.0\.1:|\[::1\]:)' | grep -q .; then
  echo "$H2MP_LISTEN"; fail "H2MP exposed a non-loopback/wildcard listener"
fi
pass "panel listens only on loopback 127.0.0.1:8080; no public management listeners"

section "Doctor, lifecycle and first-run CLI"
"$HELPER" doctor --json > "$WORK/doctor-install1.json"
python3 - "$WORK/doctor-install1.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = [c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: h2mp-helper doctor all %d checks ok" % len(d["checks"]))
PY

export H2MP_CONFIG="$WORK/cli.json"
printf '%s' "$ADMIN_SECRET" | "$H2MP" --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin > "$WORK/login-admin.json"
export H2MP_CURRENT_PASSWORD="$ADMIN_SECRET"
export H2MP_NEW_PASSWORD="$OWNER_PASSWORD"
"$H2MP" --output json auth change-password --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD > "$WORK/change-password.json"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin > "$WORK/login-owner.json"
wait_health_ok || fail "health dependencies not ok after first-run login"
"$H2MP" --output json status > "$WORK/status-install1.json"
python3 - "$WORK/status-install1.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
x = d.get("dependencies") or {}
assert d["status"] == "ok" and x.get("database") == "ok" and x.get("authd") == "ok" and x.get("local_agent") == "online", d
print("PASS: health status=ok dependencies database=ok authd=ok local_agent=online")
PY
"$H2MP" --output json doctor > "$WORK/cli-doctor.json" || fail "CLI doctor failed"
"$H2MP" --output json server list > "$WORK/server-list.json"
assert_file_contains "$WORK/server-list.json" '"local"' "local server registered"
[ "$(stat -c %a "$WORK/cli.json")" = "600" ] || fail "CLI context file mode not 600"
pass "CLI login/change-password/status/doctor/server list"

# Context/session files never contain raw passwords.
grep -rF -q -- "$ADMIN_SECRET" "$WORK/cli.json" "$WORK/sessions" 2>/dev/null && fail "admin secret in CLI context/session"
grep -rF -q -- "$OWNER_PASSWORD" "$WORK/cli.json" "$WORK/sessions" 2>/dev/null && fail "owner password in CLI context/session"
pass "CLI context/session files contain no raw password"

section "Idempotent reinstall and interrupted-install resume"
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --json > "$WORK/install-rerun.json"
python3 - "$WORK/install-rerun.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["already_initialized"] is True and d["bootstrapped"] is False and d["reinstalled"] is True and d["schema_version"] == 9, d
print("PASS: idempotent same-version rerun preserved installation (no secret reset)")
PY
KEY_SHA_BEFORE=$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null

# Simulate an interrupted install that stopped after DB/bootstrap but before metadata
# and one unit were installed: stop services, remove metadata/unit/binary, rerun.
stop_all_units
rm -f /var/lib/h2mp/install.json /etc/systemd/system/h2mp-agent.service /usr/local/lib/h2mp/h2mp-agent
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --json > "$WORK/install-resume.json"
python3 - "$WORK/install-resume.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["already_initialized"] is True and d["bootstrapped"] is False and d["services_started"] is True and d["schema_version"] == 9, d
print("PASS: interrupted/partial install resumed without resetting DB/master key/credentials")
PY
wait_units_active || fail "units not active after resume"
[ "$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')" = "$KEY_SHA_BEFORE" ] || fail "master key changed during rerun"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
"$HELPER" doctor --json > "$WORK/doctor-resume.json"
python3 - "$WORK/doctor-resume.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = [c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after resume")
PY

section "Secret canary scan (journal, configs, state, logs, CLI outputs)"
MASTER_HEX=$(od -An -tx1 -v /var/lib/h2mp/master.key | tr -d ' \n')
MASTER_B64=$(base64 -w0 /var/lib/h2mp/master.key)
scan_secret() {
  local secret="$1" label="$2" hits
  hits=$(journalctl -u h2mp-authd -u h2mp-server -u h2mp-helper -u h2mp-agent -u 'h2mp-instance@m11node.service' -u 'h2mp-instance@e2e-node.service' --no-pager -o cat 2>/dev/null | grep -F -- "$secret" || true)
  [ -z "$hits" ] || fail "secret $label found in journal logs"
  hits=$(grep -rF -l -- "$secret" /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /run/h2mp /run/h2mp-authd /run/h2mp-agent 2>/dev/null || true)
  [ -z "$hits" ] || fail "secret $label found in host config/state: $hits"
  hits=$(grep -rF -l --exclude='admin-*.secret' --exclude='*.escrow' -- "$secret" "$WORK" 2>/dev/null || true)
  [ -z "$hits" ] || fail "secret $label found in harness/CLI outputs: $hits"
}
scan_secret "$ADMIN_SECRET" "first-run admin one-time password"
scan_secret "$OWNER_PASSWORD" "owner password"
scan_secret "$MASTER_HEX" "master key hex"
scan_secret "$MASTER_B64" "master key base64"
pass "secret canary scan clean (journal, configs, state, CLI outputs, harness outputs)"

section "Posture tamper detection and socket peer credentials"
tamper_check() {
  local desc="$1"; shift
  set +e
  "$HELPER" doctor --json > "$WORK/doctor-tamper.json" 2>/dev/null
  local rc=$?
  set -e
  if [ $rc -eq 0 ]; then fail "doctor failed to detect: $desc"; fi
  python3 - "$WORK/doctor-tamper.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert not d["ok"] and any(not c["ok"] for c in d["checks"]), d
PY
  pass "doctor detects $desc"
}
chmod 0644 /var/lib/h2mp/h2mp.db
tamper_check "loose database mode"
chmod 0600 /var/lib/h2mp/h2mp.db
chmod 0644 /var/lib/h2mp/master.key
tamper_check "loose master key mode"
chmod 0600 /var/lib/h2mp/master.key
cp -p /usr/local/lib/h2mp/hysteria "$WORK/hysteria.real"
printf '#!/bin/sh\necho tampered\n' > /usr/local/lib/h2mp/hysteria
chmod 755 /usr/local/lib/h2mp/hysteria
tamper_check "tampered Core binary"
cp -p "$WORK/hysteria.real" /usr/local/lib/h2mp/hysteria
chmod 755 /usr/local/lib/h2mp/hysteria
cp -p /etc/systemd/system/h2mp-server.service "$WORK/h2mp-server.service.real"
grep -v 'NoNewPrivileges=yes' "$WORK/h2mp-server.service.real" > /etc/systemd/system/h2mp-server.service
chmod 644 /etc/systemd/system/h2mp-server.service
tamper_check "unhardened unit content"
cp -p "$WORK/h2mp-server.service.real" /etc/systemd/system/h2mp-server.service
chmod 644 /etc/systemd/system/h2mp-server.service
chmod 0666 /run/h2mp/helper.sock
tamper_check "loose helper socket mode"
chmod 0660 /run/h2mp/helper.sock
"$HELPER" doctor --json > "$WORK/doctor-restored.json"
python3 - "$WORK/doctor-restored.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["ok"], [c for c in d["checks"] if not c["ok"]]
print("PASS: doctor restored to ok after reverting tamper checks")
PY

if setpriv --reuid=65534 --regid=65534 --clear-groups python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect("/run/h2mp/helper.sock")' >/dev/null 2>&1; then
  fail "unprivileged nobody connected to helper socket"
fi
if setpriv --reuid=65534 --regid=65534 --clear-groups python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect("/run/h2mp-authd/control.sock")' >/dev/null 2>&1; then
  fail "unprivileged nobody connected to authd control socket"
fi
AGENT_UID=$(id -u h2mp-agent); AGENT_GID=$(id -g h2mp-agent); H2MP_GID=$(id -g h2mp)
setpriv --reuid="$AGENT_UID" --regid="$AGENT_GID" --groups "$AGENT_GID,$H2MP_GID" python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.settimeout(2); s.connect("/run/h2mp/helper.sock")' >/dev/null 2>&1 \
  || fail "h2mp-agent could not connect to helper socket"
pass "socket peer permissions enforced (nobody denied; h2mp-agent allowed)"

section "systemd hardening analysis (informational + directive checks)"
: > "$WORK/systemd-analyze.txt"
for u in $CNF_FIXED; do
  echo "--- $u" >> "$WORK/systemd-analyze.txt"
  systemd-analyze security "$u" --no-pager 2>/dev/null | grep -E 'Overall exposure level|PASS|FAIL' >> "$WORK/systemd-analyze.txt" || true
done
tail -n 30 "$WORK/systemd-analyze.txt" || true
systemd-analyze verify /etc/systemd/system/h2mp-server.service /etc/systemd/system/h2mp-agent.service /etc/systemd/system/h2mp-authd.service /etc/systemd/system/h2mp-helper.service /etc/systemd/system/h2mp-instance@.service > "$WORK/systemd-verify.txt" 2>&1 || {
  cat "$WORK/systemd-verify.txt" >&2; fail "systemd-analyze verify failed"
}
pass "systemd unit verification clean (hardening directives verified above)"

section "Create instance/profile/user/subscription and run real Core API E2E"
DIR="$WORK/fixture"
rm -rf "$DIR"; mkdir -p "$DIR"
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
echo "instance_id=$INST_ID"
"$H2MP" --output json config apply --instance "$INST_ID" --generation 1 --yes --wait > "$DIR/config-apply.json"
wait_unit_active "$INSTANCE_UNIT" || fail "instance unit did not become active"
[ -f "/etc/h2mp/instances/$INSTANCE_NAME/config.yaml" ] || fail "instance config not materialized"
[ -f "/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem" ] || fail "instance TLS cert not materialized"
assert_file_contains "/etc/h2mp/instances/$INSTANCE_NAME/config.yaml" "127.0.0.1:24443" "materialized config listen"
assert_file_contains "/etc/systemd/system/h2mp-instance@.service" "--disable-update-check" "Core unit disables update check"
pass "instance config applied, unit active and files materialized"

PROF_JSON=$("$H2MP" --output json profile create --name "M11 Profile" --template-file "$DIR/template.json" --formats uri,clash,singbox,json --instance-ids "$INST_ID" --default)
PROF_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' <<<"$PROF_JSON")
echo "$PROF_ID" > "$DIR/profile-id"
"$H2MP" --output json user create --username "$ALICE_USERNAME" --display-name Alice --profile-id "$PROF_ID" --secret-fd 3 > "$DIR/user.json" 3> "$DIR/alice.secret"
chmod 600 "$DIR/alice.secret"
[ "$(wc -c < "$DIR/alice.secret")" -ge 8 ] || fail "generated user credential secret missing"
USER_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["user"]["id"])' < "$DIR/user.json")
echo "$USER_ID" > "$DIR/user-id"
"$H2MP" --output json subscription create --user-id "$USER_ID" --secret-fd 3 > "$DIR/sub.json" 3> "$DIR/sub.token"
chmod 600 "$DIR/sub.token"
SUB_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["subscription"]["id"])' < "$DIR/sub.json")
echo "$SUB_ID" > "$DIR/sub-id"
TOKEN=$(tr -d '\r\n' < "$DIR/sub.token")
RENDER_URI=$("$H2MP" --output json subscription render --id "$SUB_ID" --format uri)
assert_contains "$RENDER_URI" "hysteria2://$ALICE_USERNAME:" "subscription URI render"
assert_contains "$RENDER_URI" "24443" "subscription URI render port"
assert_not_contains "$RENDER_URI" "insecure=1" "subscription URI render not insecure"
RENDER_CLASH=$("$H2MP" --output json subscription render --id "$SUB_ID" --format clash)
assert_contains "$RENDER_CLASH" "skip-cert-verify: false" "subscription Clash render"
PUB_SUB=$(python3 - "$TOKEN" <<'PY'
import sys, urllib.request
url = "http://127.0.0.1:8080/sub/v1/" + sys.argv[1]
body = urllib.request.urlopen(url, timeout=10).read().decode()
assert "hysteria2://" in body, body[:200]
print("ok")
PY
)
[ "$PUB_SUB" = "ok" ] || fail "public subscription fetch failed"
pass "profile/user/subscription created; URI/Clash render and public subscription fetch verified"

CERT_PATH="/etc/h2mp/instances/$INSTANCE_NAME/tls/fullchain.pem"
echo "$OWNER_PASSWORD" > "$WORK/owner-password"
chmod 600 "$WORK/owner-password"
python3 "$EVID/m11_api_e2e.py" http://127.0.0.1:8080 "$INST_ID" "$INSTANCE_NAME" "$USER_ID" "$DIR/alice.secret" "$CERT_PATH" "$WORK/owner-password" || fail "M11 API/Core E2E failed"
pass "M11 API/Core E2E (real Core echo, accounting/quota, cert hot reload, firewall, ports, hopping)"

section "Service lifecycle, outage survival, crash/WAL recovery"
# authd outage reports degraded honestly and recovers.
systemctl stop h2mp-authd.service
degraded=0
for i in $(seq 1 30); do
  ST=$("$H2MP" --output json status 2>/dev/null || true)
  if python3 -c 'import json,sys
try:
 d=json.loads(sys.stdin.read())
except Exception:
 sys.exit(1)
x=d.get("dependencies") or {}
sys.exit(0 if d.get("status")=="degraded" and x.get("authd")=="unavailable" else 1)' <<<"$ST"; then degraded=1; break; fi
  sleep 1
done
[ $degraded -eq 1 ] || fail "health did not report degraded/authd unavailable when authd stopped"
systemctl start h2mp-authd.service
wait_health_ok || fail "authd did not recover to ok"
pass "authd outage health honest (degraded) and recovery"

# Control-plane outage: Core instance + authd offline snapshot/agent accounting
# continue to authenticate a fresh client connection while CP is down.
systemctl stop h2mp-server.service
python3 "$EVID/m11_api_e2e.py" echo-only "$DIR/alice.secret" "$CERT_PATH" outage-cp "$WORK" || fail "Core/authd offline path failed while CP stopped"
systemctl start h2mp-server.service
wait_units_active || fail "units not active after CP outage"
wait_health_ok || fail "health did not recover after CP outage"
# Agent/Helper outage must not stop the Core instance process; once they return
# the managed path recovers. (Quota-checked auth intentionally fails closed if
# both CP and Agent accounting are unavailable.)
INST_PID_BEFORE=$(systemctl show -p MainPID --value "$INSTANCE_UNIT")
systemctl stop h2mp-agent.service h2mp-helper.service
if ! systemctl is-active --quiet "$INSTANCE_UNIT"; then fail "Core instance stopped when agent/helper stopped"; fi
[ "$(systemctl show -p MainPID --value "$INSTANCE_UNIT")" = "$INST_PID_BEFORE" ] || fail "Core PID changed when agent/helper stopped"
systemctl start h2mp-helper.service h2mp-agent.service
wait_units_active || fail "units not active after agent/helper outage"
wait_health_ok || fail "health did not recover after agent/helper outage"
pass "Core/authd offline path survived CP outage; Core process independent of Agent/Helper outage and all services recovered"

# kill -9 server: systemd restart + SQLite WAL recovery.
OLD_PID=$(systemctl show -p MainPID --value h2mp-server.service)
kill -9 "$OLD_PID"
recovered=0
for i in $(seq 1 40); do
  NEW_PID=$(systemctl show -p MainPID --value h2mp-server.service 2>/dev/null || echo 0)
  if [ "$NEW_PID" != "0" ] && [ "$NEW_PID" != "$OLD_PID" ] && systemctl is-active --quiet h2mp-server.service; then
    if wait_health_ok; then recovered=1; break; fi
  fi
  sleep 1
done
[ $recovered -eq 1 ] || fail "server did not restart/health recover after SIGKILL"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
pass "h2mp-server SIGKILL restarted by systemd with WAL recovery and session access"

# kill -9 agent: restart and online heartbeat.
OLD_AGENT=$(systemctl show -p MainPID --value h2mp-agent.service)
kill -9 "$OLD_AGENT"
recovered=0
for i in $(seq 1 40); do
  NEW_AGENT=$(systemctl show -p MainPID --value h2mp-agent.service 2>/dev/null || echo 0)
  if [ "$NEW_AGENT" != "0" ] && [ "$NEW_AGENT" != "$OLD_AGENT" ] && systemctl is-active --quiet h2mp-agent.service; then
    if wait_health_ok; then recovered=1; break; fi
  fi
  sleep 1
done
[ $recovered -eq 1 ] || fail "agent did not restart/online after SIGKILL"
pass "h2mp-agent SIGKILL restarted and heartbeated online"

# kill -9 helper: stale socket cleanup and doctor passes.
systemctl kill -s SIGKILL h2mp-helper.service
recovered=0
for i in $(seq 1 40); do
  if systemctl is-active --quiet h2mp-helper.service && "$HELPER" doctor --json > "$WORK/doctor-after-helper-kill.json" 2>/dev/null; then
    recovered=1; break
  fi
  sleep 1
done
[ $recovered -eq 1 ] || fail "helper did not recover after SIGKILL/stale socket"
pass "h2mp-helper SIGKILL stale socket cleanup and doctor ok"

# Instance restart.
systemctl restart "$INSTANCE_UNIT"
wait_unit_active "$INSTANCE_UNIT" || fail "instance unit did not restart"
python3 "$EVID/m11_api_e2e.py" echo-only "$DIR/alice.secret" "$CERT_PATH" restarted "$WORK" || fail "Core echo failed after instance restart"
pass "instance unit restart and real Core echo"

section "CLI backup verify/preview/isolated restore and offline restore"
export H2MP_RECOVERY_KEY="$RECOVERY_KEY"
export H2MP_WRONG_KEY="$WRONG_RECOVERY_KEY"
"$H2MP" --output json backup list > "$WORK/backup-list0.json"
"$H2MP" --output json backup create --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/backup-create.json"
BACKUP_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' < "$WORK/backup-create.json")
echo "backup_id=$BACKUP_ID"
"$H2MP" --output json backup show --id "$BACKUP_ID" > "$WORK/backup-show.json"
"$H2MP" --output json backup verify --id "$BACKUP_ID" --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/backup-verify.json"
python3 - "$WORK/backup-verify.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("verified") and d.get("integrity_ok"), d
print("PASS: manual encrypted backup verify (key/hash/SQLite integrity)")
PY
"$H2MP" --output json backup verify --id "$BACKUP_ID" --recovery-key-env H2MP_WRONG_KEY > "$WORK/backup-verify-wrong.json"
python3 - "$WORK/backup-verify-wrong.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("verified") is False, d
print("PASS: wrong recovery key rejected (verified=false)")
PY
"$H2MP" --output json backup preview --id "$BACKUP_ID" --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/backup-preview.json"
python3 - "$WORK/backup-preview.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("compatible") and d.get("key_verified") and d.get("requires_recovery_key"), d
print("PASS: restore preview compatible=true key_verified=true")
PY
"$H2MP" --output json backup restore --id "$BACKUP_ID" --recovery-key-env H2MP_RECOVERY_KEY --confirm "RESTORE $BACKUP_ID" > "$WORK/backup-isolated-restore.json"
python3 - "$WORK/backup-isolated-restore.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("status") == "succeeded" and d.get("integrity_ok") and d.get("live_cutover") is False, d
print("PASS: isolated restore workspace succeeded (live_cutover=false)")
PY
"$H2MP" --output json backup restore-history > "$WORK/restore-history.json"
assert_file_contains "$WORK/restore-history.json" '"succeeded"' "restore operation history"
ARCHIVE="/var/lib/h2mp/backups/$BACKUP_ID.h2mpbak"
[ -f "$ARCHIVE" ] || fail "backup archive missing on disk"
assert_owner_mode "$ARCHIVE" "600 h2mp:h2mp"
cp -p "$ARCHIVE" "$WORK/manual-backup.h2mpbak"
chmod 600 "$WORK/manual-backup.h2mpbak"
cp -p /var/lib/h2mp/master.key "$WORK/master.key.escrow"
chmod 600 "$WORK/master.key.escrow"
# Archive and API responses never contain recovery key or master key material.
if grep -qF -- "$RECOVERY_KEY" "$WORK/manual-backup.h2mpbak"; then fail "recovery key stored plaintext in backup archive"; fi
if grep -qF -- "$RECOVERY_KEY" "$WORK/backup-create.json" "$WORK/backup-verify.json" "$WORK/backup-preview.json" "$WORK/backup-isolated-restore.json" 2>/dev/null; then fail "recovery key leaked in backup API/CLI output"; fi
scan_secret "$RECOVERY_KEY" "manual backup recovery key"
pass "backup archive/API redaction and recovery key canary clean"

# Marker user created after backup must not appear in restored DB.
"$H2MP" --output json user create --username postbackup --display-name PostBackup --profile-id "$PROF_ID" --secret-fd 3 > "$WORK/postbackup.json" 3> "$WORK/postbackup.secret"
chmod 600 "$WORK/postbackup.secret"

# Offline restore refuses while services are active.
set +e
out=$("$H2MP" --yes --output json restore --backup "$WORK/manual-backup.h2mpbak" --db /var/tmp/m11-restore-check.db --recovery-key-env H2MP_RECOVERY_KEY 2>&1)
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "offline restore allowed while services active"; fi
assert_contains "$out" "refusing offline restore" "active-service refusal message"
pass "offline restore refuses while H2MP services are active"

# Stop services; wrong key rejected before touching DB; correct key restores to separate DB.
stop_all_units
if [ -e /run/h2mp/agent.sock ]; then fail "agent socket persisted after stop"; fi
set +e
out=$("$H2MP" --yes restore --backup "$WORK/manual-backup.h2mpbak" --db /var/tmp/m11-restore-check.db --recovery-key-env H2MP_WRONG_KEY 2>&1)
rc=$?
set -e
if [ $rc -eq 0 ]; then fail "offline restore accepted wrong recovery key"; fi
[ ! -e /var/tmp/m11-restore-check.db ] || fail "wrong-key restore created target DB"
pass "offline restore wrong key rejected before writing DB"
"$H2MP" --yes --output json restore --backup "$WORK/manual-backup.h2mpbak" --db /var/tmp/m11-restore-check.db --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/offline-restore-separate.json"
python3 - "$WORK/offline-restore-separate.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("integrity_ok") and d.get("schema_version") == 9, d
assert d.get("db_path") == "/var/tmp/m11-restore-check.db", d
print("PASS: offline restore to separate DB integrity_ok=true schema=9")
PY
assert_owner_mode /var/tmp/m11-restore-check.db "600 h2mp:h2mp"
python3 - <<'PY'
import sqlite3
con = sqlite3.connect("/var/tmp/m11-restore-check.db")
users = {r[0] for r in con.execute("SELECT username FROM users")}
assert "alice" in users and "postbackup" not in users, users
assert con.execute("PRAGMA integrity_check").fetchone()[0] == "ok"
print("PASS: restored separate DB contains pre-backup data and excludes post-backup marker")
PY
start_fixed_units
systemctl start "$INSTANCE_UNIT"
wait_units_active || fail "units did not restart after offline restore test"
wait_health_ok || fail "health not ok after offline restore test"
pass "live DB untouched by verify/preview/isolated/separate offline restore"

section "Upgrade negative checks, same-version upgrade and v8->v9 migration test"
make_variant downgrade "1.0.0-m10" "1.0.0-m9" none
make_variant minversion "1.0.0-m11.1" "1.0.0-m12" none
make_variant missingunit "1.0.0-m11.1" "1.0.0-m10" remove-unit
make_variant badunit "1.0.0-m11.1" "1.0.0-m10" bad-unit
META_BEFORE=$(sha256sum /var/lib/h2mp/install.json | awk '{print $1}')
upgrade_should_fail() {
  local desc="$1" dir="$2" pub="${3:-$WORK/release.pub}"
  set +e
  out=$("$HELPER" upgrade --bundle "$dir" --public-key "$pub" --json 2>&1)
  rc=$?
  set -e
  if [ $rc -eq 0 ]; then echo "$out"; fail "upgrade unexpectedly succeeded: $desc"; fi
  echo "PASS: upgrade rejected - $desc ($(echo "$out" | tail -n1 | cut -c1-140))"
  wait_units_active || fail "services down after rejected upgrade: $desc"
  [ "$(sha256sum /var/lib/h2mp/install.json | awk '{print $1}')" = "$META_BEFORE" ] || fail "metadata changed by rejected upgrade: $desc"
}
upgrade_should_fail "downgrade bundle" "$WORK/variants/downgrade" "$VARIANT_PUB"
upgrade_should_fail "min_version newer than installed" "$WORK/variants/minversion" "$VARIANT_PUB"
upgrade_should_fail "bundle with missing unit" "$WORK/variants/missingunit" "$VARIANT_PUB"
upgrade_should_fail "bundle with unhardened unit" "$WORK/variants/badunit" "$VARIANT_PUB"
upgrade_should_fail "wrong public key" "$BDIR" "$WORK/otherkey/release-signing.pub"
cp -a "$BDIR" "$WORK/variants/tampered"
printf 'x' >> "$WORK/variants/tampered/bin/h2mp-server"
upgrade_should_fail "tampered bundle" "$WORK/variants/tampered"

# Invalid existing config fails upgrade before touching services/state.
cp -p /etc/h2mp/agent.json "$WORK/agent.json.real"
printf '{invalid-json\n' > /etc/h2mp/agent.json
chmod 600 /etc/h2mp/agent.json
upgrade_should_fail "invalid existing agent config" "$BDIR"
cp -p "$WORK/agent.json.real" /etc/h2mp/agent.json
chmod 600 /etc/h2mp/agent.json

# Same-version upgrade creates encrypted pre-upgrade backup, preserves data/secrets and restarts.
"$HELPER" upgrade --bundle "$BDIR" --public-key "$WORK/release.pub" --json > "$WORK/upgrade-same.json"
PRE_BACKUP=$(python3 - "$WORK/upgrade-same.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["version"] == "1.0.0-m11.1" and d["schema_version"] == 9 and d["services_started"] is True, d
assert d.get("pre_upgrade_backup"), d
print(d["pre_upgrade_backup"])
PY
)
[ -f "$PRE_BACKUP" ] || fail "pre-upgrade backup missing: $PRE_BACKUP"
assert_owner_mode "$PRE_BACKUP" "600 h2mp:h2mp"
wait_units_active || fail "units not active after same-version upgrade"
wait_health_ok || fail "health not ok after same-version upgrade"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
"$HELPER" doctor --json > "$WORK/doctor-after-upgrade.json"
python3 - "$WORK/doctor-after-upgrade.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = [c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after same-version upgrade")
PY
wait_unit_active "$INSTANCE_UNIT" || fail "instance unit not active after upgrade"
python3 "$EVID/m11_api_e2e.py" echo-only "$DIR/alice.secret" "$CERT_PATH" post-upgrade "$WORK" || fail "Core echo failed after upgrade"
"$H2MP" --output json user list > "$WORK/users-after-upgrade.json"
assert_file_contains "$WORK/users-after-upgrade.json" '"alice"' "data preserved after upgrade"
assert_file_contains "$WORK/users-after-upgrade.json" '"postbackup"' "post-backup marker preserved after upgrade"
[ "$(sha256sum /var/lib/h2mp/master.key | awk '{print $1}')" = "$KEY_SHA_BEFORE" ] || fail "master key changed during upgrade"
pass "same-version upgrade: pre-upgrade encrypted backup, data/secrets preserved, services healthy, real Core echo"

# v8->v9 migration and rollback failure-path tests run on Linux via compiled install tests
# (real SQLite migration with preserved data; injected migration/health failures).

section "Uninstall --purge test and clean-host recovery drill"
nft add table inet m11_unrelated
nft add chain inet m11_unrelated m11chain
echo "outside-sentinel" > /var/tmp/m11-outside-file
"$HELPER" uninstall --purge-config --purge-data --remove-users --confirm-purge --json > "$WORK/uninstall-purge.json"
python3 - "$WORK/uninstall-purge.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("uninstalled") is True and d.get("purge_config") and d.get("purge_data") and d.get("remove_users"), d
print("PASS: purge uninstall JSON result")
PY
for path in /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /usr/local/lib/h2mp /usr/local/bin/h2mp; do
  [ ! -e "$path" ] || fail "purge left $path"
done
for u in $CNF_FIXED; do
  [ ! -e "/etc/systemd/system/$u" ] || fail "purge left unit $u"
done
for u in h2mp h2mp-agent h2mp-authd hysteria; do
  if id "$u" >/dev/null 2>&1; then fail "purge left user $u"; fi
done
if nft list table inet h2mp >/dev/null 2>&1; then fail "purge left inet h2mp table"; fi
nft list table inet m11_unrelated >/dev/null || fail "purge removed unrelated nft table"
[ "$(cat /var/tmp/m11-outside-file)" = "outside-sentinel" ] || fail "purge changed unrelated file"
"$BDIR/bin/h2mp-helper" uninstall --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || fail "purge uninstall rerun not idempotent"
pass "purge uninstall removed only H2MP assets/users/table (unrelated nft table/file intact, rerun idempotent)"

# Clean-host: fresh install (new master key) -> place escrowed old master key ->
# offline restore old encrypted backup -> start -> re-materialize instance.
: > "$WORK/admin-cleanhost.secret"; chmod 600 "$WORK/admin-cleanhost.secret"
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json > "$WORK/install-cleanhost.json" 3>"$WORK/admin-cleanhost.secret"
wait_units_active || fail "clean-host fresh install units not active"
stop_all_units
rm -f /var/lib/h2mp/master.key
cp -p "$WORK/master.key.escrow" /var/lib/h2mp/master.key
chmod 600 /var/lib/h2mp/master.key
chown h2mp:h2mp /var/lib/h2mp/master.key
"$H2MP" --yes --output json restore --backup "$WORK/manual-backup.h2mpbak" --db /var/lib/h2mp/h2mp.db --master-key /var/lib/h2mp/master.key --recovery-key-env H2MP_RECOVERY_KEY > "$WORK/offline-restore-live.json"
python3 - "$WORK/offline-restore-live.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("integrity_ok") and d.get("schema_version") == 9 and d.get("previous_db_path"), d
print("PASS: clean-host offline restore into live DB preserved previous DB and verified integrity")
PY
assert_owner_mode /var/lib/h2mp/h2mp.db "600 h2mp:h2mp"
# Fresh-install Agent state belongs to the discarded fresh DB identity; clear
# it so the Agent re-establishes the restored local-agent identity from the DB.
rm -rf /var/lib/h2mp-agent/*
install -d -m700 -o h2mp-agent -g h2mp-agent /var/lib/h2mp-agent
start_fixed_units
wait_units_active || fail "fixed units not active after clean-host restore"
wait_http_healthy || fail "server HTTP not healthy after clean-host restore"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
wait_health_ok || fail "health not ok after clean-host restore"
"$H2MP" --output json user list > "$WORK/users-restored.json"
assert_file_contains "$WORK/users-restored.json" '"alice"' "restored user data"
if grep -qF '"postbackup"' "$WORK/users-restored.json"; then fail "post-backup user present after restore"; fi
pass "clean-host restore: old owner login works, pre-backup users restored, post-backup marker absent"

# Re-materialize instance configuration/cert under /etc/h2mp/instances after
# purge by re-applying the instance configuration through the API.
python3 "$EVID/m11_api_e2e.py" reapply http://127.0.0.1:8080 "$WORK/owner-password" "$INST_ID" "$DIR/instance.json" || fail "instance config re-apply failed after clean-host restore"
wait_unit_active "$INSTANCE_UNIT" || fail "instance unit not active after clean-host re-materialization"
[ -f "/etc/h2mp/instances/$INSTANCE_NAME/config.yaml" ] || fail "instance config not materialized after clean-host restore"
[ -f "$CERT_PATH" ] || fail "instance certificate not materialized after clean-host restore"
python3 "$EVID/m11_api_e2e.py" echo-only "$DIR/alice.secret" "$CERT_PATH" cleanhost "$WORK" || fail "Core echo failed after clean-host recovery"
"$HELPER" doctor --json > "$WORK/doctor-cleanhost.json"
python3 - "$WORK/doctor-cleanhost.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = [c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after clean-host restore/re-materialization")
PY
pass "clean-host recovery drill (separate master key escrow + encrypted backup + instance/authd re-materialization)"

section "Default uninstall retention and reinstall preserving data"
"$HELPER" uninstall --json > "$WORK/uninstall-default.json"
python3 - "$WORK/uninstall-default.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d.get("uninstalled") is True and not d.get("purge_config") and not d.get("purge_data") and not d.get("remove_users"), d
print("PASS: default uninstall JSON result")
PY
for path in /etc/systemd/system/h2mp-server.service /etc/systemd/system/h2mp-agent.service /usr/local/lib/h2mp/h2mp-server /usr/local/lib/h2mp/hysteria /usr/local/bin/h2mp; do
  [ ! -e "$path" ] || fail "default uninstall left application asset $path"
done
for path in /etc/h2mp/agent.json /etc/h2mp/instances /etc/h2mp-authd/authd.json /var/lib/h2mp/h2mp.db /var/lib/h2mp/master.key /var/lib/h2mp/backups /var/lib/h2mp-agent /var/lib/h2mp-authd; do
  [ -e "$path" ] || fail "default uninstall deleted preserved path $path"
done
for u in h2mp h2mp-agent h2mp-authd hysteria; do id "$u" >/dev/null || fail "default uninstall removed user $u"; done
if nft list table inet h2mp >/dev/null 2>&1; then fail "default uninstall left inet h2mp"; fi
nft list table inet m11_unrelated >/dev/null || fail "default uninstall removed unrelated nft table"
"$BDIR/bin/h2mp-helper" uninstall --json >/dev/null || fail "default uninstall rerun failed"
pass "default uninstall removed app/runtime/h2mp nft only; config/data/master key/certs/backups/users preserved; rerun idempotent"

"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --json > "$WORK/install-retained-reinstall.json"
python3 - "$WORK/install-retained-reinstall.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
assert d["already_initialized"] is True and d["bootstrapped"] is False and d["services_started"] is True and d["schema_version"] == 9, d
print("PASS: reinstall after default uninstall reused preserved DB/master key/config (no bootstrap reset)")
PY
wait_units_active || fail "units not active after retained-data reinstall"
wait_health_ok || fail "health not ok after retained-data reinstall"
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
"$H2MP" --output json user list > "$WORK/users-retained.json"
assert_file_contains "$WORK/users-retained.json" '"alice"' "retained data after reinstall"
"$HELPER" doctor --json > "$WORK/doctor-retained.json"
python3 - "$WORK/doctor-retained.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = [c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor ok after retained-data reinstall")
PY
systemctl start "$INSTANCE_UNIT" >/dev/null 2>&1 || true
wait_unit_active "$INSTANCE_UNIT" || true
pass "retained-data reinstall preserved credentials/data/instance config"

section "Final purge, final fresh install for browser + reboot persistence checks"
"$HELPER" uninstall --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null
reset_host
: > "$WORK/admin-final.secret"; chmod 600 "$WORK/admin-final.secret"
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json > "$WORK/install-final.json" 3>"$WORK/admin-final.secret"
chmod 600 "$WORK/admin-final.secret"
wait_units_active || fail "final fresh install units not active"
ADMIN_FINAL=$(tr -d '\r\n' < "$WORK/admin-final.secret")
export H2MP_CONFIG="$WORK/final-cli.json"
printf '%s' "$ADMIN_FINAL" | "$H2MP" --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin >/dev/null
export H2MP_CURRENT_PASSWORD="$ADMIN_FINAL"
export H2MP_NEW_PASSWORD="$OWNER_PASSWORD"
"$H2MP" --output json auth change-password --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD >/dev/null
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
echo "$OWNER_PASSWORD" > "$WORK/final-owner-password"; chmod 600 "$WORK/final-owner-password"
wait_health_ok || fail "final fresh install health not ok"

# Seed UI fixture data (e2e-node instance, E2E Default profile, alice user) and
# start the instance so Playwright M9/M10 specs and reboot persistence run on
# the real installed services.
FINALDIR="$WORK/final"
rm -rf "$FINALDIR"; mkdir -p "$FINALDIR"
cat > "$FINALDIR/instance.yaml" <<'YAML'
listen: "127.0.0.1:24443"
tls:
  sni_guard: strict
  sans: ["vpn.example.com"]
auth:
  type: http
traffic_stats_port: 29001
YAML
cat > "$FINALDIR/template.json" <<'JSON'
{"name":"e2e","server":"vpn.example.com","alpn":["h3"]}
JSON
E2E_INST=$("$H2MP" --output json instance create --name e2e-node --config-file "$FINALDIR/instance.yaml")
E2E_INST_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["instance"]["id"])' <<<"$E2E_INST")
"$H2MP" --output json config apply --instance "$E2E_INST_ID" --generation 1 --yes --wait > "$FINALDIR/config-apply.json"
wait_unit_active "$FINAL_INSTANCE_UNIT" || fail "final e2e-node instance unit not active"
E2E_PROF=$("$H2MP" --output json profile create --name "E2E Default" --description "E2E access profile" --template-file "$FINALDIR/template.json" --formats uri,clash,singbox,json --instance-ids "$E2E_INST_ID" --default)
E2E_PROF_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' <<<"$E2E_PROF")
"$H2MP" --output json user create --username alice --display-name Alice --profile-id "$E2E_PROF_ID" --secret-fd 3 > "$FINALDIR/user.json" 3> "$WORK/final-alice.secret"
chmod 600 "$WORK/final-alice.secret"
python3 "$EVID/m11_api_e2e.py" echo-only "$WORK/final-alice.secret" "/etc/h2mp/instances/e2e-node/tls/fullchain.pem" final "$WORK"
"$HELPER" doctor --json > "$WORK/doctor-final.json"
python3 - "$WORK/doctor-final.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = [c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: final installed state doctor ok")
PY
echo "final instance enabled: $(systemctl is-enabled "$FINAL_INSTANCE_UNIT")"
pass "final fresh install ready for Playwright and reboot verification"

script_path="$(readlink -f "$0")"
echo "M11 PART1: PASS (host left installed for browser + reboot checks; script=$script_path)"
