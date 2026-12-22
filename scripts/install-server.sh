#!/usr/bin/env bash
# H2MP Standalone (Mode A) server installer wrapper — Ubuntu 24.04 amd64 only.
# Downloads/verifies the signed release bundle, then reuses the approved signed-
# bundle h2mp-helper install lifecycle without duplicating installation logic.
set -euo pipefail
umask 077
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib/common.sh
source "$SCRIPT_DIR/lib/common.sh"
trap cleanup EXIT

ARCHIVE=""
VERIFY_ONLY=0
SECRET_OUTPUT="/root/h2mp-first-run-secret"
ADMIN_USERNAME="owner"
ADMIN_DISPLAY_NAME=""
ADMIN_EMAIL=""
TENANT_SLUG="default"
TENANT_NAME=""
INSTANCE_NAME=""

usage() {
  cat <<'EOF'
Usage: sudo bash scripts/install-server.sh [options]

Verified Ubuntu 24.04 amd64 standalone installer wrapper (M11 release 1.0.0-m11.1).
Reuses the signed bundle's h2mp-helper install lifecycle; no default password.

Options:
  --archive PATH            Use a pre-downloaded signed release .tar.gz instead
                            of downloading from the GitHub Release.
  --verify-only             Download/extract/verify the release and exit without
                            installing or mutating the host (non-root allowed).
  --secret-output PATH      Root-only 0600 file for the one-time Owner credential
                            (default: /root/h2mp-first-run-secret). Never printed.
  --admin-username NAME     Initial Owner username (default: owner).
  --admin-display-name NAME Initial Owner display name.
  --admin-email EMAIL       Initial Owner email.
  --tenant-slug SLUG        Default tenant slug (default: default).
  --tenant-name NAME        Default tenant name.
  --instance-name NAME      Installation display name.
  -h, --help                Show this help.

GitHub Release download: public releases need no credential. If you use a
private fork/mirror, export H2MP_GITHUB_READ_TOKEN with a least-privilege
read-only token (Contents: Read) or enter it at the hidden prompt. Never use a
write-capable token on a production server.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --archive) [[ $# -ge 2 ]] || die "--archive requires a path"; ARCHIVE="$2"; shift 2 ;;
    --verify-only) VERIFY_ONLY=1; shift ;;
    --secret-output) [[ $# -ge 2 ]] || die "--secret-output requires a path"; SECRET_OUTPUT="$2"; shift 2 ;;
    --admin-username) [[ $# -ge 2 ]] || die "--admin-username requires a value"; ADMIN_USERNAME="$2"; shift 2 ;;
    --admin-display-name) [[ $# -ge 2 ]] || die "--admin-display-name requires a value"; ADMIN_DISPLAY_NAME="$2"; shift 2 ;;
    --admin-email) [[ $# -ge 2 ]] || die "--admin-email requires a value"; ADMIN_EMAIL="$2"; shift 2 ;;
    --tenant-slug) [[ $# -ge 2 ]] || die "--tenant-slug requires a value"; TENANT_SLUG="$2"; shift 2 ;;
    --tenant-name) [[ $# -ge 2 ]] || die "--tenant-name requires a value"; TENANT_NAME="$2"; shift 2 ;;
    --instance-name) [[ $# -ge 2 ]] || die "--instance-name requires a value"; INSTANCE_NAME="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown option: $1 (use --help)" ;;
  esac
done

[[ "$SECRET_OUTPUT" == /* ]] || die "--secret-output must be an absolute path"
[[ "$SECRET_OUTPUT" != *$'\n'* && "$SECRET_OUTPUT" != *$'\r'* ]] || die "invalid --secret-output path"
[[ "$ADMIN_USERNAME" =~ ^[A-Za-z0-9._-]+$ ]] || die "--admin-username contains invalid characters"

check_platform
check_dependencies
check_disk_space

if [[ "$VERIFY_ONLY" -eq 0 ]]; then
  require_root
fi

resolve_archive_and_bundle "$ARCHIVE"

if [[ "$VERIFY_ONLY" -eq 1 ]]; then
  log "verify-only complete: release signature, hashes, Core pin and version verified; host not modified"
  exit 0
fi

# Refuse to overwrite an existing non-empty one-time secret before a fresh install;
# on an already-initialized host no new secret is generated, so it is preserved.
if [[ ! -e /var/lib/h2mp/install.json && ! -e /var/lib/h2mp/h2mp.db && ! -e /etc/h2mp/agent.json ]]; then
  if [[ -e "$SECRET_OUTPUT" && -s "$SECRET_OUTPUT" ]]; then
    die "refusing fresh install: secret output '$SECRET_OUTPUT' already exists and is non-empty; move it or pass --secret-output"
  fi
fi

SECRET_TMP="$WORK_DIR/secret.out"
RESULT_JSON="$WORK_DIR/install-result.json"
HELPER_LOG="$WORK_DIR/install-helper.log"
: > "$SECRET_TMP"
chmod 0600 "$SECRET_TMP"

args=(install --bundle "$BUNDLE_DIR" --public-key "$PUBLIC_KEY_FILE" --secret-fd 3 --json
  --admin-username "$ADMIN_USERNAME" --tenant-slug "$TENANT_SLUG")
[[ -z "$ADMIN_DISPLAY_NAME" ]] || args+=(--admin-display-name "$ADMIN_DISPLAY_NAME")
[[ -z "$ADMIN_EMAIL" ]] || args+=(--admin-email "$ADMIN_EMAIL")
[[ -z "$TENANT_NAME" ]] || args+=(--tenant-name "$TENANT_NAME")
[[ -z "$INSTANCE_NAME" ]] || args+=(--instance-name "$INSTANCE_NAME")

log "invoking approved signed-bundle installer (h2mp-helper install)"
if ! "$BUNDLE_DIR/bin/h2mp-helper" "${args[@]}" > "$RESULT_JSON" 3> "$SECRET_TMP" 2> "$HELPER_LOG"; then
  cat "$HELPER_LOG" >&2 || true
  die "H2MP installation failed; no secrets are written to logs; inspect the error above"
fi

python3 - "$RESULT_JSON" <<'PY' || die "installer returned an invalid result"
import json, sys
d = json.load(open(sys.argv[1], encoding="utf-8"))
assert d.get("version") == "1.0.0-m11.1", d
assert d.get("schema_version") == 9, d
assert d.get("services_started") is True, d
assert d.get("core_installed_sha256") == "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2", d
print("INSTALLED version=%s schema=%d bootstrapped=%s already_initialized=%s services_started=%s" % (
    d["version"], d["schema_version"], d.get("bootstrapped"), d.get("already_initialized"), d["services_started"]))
PY

# Wait for health endpoints (helper already waited, but verify independently).
healthy=0
for _ in $(seq 1 20); do
  if curl -fsS --max-time 5 http://127.0.0.1:8080/healthz >/dev/null 2>&1 && \
     curl -fsS --max-time 5 http://127.0.0.1:8080/readyz >/dev/null 2>&1; then
    healthy=1
    break
  fi
  sleep 1
done
[[ "$healthy" -eq 1 ]] || die "H2MP services did not pass independent /healthz and /readyz checks"

for unit in h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service; do
  systemctl is-active --quiet "$unit" || die "required unit is not active: $unit"
done
if ! grep -q -- '--listen 127.0.0.1:8080' /etc/systemd/system/h2mp-server.service; then
  die "installed server unit does not use the approved loopback panel listener 127.0.0.1:8080"
fi
for sock in /run/h2mp/helper.sock /run/h2mp/agent.sock /run/h2mp/authd.sock /run/h2mp-authd/control.sock /run/h2mp-agent/accounting.sock; do
  [[ -S "$sock" ]] || die "required Unix socket missing: $sock"
  [[ "$(stat -c %a "$sock")" == "660" ]] || die "unexpected socket mode for $sock (want 660)"
done

DOCTOR_JSON="$WORK_DIR/doctor.json"
/usr/local/lib/h2mp/h2mp-helper doctor --json > "$DOCTOR_JSON" || die "post-install h2mp-helper doctor failed"
python3 - "$DOCTOR_JSON" <<'PY' || die "post-install doctor reported failed checks"
import json, sys
d = json.load(open(sys.argv[1], encoding="utf-8"))
bad = [c for c in d.get("checks", []) if not c.get("ok")]
assert d.get("ok") is True and not bad, bad
print("DOCTOR_OK checks=%d" % len(d.get("checks", [])))
PY

secret_bytes=0
if [[ -f "$SECRET_TMP" ]]; then
  secret_bytes=$(stat -c %s "$SECRET_TMP")
fi
if [[ "$secret_bytes" -gt 0 ]]; then
  if [[ -e "$SECRET_OUTPUT" && -s "$SECRET_OUTPUT" ]]; then
    die "fresh bootstrap generated a one-time credential but '$SECRET_OUTPUT' already exists; refusing to overwrite it"
  fi
  install -m 0600 -o root -g root "$SECRET_TMP" "$SECRET_OUTPUT"
  log "one-time Owner credential written to $SECRET_OUTPUT (mode 0600; content never printed)"
  log "read it once to log in, change the password immediately, then delete that file"
else
  log "no new one-time credential was generated (existing installation preserved)"
  rm -f -- "$SECRET_TMP"
fi

log "installation complete: H2MP 1.0.0-m11.1 schema 9; Core pinned v2.14.1 verified"
log "panel listens only on loopback 127.0.0.1:8080; use SSH forwarding, for example:"
log "  ssh -L 18080:127.0.0.1:8080 <admin-user>@<server>"
log "  (then browse to http://localhost:18080 on your administrator computer)"
log "verify anytime with: sudo bash scripts/doctor-server.sh"
