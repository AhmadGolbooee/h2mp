#!/usr/bin/env bash
# H2MP one-command installer (1.0.0-m17.2) for Standalone, Control Plane only
# and Remote Node profiles. (All-in-one is a legacy alias for Standalone and is
# no longer shown as a separate profile.)
# Downloads and verifies the signed release bundle, installs nftables if needed,
# asks only the profile-specific inputs (configuration/apex domain + panel
# subdomain for panel modes; CP URL + enrollment token for Remote Node), then
# runs the guided wizard unattended.
set -Eeuo pipefail
umask 077

VERSION="1.0.0-m17.2"
TAG="v1.0.0-m17.2"
REPO="AhmadGolbooee/h2mp"
STANDALONE_BUNDLE="h2mp-${VERSION}-linux-amd64"
STANDALONE_TAR="${STANDALONE_BUNDLE}.tar.gz"
AGENT_BUNDLE="h2mp-agent-${VERSION}-linux-amd64"
AGENT_TAR="${AGENT_BUNDLE}.tar.gz"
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
trim() { printf '%s' "$1" | tr -d '\r' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//'; }
ask() {
  local label="$1" value=""
  while [ -z "$value" ]; do
    printf '%s' "$label" >/dev/tty
    IFS= read -r value </dev/tty || die "input cancelled"
    value="$(trim "$value")"
  done
  printf '%s' "$value"
}
ask_default() {
  local label="$1" def="$2" value=""
  printf '%s' "$label" >/dev/tty
  IFS= read -r value </dev/tty || die "input cancelled"
  value="$(trim "$value")"
  [ -n "$value" ] || value="$def"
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

# ---- public IPv4 validation shared by panel and remote-node DNS stages ----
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

WORK_DIR="$(mktemp -d /root/h2mp-install.XXXXXX)"
chmod 0700 "$WORK_DIR"
printf '%s\n' "$PUBKEY_HEX" > "$WORK_DIR/trusted-release.pub"
chmod 0644 "$WORK_DIR/trusted-release.pub"
PUBFILE="$WORK_DIR/trusted-release.pub"

# ---- choose installation profile ----
say "Choose the installation profile:"
cat >/dev/tty <<'EOF'
  1) Standalone          Panel + local Hysteria 2 Agent/Core on this server (recommended)
  2) Control Plane only  Panel only; manage separate remote nodes (no local Agent/Core)
  3) Remote Node         Agent only; join an existing Control Plane
EOF
PROFILE_CHOICE="$(ask_default 'Select profile [1-3] (default 1): ' '1')"
case "$PROFILE_CHOICE" in
  1) PROFILE="standalone" ;;
  2) PROFILE="control-plane" ;;
  3) PROFILE="node" ;;
  4) PROFILE="standalone"; printf '\n[h2mp] All-in-one is a legacy alias for Standalone; continuing as Standalone.\n' >&2 ;;
  *) die "invalid profile choice: $PROFILE_CHOICE (expected 1, 2 or 3)" ;;
esac

# =====================================================================
# Remote Node profile (agent bundle; joins an existing Control Plane)
# =====================================================================
if [ "$PROFILE" = "node" ]; then
  CP_URL="$(ask 'Control Plane URL (e.g. https://panel.example.com:8443): ')"
  CP_URL="$(trim "$CP_URL")"
  printf '%s' "$CP_URL" | grep -Eq '^https://[^/]+$' || die "Control Plane URL must look like https://panel.example.com:8443"

  # Auto-fetch the Control Plane certificate chain (the gateway uses the same panel cert).
  hp="${CP_URL#https://}"
  cp_host="${hp%%:*}"
  if [ "$hp" = "$cp_host" ]; then cp_port=443; else cp_port="${hp##*:}"; fi
  CA_FILE="$WORK_DIR/cp-ca.pem"
  openssl s_client -connect "${cp_host}:${cp_port}" -servername "$cp_host" -showcerts </dev/null 2>/dev/null \
    | sed -n '/-----BEGIN CERTIFICATE-----/,/-----END CERTIFICATE-----/p' > "$CA_FILE" || true
  if [ ! -s "$CA_FILE" ]; then
    CA_SRC="$(ask 'Could not fetch the Control Plane certificate automatically. Path to Control Plane CA PEM file: ')"
    [ -r "$CA_SRC" ] || die "CA file not readable: $CA_SRC"
    cp "$CA_SRC" "$CA_FILE"
  fi
  chmod 0644 "$CA_FILE"
  ENROLL_TOKEN="$(ask_secret 'One-time enrollment token (from h2mp-wizard enroll on the Control Plane): ')"
  TOKEN_FILE="$WORK_DIR/enrollment-token"
  printf '%s' "$ENROLL_TOKEN" > "$TOKEN_FILE"
  chmod 0600 "$TOKEN_FILE"
  unset ENROLL_TOKEN

  APEX_DOMAIN="$(ask 'Configuration/apex domain for Hysteria2 subscriptions (e.g. example.com): ')"
  APEX_DOMAIN="$(printf '%s' "$APEX_DOMAIN" | tr '[:upper:]' '[:lower:]' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//; s/\.$//')"
  printf '%s' "$APEX_DOMAIN" | grep -Eq '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$' || die "invalid configuration/apex domain: $APEX_DOMAIN"
  say "Choose the DNS configuration method for apex records:"
  cat >/dev/tty <<'EOF'
  1) Cloudflare API  Automatically create/update apex A/AAAA records (requires a Cloudflare API token)
  2) Manual DNS      You create the displayed apex A/AAAA records; the installer verifies propagation
EOF
  NODE_DNS_CHOICE="$(ask_default 'Select DNS method [1-2] (default 1): ' '1')"
  case "$NODE_DNS_CHOICE" in
    1) NODE_DNS_METHOD="cloudflare" ;;
    2) NODE_DNS_METHOD="manual" ;;
    *) die "invalid DNS method choice: $NODE_DNS_CHOICE (expected 1 or 2)" ;;
  esac
  if [ "$NODE_DNS_METHOD" = "cloudflare" ]; then
    CF_TOKEN="$(ask_secret 'Cloudflare API token (Zone:Read + DNS:Edit; input hidden; used to create apex A/AAAA for this node): ')"
    CF_TOKEN_FILE="$WORK_DIR/cf-token-node"
    ( umask 077; printf '%s' "$CF_TOKEN" > "$CF_TOKEN_FILE" )
    chmod 0600 "$CF_TOKEN_FILE"
    unset CF_TOKEN
  fi

  # Detect this node's public addresses for automatic apex DNS records.
  local_src4="$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n1 || true)"
  PUBLIC_IPV4=""
  for url in https://api.ipify.org https://ipv4.icanhazip.com https://ifconfig.me/ip; do
    cand="$(curl -4 --noproxy '*' -fsS --max-time 6 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
    if is_public_ipv4 "$cand"; then PUBLIC_IPV4="$cand"; break; fi
  done
  if [ -z "$PUBLIC_IPV4" ] && is_public_ipv4 "$local_src4"; then PUBLIC_IPV4="$local_src4"; fi
  if [ -z "$PUBLIC_IPV4" ]; then
    PUBLIC_IPV4="$(ask 'Public IPv4 address of this Remote Node (or type none to skip apex A record): ')"
    [ "$PUBLIC_IPV4" = "none" ] && PUBLIC_IPV4=""
    if [ -n "$PUBLIC_IPV4" ] && ! is_public_ipv4 "$PUBLIC_IPV4"; then die "invalid public IPv4 address: $PUBLIC_IPV4"; fi
  fi
  PUBLIC_IPV6=""
  v6_src="$(ip -6 route get 2606:4700:4700::1111 2>/dev/null | sed -n 's/.* src \([0-9a-fA-F:]*\).*/\1/p' | head -n1 || true)"
  if [ -n "$v6_src" ] && ! printf '%s' "$v6_src" | grep -Eiq '^(::1$|::|fe80:|fc|fd|ff)'; then
    if curl -6 --noproxy '*' -ksS --max-time 4 -o /dev/null 'https://[2606:4700:4700::1111]/' 2>/dev/null; then
      PUBLIC_IPV6="$v6_src"
    fi
  fi
  if [ "$NODE_DNS_METHOD" = "manual" ] && [ -z "$PUBLIC_IPV4" ] && [ -z "$PUBLIC_IPV6" ]; then
    die "manual DNS requires a public IPv4 or IPv6 address for the apex A/AAAA records"
  fi

  say "Downloading signed Agent bundle ${VERSION}..."
  curl -fsSL --retry 3 --connect-timeout 20 -o "$WORK_DIR/$AGENT_TAR" \
    "https://github.com/${REPO}/releases/download/${TAG}/${AGENT_TAR}"
  tar -xzf "$WORK_DIR/$AGENT_TAR" -C "$WORK_DIR"
  BUNDLE="$WORK_DIR/$AGENT_BUNDLE"
  [ -x "$BUNDLE/bin/h2mp-wizard" ] || die "agent bundle is missing bin/h2mp-wizard"
  ( cd "$BUNDLE" && sha256sum -c SHA256SUMS >/dev/null )

  say "Installing H2MP Remote Node, enrolling with ${CP_URL} and configuring apex DNS (${NODE_DNS_METHOD}) for ${APEX_DOMAIN}..."
  NODE_DNS_ARGS=(--apex-domain "$APEX_DOMAIN" --dns-method "$NODE_DNS_METHOD")
  if [ "$NODE_DNS_METHOD" = "cloudflare" ]; then
    NODE_DNS_ARGS+=(--cf-token-fd 3)
  fi
  if [ -n "$PUBLIC_IPV4" ]; then NODE_DNS_ARGS+=(--ipv4 "$PUBLIC_IPV4"); fi
  if [ -n "$PUBLIC_IPV6" ]; then NODE_DNS_ARGS+=(--ipv6 "$PUBLIC_IPV6"); fi
  if [ "$NODE_DNS_METHOD" = "cloudflare" ]; then
    "$BUNDLE/bin/h2mp-wizard" enroll --node-side \
      --bundle "$BUNDLE" \
      --public-key "$PUBFILE" \
      --control-plane "$CP_URL" \
      --cp-ca-file "$CA_FILE" \
      --enrollment-token-file "$TOKEN_FILE" \
      "${NODE_DNS_ARGS[@]}" 3< "$CF_TOKEN_FILE"
  else
    "$BUNDLE/bin/h2mp-wizard" enroll --node-side \
      --bundle "$BUNDLE" \
      --public-key "$PUBFILE" \
      --control-plane "$CP_URL" \
      --cp-ca-file "$CA_FILE" \
      --enrollment-token-file "$TOKEN_FILE" \
      "${NODE_DNS_ARGS[@]}"
  fi
  rm -f "$TOKEN_FILE"
  say "Remote Node installation finished!"
  printf '\nVerify on node: /usr/local/lib/h2mp/h2mp-helper doctor --mode agent\nCheck Control Plane: Servers page / h2mp server list\n' >&2
  exit 0
fi

# =====================================================================
# Panel profiles: Standalone or Control Plane only
# =====================================================================
say "H2MP ${VERSION} quick installer (profile: ${PROFILE})."
APEX_DOMAIN="$(ask 'Configuration/apex domain for Hysteria2 subscriptions (e.g. example.com): ')"
APEX_DOMAIN="$(printf '%s' "$APEX_DOMAIN" | tr '[:upper:]' '[:lower:]' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//; s/\.$//')"
printf '%s' "$APEX_DOMAIN" | grep -Eq '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$' || die "invalid configuration/apex domain: $APEX_DOMAIN"
PANEL_SUBDOMAIN="$(ask_default 'Panel subdomain (e.g. panel or panel.example.com; leave empty to generate a random 5-character subdomain): ' '')"
PANEL_SUBDOMAIN="$(printf '%s' "$PANEL_SUBDOMAIN" | tr '[:upper:]' '[:lower:]' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//; s/\.$//')"
if [ -n "$PANEL_SUBDOMAIN" ]; then
  case "$PANEL_SUBDOMAIN" in
    "$APEX_DOMAIN") die "panel subdomain must be distinct from the configuration/apex domain: $APEX_DOMAIN" ;;
    *."$APEX_DOMAIN") PANEL_SUBDOMAIN="${PANEL_SUBDOMAIN%."$APEX_DOMAIN"}" ;;
  esac
  [ -n "$PANEL_SUBDOMAIN" ] || die "panel subdomain cannot be empty"
  printf '%s' "$PANEL_SUBDOMAIN" | grep -Eq '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$' || die "invalid panel subdomain: $PANEL_SUBDOMAIN"
fi
EMAIL_VALUE="$(ask 'Email address for Let'\''s Encrypt: ')"
printf '%s' "$EMAIL_VALUE" | grep -Eq '^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$' || die "invalid email address (use ASCII characters only, e.g. name@example.com)"

while :; do
  ADMIN_PASSWORD="$(ask_secret 'New admin password (at least 12 characters): ')"
  [ "${#ADMIN_PASSWORD}" -ge 12 ] || { printf 'Password must be at least 12 characters.\n' >/dev/tty; continue; }
  ADMIN_PASSWORD_CONFIRM="$(ask_secret 'Repeat admin password: ')"
  [ "$ADMIN_PASSWORD" = "$ADMIN_PASSWORD_CONFIRM" ] || { printf 'Passwords did not match.\n' >/dev/tty; continue; }
  break
done
say "Choose the DNS configuration method:"
cat >/dev/tty <<'EOF'
  1) Cloudflare API  Automatically create/manage DNS records (requires a Cloudflare API token)
  2) Manual DNS      You create the displayed DNS records; certificates use HTTP-01
EOF
DNS_CHOICE="$(ask_default 'Select DNS method [1-2] (default 1): ' '1')"
case "$DNS_CHOICE" in
  1) DNS_METHOD="cloudflare" ;;
  2) DNS_METHOD="manual" ;;
  *) die "invalid DNS method choice: $DNS_CHOICE (expected 1 or 2)" ;;
esac
if [ "$DNS_METHOD" = "cloudflare" ]; then
  CF_TOKEN="$(ask_secret 'Cloudflare API token (Zone:Read + DNS:Edit; input hidden): ')"
  CF_TOKEN_FILE="$WORK_DIR/cf-token"
  ( umask 077; printf '%s' "$CF_TOKEN" > "$CF_TOKEN_FILE" )
  chmod 0600 "$CF_TOKEN_FILE"
  unset CF_TOKEN
fi

# ---- detect public IPv4/IPv6 (matching the wizard's own checks) ----
local_src4="$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n1 || true)"
if is_public_ipv4 "$local_src4"; then WIZARD_DETECTS_IPV4=yes; else WIZARD_DETECTS_IPV4=no; fi
PUBLIC_IPV4=""
for url in https://api.ipify.org https://ipv4.icanhazip.com https://ifconfig.me/ip; do
  cand="$(curl -4 --noproxy '*' -fsS --max-time 6 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
  if is_public_ipv4 "$cand"; then PUBLIC_IPV4="$cand"; break; fi
done
if [ -z "$PUBLIC_IPV4" ] && [ "$WIZARD_DETECTS_IPV4" = yes ]; then PUBLIC_IPV4="$local_src4"; fi
if [ -z "$PUBLIC_IPV4" ]; then
  if [ "$DNS_METHOD" = "manual" ]; then
    PUBLIC_IPV4="$(ask 'Public IPv4 address of this server (required for manual DNS A records unless this host has public IPv6): ')"
  else
    PUBLIC_IPV4="$(ask 'Public IPv4 address of this server (or type none to skip DNS record creation): ')"
    [ "$PUBLIC_IPV4" = "none" ] && PUBLIC_IPV4=""
  fi
  if [ -n "$PUBLIC_IPV4" ] && ! is_public_ipv4 "$PUBLIC_IPV4"; then die "invalid public IPv4 address: $PUBLIC_IPV4"; fi
fi

HAS_PUBLIC_IPV6=no
PUBLIC_IPV6=""
v6_src="$(ip -6 route get 2606:4700:4700::1111 2>/dev/null | sed -n 's/.* src \([0-9a-fA-F:]*\).*/\1/p' | head -n1 || true)"
if [ -n "$v6_src" ] && ! printf '%s' "$v6_src" | grep -Eiq '^(::1$|::|fe80:|fc|fd|ff)'; then
  if curl -6 --noproxy '*' -ksS --max-time 4 -o /dev/null 'https://[2606:4700:4700::1111]/' 2>/dev/null; then
    HAS_PUBLIC_IPV6=yes
    PUBLIC_IPV6="$v6_src"
  fi
fi

# ---- download, verify and extract the signed standalone bundle ----
say "Downloading signed release ${VERSION}..."
curl -fsSL --retry 3 --connect-timeout 20 -o "$WORK_DIR/$STANDALONE_TAR" \
  "https://github.com/${REPO}/releases/download/${TAG}/${STANDALONE_TAR}"
tar -xzf "$WORK_DIR/$STANDALONE_TAR" -C "$WORK_DIR"
BUNDLE="$WORK_DIR/$STANDALONE_BUNDLE"
[ -x "$BUNDLE/bin/h2mp-wizard" ] || die "bundle is missing bin/h2mp-wizard"
say "Verifying bundle signature and artifact integrity..."
"$BUNDLE/bin/h2mp" update verify --bundle "$BUNDLE" --public-key "$PUBFILE" >/dev/null
( cd "$BUNDLE" && sha256sum -c SHA256SUMS >/dev/null )

# ---- build the exact answers for the guided wizard's prompts ----
ANSWERS_FILE="$(mktemp /root/h2mp-answers.XXXXXX)"
chmod 0600 "$ANSWERS_FILE"
{
  printf '%s\n' "$ADMIN_PASSWORD"
  printf '443\n'                       # public panel HTTPS port
  printf '\n'                          # trusted proxy CIDRs: none
} > "$ANSWERS_FILE"

# ---- run the guided installer unattended (only Let's Encrypt staging is opt-in) ----
WIZARD_ARGS=(install --profile "$PROFILE" --bundle "$BUNDLE"
  --public-key "$PUBFILE"
  --apex-domain "$APEX_DOMAIN" --email "$EMAIL_VALUE"
  --yes --dns-method "$DNS_METHOD")
if [ "$DNS_METHOD" = "cloudflare" ]; then
  WIZARD_ARGS+=(--cf-token-fd 3)
fi
if [ -n "$PANEL_SUBDOMAIN" ]; then
  WIZARD_ARGS+=(--panel-label "$PANEL_SUBDOMAIN")
fi
if [ -n "$PUBLIC_IPV4" ]; then
  WIZARD_ARGS+=(--ipv4 "$PUBLIC_IPV4")
fi
if [ -n "$PUBLIC_IPV6" ]; then
  WIZARD_ARGS+=(--ipv6 "$PUBLIC_IPV6")
fi
if [ "$PROFILE" = "control-plane" ]; then
  # Panel-only hosts have no local Agent for the H2MP local firewall apply path;
  # the wizard reports local firewall automation BLOCKED and the operator must
  # open TCP 80/443/8443 in the provider/host firewall.
  WIZARD_ARGS+=(--no-firewall)
fi
if [ "${H2MP_STAGING:-0}" = "1" ]; then
  WIZARD_ARGS+=(--staging)
fi
WIZARD_LOG="$WORK_DIR/wizard.log"
say "Installing H2MP (${PROFILE}) for configuration domain ${APEX_DOMAIN} with ${DNS_METHOD} DNS (this can take a few minutes)..."
set +e
if [ "$DNS_METHOD" = "cloudflare" ]; then
  "$BUNDLE/bin/h2mp-wizard" "${WIZARD_ARGS[@]}" < "$ANSWERS_FILE" 3< "$CF_TOKEN_FILE" | tee "$WIZARD_LOG"
else
  "$BUNDLE/bin/h2mp-wizard" "${WIZARD_ARGS[@]}" < "$ANSWERS_FILE" | tee "$WIZARD_LOG"
fi
WIZARD_RC=${PIPESTATUS[0]}
set -e
if [ "$WIZARD_RC" -ne 0 ]; then
  die "wizard failed (exit ${WIZARD_RC}); fix the reported cause and re-run. State is resumable at /var/lib/h2mp/wizard-state.json"
fi
unset ADMIN_PASSWORD ADMIN_PASSWORD_CONFIRM
PANEL_HOST="$(sed -n 's/^  panel hostname: *\([^ ]*\).*/\1/p' "$WIZARD_LOG" | head -n1 || true)"
if [ -z "$PANEL_HOST" ] && [ -r /var/lib/h2mp/wizard-state.json ]; then
  PANEL_HOST="$(sed -n 's/.*"hostname": *"\([^"]*\)".*/\1/p' /var/lib/h2mp/wizard-state.json | head -n1 || true)"
fi
if [ -z "$PANEL_HOST" ]; then
  if [ -n "$PANEL_SUBDOMAIN" ]; then PANEL_HOST="${PANEL_SUBDOMAIN}.${APEX_DOMAIN}"; else PANEL_HOST="${APEX_DOMAIN}"; fi
fi

cat > /root/h2mp-install-summary.txt <<EOF
H2MP ${VERSION} installation completed
Profile: ${PROFILE}
Configuration/apex domain: ${APEX_DOMAIN}
DNS configuration method: ${DNS_METHOD}
Panel hostname: ${PANEL_HOST}
Panel URL: https://${PANEL_HOST}/
Username: owner
Password: the admin password you entered during installation
Verify: /usr/local/lib/h2mp/h2mp-helper doctor
Services: systemctl status h2mp-helper h2mp-authd h2mp-server h2mp-agent
EOF
chmod 0600 /root/h2mp-install-summary.txt
say "Installation finished!"
if [ "$PROFILE" = "control-plane" ]; then
  printf '\nOpen:      https://%s/\nOnboarding: https://%s/onboarding\nLogin:     owner  (password you entered)\nProfile:   Control Plane only (no local Agent/Core; local firewall BLOCKED, open TCP 80/443/8443 at the provider/host firewall; remote node ports are reconciled on the responsible node)\nVerify:    /usr/local/lib/h2mp/h2mp-helper doctor\n' "$PANEL_HOST" "$PANEL_HOST" >&2
else
  printf '\nOpen:      https://%s/\nOnboarding: https://%s/onboarding\nLogin:     owner  (password you entered)\nProfile:   %s (configuration domain %s)\nVerify:    /usr/local/lib/h2mp/h2mp-helper doctor\n' "$PANEL_HOST" "$PANEL_HOST" "$PROFILE" "$APEX_DOMAIN" >&2
fi
printf '\nNext: open the panel, finish the Setup wizard (Interface, access profile, client user, subscription) and run connectivity diagnostics. Provider/network firewall UDP rules are outside the server and must be opened in your VPS provider panel; H2MP reports them honestly as BLOCKED/NOT VERIFIED.\n' >&2
