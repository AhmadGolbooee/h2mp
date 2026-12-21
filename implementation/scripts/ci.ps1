param([switch]$RequireRace)

$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Invoke-Native-Check([string]$Label, [scriptblock]$Action) {
    Write-Host ""
    Write-Host "== $Label =="
    & $Action
}

Write-Host "== gofmt -l . =="
$fmtOutput = & gofmt -l .
if ($LASTEXITCODE -ne 0) { throw "gofmt failed (exit $LASTEXITCODE)" }
if ($fmtOutput) {
    $fmtOutput | ForEach-Object { Write-Host $_ }
    throw "gofmt found unformatted files"
}
Write-Host "AC6 format: PASS"

Write-Host ""
Write-Host "== go vet ./... =="
& go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed (exit $LASTEXITCODE)" }
Write-Host "AC6 vet: PASS"

Write-Host ""
Write-Host "== go test -count=1 ./... =="
& go test -count=1 ./...
if ($LASTEXITCODE -ne 0) { throw "go test failed (exit $LASTEXITCODE)" }
Write-Host "AC6 unit/integration tests: PASS"

Write-Host ""
Write-Host "== go test -race ./... =="
$oldCGO = $env:CGO_ENABLED
$env:CGO_ENABLED = '1'
$raceLines = & go test -race ./... 2>&1
$raceRc = $LASTEXITCODE
$raceText = ($raceLines | Out-String)
if ($raceRc -eq 0) {
    Write-Host $raceText
    Write-Host "AC6 race: PASS"
}
elseif ($raceText -match 'C compiler|requires cgo|cgo:') {
    Write-Host $raceText
    Write-Host "AC6 race: NOT VERIFIED - Go race detector requires a C compiler (gcc) not available in this environment"
    if ($RequireRace) { throw "race detector unavailable and -RequireRace was set" }
}
else {
    Write-Host $raceText
    throw "go test -race failed (exit $raceRc)"
}
if ($null -eq $oldCGO) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { Set-Item Env:CGO_ENABLED $oldCGO }

Write-Host ""
Write-Host "== fuzz short seed run =="
& go test '-run=^$' -fuzz=FuzzDecodeManifest -fuzztime=2s ./internal/release
if ($LASTEXITCODE -ne 0) { throw "short fuzz run failed (exit $LASTEXITCODE)" }
& go test '-run=^$' -fuzz=FuzzCompileNeverEscapesTypedModel -fuzztime=2s ./internal/network
if ($LASTEXITCODE -ne 0) { throw "network firewall fuzz run failed (exit $LASTEXITCODE)" }
& go test '-run=^$' -fuzz=FuzzM10DomainAndEmailValidators -fuzztime=2s ./internal/domain
if ($LASTEXITCODE -ne 0) { throw "domain validator fuzz run failed (exit $LASTEXITCODE)" }
Write-Host "AC6 fuzz seed: PASS"

Write-Host ""
& "$PSScriptRoot\static-check.ps1"
if ($LASTEXITCODE -ne 0) { throw "static checks failed" }
Write-Host "AC6 static/secret/provenance: PASS"
Write-Host "AC7 provenance: PASS"

Write-Host ""
& "$PSScriptRoot\build.ps1"
if ($LASTEXITCODE -ne 0) { throw "build failed" }

Write-Host ""
& "$PSScriptRoot\acceptance-m0.ps1" -NoBuild
if ($LASTEXITCODE -ne 0) { throw "M0 acceptance failed" }

Write-Host ""
Write-Host "CI: PASS"
