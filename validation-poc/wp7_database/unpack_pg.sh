#!/usr/bin/env bash
set -euo pipefail
BASE=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable
cd "$BASE"
if [ ! -f postgres-linux-x86_64.txz ]; then
  python3 - <<'PY'
import zipfile
with zipfile.ZipFile('pg.jar') as z:
    with z.open('postgres-linux-x86_64.txz') as src, open('postgres-linux-x86_64.txz', 'wb') as dst:
        dst.write(src.read())
PY
fi
rm -rf pg && mkdir -p pg
tar -xJf postgres-linux-x86_64.txz -C pg
ls pg/bin | head -20
./pg/bin/postgres --version || true
ldd ./pg/bin/postgres | head -30 || true
