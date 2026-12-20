$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$version = if ($env:H2MP_BUILD_VERSION) { $env:H2MP_BUILD_VERSION } else { '0.0.0-m0' }
$commit = if ($env:H2MP_BUILD_COMMIT) { $env:H2MP_BUILD_COMMIT } else { 'unknown' }
$date = if ($env:H2MP_BUILD_DATE) { $env:H2MP_BUILD_DATE } else { (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ') }
$dirty = if ($env:H2MP_BUILD_DIRTY) { $env:H2MP_BUILD_DIRTY } else { 'false' }

$ldflags = "-X h2mp.local/h2mp/internal/version.Version=$version -X h2mp.local/h2mp/internal/version.Commit=$commit -X h2mp.local/h2mp/internal/version.Date=$date -X h2mp.local/h2mp/internal/version.Dirty=$dirty"
$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $dist | Out-Null

$oldGOOS = $env:GOOS
$oldGOARCH = $env:GOARCH
$oldCGO = $env:CGO_ENABLED
$oldArtifact = $env:H2MP_RELEASE_ARTIFACT
$oldOut = $env:H2MP_RELEASE_OUT
$oldReleaseVersion = $env:H2MP_RELEASE_VERSION
$oldManifestDir = $env:H2MP_M0_MANIFEST_DIR

function Restore-EnvVar([string]$Name, $OldValue) {
    if ($null -eq $OldValue) {
        Remove-Item "Env:$Name" -ErrorAction SilentlyContinue
    } else {
        Set-Item "Env:$Name" $OldValue
    }
}

try {
    $winBin = Join-Path $dist 'h2mp.exe'
    $linuxBin = Join-Path $dist 'h2mp'
    $winServer = Join-Path $dist 'h2mp-server.exe'
    $linuxServer = Join-Path $dist 'h2mp-server'
    $winHelper = Join-Path $dist 'h2mp-helper.exe'
    $linuxHelper = Join-Path $dist 'h2mp-helper'
    $winAgent = Join-Path $dist 'h2mp-agent.exe'
    $linuxAgent = Join-Path $dist 'h2mp-agent'
    $winAuthd = Join-Path $dist 'h2mp-authd.exe'
    $linuxAuthd = Join-Path $dist 'h2mp-authd'

    Write-Host "== build windows/amd64 =="
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    & go build -trimpath -ldflags $ldflags -o $winBin ./cmd/h2mp
    if ($LASTEXITCODE -ne 0) { throw "windows build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $winServer ./cmd/h2mp-server
    if ($LASTEXITCODE -ne 0) { throw "windows server build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $winHelper ./cmd/h2mp-helper
    if ($LASTEXITCODE -ne 0) { throw "windows helper build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $winAgent ./cmd/h2mp-agent
    if ($LASTEXITCODE -ne 0) { throw "windows agent build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $winAuthd ./cmd/h2mp-authd
    if ($LASTEXITCODE -ne 0) { throw "windows authd build failed (exit $LASTEXITCODE)" }

    Write-Host "== build linux/amd64 =="
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    & go build -trimpath -ldflags $ldflags -o $linuxBin ./cmd/h2mp
    if ($LASTEXITCODE -ne 0) { throw "linux build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $linuxServer ./cmd/h2mp-server
    if ($LASTEXITCODE -ne 0) { throw "linux server build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $linuxHelper ./cmd/h2mp-helper
    if ($LASTEXITCODE -ne 0) { throw "linux helper build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $linuxAgent ./cmd/h2mp-agent
    if ($LASTEXITCODE -ne 0) { throw "linux agent build failed (exit $LASTEXITCODE)" }
    & go build -trimpath -ldflags $ldflags -o $linuxAuthd ./cmd/h2mp-authd
    if ($LASTEXITCODE -ne 0) { throw "linux authd build failed (exit $LASTEXITCODE)" }

    Restore-EnvVar 'GOOS' $oldGOOS
    Restore-EnvVar 'GOARCH' $oldGOARCH
    Restore-EnvVar 'CGO_ENABLED' $oldCGO

    Write-Host "== generate placeholder manifest (ephemeral test key only) =="
    $env:H2MP_RELEASE_ARTIFACT = $linuxBin
    $env:H2MP_RELEASE_OUT = $dist
    $env:H2MP_RELEASE_VERSION = $version
    & go test ./internal/release -run '^TestPlaceholderArtifactsForBuiltBinary$' -count=1 -v
    if ($LASTEXITCODE -ne 0) { throw "placeholder manifest generation failed (exit $LASTEXITCODE)" }

    Write-Host "== verify generated placeholder manifest =="
    $env:H2MP_M0_MANIFEST_DIR = $dist
    & go test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v
    if ($LASTEXITCODE -ne 0) { throw "generated manifest verification failed (exit $LASTEXITCODE)" }

    Write-Host "BUILD: PASS"
    Write-Host "artifacts: $winBin , $linuxBin , $winServer , $linuxServer , $winHelper , $linuxHelper , $winAgent , $linuxAgent , $winAuthd , $linuxAuthd , $dist/manifest.json , $dist/manifest.sig , $dist/public.key"
}
finally {
    Restore-EnvVar 'GOOS' $oldGOOS
    Restore-EnvVar 'GOARCH' $oldGOARCH
    Restore-EnvVar 'CGO_ENABLED' $oldCGO
    Restore-EnvVar 'H2MP_RELEASE_ARTIFACT' $oldArtifact
    Restore-EnvVar 'H2MP_RELEASE_OUT' $oldOut
    Restore-EnvVar 'H2MP_RELEASE_VERSION' $oldReleaseVersion
    Restore-EnvVar 'H2MP_M0_MANIFEST_DIR' $oldManifestDir
}
