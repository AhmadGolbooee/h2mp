#!/usr/bin/env bash
# H2MP one-command standalone installer (1.0.0-m13.2).
# Downloads and verifies the signed release bundle, installs nftables if needed,
# asks a few questions, then runs the guided wizard non-interactively.
set -Eeuo pipefail
umask 077

VERSION="1.0.0-m13.2"
TAG="v1.0.0-m13.2"
REPO="AhmadGolbooee/h2mp"
BUNDLE_NAME="h2mp-${VERSION}-linux-amd64"
TAR_NAME="${BUNDLE_NAME}.tar.gz"
TAR_SHA256="a4363032be3da96b167d3243fa30298d6f61f659ffd41980d4719f3828216f35"
PUBKEY_HEX="61032763929db2c40dd12613105d6db9d4a5caf5745c6773d8b65c39552cffb6"

WORK_DIR=""
ANSWERS_FILE=""
cleanup() {
  if [ -n "${ANSWERS_FILE:-}" ] && [ -f "$ANSWERS_FILE" ]; then
    rm -f -- "$ANSWERS_FILE"
  fi
  if [ -n "${WORK_DIR:-}" ] && [ -d "$WORK_DIR" ]; then
    rm -rf -- "$WORK_DIR"
  fi
}
trap cleanup EXIT

say() { printf '\n[h2mp] %s\n' "$*" >&2; }
die() { printf '\n[h2mp] ERROR: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run as root (for example: curl -fsSL https://raw.githubusercontent.com/${REPO}/master/install.sh | sudo bash)"
[ -r /dev/tty ] || die "an interactive terminal is required for the installation questions"
case "$(uname -s)/$(uname -m)" in
  Linux/x86_64|Linux/amd64) ;;
  *) die "this installer supports Linux amd64 (x86_64) only" ;;
esac
[ -d /run/systemd/system ] || die "systemd is required and must be running as PID 1"

# ---- prompt helpers (always read from the terminal, never from a pipe) ----
ask() {
  local label="$1" value=""
  while [ -z "$value" ]; do
    printf '%s' "$label" >/dev/tty
    IFS= read -r value </dev/tty || die "input cancelled"
    value="$(printf '%s' "$value" | tr -d '\r' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')"
  done
  printf '%s' "$value"
}
ask_secret() {
  local label="$1" value=""
  while [ -z "$value" ]; do
    printf '%s' "$label" >/dev/tty
    IFS= read -rsp '' value </dev/tty || die "input cancelled"
    printf '\n' >/dev/tty
    value="$(printf '%s' "$value" | tr -d '\r\n')"
  done
  printf '%s' "$value"
}

# ---- install basic host prerequisites (nftables is mandatory) ----
need_pkgs=0
[ -x /usr/sbin/nft ] || need_pkgs=1
for cmd in curl tar sha256sum openssl; do
  command -v "$cmd" >/dev/null 2>&1 || need_pkgs=1
done
if [ "$need_pkgs" -eq 1 ]; then
  say "Installing required packages (nftables, curl, ca-certificates, tar, openssl)..."
  if command -v apt-get >/dev/null 2>&1; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -qq
    apt-get install -y -qq nftables ca-certificates curl tar openssl iproute2 >/dev/null
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y -q nftables ca-certificates curl tar openssl iproute >/dev/null
  else
    die "could not install nftables automatically: install nftables, curl, tar, openssl and ca-certificates first"
  fi
fi
[ -x /usr/sbin/nft ] || die "nftables (/usr/sbin/nft) is still missing; install it and rerun"

# ---- collect the few required values ----
say "H2MP ${VERSION} quick installer. You will be asked for the hostname, email, admin password and Cloudflare API token."
HOSTNAME_VALUE="$(ask 'Panel hostname (e.g. panel.example.com): ')"
HOSTNAME_VALUE="$(printf '%s' "$HOSTNAME_VALUE" | sed 's/\.$//')"
printf '%s' "$HOSTNAME_VALUE" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$' || die "invalid hostname: $HOSTNAME_VALUE"
EMAIL_VALUE="$(ask 'Email address for Let'\''s Encrypt: ')"
printf '%s' "$EMAIL_VALUE" | grep -Eq '^[^[:space:]@]+@[^[:space:]@]+\.[^[:space:]@]+$' || die "invalid email address"

while :; do
  ADMIN_PASSWORD="$(ask_secret 'New admin password (at least 12 characters): ')"
  [ "${#ADMIN_PASSWORD}" -ge 12 ] || { printf 'Password must be at least 12 characters.\n' >/dev/tty; continue; }
  ADMIN_PASSWORD_CONFIRM="$(ask_secret 'Repeat admin password: ')"
  [ "$ADMIN_PASSWORD" = "$ADMIN_PASSWORD_CONFIRM" ] || { printf 'Passwords did not match.\n' >/dev/tty; continue; }
  break
done
CF_TOKEN="$(ask_secret 'Cloudflare API token (Zone:Read + DNS:Edit; input hidden): ')"

# ---- detect public IPv4/IPv6 (matching the wizard's own checks) ----
is_public_ipv4() {
  local ip="$1" o1 o2
  printf '%s' "$ip" | grep -Eq '^([0-9]{1,3}\.){3}[0-9]{1,3}$' || return 1
  o1="${ip%%.*}"
  o2="${ip#*.}"; o2="${o2%%.*}"
  [ "$o1" -ge 1 ] && [ "$o1" -le 223 ] || return 1
  case "$o1" in 0|10|127) return 1 ;; esac
  if [ "$o1" -eq 169 ] && [ "$o2" -eq 254 ]; then return 1; fi
  if [ "$o1" -eq 192 ] && [ "$o2" -eq 168 ]; then return 1; fi
  if [ "$o1" -eq 172 ] && [ "$o2" -ge 16 ] && [ "$o2" -le 31 ]; then return 1; fi
  if [ "$o1" -eq 100 ] && [ "$o2" -ge 64 ] && [ "$o2" -le 127 ]; then return 1; fi
  return 0
}
local_src4="$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n1 || true)"
if is_public_ipv4 "$local_src4"; then WIZARD_DETECTS_IPV4=yes; else WIZARD_DETECTS_IPV4=no; fi
PUBLIC_IPV4=""
for url in https://api.ipify.org https://ipv4.icanhazip.com https://ifconfig.me/ip; do
  cand="$(curl -4 --noproxy '*' -fsS --max-time 6 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
  if is_public_ipv4 "$cand"; then PUBLIC_IPV4="$cand"; break; fi
done
if [ -z "$PUBLIC_IPV4" ] && [ "$WIZARD_DETECTS_IPV4" = yes ]; then PUBLIC_IPV4="$local_src4"; fi
if [ -z "$PUBLIC_IPV4" ]; then
  PUBLIC_IPV4="$(ask 'Public IPv4 address of this server (leave empty only if DNS is already configured; type none to skip): ')"
  [ "$PUBLIC_IPV4" = "none" ] && PUBLIC_IPV4=""
  if [ -n "$PUBLIC_IPV4" ] && ! is_public_ipv4 "$PUBLIC_IPV4"; then die "invalid public IPv4 address: $PUBLIC_IPV4"; fi
fi

HAS_PUBLIC_IPV6=no
v6_src="$(ip -6 route get 2606:4700:4700::1111 2>/dev/null | sed -n 's/.* src \([0-9a-fA-F:]*\).*/\1/p' | head -n1 || true)"
if [ -n "$v6_src" ] && ! printf '%s' "$v6_src" | grep -Eiq '^(::1$|::|fe80:|fc|fd|ff)'; then
  if curl -6 --noproxy '*' -ksS --max-time 4 -o /dev/null 'https://[2606:4700:4700::1111]/' 2>/dev/null; then
    HAS_PUBLIC_IPV6=yes
  fi
fi

# ---- download, verify and extract the signed bundle ----
WORK_DIR="$(mktemp -d /root/h2mp-install.XXXXXX)"
chmod 0700 "$WORK_DIR"
say "Downloading signed release ${VERSION}..."
curl -fsSL --retry 3 --connect-timeout 20 -o "$WORK_DIR/$TAR_NAME" \
  "https://github.com/${REPO}/releases/download/${TAG}/${TAR_NAME}"
actual_sha="$(sha256sum "$WORK_DIR/$TAR_NAME" | awk '{print $1}')"
[ "$actual_sha" = "$TAR_SHA256" ] || die "release archive checksum mismatch (got $actual_sha)"
tar -xzf "$WORK_DIR/$TAR_NAME" -C "$WORK_DIR"
BUNDLE="$WORK_DIR/$BUNDLE_NAME"
[ -x "$BUNDLE/bin/h2mp-wizard" ] || die "bundle is missing bin/h2mp-wizard"
printf '%s\n' "$PUBKEY_HEX" > "$WORK_DIR/trusted-release.pub"
chmod 0644 "$WORK_DIR/trusted-release.pub"
say "Verifying bundle signature and artifact integrity..."
"$BUNDLE/bin/h2mp" update verify --bundle "$BUNDLE" --public-key "$WORK_DIR/trusted-release.pub" >/dev/null
( cd "$BUNDLE" && sha256sum -c SHA256SUMS >/dev/null )

# ---- build the exact answers for the guided wizard's prompts ----
ANSWERS_FILE="$(mktemp /root/h2mp-answers.XXXXXX)"
chmod 0600 "$ANSWERS_FILE"
{
  printf '%s\n' "$ADMIN_PASSWORD"
  if [ -n "$PUBLIC_IPV4" ]; then
    printf 'y\n'                       # create/verify the Cloudflare A record
    if [ "$WIZARD_DETECTS_IPV4" != yes ]; then
      printf '%s\n' "$PUBLIC_IPV4"     # public IPv4 prompt when auto-detection is blank
    fi
    printf 'n\n'                       # do not proxy the panel through Cloudflare edge
  else
    printf 'n\n'                       # keep DNS manual (record must already exist)
  fi
  if [ "$HAS_PUBLIC_IPV6" = yes ]; then
    printf 'n\n'                       # skip AAAA record management
  fi
  printf '443\n'                       # public HTTPS port
  printf '\n'                          # trusted proxy CIDRs: none
} > "$ANSWERS_FILE"

# ---- run the guided installer unattended (only Let's Encrypt staging is opt-in) ----
WIZARD_ARGS=(install --profile standalone --bundle "$BUNDLE"
  --public-key "$WORK_DIR/trusted-release.pub"
  --hostname "$HOSTNAME_VALUE" --email "$EMAIL_VALUE"
  --no-firewall --yes --cf-token-env H2MP_CF_TOKEN)
if [ "${H2MP_STAGING:-0}" = "1" ]; then
  WIZARD_ARGS+=(--staging)
fi
say "Installing H2MP on ${HOSTNAME_VALUE} (this takes a couple of minutes)..."
H2MP_CF_TOKEN="$CF_TOKEN" "$BUNDLE/bin/h2mp-wizard" "${WIZARD_ARGS[@]}" < "$ANSWERS_FILE"
unset CF_TOKEN ADMIN_PASSWORD ADMIN_PASSWORD_CONFIRM

cat > /root/h2mp-install-summary.txt <<EOF
H2MP ${VERSION} installation completed
Panel URL: https://${HOSTNAME_VALUE}/
Username: owner
Password: the admin password you entered during installation
Verify: /usr/local/lib/h2mp/h2mp-helper doctor
Services: systemctl status h2mp-helper h2mp-authd h2mp-server h2mp-agent
EOF
chmod 0600 /root/h2mp-install-summary.txt
say "Installation finished!"
printf '\nOpen:    https://%s/\nLogin:   owner  (password you entered)\nVerify:  /usr/local/lib/h2mp/h2mp-helper doctor\n' "$HOSTNAME_VALUE" >&2
