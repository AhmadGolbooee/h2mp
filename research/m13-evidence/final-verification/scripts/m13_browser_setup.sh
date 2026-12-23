#!/bin/bash
# Install M13 on disposable Ubuntu 24.04 WSL and seed the UI E2E fixture.
set -euo pipefail
umask 077
REPO=/mnt/d/Project/hy
EVID="$REPO/research/m13-evidence/final-verification"
WORK=/var/tmp/m13-browser
BUNDLE_TGZ=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/build-a/h2mp-1.0.0-m13-linux-amd64.tar.gz
PUB=/mnt/c/Users/X/AppData/Local/Temp/opencode/m13-release/keys/release-signing.pub
OWNER_PASSWORD='M13-Browser-Owner-2026!'
FIXED="h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service"
INSTANCE_UNIT="h2mp-instance@e2e-node.service"

if [ "$(id -u)" != "0" ]; then echo "must run as root" >&2; exit 1; fi
if [ ! -d /run/systemd/system ]; then echo "systemd not running" >&2; exit 1; fi
# reset any existing installation
for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u); do
  systemctl stop "$u" >/dev/null 2>&1 || true; systemctl disable "$u" >/dev/null 2>&1 || true
done
rm -f /etc/systemd/system/h2mp*.service /etc/systemd/system/multi-user.target.wants/h2mp*.service
systemctl daemon-reload >/dev/null 2>&1 || true
/usr/sbin/nft delete table inet h2mp >/dev/null 2>&1 || true
rm -rf /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /run/h2mp /run/h2mp-authd /run/h2mp-agent /usr/local/lib/h2mp /usr/local/bin/h2mp
for u in h2mp-agent h2mp-authd hysteria h2mp; do userdel "$u" >/dev/null 2>&1 || true; done
for g in h2mp-agent h2mp-authd hysteria h2mp; do groupdel "$g" >/dev/null 2>&1 || true; done
rm -rf "$WORK"; mkdir -p "$WORK/bundle"; chmod 700 "$WORK"
tar -xzf "$BUNDLE_TGZ" -C "$WORK/bundle"
BUNDLE_DIR=$(find "$WORK/bundle" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
[ -n "$BUNDLE_DIR" ] || { echo "bundle directory missing" >&2; exit 1; }
cp "$PUB" "$WORK/release.pub"; chmod 644 "$WORK/release.pub"
: > "$WORK/admin.secret"; chmod 600 "$WORK/admin.secret"
"$BUNDLE_DIR/bin/h2mp-helper" install --bundle "$BUNDLE_DIR" --public-key "$WORK/release.pub" --secret-fd 3 --json > "$WORK/install.json" 3>"$WORK/admin.secret"
ADMIN_SECRET=$(tr -d '\r\n' < "$WORK/admin.secret")
H2MP=/usr/local/bin/h2mp
export H2MP_CONFIG="$WORK/cli.json"
printf '%s' "$ADMIN_SECRET" | "$H2MP" --output json auth login --url http://127.0.0.1:8080 --username owner --password-stdin >/dev/null
export H2MP_CURRENT_PASSWORD="$ADMIN_SECRET" H2MP_NEW_PASSWORD="$OWNER_PASSWORD"
"$H2MP" --output json auth change-password --current-env H2MP_CURRENT_PASSWORD --new-env H2MP_NEW_PASSWORD >/dev/null
printf '%s' "$OWNER_PASSWORD" | "$H2MP" --output json auth login --username owner --password-stdin >/dev/null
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
cat > "$DIR/template.json" <<'JSON'
{"name":"e2e","server":"vpn.example.com","alpn":["h3"]}
JSON
INST_JSON=$("$H2MP" --output json instance create --name e2e-node --config-file "$DIR/instance.yaml")
INST_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["instance"]["id"])' <<<"$INST_JSON")
"$H2MP" --output json config apply --instance "$INST_ID" --generation 1 --yes --wait > "$DIR/config-apply.json"
for i in $(seq 1 80); do systemctl is-active --quiet "$INSTANCE_UNIT" && break; sleep 0.25; done
systemctl is-active --quiet "$INSTANCE_UNIT" || { echo "instance unit not active" >&2; exit 1; }
PROF_JSON=$("$H2MP" --output json profile create --name "E2E Default" --description "E2E access profile" --template-file "$DIR/template.json" --formats uri,clash,singbox,json --instance-ids "$INST_ID" --default)
PROF_ID=$(python3 -c 'import json,sys; print(json.loads(sys.stdin.read())["id"])' <<<"$PROF_JSON")
"$H2MP" --output json user create --username alice --display-name Alice --profile-id "$PROF_ID" --secret-fd 3 > "$DIR/user.json" 3> "$DIR/alice.secret"
chmod 600 "$DIR/alice.secret"
printf '%s\n' "$OWNER_PASSWORD" > "$WORK/owner-password"; chmod 600 "$WORK/owner-password"
echo "M13 BROWSER FIXTURE READY"
