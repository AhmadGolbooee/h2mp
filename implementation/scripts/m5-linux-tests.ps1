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
    Write-Host "== cross-compile Linux M5 tests =="
    & go test -c -o (Join-Path $dist 'core.test') ./internal/core
    if ($LASTEXITCODE -ne 0) { throw "core.test build failed" }
    & go test -c -o (Join-Path $dist 'agent.test') ./internal/agent
    if ($LASTEXITCODE -ne 0) { throw "agent.test build failed" }
    & go test -c -o (Join-Path $dist 'agentgw.test') ./internal/agentgw
    if ($LASTEXITCODE -ne 0) { throw "agentgw.test build failed" }
    & go test -c -o (Join-Path $dist 'helper.test') ./internal/helper
    if ($LASTEXITCODE -ne 0) { throw "helper.test build failed" }
} finally {
    if ($null -eq $oldGOOS) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $oldGOOS }
    if ($null -eq $oldGOARCH) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $oldGOARCH }
    if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $oldCGO }
}

Write-Host "== WSL Linux portable M5 tests (core + agent + agentgw) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; H2MP_M5_CORE_BIN=/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64 ./dist/core.test -test.v -test.count=1 && ./dist/agent.test -test.v -test.count=1 && ./dist/agentgw.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M5 Linux portable tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL root M5 integration tests (real pinned Core binary + systemd + helper + agent) =="
& wsl -u root bash -lc 'cd /mnt/d/Project/hy/implementation; H2MP_M5_ROOT_TESTS=1 H2MP_M5_CORE_BIN=/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64 ./dist/helper.test -test.v -test.run "^TestM5" -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M5 root integration tests failed (exit $LASTEXITCODE)" }

Write-Host "M5 LINUX TESTS: PASS"
