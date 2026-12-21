$ErrorActionPreference = 'Continue'
$env:WSL_UTF8 = '1'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $dist | Out-Null

$oldGOOS = $env:GOOS
$oldGOARCH = $env:GOARCH
$oldCGO = $env:CGO_ENABLED
try {
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    Write-Host "== cross-compile Linux M9 test binaries =="
    foreach ($pair in @(
        @('sqlite.test', './internal/store/sqlite'),
        @('postgres.test', './internal/store/postgres'),
        @('crypto.test', './internal/crypto'),
        @('api.test', './internal/api'),
        @('app.test', './internal/app'),
        @('backup.test', './internal/backup'),
        @('schedule.test', './internal/schedule'),
        @('monitor.test', './internal/monitor'),
        @('logging.test', './internal/logging'),
        @('web.test', './internal/web'),
        @('server.test', './internal/server'),
        @('cli.test', './internal/cli'),
        @('clientconfig.test', './internal/clientconfig')
    )) {
        & go test -c -o (Join-Path $dist $pair[0]) $pair[1]
        if ($LASTEXITCODE -ne 0) { throw "$($pair[0]) build failed" }
    }
} finally {
    if ($null -eq $oldGOOS) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $oldGOOS }
    if ($null -eq $oldGOARCH) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $oldGOARCH }
    if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCGO }
}

Write-Host "== WSL Linux SQLite M9 migration, backup/restore and full contracts =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/sqlite.test -test.v -test.run ''TestSQLiteM9|TestSQLiteContractSuite|TestSQLiteM8|TestSQLiteM7|TestSQLiteMigrationLifecycle'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 Linux SQLite tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M9 backup archive, cron, monitor, logging and embedded SPA tests =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/backup.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 backup tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/schedule.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 cron tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/monitor.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 monitor tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/logging.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 logging tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/web.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 embedded SPA tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M9 API + full M0-M8 regression tests (SQLite) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/api.test -test.v -test.run ''TestM9'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 Linux API tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/api.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux full API regression tests failed (exit $LASTEXITCODE)" }
Write-Host "== WSL Linux M9 app + server + CLI/clientconfig regression tests (SQLite) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/app.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 Linux app tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/server.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M9 Linux server tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/cli.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux CLI regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/clientconfig.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux clientconfig regression tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL PostgreSQL 16.2 M9 migration + full store contracts + M0-M8 regressions =="
& wsl bash /mnt/d/Project/hy/research/m2-evidence/run_m2_linux_tests.sh
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL/M9 contract tests failed (exit $LASTEXITCODE)" }

Write-Host "M9 LINUX TESTS: PASS"
exit 0