$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

Write-Host "== M0 static constraints / secret / provenance / layout =="
& go test ./internal/testutil -run 'TestM[01](RequiredLayout|StaticConstraints|SecretScan|Provenance)$' -count=1 -v
if ($LASTEXITCODE -ne 0) { throw "static checks failed (exit $LASTEXITCODE)" }
Write-Host "STATIC: PASS"
