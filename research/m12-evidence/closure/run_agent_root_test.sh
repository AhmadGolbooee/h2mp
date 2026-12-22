set -euo pipefail
rm -rf /tmp/m12-agent-root-test
mkdir -p /tmp/m12-agent-root-test && chmod 700 /tmp/m12-agent-root-test
tar -xzf /mnt/c/Users/X/AppData/Local/Temp/opencode/m12-agent-release/h2mp-agent-1.0.0-m12-linux-amd64.tar.gz -C /tmp/m12-agent-root-test
B=/tmp/m12-agent-root-test/h2mp-agent-1.0.0-m12-linux-amd64
openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/m12-agent-root-test/ca.key -out /tmp/m12-agent-root-test/ca.pem -days 1 -subj /CN=127.0.0.1 >/dev/null 2>&1
python3 -c 'import secrets; print(secrets.token_hex(32))' > /tmp/m12-agent-root-test/enroll.token
chmod 600 /tmp/m12-agent-root-test/enroll.token /tmp/m12-agent-root-test/ca.key
"$B/bin/h2mp-helper" install --mode agent --bundle "$B" --public-key "$B/public.key" --control-plane-url https://127.0.0.1:18443 --cp-ca-file /tmp/m12-agent-root-test/ca.pem --enrollment-token-file /tmp/m12-agent-root-test/enroll.token --start=false --json > /tmp/m12-agent-root-test/install.json
cat /tmp/m12-agent-root-test/install.json
test ! -e /usr/local/lib/h2mp/h2mp-server
test ! -e /etc/systemd/system/h2mp-server.service
test -f /usr/local/lib/h2mp/h2mp-agent
test -f /etc/h2mp/agent.json
stat -c '%a %U:%G %n' /etc/h2mp/agent.json /var/lib/h2mp-agent/enroll.token /var/lib/h2mp-agent/tls /usr/local/lib/h2mp/h2mp-agent /etc/systemd/system/h2mp-agent.service
python3 - <<'PY'
import json
cfg=json.load(open('/etc/h2mp/agent.json'))
assert cfg['mode']=='remote' and cfg['control_plane_url']=='https://127.0.0.1:18443'
assert cfg['tls_key_file']=='/var/lib/h2mp-agent/tls/agent.key'
print('CONFIG_OK')
PY
/usr/local/lib/h2mp/h2mp-helper uninstall --mode agent --purge-config --purge-data --remove-users --confirm-purge --json
test ! -e /usr/local/lib/h2mp/h2mp-agent
test ! -e /etc/h2mp/agent.json
test ! -e /etc/systemd/system/h2mp-agent.service
echo REAL_AGENT_ONLY_INSTALL_UNINSTALL_PASS