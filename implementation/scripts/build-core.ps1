param(
    [string]$SourceRepo = (Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) 'repositories\apernet-hysteria'),
    [string]$OutDir = (Join-Path (Split-Path -Parent $PSScriptRoot) 'dist'),
    [string]$GoToolchain = 'local'
)

$ErrorActionPreference = 'Stop'
$pinCommit = '9e099131c474a699d2c310bab676d0d717c497f0'
$pinVersion = 'v2.14.1'
$expectedSha = 'a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2'
$expectedSize = 25313440
$libVersion = 'github.com/apernet/quic-go/v0.65.1-0.20261109005002-2895f039137a'

if (-not (Test-Path $SourceRepo)) { throw "core source repo not found: $SourceRepo" }
$head = (& git -C $SourceRepo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $head -ne $pinCommit) { throw "pinned core commit mismatch: got $head want $pinCommit" }
$dirty = (& git -C $SourceRepo status --porcelain)
if ($dirty) { throw "pinned core source worktree is not clean" }

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("h2mp-core-build-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $tmp | Out-Null
try {
    $zip = Join-Path $tmp 'src.zip'
    $src = Join-Path $tmp 'src'
    & git -C $SourceRepo archive -o $zip $pinCommit
    if ($LASTEXITCODE -ne 0) { throw "git archive failed" }
    Expand-Archive -Path $zip -DestinationPath $src
    $outBin = Join-Path $OutDir 'hysteria-linux-amd64'
    $ldflags = @(
        '-s', '-w',
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appVersion=$pinVersion",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appDate=2026-12-15T21:57:24Z",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appType=release",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appToolchain=go1.27.3",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appCommit=$pinCommit",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appPlatform=linux",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.appArch=amd64",
        "-X", "github.com/apernet/hysteria/app/v2/cmd.libVersion=$libVersion"
    ) -join ' '
    $oldToolchain = $env:GOTOOLCHAIN
    $oldCGO = $env:CGO_ENABLED
    $oldGOOS = $env:GOOS
    $oldGOARCH = $env:GOARCH
    try {
        $env:GOTOOLCHAIN = $GoToolchain
        $env:CGO_ENABLED = '0'
        $env:GOOS = 'linux'
        $env:GOARCH = 'amd64'
        Push-Location (Join-Path $src 'app')
        try {
            & go build -trimpath -ldflags $ldflags -o $outBin .
            if ($LASTEXITCODE -ne 0) { throw "core build failed (exit $LASTEXITCODE)" }
        } finally { Pop-Location }
    } finally {
        foreach ($pair in @(@('GOTOOLCHAIN', $oldToolchain), @('CGO_ENABLED', $oldCGO), @('GOOS', $oldGOOS), @('GOARCH', $oldGOARCH))) {
            if ($null -eq $pair[1]) { Remove-Item "Env:$($pair[0])" -ErrorAction SilentlyContinue } else { Set-Item "Env:$($pair[0])" $pair[1] }
        }
    }
    $hash = (Get-FileHash $outBin -Algorithm SHA256).Hash.ToLowerInvariant()
    $size = (Get-Item $outBin).Length
    if ($hash -ne $expectedSha -or $size -ne $expectedSize) {
        throw "core artifact mismatch: sha=$hash size=$size expected sha=$expectedSha size=$expectedSize"
    }
    Write-Host "CORE BUILD: PASS"
    Write-Host "source commit: $pinCommit ($pinVersion)"
    Write-Host "artifact: $outBin"
    Write-Host "sha256: $hash"
    Write-Host "size: $size"
}
finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
