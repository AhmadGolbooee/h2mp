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
    Write-Host "== cross-compile Linux M3 helper tests =="
    & go test -c -o (Join-Path $dist 'helper.test') ./internal/helper
    if ($LASTEXITCODE -ne 0) { throw "helper.test build failed" }
    Write-Host "== cross-compile M2 regression binaries =="
    & go test -c -o (Join-Path $dist 'sqlite.test') ./internal/store/sqlite
    if ($LASTEXITCODE -ne 0) { throw "sqlite.test build failed" }
    & go test -c -o (Join-Path $dist 'crypto.test') ./internal/crypto
    if ($LASTEXITCODE -ne 0) { throw "crypto.test build failed" }
    & go test -c -o (Join-Path $dist 'postgres.test') ./internal/store/postgres
    if ($LASTEXITCODE -ne 0) { throw "postgres.test build failed" }
} finally {
    if ($null -eq $oldGOOS) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $oldGOOS }
    if ($null -eq $oldGOARCH) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $oldGOARCH }
    if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCGO }
}

Write-Host "== WSL root M3 helper integration tests (systemd + nftables + peercred) =="
& wsl -u root bash -lc 'cd /mnt/d/Project/hy/implementation; H2MP_M3_ROOT_TESTS=1 ./dist/helper.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M3 root integration tests failed (exit $LASTEXITCODE)" }

Write-Host "== M2 Linux regression suite =="
& wsl bash /mnt/d/Project/hy/research/m2-evidence/run_m2_linux_tests.sh
if ($LASTEXITCODE -ne 0) { throw "M2 Linux regression suite failed (exit $LASTEXITCODE)" }

Write-Host "M3 LINUX TESTS: PASS"