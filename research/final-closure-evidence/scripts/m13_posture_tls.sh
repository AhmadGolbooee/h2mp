#!/bin/bash
# M13 fresh-install posture + TLS/port scan (disposable WSL2 Ubuntu 24.04 root).
set -euo pipefail
umask 077
REPO=/mnt/d/Project/hy
EVID="$REPO/research/final-closure-evidence"
WORK=/var/tmp/m13-posture
SERVER_BIN=/mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release/build/h2mp-1.0.0-m13-linux-amd64/bin/h2mp-server
BUNDLE_TGZ=/mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release/build/h2mp-1.0.0-m13-linux-amd64.tar.gz
PUB=/mnt/c/Users/X/AppData/Local/Temp/opencode/final-closure-release/keys/release-signing.pub
NS=h2mp-m13-posture-ns
VETH_HOST=10.240.0.1
VETH_NS=10.240.0.2
VETH_IF=h13p-host
VETH_PEER=h13p-ns
TLSTMP=/tmp/m13-posture-tls
PORT=18443
FIXED="h2mp-authd.service h2mp-server.service h2mp-helper.service h2mp-agent.service"
LOG="$EVID/posture-tls-port-scan.log"
exec > >(tee "$LOG") 2>&1

section() { echo; echo "===== $* ====="; }
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
cleanup() {
  set +e
  if [ -f "$TLSTMP/tls.pid" ]; then kill "$(cat "$TLSTMP/tls.pid" 2>/dev/null)" 2>/dev/null || true; fi
  if [ -d "$TLSTMP" ]; then ip netns exec "$NS" runuser -u x -- bash -c "pkill -f '$TLSTMP/h2mp-server' 2>/dev/null || true"; fi
  ip link del "$VETH_IF" 2>/dev/null || true
  ip netns del "$NS" 2>/dev/null || true
  if [ -x /usr/local/lib/h2mp/h2mp-helper ]; then
    /usr/local/lib/h2mp/h2mp-helper uninstall --purge-config --purge-data --remove-users --confirm-purge --json >/dev/null 2>&1 || true
  fi
  ip link del "$VETH_IF" 2>/dev/null || true
  ip netns del "$NS" 2>/dev/null || true
  rm -rf "$TLSTMP" 2>/dev/null || true
  for u in $(systemctl list-units --all --plain --no-legend 'h2mp-*' 2>/dev/null | awk '{print $1}' | sort -u); do
    systemctl stop "$u" >/dev/null 2>&1 || true; systemctl disable "$u" >/dev/null 2>&1 || true
  done
  rm -f /etc/systemd/system/h2mp*.service /etc/systemd/system/multi-user.target.wants/h2mp*.service
  systemctl daemon-reload >/dev/null 2>&1 || true
  /usr/sbin/nft delete table inet h2mp >/dev/null 2>&1 || true
  rm -rf /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd /run/h2mp /run/h2mp-authd /run/h2mp-agent /usr/local/lib/h2mp /usr/local/bin/h2mp
  for u in h2mp-agent h2mp-authd hysteria h2mp; do userdel "$u" >/dev/null 2>&1 || true; done
  for g in h2mp-agent h2mp-authd hysteria h2mp; do groupdel "$g" >/dev/null 2>&1 || true; done
  rm -rf "$WORK"
}
trap cleanup EXIT
if [ "$(id -u)" != "0" ]; then echo "must run as root" >&2; exit 1; fi
cleanup
mkdir -p "$WORK/bundle"; chmod 700 "$WORK"

section "Fresh install M13 candidate"
tar -xzf "$BUNDLE_TGZ" -C "$WORK/bundle"
BDIR=$(find "$WORK/bundle" -mindepth 1 -maxdepth 1 -type d -name 'h2mp-*' | head -n1)
[ -n "$BDIR" ] || fail "bundle missing"
cp "$PUB" "$WORK/release.pub"; chmod 644 "$WORK/release.pub"
: > "$WORK/admin.secret"; chmod 600 "$WORK/admin.secret"
"$BDIR/bin/h2mp-helper" install --bundle "$BDIR" --public-key "$WORK/release.pub" --secret-fd 3 --json > "$WORK/install.json" 3>"$WORK/admin.secret"
python3 - "$WORK/install.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); assert d["version"]=="1.0.0-m13" and d["services_started"], d
print("PASS: fresh signed install version=1.0.0-m13")
PY
for u in $FIXED; do
  for i in $(seq 1 60); do systemctl is-active --quiet "$u" && break; sleep 0.5; done
  systemctl is-active --quiet "$u" || fail "$u not active"
done
curl -fsS http://127.0.0.1:8080/healthz >/dev/null
pass "fresh install services active and loopback panel healthz 200"

section "Posture: listeners, modes, doctor, no default credentials, update check disabled"
LISTEN=$(ss -lntup 2>/dev/null || true)
H2MP_LISTEN=$(printf '%s\n' "$LISTEN" | grep -E 'h2mp|hysteria' || true)
echo "$H2MP_LISTEN"
if printf '%s\n' "$H2MP_LISTEN" | awk 'NF>=5 {print $5}' | grep -Ev '^(127\.0\.0\.1:|\[::1\]:)' | grep -q .; then
  fail "fresh install exposed non-loopback listener"
fi
printf '%s\n' "$H2MP_LISTEN" | grep -q '127.0.0.1:8080' || fail "panel loopback listener not found"
pass "port scan: only loopback 127.0.0.1:8080 TCP listener for H2MP; no wildcard/public listeners"

for item in \
  "/etc/h2mp 751 root:root" "/etc/h2mp/instances 750 root:hysteria" "/etc/h2mp/certs 700 root:root" \
  "/etc/h2mp/agent.json 600 h2mp-agent:h2mp-agent" "/etc/h2mp-authd 750 h2mp-authd:h2mp" \
  "/etc/h2mp-authd/authd.json 600 h2mp-authd:h2mp" "/var/lib/h2mp 700 h2mp:h2mp" \
  "/var/lib/h2mp/master.key 600 h2mp:h2mp" "/var/lib/h2mp/h2mp.db 600 h2mp:h2mp" \
  "/var/lib/h2mp-agent 700 h2mp-agent:h2mp-agent" "/var/lib/h2mp-authd 700 h2mp-authd:h2mp"; do
  read -r path mode owner_group <<< "$item"
  want="$mode $owner_group"
  got=$(stat -c '%a %U:%G' "$path" 2>/dev/null || true)
  [ "$got" = "$want" ] || fail "custody $path got '$got' want '$want'"
done
WORLD=$(find /etc/h2mp /etc/h2mp-authd /var/lib/h2mp /var/lib/h2mp-agent /var/lib/h2mp-authd -xdev -type f -perm -0004 2>/dev/null | grep -vE '/(config\.yaml|fullchain\.pem|ca\.pem|install\.json)$' || true)
[ -z "$WORLD" ] || fail "world-readable secret-like files: $WORLD"
/usr/local/lib/h2mp/h2mp-helper doctor --json > "$WORK/doctor.json"
python3 - "$WORK/doctor.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1])); bad=[c for c in d["checks"] if not c["ok"]]
assert d["ok"] and not bad, bad
print("PASS: doctor all %d checks ok" % len(d["checks"]))
PY
grep -q -- '--disable-update-check' /etc/systemd/system/h2mp-instance@.service || fail "core update check arg missing"
grep -q 'HYSTERIA_DISABLE_UPDATE_CHECK=1' /etc/systemd/system/h2mp-instance@.service || fail "core update check env missing"
pass "file/dir modes 0700/0600/0640 and service users/doctor verified; Core update-check disabled by arg+env"

# Fresh install must not contain a known/default credential string; bootstrap value is random TTY/secret-fd only.
ADMIN_SECRET=$(tr -d '\r\n' < "$WORK/admin.secret")
[ "${#ADMIN_SECRET}" -ge 20 ] || fail "bootstrap secret too short"
if journalctl -u h2mp-authd -u h2mp-server -u h2mp-helper -u h2mp-agent --no-pager -o cat 2>/dev/null | grep -Fq -- "$ADMIN_SECRET"; then fail "bootstrap secret leaked to journal"; fi
pass "bootstrap secret high-entropy and absent from journal logs"

section "TLS scan (isolated netns non-loopback panel)"
ip netns add "$NS"
ip link add "$VETH_IF" type veth peer name "$VETH_PEER"
ip link set "$VETH_PEER" netns "$NS"
ip addr add "$VETH_HOST/24" dev "$VETH_IF"
ip link set "$VETH_IF" up
ip netns exec "$NS" ip addr add "$VETH_NS/24" dev "$VETH_PEER"
ip netns exec "$NS" ip link set lo up
ip netns exec "$NS" ip link set "$VETH_PEER" up
rm -rf "$TLSTMP"; mkdir -p "$TLSTMP"; chmod 755 "$TLSTMP"; chown x:x "$TLSTMP"
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$TLSTMP/tls.key" -out "$TLSTMP/tls.crt" -days 2 \
  -subj "/CN=$VETH_NS" -addext "subjectAltName=IP:$VETH_NS,DNS:localhost" >/dev/null 2>&1
chmod 600 "$TLSTMP/tls.key"; chmod 644 "$TLSTMP/tls.crt"; chown x:x "$TLSTMP/tls.key" "$TLSTMP/tls.crt"
cp "$SERVER_BIN" "$TLSTMP/h2mp-server"; chmod 755 "$TLSTMP/h2mp-server"
chown -R x:x "$TLSTMP"
ip netns exec "$NS" runuser -u x -- "$TLSTMP/h2mp-server" keygen --path "$TLSTMP/master.key" >/dev/null
ip netns exec "$NS" runuser -u x -- "$TLSTMP/h2mp-server" bootstrap --db "$TLSTMP/h2mp.db" --master-key "$TLSTMP/master.key" > "$TLSTMP/boot.out" 2> "$TLSTMP/boot.err"
ip netns exec "$NS" runuser -u x -- bash -c "echo \$\$ > '$TLSTMP/tls.pid'; exec '$TLSTMP/h2mp-server' serve --listen '$VETH_NS:$PORT' --tls-cert '$TLSTMP/tls.crt' --tls-key '$TLSTMP/tls.key' --http-redirect '$VETH_NS:18444' --db '$TLSTMP/h2mp.db' --master-key '$TLSTMP/master.key'" > "$TLSTMP/server.log" 2>&1 &
for i in $(seq 1 80); do
  if curl -fsS --cacert "$TLSTMP/tls.crt" "https://$VETH_NS:$PORT/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -fsS --cacert "$TLSTMP/tls.crt" "https://$VETH_NS:$PORT/healthz" >/dev/null || { cat "$TLSTMP/server.log" >&2; fail "TLS server did not start"; }
# TLS 1.0/1.1 must fail; TLS 1.2/1.3 succeeds and HSTS is present.
for proto in tls1 tls1_1; do
  if timeout 8 openssl s_client -connect "$VETH_NS:$PORT" -"$proto" -brief </dev/null >/dev/null 2>&1; then
    fail "TLS $proto handshake unexpectedly succeeded"
  fi
done
pass "TLS 1.0/1.1 handshakes rejected"
python3 - "$VETH_NS" "$PORT" "$TLSTMP/tls.crt" <<'PY'
import http.client, json, socket, ssl, sys
host, port, ca = sys.argv[1], int(sys.argv[2]), sys.argv[3]
ctx = ssl.create_default_context(cafile=ca)
# Force maximum TLS 1.2 to verify 1.2 works, then default TLS to observe negotiated version.
for label, setup in [("tls1.2", lambda c: setattr(c, "maximum_version", ssl.TLSVersion.TLSv1_2)), ("default", lambda c: None)]:
    c = ssl.create_default_context(cafile=ca); setup(c)
    conn = socket.create_connection((host, port), timeout=5)
    tls = c.wrap_socket(conn, server_hostname=host)
    ver = tls.version()
    tls.sendall(b"GET /healthz HTTP/1.1\r\nHost: " + host.encode() + b"\r\nConnection: close\r\n\r\n")
    data = b""
    while True:
        chunk = tls.recv(4096)
        if not chunk: break
        data += chunk
    tls.close()
    head = data.decode(errors="replace").split("\r\n\r\n", 1)[0]
    assert head.startswith("HTTP/1.1 200"), head
    assert "Strict-Transport-Security: max-age=31536000" in head, head
    assert "X-Content-Type-Options: nosniff" in head, head
    assert "Content-Security-Policy:" in head, head
    print(f"PASS: {label} negotiated {ver}, healthz 200, HSTS/security headers present")
# Plain HTTP to the TLS port must not serve a success response.
s = socket.create_connection((host, port), timeout=5)
s.sendall(b"GET /healthz HTTP/1.1\r\nHost: " + host.encode() + b"\r\nConnection: close\r\n\r\n")
raw = s.recv(1024).decode(errors="replace")
s.close()
assert not raw.startswith("HTTP/1.1 200"), raw[:100]
print("PASS: plaintext HTTP to TLS port did not return success")
PY
pass "TLS 1.2+ with HSTS/security headers verified; plaintext request to TLS port rejected"
REDIR=$(curl -sS -o /dev/null -w "%{http_code} %{redirect_url}" "http://$VETH_NS:18444/healthz?x=1")
[ "$REDIR" = "308 https://$VETH_NS/healthz?x=1" ] || fail "HTTP-to-HTTPS redirect status/location unexpected: $REDIR"
pass "HTTP redirect listener returned 308 to https://host/path and never served credentials"

TCP_SCAN=$(python3 "$EVID/scripts/m13_port_scan.py" "$VETH_NS")
echo "TCP_SCAN $TCP_SCAN"
python3 - "$VETH_NS" "$PORT" "$TCP_SCAN" <<'PY'
import json,sys
host, port, raw = sys.argv[1], int(sys.argv[2]), sys.argv[3]
d=json.loads(raw)
ports=d["open_tcp_ports"]
assert ports==[port, 18444], f"unexpected open TCP ports on isolated TLS target: {ports} (expected [{port}, 18444])"
print(f"PASS: full TCP scan 1-65535 on {host} shows only intended panel TLS port {port} and redirect port 18444")
PY
NETNS_LISTEN=$(ip netns exec "$NS" ss -lntup 2>/dev/null || true)
if printf '%s\n' "$NETNS_LISTEN" | grep -E ':(8080|20000|29001|18445)\b' | grep -vE '127\.0\.0\.1|\[::1\]' | grep -q .; then
  echo "$NETNS_LISTEN"; fail "unexpected non-loopback management/stats listener in TLS netns"
fi
pass "no public stats/authd/agent/helper listeners in isolated namespace"

# Non-loopback plain HTTP must be refused at startup.
set +e
PLAIN_OUT=$(timeout 10 ip netns exec "$NS" runuser -u x -- "$TLSTMP/h2mp-server" serve --listen "$VETH_NS:18446" --db "$TLSTMP/plain.db" --master-key "$TLSTMP/master.key" 2>&1)
PLAIN_RC=$?
set -e
if [ $PLAIN_RC -eq 0 ]; then fail "non-loopback plain HTTP server started"; fi
printf '%s' "$PLAIN_OUT" | grep -q "non-loopback plain HTTP" || { echo "$PLAIN_OUT"; fail "missing non-loopback plain HTTP refusal"; }
pass "non-loopback plain HTTP listener refused at startup"

section "Static no-insecure/default-credential/source scan"
cd "$REPO/implementation"
runuser -u x -- env PATH="/opt/go/bin:$PATH" GOMODCACHE=/mnt/c/Users/X/go/pkg/mod GOCACHE=/home/x/.cache/go-build \
  go test -count=1 ./internal/testutil -run 'TestM[01](RequiredLayout|StaticConstraints|SecretScan|Provenance)$' > "$EVID/posture-static-scan.log" 2>&1
if grep -RInE --include='*.go' 'InsecureSkipVerify[[:space:]]*:[[:space:]]*true' internal cmd 2>/dev/null | grep -v '_test.go' | grep -q .; then
  fail "static scan found InsecureSkipVerify: true outside tests"
fi
if grep -RInE --include='*.yaml' --include='*.yml' --include='*.json' 'skip-cert-verify[[:space:]]*:[[:space:]]*true' internal/helper/units cmd scripts 2>/dev/null | grep -q .; then
  fail "static scan found skip-cert-verify: true in template/config"
fi
if grep -RInE --include='*.go' --include='*.sh' --include='*.ps1' --include='*.ts' --include='*.vue' 'password[[:space:]]*=[[:space:]]*["'\''](admin|password|changeme|123456)' internal cmd scripts ../implementation/web/src 2>/dev/null | grep -v '_test.go' | grep -q .; then
  fail "static scan found hard-coded default password pattern"
fi
if grep -RInE --include='*.go' --include='*.sh' --include='*.ps1' --include='*.ts' --include='*.go' -- '--no-check-certificate|curl[^#\\n]*\\|[[:space:]]*(ba)?sh|wget[^#\\n]*\\|[[:space:]]*(ba)?sh' internal cmd scripts 2>/dev/null | grep -v '_test.go' | grep -q .; then
  fail "static scan found insecure remote script execution pattern"
fi
pass "static constraints/secret/provenance scan clean; no insecure transport, remote-script or default-credential patterns"

section "Cleanup"
cleanup
echo "M13 POSTURE/TLS/PORT SCAN: PASS"
