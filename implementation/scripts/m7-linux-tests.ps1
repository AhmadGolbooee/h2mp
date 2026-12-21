$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $dist | Out-Null

Write-Host "== reproducible pinned Core build =="
& powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-core.ps1')
if ($LASTEXITCODE -ne 0) { throw "core build failed" }

$oldGOOS = $env:GOOS
$oldGOARCH = $env:GOARCH
$oldCGO = $env:CGO_ENABLED
try {
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    Write-Host "== cross-compile Linux M7 binaries and tests =="
    foreach ($pair in @(
        @('h2mp-agent', './cmd/h2mp-agent'),
        @('h2mp-authd', './cmd/h2mp-authd'),
        @('h2mp-server', './cmd/h2mp-server'),
        @('h2mp-helper', './cmd/h2mp-helper')
    )) {
        & go build -o (Join-Path $dist $pair[0]) $pair[1]
        if ($LASTEXITCODE -ne 0) { throw "$($pair[0]) build failed" }
    }
    foreach ($pair in @(
        @('authd.test', './internal/authd'),
        @('helper.test', './internal/helper'),
        @('postgres.test', './internal/store/postgres'),
        @('sqlite.test', './internal/store/sqlite'),
        @('crypto.test', './internal/crypto')
    )) {
        & go test -c -o (Join-Path $dist $pair[0]) $pair[1]
        if ($LASTEXITCODE -ne 0) { throw "$($pair[0]) build failed" }
    }
} finally {
    if ($null -eq $oldGOOS) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $oldGOOS }
    if ($null -eq $oldGOARCH) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $oldGOARCH }
    if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCGO }
}

Write-Host "== WSL Linux portable M7 authd tests (snapshot/quota/IPC/ledger/daemon) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/authd.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M7 Linux portable authd tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL root M7 E2E (real pinned Core + authd + Agent + helper + systemd) =="
& wsl -u root bash -lc 'cd /mnt/d/Project/hy/implementation; H2MP_M7_ROOT_TESTS=1 H2MP_M5_CORE_BIN=/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64 ./dist/helper.test -test.v -test.run "^TestM7" -test.count=1 -test.timeout=300s'
if ($LASTEXITCODE -ne 0) { throw "M7 root E2E tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL PostgreSQL 16.2 contract suite + M6->M7 migration (SQLite/PostgreSQL) =="
& wsl bash /mnt/d/Project/hy/research/m2-evidence/run_m2_linux_tests.sh
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL/M7 contract tests failed (exit $LASTEXITCODE)" }

Write-Host "M7 LINUX TESTS: PASS"
