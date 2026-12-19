param(
    [string]$ManifestDir = ""
)

$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if ($ManifestDir -ne "") {
    $resolved = (Resolve-Path -Path $ManifestDir).Path
    $old = $env:H2MP_M0_MANIFEST_DIR
    $env:H2MP_M0_MANIFEST_DIR = $resolved
    $rc = 0
    try {
        & go test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v
        $rc = $LASTEXITCODE
    }
    finally {
        if ($null -eq $old) { Remove-Item Env:H2MP_M0_MANIFEST_DIR -ErrorAction SilentlyContinue }
        else { Set-Item Env:H2MP_M0_MANIFEST_DIR $old }
    }
    if ($rc -ne 0) { throw "manifest verification failed (exit $rc)" }
}
else {
    & go test ./internal/release -count=1 -v
    if ($LASTEXITCODE -ne 0) { throw "release package tests failed (exit $LASTEXITCODE)" }
}

Write-Host "MANIFEST-VERIFY: PASS"
