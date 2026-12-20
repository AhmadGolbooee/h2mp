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
    Write-Host "== cross-compile Linux M4 tests =="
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

Write-Host "== WSL Linux portable M4 tests (agent + agentgw) =="
& wsl bash -lc 'cd /mnt/d/Project/hy/implementation; ./dist/agent.test -test.v -test.count=1 && ./dist/agentgw.test -test.v -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M4 Linux portable tests failed (exit $LASTEXITCODE)" }

Write-Host "== WSL root M4 integration tests (real SO_PEERCRED + helper + agentgw + agent) =="
& wsl -u root bash -lc 'cd /mnt/d/Project/hy/implementation; H2MP_M4_ROOT_TESTS=1 ./dist/helper.test -test.v -test.run "^TestM4" -test.count=1'
if ($LASTEXITCODE -ne 0) { throw "M4 root integration tests failed (exit $LASTEXITCODE)" }

Write-Host "M4 LINUX TESTS: PASS"
