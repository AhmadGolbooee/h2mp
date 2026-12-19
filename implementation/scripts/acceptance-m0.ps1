param([switch]$NoBuild)

$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$goExe = (Get-Command go).Source

function Fail([string]$Message) { throw "M0 ACCEPTANCE FAIL: $Message" }
function Assert-True([bool]$Condition, [string]$Message) {
    if (-not $Condition) { Fail $Message }
}

function Invoke-Proc {
    param(
        [string]$FilePath,
        [string[]]$Arguments,
        [string]$WorkingDirectory = $root
    )
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $FilePath
    $quoted = @()
    foreach ($a in $Arguments) {
        if ($a -match '[\s"]') { $quoted += '"' + ($a -replace '"', '\"') + '"' }
        else { $quoted += $a }
    }
    $psi.Arguments = ($quoted -join ' ')
    $psi.WorkingDirectory = $WorkingDirectory
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true
    $p = New-Object System.Diagnostics.Process
    $p.StartInfo = $psi
    [void]$p.Start()
    $out = $p.StandardOutput.ReadToEnd()
    $err = $p.StandardError.ReadToEnd()
    $p.WaitForExit()
    return [pscustomobject]@{ ExitCode = $p.ExitCode; StdOut = $out; StdErr = $err }
}

function Assert-VersionJson([string]$JsonText, [string]$Label, [string]$ExpectedOS) {
    $json = $JsonText | ConvertFrom-Json
    $names = @('version', 'commit', 'date', 'dirty', 'go_version', 'os', 'arch')
    $actual = @($json.PSObject.Properties | ForEach-Object { $_.Name })
    Assert-True ($actual.Count -eq $names.Count) "$Label unexpected field count: $($actual -join ',')"
    foreach ($name in $names) {
        Assert-True ($actual -contains $name) "$Label missing JSON field $name"
        $value = [string]$json.PSObject.Properties[$name].Value
        Assert-True (-not [string]::IsNullOrWhiteSpace($value)) "$Label empty JSON field $name"
    }
    Assert-True ([string]$json.version -eq '0.0.0-m0') "$Label unexpected version $($json.version)"
    Assert-True ([string]$json.os -eq $ExpectedOS) "$Label unexpected os $($json.os)"
    Assert-True ([string]$json.arch -eq 'amd64') "$Label unexpected arch $($json.arch)"
}

if (-not $NoBuild) {
    Write-Host "== building M0 artifacts =="
    & "$PSScriptRoot\build.ps1"
    if ($LASTEXITCODE -ne 0) { Fail "build failed" }
}

$dist = Join-Path $root 'dist'
$linuxBin = Join-Path $dist 'h2mp'
$winBin = Join-Path $dist 'h2mp.exe'

Write-Host "== AC1: build artifacts =="
Assert-True (Test-Path $linuxBin) "missing dist/h2mp"
Assert-True (Test-Path $winBin) "missing dist/h2mp.exe"
Assert-True (Test-Path (Join-Path $dist 'manifest.json')) "missing dist/manifest.json"
Assert-True (Test-Path (Join-Path $dist 'manifest.sig')) "missing dist/manifest.sig"
Assert-True (Test-Path (Join-Path $dist 'public.key')) "missing dist/public.key"
$verMod = Invoke-Proc $goExe @('version', '-m', $linuxBin) $root
Assert-True ($verMod.ExitCode -eq 0) "go version -m failed: $($verMod.StdErr)"
Assert-True ($verMod.StdOut -match 'h2mp\.local/h2mp') "go version -m missing module path"
Assert-True ($verMod.StdOut -match 'trimpath') "binary was not built with -trimpath"
Write-Host ("AC1: PASS" + "`n" + $verMod.StdOut.Trim())

Write-Host "== AC2: version output =="
$winVersion = Invoke-Proc $winBin @('version', '--json') $root
Assert-True ($winVersion.ExitCode -eq 0) "windows version --json exited $($winVersion.ExitCode): $($winVersion.StdErr)"
Assert-VersionJson $winVersion.StdOut 'windows version --json' 'windows'

$winText = Invoke-Proc $winBin @('version') $root
Assert-True ($winText.ExitCode -eq 0) "windows version text exited $($winText.ExitCode)"
Assert-True ($winText.StdOut -match 'h2mp version 0\.0\.0-m0') "windows version text unexpected: $($winText.StdOut)"

$wsl = Get-Command wsl.exe -ErrorAction SilentlyContinue
Assert-True ($null -ne $wsl) "wsl.exe not available; Linux binary runtime check cannot be performed"
$rootPosix = '/mnt/' + $root.Substring(0, 1).ToLower() + ($root.Substring(2) -replace '\\', '/')
$wslPath = "$rootPosix/dist/h2mp"
$linuxVersion = Invoke-Proc $wsl.Source @('-e', $wslPath, 'version', '--json') $root
Assert-True ($linuxVersion.ExitCode -eq 0) "linux version --json exited $($linuxVersion.ExitCode): $($linuxVersion.StdErr)"
Assert-VersionJson $linuxVersion.StdOut 'linux version --json' 'linux'
Write-Host "AC2: PASS"

Write-Host "== AC3: CLI behavior and no side effects =="
$work = Join-Path ([System.IO.Path]::GetTempPath()) ('h2mp-m0-accept-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
try {
    $help = Invoke-Proc $winBin @('--help') $work
    Assert-True ($help.ExitCode -eq 0) "--help exited $($help.ExitCode)"
    Assert-True ($help.StdOut -match '(?m)^\s*version\s') "--help does not list version"
    Assert-True ($help.StdErr -eq '') "--help wrote stderr: $($help.StdErr)"

    $unknown = Invoke-Proc $winBin @('definitely-not-a-command') $work
    Assert-True ($unknown.ExitCode -eq 2) "unknown command exited $($unknown.ExitCode), want 2"
    Assert-True ($unknown.StdOut -eq '') "unknown command wrote stdout"
    Assert-True ($unknown.StdErr -match 'unknown command "definitely-not-a-command"') "unknown command stderr unexpected"
    Assert-True ($unknown.StdErr -match 'Usage:') "unknown command missing usage"

    $bogusOpt = Invoke-Proc $winBin @('version', '--bogus') $work
    Assert-True ($bogusOpt.ExitCode -eq 2) "unknown option exited $($bogusOpt.ExitCode), want 2"
    Assert-True ($bogusOpt.StdOut -eq '') "unknown option wrote stdout"
    Assert-True ($bogusOpt.StdErr -match 'unknown option') "unknown option stderr unexpected"

    $files = @(Get-ChildItem -Force $work)
    Assert-True ($files.Count -eq 0) "CLI created unexpected files: $($files.Name -join ',')"
    Write-Host "AC3: PASS"
}
finally {
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}

Write-Host "== AC4: config/redaction and logging tests =="
& $goExe test ./internal/config ./internal/logging -count=1 -v
Assert-True ($LASTEXITCODE -eq 0) "config/logging tests failed"
Write-Host "AC4: PASS"

Write-Host "== AC5: manifest verification =="
& $goExe test ./internal/release -count=1 -v
Assert-True ($LASTEXITCODE -eq 0) "release package tests failed"
$oldManifestDir = $env:H2MP_M0_MANIFEST_DIR
$env:H2MP_M0_MANIFEST_DIR = $dist
try {
    & $goExe test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v
    Assert-True ($LASTEXITCODE -eq 0) "generated manifest verification failed"
}
finally {
    if ($null -eq $oldManifestDir) { Remove-Item Env:H2MP_M0_MANIFEST_DIR -ErrorAction SilentlyContinue }
    else { Set-Item Env:H2MP_M0_MANIFEST_DIR $oldManifestDir }
}

$tamperWork = Join-Path ([System.IO.Path]::GetTempPath()) ('h2mp-m0-tamper-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tamperWork | Out-Null
try {
    Copy-Item (Join-Path $dist 'manifest.json') $tamperWork
    Copy-Item (Join-Path $dist 'manifest.sig') $tamperWork
    Copy-Item (Join-Path $dist 'public.key') $tamperWork
    $manifestPath = Join-Path $tamperWork 'manifest.json'
    $original = [System.IO.File]::ReadAllText($manifestPath)
    $tampered = $original -replace '"artifact":"[^"]*"', '"artifact":"h2mp-tampered"'
    Assert-True ($tampered -ne $original) "tamper replacement did not change manifest"
    [System.IO.File]::WriteAllText($manifestPath, $tampered, (New-Object System.Text.UTF8Encoding($false)))
    $env:H2MP_M0_MANIFEST_DIR = $tamperWork
    $tamperLines = & $goExe test ./internal/release -run '^TestVerifyGeneratedArtifacts$' -count=1 -v 2>&1
    $tamperRc = $LASTEXITCODE
    $tamperText = ($tamperLines | Out-String)
    Assert-True ($tamperRc -ne 0) "tampered manifest unexpectedly passed verification"
    Assert-True ($tamperText -match 'invalid manifest signature') "tampered manifest failure did not report invalid signature"
    Write-Host "AC5 tampered manifest rejected: PASS"
}
finally {
    if ($null -eq $oldManifestDir) { Remove-Item Env:H2MP_M0_MANIFEST_DIR -ErrorAction SilentlyContinue }
    else { Set-Item Env:H2MP_M0_MANIFEST_DIR $oldManifestDir }
    Remove-Item -Recurse -Force $tamperWork -ErrorAction SilentlyContinue
}
Write-Host "AC5: PASS"

Write-Host "== AC7/AC6 static constraints, secret scan, provenance =="
& "$PSScriptRoot\static-check.ps1"
Assert-True ($LASTEXITCODE -eq 0) "static checks failed"
Write-Host "AC7: PASS"

Write-Host "== AC8: deliberately broken test must fail the gate =="
$brokenRoot = Join-Path ([System.IO.Path]::GetTempPath()) ('h2mp-m0-broken-' + [guid]::NewGuid().ToString('N'))
try {
    Copy-Item -Path $root -Destination $brokenRoot -Recurse -Force
    $brokenTest = Join-Path $brokenRoot 'internal/cli/broken_test.go'
    $brokenContent = "package cli_test`n`nimport `"testing`"`n`nfunc TestDeliberateFailure(t *testing.T) {`n`tt.Fatal(`"intentional failure for M0 gate verification`")`n}`n"
    [System.IO.File]::WriteAllText($brokenTest, $brokenContent, (New-Object System.Text.UTF8Encoding($false)))
    $broken = Invoke-Proc $goExe @('test', './internal/cli', '-run', 'TestDeliberateFailure', '-count=1') $brokenRoot
    $brokenText = $broken.StdOut + "`n" + $broken.StdErr
    Assert-True ($broken.ExitCode -ne 0) "deliberately broken test unexpectedly passed"
    Assert-True ($brokenText -match 'intentional failure') "deliberately broken test output missing marker"
    Write-Host "AC8 deliberate failing test rejected: PASS"
}
finally {
    Remove-Item -Recurse -Force $brokenRoot -ErrorAction SilentlyContinue
}

Write-Host "M0 ACCEPTANCE: PASS"
