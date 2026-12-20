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
    Write-Host "== cross-compile Linux M6 binaries and tests =="
    & go build -o (Join-Path $dist 'h2mp-authd') ./cmd/h2mp-authd
    if ($LASTEXITCODE -ne 0) { throw "h2mp-authd build failed" }
    & go build -o (Join-Path $dist 'h2mp-agent') ./cmd/h2mp-agent
    if ($LASTEXITCODE -ne 0) { throw "h2mp-agent build failed" }
    & go build -o (Join-Path $dist 'h2mp-server') ./cmd/h2mp-server
    if ($LASTEXITCODE -ne 0) { throw "h2mp-server build failed" }
    & go build -o (Join-Path $dist 'h2mp-helper') ./cmd/h2mp-helper
    if ($LASTEXITCODE -ne 0) { throw "h2mp-helper build failed" }
    & go test -c -o (Join-Path $dist 'authd.test') ./internal/authd
    if ($LASTEXITCODE -ne 0) { throw "authd.test build failed" }
    & go test -c -o (Join-Path $dist 'helper.test') ./internal/helper
    if ($LASTEXITCODE -ne 0) { throw "helper.test build failed" }
} finally {
    if ($null -eq $oldGOOS) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $oldGOOS }
    if ($null -eq $oldGOARCH) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $oldGOARCH }
    if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCGO }
}

Write-Host "== WSL Linux portable M6 authd tests (snapshot/PKI/daemon isolation) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/authd.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M6 Linux portable tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL root M6 integration tests (real pinned Core + authd + Agent + helper + systemd) =="
& wsl -u root bash -lc 'cd /mnt/d/Project/hy/implementation; H2MP_M6_ROOT_TESTS=1 H2MP_M5_CORE_BIN=/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64 ./dist/helper.test -test.v -test.run "^TestM6" -test.count=1 -test.timeout=240s'
if ($LASTEXITCODE -ne 0) { throw "M6 root integration tests failed (exit $LASTEXITCODE)" }

Write-Host "M6 LINUX TESTS: PASS"
