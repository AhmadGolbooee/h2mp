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
    Write-Host "== cross-compile Linux M10 test binaries =="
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
        @('clientconfig.test', './internal/clientconfig'),
        @('helper.test', './internal/helper')
    )) {
        & go test -c -o (Join-Path $dist $pair[0]) $pair[1]
        if ($LASTEXITCODE -ne 0) { throw "$($pair[0]) build failed" }
    }
} finally {
    if ($null -eq $oldGOOS) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $oldGOOS }
    if ($null -eq $oldGOARCH) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $oldGOARCH }
    if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCGO }
}

Write-Host "== WSL Linux SQLite M10 migration, backup/restore and full contracts =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/sqlite.test -test.v -test.run ''TestSQLiteM10|TestSQLiteM9|TestSQLiteContractSuite|TestSQLiteM8|TestSQLiteM7|TestSQLiteMigrationLifecycle'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M10 Linux SQLite tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M10 API/app/clientconfig/embedded-SPA tests =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/api.test -test.v -test.run ''TestM10'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M10 Linux API tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/app.test -test.v -test.run ''TestM10'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M10 Linux app tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/clientconfig.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M10 Linux clientconfig tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/web.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M10 Linux embedded SPA tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M0-M10 full API/app/server/CLI regression tests (SQLite) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/api.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux full API regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/app.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux full app regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/server.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux server regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/cli.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux CLI regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/backup.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux backup regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/schedule.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux schedule regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/monitor.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux monitor regression tests failed (exit $LASTEXITCODE)" }
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/logging.test -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "Linux logging regression tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL PostgreSQL 16.2 M10 migration + full store contracts + M0-M9 regressions =="
& wsl bash /mnt/d/Project/hy/research/m2-evidence/run_m2_linux_tests.sh
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL/M10 contract tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL isolated netns root M10 firewall range/redirect/rollback test =="
& wsl -u root bash -lc 'cd /mnt/d/Project/hy/implementation && H2MP_M3_ROOT_TESTS=1 unshare -n ./dist/helper.test -test.v -test.run ''^TestM10RootFirewallPortRangePreservesUnrelated$'' -test.count=1' 2>$null
if ($LASTEXITCODE -ne 0) { throw "M10 root firewall test failed (exit $LASTEXITCODE)" }
Write-Host "M10 root firewall test: PASS"

Write-Host "== WSL two-namespace real pinned Core port-hopping E2E =="
& wsl -u root bash /mnt/d/Project/hy/research/m10-evidence/run_m10_core_hopping_e2e.sh 2>$null
if ($LASTEXITCODE -ne 0) { throw "M10 real pinned Core hopping E2E failed (exit $LASTEXITCODE)" }
Write-Host "M10 real pinned Core hopping E2E: PASS"

Write-Host "M10 LINUX TESTS: PASS"
exit 0
