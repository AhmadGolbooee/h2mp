#!/usr/bin/env bash
# Shared helpers for H2MP standalone server deployment wrappers.
# No secrets are accepted in argv or written to logs. GitHub read-only release
# tokens are used through a mode-0600 temporary curl config file and removed.

H2MP_EXPECTED_VERSION="1.0.0-m11.1"
H2MP_RELEASE_TAG="v1.0.0-m11.1"
H2MP_GITHUB_REPO="AhmadGolbooee/h2mp"
# SHA-256(raw 32-byte Ed25519 public key) = ee3236d336f03518e2299a0b43eb9351a24ece9925c23be2cb10f88833f9d206
H2MP_RELEASE_PUBLIC_KEY_HEX="b7025ca7532d0affe81c5fbe6815815dd65cee341c491d9b572aec80e4d309a3"
H2MP_MIN_FREE_KIB=262144

WORK_DIR=""
CURL_CONFIG=""

log() { printf '[h2mp] %s\n' "$*" >&2; }
die() { printf '[h2mp] ERROR: %s\n' "$*" >&2; exit 1; }

cleanup() {
  if [[ -n "${CURL_CONFIG:-}" && -f "$CURL_CONFIG" ]]; then
    rm -f -- "$CURL_CONFIG"
  fi
  CURL_CONFIG=""
  if [[ -n "${WORK_DIR:-}" && -d "$WORK_DIR" ]]; then
    rm -rf -- "$WORK_DIR"
  fi
  WORK_DIR=""
}
new_workdir() {
  WORK_DIR=$(mktemp -d /var/tmp/h2mp-release.XXXXXX)
  chmod 0700 "$WORK_DIR"
}

require_root() {
  if [[ "${EUID}" -ne 0 ]]; then
    die "this operation must run as root (use sudo); the H2MP services themselves run as non-root service users"
  fi
}

need_cmd() {
  local p
  p=$(command -v "$1" 2>/dev/null || true)
  if [[ -z "$p" || ! -x "$p" ]]; then
    die "required dependency missing: $1"
  fi
}

check_platform() {
  [[ -r /etc/os-release ]] || die "cannot read /etc/os-release; unsupported platform"
  local distro_id version_id arch systemd_version nft_version
  distro_id=$(sed -n 's/^ID=//p' /etc/os-release | head -n1 | tr -d '"')
  version_id=$(sed -n 's/^VERSION_ID=//p' /etc/os-release | head -n1 | tr -d '"')
  if [[ "$distro_id" != "ubuntu" || "$version_id" != "24.04" ]]; then
    die "unsupported Linux distribution '${distro_id:-unknown} ${version_id:-unknown}'; supported/validated: Ubuntu 24.04 LTS amd64 only (M11 evidence under WSL2)"
  fi
  arch=$(uname -m)
  if [[ "$arch" != "x86_64" && "$arch" != "amd64" ]]; then
    die "unsupported CPU architecture '$arch'; supported/validated: amd64/x86_64 only"
  fi
  if [[ ! -d /run/systemd/system ]]; then
    die "systemd is required (system state is not running); unsupported service manager"
  fi
  need_cmd systemctl
  systemd_version=$(systemctl --version | head -n1)
  if [[ "$systemd_version" != "systemd 255"* ]]; then
    die "unsupported systemd version '$systemd_version'; validated: systemd 255 (Ubuntu 24.04)"
  fi
  if [[ ! -x /usr/sbin/nft ]]; then
    die "nftables (/usr/sbin/nft) is required for H2MP standalone firewall management"
  fi
  nft_version=$(/usr/sbin/nft --version 2>/dev/null || true)
  if [[ "$nft_version" != "nftables v1.0.9"* ]]; then
    die "unsupported nftables version '$nft_version'; validated: nftables 1.0.9"
  fi
  # Supported matrix: Ubuntu 24.04 amd64 with systemd 255/nftables 1.0.9.
  # M11 executable evidence was obtained under WSL2; matching bare-metal/VPS
  # hosts are compatible by these checks but are not independently verified.
  log "platform check passed: Ubuntu $version_id amd64, $systemd_version, $nft_version (M11 tested matrix: Ubuntu 24.04 amd64 WSL2)"
}

check_dependencies() {
  local cmd
  for cmd in curl python3 openssl tar sha256sum systemctl useradd userdel groupdel df mktemp install id sed head tr awk stat grep find seq; do
    need_cmd "$cmd"
  done
}

check_disk_space() {
  local avail_kib
  avail_kib=$(df -Pk /var/lib | awk 'NR==2 {print $4}')
  if [[ -z "$avail_kib" || ! "$avail_kib" =~ ^[0-9]+$ ]]; then
    die "unable to determine free disk space for /var/lib"
  fi
  if (( avail_kib < H2MP_MIN_FREE_KIB )); then
    die "insufficient free disk space on /var/lib: ${avail_kib} KiB available, need at least ${H2MP_MIN_FREE_KIB} KiB (256 MiB)"
  fi
  log "disk space check passed: ${avail_kib} KiB available on /var/lib"
}

extract_and_verify_archive() {
  local archive="$1" expected_dir="h2mp-${H2MP_EXPECTED_VERSION}-linux-amd64"
  [[ -f "$archive" && -r "$archive" ]] || die "release archive is missing or unreadable"
  if [[ -L "$archive" ]]; then die "release archive path must not be a symlink"; fi
  python3 - "$archive" "$expected_dir" <<'PY'
import sys, tarfile
archive, prefix = sys.argv[1], sys.argv[2]
try:
    tf = tarfile.open(archive, "r:gz")
except Exception as exc:
    raise SystemExit("release archive is not a valid gzip tar: %s" % exc)
count = 0
for m in tf.getmembers():
    n = m.name
    if not (n == prefix or n.startswith(prefix + "/")):
        raise SystemExit("release archive contains an unexpected top-level path: %s" % n)
    if n.startswith("/") or "\\" in n or any(p in ("", ".", "..") for p in n.split("/")):
        raise SystemExit("release archive contains an unsafe path: %s" % n)
    if m.issym() or m.islnk() or m.isdev() or m.isfifo():
        raise SystemExit("release archive contains a forbidden link/device entry: %s" % n)
    if not (m.isfile() or m.isdir()):
        raise SystemExit("release archive contains unsupported entry type: %s" % n)
    count += 1
if count == 0:
    raise SystemExit("release archive is empty")
PY
  tar --no-same-owner --preserve-permissions -xzf "$archive" -C "$WORK_DIR" || die "failed to extract verified release archive"
  BUNDLE_DIR="$WORK_DIR/$expected_dir"
  [[ -d "$BUNDLE_DIR" ]] || die "release bundle directory '$expected_dir' missing after extraction"
  PUBLIC_KEY_FILE="$WORK_DIR/release-public.pub"
  printf '%s\n' "$H2MP_RELEASE_PUBLIC_KEY_HEX" > "$PUBLIC_KEY_FILE"
  chmod 0644 "$PUBLIC_KEY_FILE"
  local summary
  summary=$(python3 "$SCRIPT_DIR/lib/verify-release.py" \
    --bundle "$BUNDLE_DIR" --public-key-hex "$H2MP_RELEASE_PUBLIC_KEY_HEX" \
    --expected-version "$H2MP_EXPECTED_VERSION") || die "release verification failed; refusing to install or execute bundle"
  log "$summary"
  return 0
}

write_curl_config() {
  local token="$1"
  CURL_CONFIG="$WORK_DIR/curl-auth.conf"
  umask 077
  printf 'header = "Authorization: Bearer %s"\n' "$token" > "$CURL_CONFIG"
  chmod 0600 "$CURL_CONFIG"
}

download_release_archive() {
  local dest="$1"
  local releases_json="$WORK_DIR/release.json"
  local name="h2mp-${H2MP_EXPECTED_VERSION}-linux-amd64.tar.gz"
  local asset_id="" had_token=0
  local curl_common=(-fsSL --proto '=https' --tlsv1.2)
  local curl_auth=()
  umask 077
  if [[ -n "${H2MP_GITHUB_READ_TOKEN:-}" ]]; then
    write_curl_config "$H2MP_GITHUB_READ_TOKEN"
    curl_auth=(-K "$CURL_CONFIG")
    had_token=1
  fi
  unset H2MP_GITHUB_READ_TOKEN

  # Public release downloads work without credentials. If the release/fork is
  # private, fall back to a hidden read-only token prompt (never argv/logs).
  if ! curl "${curl_common[@]}" "${curl_auth[@]}" \
      -H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28' \
      "https://api.github.com/repos/${H2MP_GITHUB_REPO}/releases/tags/${H2MP_RELEASE_TAG}" \
      -o "$releases_json"; then
    if [[ "$had_token" -eq 1 ]]; then
      rm -f -- "${CURL_CONFIG:-}"
      CURL_CONFIG=""
      die "failed to query GitHub release ${H2MP_RELEASE_TAG}; verify the token is valid and has Contents: Read access"
    fi
    rm -f "$releases_json"
    if [[ ! -r /dev/tty ]]; then
      die "failed to query public GitHub release ${H2MP_RELEASE_TAG}; if the repository/release is private, provide a least-privilege read-only token via H2MP_GITHUB_READ_TOKEN or an interactive terminal"
    fi
    printf 'GitHub read-only release-download token (input hidden; optional for public releases): ' > /dev/tty
    local token=""
    IFS= read -r -s token < /dev/tty || true
    printf '\n' > /dev/tty
    [[ -n "$token" ]] || die "no token supplied; cannot access release ${H2MP_RELEASE_TAG}"
    write_curl_config "$token"
    unset token
    curl_auth=(-K "$CURL_CONFIG")
    curl "${curl_common[@]}" "${curl_auth[@]}" \
      -H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28' \
      "https://api.github.com/repos/${H2MP_GITHUB_REPO}/releases/tags/${H2MP_RELEASE_TAG}" \
      -o "$releases_json" || die "failed to query GitHub release ${H2MP_RELEASE_TAG}; verify the read-only token has Contents: Read access"
  fi
  asset_id=$(python3 - "$releases_json" "$H2MP_RELEASE_TAG" "$name" <<'PY'
import json, sys
path, tag, wanted = sys.argv[1], sys.argv[2], sys.argv[3]
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception:
    raise SystemExit("release API response is not valid JSON")
if data.get("tag_name") != tag:
    raise SystemExit("release tag mismatch from GitHub API")
if data.get("draft"):
    raise SystemExit("refusing draft release")
assets = [a for a in data.get("assets", []) if a.get("name") == wanted]
if len(assets) != 1:
    raise SystemExit("release does not contain exactly one asset named %s" % wanted)
aid = assets[0].get("id")
if not isinstance(aid, int) or aid <= 0:
    raise SystemExit("release asset id invalid")
print(aid)
PY
  ) || die "release asset metadata validation failed"
  log "downloading approved release asset $name from GitHub release $H2MP_RELEASE_TAG"
  curl "${curl_common[@]}" "${curl_auth[@]}" \
    -H 'Accept: application/octet-stream' -H 'X-GitHub-Api-Version: 2022-11-28' \
    "https://api.github.com/repos/${H2MP_GITHUB_REPO}/releases/assets/${asset_id}" \
    -o "$dest" || die "failed to download release asset $name"
  rm -f -- "${CURL_CONFIG:-}"
  CURL_CONFIG=""
  [[ -s "$dest" ]] || die "downloaded release archive is empty"
  log "release archive downloaded"
}

resolve_archive_and_bundle() {
  local supplied_archive="$1"
  new_workdir
  if [[ -n "$supplied_archive" ]]; then
    ARCHIVE_PATH="$supplied_archive"
    log "using supplied local release archive"
  else
    ARCHIVE_PATH="$WORK_DIR/h2mp-${H2MP_EXPECTED_VERSION}-linux-amd64.tar.gz"
    download_release_archive "$ARCHIVE_PATH"
  fi
  extract_and_verify_archive "$ARCHIVE_PATH"
  ARCHIVE_PATH="$ARCHIVE_PATH"
}
