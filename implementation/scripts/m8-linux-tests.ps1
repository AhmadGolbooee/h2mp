$ErrorActionPreference = 'Continue'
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
    Write-Host "== cross-compile Linux M8 CLI binary and tests =="
    & go build -o (Join-Path $dist 'h2mp') ./cmd/h2mp
    if ($LASTEXITCODE -ne 0) { throw "h2mp build failed" }
    foreach ($pair in @(
        @('cli.test', './internal/cli'),
        @('api.test', './internal/api'),
        @('clientconfig.test', './internal/clientconfig'),
        @('sqlite.test', './internal/store/sqlite'),
        @('postgres.test', './internal/store/postgres'),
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

Write-Host "== WSL Linux CLI binary smoke =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/h2mp version && ./dist/h2mp version --json && ./dist/h2mp --help >/dev/null'
if ($LASTEXITCODE -ne 0) { throw "Linux CLI smoke failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M8 CLI integration + POSIX 0600 checks =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/cli.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M8 Linux CLI tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M8 clientconfig renderer/QR/fixture tests =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/clientconfig.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M8 Linux clientconfig tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux M8 API tests (SQLite) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/api.test -test.v -test.run ''TestM8|TestOpenAPI'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M8 Linux API tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL Linux SQLite M8 migration/backup + contracts =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/sqlite.test -test.v -test.run ''TestSQLiteContractSuite|TestSQLiteM8|TestSQLiteM7|TestSQLiteMigrationLifecycle'' -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M8 Linux SQLite tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL PostgreSQL 16.2 contract suite + M7->M8 migration =="
& wsl bash /mnt/d/Project/hy/research/m2-evidence/run_m2_linux_tests.sh
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL/M8 contract tests failed (exit $LASTEXITCODE)" }

Write-Host "M8 LINUX TESTS: PASS"
