#!/usr/bin/env bash
set -euo pipefail
BASE=/mnt/c/Users/X/AppData/Local/Temp/opencode/pgportable
mkdir -p "$BASE"
cd "$BASE"
if [ ! -f pg.jar ]; then
  curl -fsSL -o pg.jar https://repo1.maven.org/maven2/io/zonky/test/postgres/embedded-postgres-binaries-linux-amd64/16.2.0/embedded-postgres-binaries-linux-amd64-16.2.0.jar
fi
ls -lh pg.jar
python3 - <<'PY'
import zipfile
z = zipfile.ZipFile('pg.jar')
print('\n'.join(z.namelist()[:20]))
PY
