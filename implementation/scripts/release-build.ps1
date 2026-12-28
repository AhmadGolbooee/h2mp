param(
    [string]$Version = $(if ($env:H2MP_RELEASE_VERSION) { $env:H2MP_RELEASE_VERSION } else { '1.0.0-m13.8' }),
    [string]$Channel = $(if ($env:H2MP_RELEASE_CHANNEL) { $env:H2MP_RELEASE_CHANNEL } else { 'standalone' }),
    [string]$OutputRoot = "",
    [string]$SigningKeyFile = "",
    [string]$CoreBinary = "",
    [string]$MinVersion = $(if ($env:H2MP_MIN_VERSION) { $env:H2MP_MIN_VERSION } else { '1.0.0-m10' }),
    [switch]$AllowDirty,
    [switch]$SkipTar
)

$ErrorActionPreference = 'Stop'
if ($Channel -ne 'standalone' -and $Channel -ne 'agent') { throw 'Channel must be standalone or agent' }
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if ($SigningKeyFile -eq "") { $SigningKeyFile = $env:H2MP_RELEASE_SIGNING_KEY_FILE }
if ($SigningKeyFile -eq "") { throw "H2MP_RELEASE_SIGNING_KEY_FILE or -SigningKeyFile is required (never commit the private key)" }
if (-not (Test-Path $SigningKeyFile)) { throw "signing key file not found: $SigningKeyFile" }

$commit = (& git rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $commit -eq "") { throw "unable to determine git commit" }
$dirty = ((& git status --porcelain -- .) | Out-String).Trim()
if ($dirty -ne "" -and -not $AllowDirty -and $env:H2MP_ALLOW_DIRTY -ne "1") {
    throw "working tree is dirty; commit changes or set H2MP_ALLOW_DIRTY=1 for non-release test builds"
}
$dirtyFlag = if ($dirty -ne "") { "true" } else { "false" }

$buildDate = $env:H2MP_BUILD_DATE
if (-not $buildDate) {
    if ($env:SOURCE_DATE_EPOCH) {
        $buildDate = [DateTimeOffset]::FromUnixTimeSeconds([int64]$env:SOURCE_DATE_EPOCH).UtcDateTime.ToString('yyyy-MM-ddTHH:mm:ssZ')
    } else {
        $epoch = (& git show -s --format=%ct $commit).Trim()
        $buildDate = [DateTimeOffset]::FromUnixTimeSeconds([int64]$epoch).UtcDateTime.ToString('yyyy-MM-ddTHH:mm:ssZ')
    }
}
if (-not $CoreBinary) { $CoreBinary = Join-Path $root 'dist\hysteria-linux-amd64' }
if (-not (Test-Path $CoreBinary)) {
    Write-Host "== pinned Core binary missing; building reproducibly =="
    & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'build-core.ps1')
    if ($LASTEXITCODE -ne 0) { throw "pinned Core build failed" }
}
$coreInfo = Get-Item $CoreBinary
$coreHash = (Get-FileHash $CoreBinary -Algorithm SHA256).Hash.ToLowerInvariant()
if ($coreHash -ne 'a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2' -or $coreInfo.Length -ne 25313440) {
    throw "Core binary hash/size mismatch: $coreHash/$($coreInfo.Length)"
}

if (-not $OutputRoot) { $OutputRoot = Join-Path $root 'dist\release' }
New-Item -ItemType Directory -Force -Path $OutputRoot | Out-Null
if ($Channel -eq 'agent') { $name = "h2mp-agent-$Version-linux-amd64"; $bins = @('h2mp', 'h2mp-agent', 'h2mp-helper', 'h2mp-authd', 'h2mp-wizard'); $units = @('h2mp-helper.service', 'h2mp-agent.service', 'h2mp-authd.service', 'h2mp-instance@.service') } else { $name = "h2mp-$Version-linux-amd64"; $bins = @('h2mp', 'h2mp-server', 'h2mp-agent', 'h2mp-helper', 'h2mp-authd', 'h2mp-wizard'); $units = @('h2mp-helper.service', 'h2mp-server.service', 'h2mp-agent.service', 'h2mp-authd.service', 'h2mp-instance@.service') }
$bundle = Join-Path $OutputRoot $name
if (Test-Path $bundle) { Remove-Item -Recurse -Force $bundle }
foreach ($d in @('bin', 'core', 'units', 'docs')) { New-Item -ItemType Directory -Force -Path (Join-Path $bundle $d) | Out-Null }
if ($Channel -eq 'standalone') { New-Item -ItemType Directory -Force -Path (Join-Path $bundle 'website\cloud-panah') | Out-Null }

$ldflags = @(
    '-s', '-w',
    '-X', "h2mp.local/h2mp/internal/version.Version=$Version",
    '-X', "h2mp.local/h2mp/internal/version.Commit=$commit",
    '-X', "h2mp.local/h2mp/internal/version.Date=$buildDate",
    '-X', "h2mp.local/h2mp/internal/version.Dirty=false"
) -join ' '

$oldGOOS = $env:GOOS; $oldGOARCH = $env:GOARCH; $oldCGO = $env:CGO_ENABLED; $oldToolchain = $env:GOTOOLCHAIN
try {
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'; $env:GOTOOLCHAIN = 'local'
    foreach ($bin in $bins) {
        $out = Join-Path $bundle "bin\$bin"
        $binLdflags = $ldflags
        if ($bin -eq 'h2mp-wizard') { $binLdflags = "$ldflags -X main.version=$Version" }
        & go build -trimpath -buildvcs=false -ldflags $binLdflags -o $out "./cmd/$bin"
        if ($LASTEXITCODE -ne 0) { throw "release build failed for $bin" }
    }
} finally {
    foreach ($pair in @(@('GOOS', $oldGOOS), @('GOARCH', $oldGOARCH), @('CGO_ENABLED', $oldCGO), @('GOTOOLCHAIN', $oldToolchain))) {
        if ($null -eq $pair[1]) { Remove-Item "Env:$($pair[0])" -ErrorAction SilentlyContinue } else { Set-Item "Env:$($pair[0])" $pair[1] }
    }
}
Copy-Item -Force $CoreBinary (Join-Path $bundle 'core\hysteria-linux-amd64')
foreach ($unitName in $units) { Copy-Item -Force (Join-Path $root "internal\helper\units\$unitName") (Join-Path $bundle 'units') }
if ($Channel -eq 'standalone') {
    $siteSource = Join-Path (Split-Path -Parent $root) 'cloud-panah'
    foreach ($siteFile in @('index.html', 'styles.css', 'app.js')) {
        Copy-Item -Force (Join-Path $siteSource $siteFile) (Join-Path $bundle "website\cloud-panah\$siteFile")
    }
}
Copy-Item -Force (Join-Path $root 'docs\provenance-and-dependencies.md') (Join-Path $bundle 'docs\DEPENDENCY-INVENTORY.md')
if (Test-Path (Join-Path $root 'docs\release-notes-m13.md')) {
    Copy-Item -Force (Join-Path $root 'docs\release-notes-m13.md') (Join-Path $bundle 'docs\RELEASE-NOTES.md')
} elseif (Test-Path (Join-Path $root 'docs\release-notes-m11.md')) {
    Copy-Item -Force (Join-Path $root 'docs\release-notes-m11.md') (Join-Path $bundle 'docs\RELEASE-NOTES.md')
} else {
    Set-Content -Path (Join-Path $bundle 'docs\RELEASE-NOTES.md') -Value "# H2MP $Version Standalone Release`n`nCommit: $commit`nBuild date: $buildDate`nCore: v2.14.1 ($coreHash)`n"
}

# Build info / SBOM traceability (Go module inventory from the pinned module graph).
$buildInfo = New-Object System.Collections.Generic.List[string]
$buildInfo.Add("version=$Version")
$buildInfo.Add("commit=$commit")
$buildInfo.Add("build_date=$buildDate")
$buildInfo.Add("dirty=$dirtyFlag")
$buildInfo.Add("core_version=v2.14.1")
$buildInfo.Add("core_commit=9e099131c474a699d2c310bab676d0d717c497f0")
$buildInfo.Add("core_sha256=$coreHash")
$buildInfo.Add("core_size=$($coreInfo.Length)")
foreach ($bin in $bins) {
    $mods = & go version -m (Join-Path $bundle "bin\$bin") 2>&1
    if ($LASTEXITCODE -ne 0) { throw "go version -m failed for $bin" }
    $buildInfo.Add("")
    $buildInfo.Add("[$bin]")
    # Normalize the absolute build output path so BUILD-INFO is independent of
    # the output directory and reproducible across clean builds.
    $buildInfo.AddRange([string[]]($mods | ForEach-Object { $_.ToString().Replace((Join-Path $bundle "bin\$bin"), "bin/$bin") }))
}
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText((Join-Path $bundle 'docs\BUILD-INFO.txt'), (($buildInfo -join "`n") + "`n"), $utf8NoBom)

$modules = @()
$modLines = & go list -m all 2>&1
if ($LASTEXITCODE -ne 0) { throw "go list -m all failed" }
foreach ($line in $modLines) {
    $text = $line.ToString().Trim()
    if ($text -eq "" -or $text -like 'h2mp.local/h2mp*') { continue }
    $parts = $text -split '\s+'
    if ($parts.Count -ge 2) { $modules += [ordered]@{ name = $parts[0]; version = $parts[1] } }
}
$sbom = [ordered]@{
    schema = 'h2mp-sbom-v1'
    product = $(if ($Channel -eq 'agent') { 'H2MP Agent' } else { 'H2MP Standalone' })
    version = $Version
    commit = $commit
    build_date = $buildDate
    modules = $modules
    core = [ordered]@{
        name = 'apernet/hysteria'; version = 'v2.14.1'; commit = '9e099131c474a699d2c310bab676d0d717c497f0'
        sha256 = $coreHash; size = $coreInfo.Length; license = 'MIT (upstream notices recorded in docs/DEPENDENCY-INVENTORY.md)'
    }
}
$sbomText = (($sbom | ConvertTo-Json -Depth 6) -replace "`r`n", "`n")
[System.IO.File]::WriteAllText((Join-Path $bundle 'sbom.json'), ($sbomText + "`n"), $utf8NoBom)

$env:H2MP_RELEASE_VERSION = $Version
$env:H2MP_BUILD_DATE = $buildDate
& go run ./scripts/release-tool sign `
    --dir $bundle --version $Version --commit $commit --build-date $buildDate `
    --min-version $MinVersion --channel $Channel --key-file $SigningKeyFile
if ($LASTEXITCODE -ne 0) { throw "release bundle signing failed" }
$pubKey = [System.IO.Path]::ChangeExtension($SigningKeyFile, '.pub')
if (-not (Test-Path $pubKey)) { throw "matching public key file not found next to signing key: $pubKey" }
New-Item -ItemType File -Force -Path (Join-Path $bundle 'public.key') | Out-Null
Copy-Item -Force $pubKey (Join-Path $bundle 'public.key')
& go run ./scripts/release-tool verify --dir $bundle --public-key $pubKey
if ($LASTEXITCODE -ne 0) { throw "release bundle verification failed" }

if (-not $SkipTar) {
    $epoch = [DateTimeOffset]::Parse($buildDate).ToUnixTimeSeconds()
    $tarPath = Join-Path $OutputRoot "$name.tar.gz"
    & go run ./scripts/release-tool archive --dir $bundle --out $tarPath --mtime "$epoch"
    if ($LASTEXITCODE -ne 0) { throw "deterministic tar.gz archive step failed" }
}
Write-Host "RELEASE BUILD: PASS"
Write-Host "bundle: $bundle"
Write-Host "version: $Version commit: $commit date: $buildDate dirty: $dirtyFlag"
$manifestHash = (Get-FileHash (Join-Path $bundle 'manifest.json') -Algorithm SHA256).Hash.ToLowerInvariant()
Write-Host "manifest_sha256: $manifestHash"
if (Test-Path (Join-Path $OutputRoot "$name.tar.gz")) {
    Write-Host "tar_sha256: $((Get-FileHash (Join-Path $OutputRoot "$name.tar.gz") -Algorithm SHA256).Hash.ToLowerInvariant())"
}
