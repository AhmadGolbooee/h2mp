param(
    [string]$BundleTar = "",
    [string]$PublicKey = "",
    [string]$SigningKey = "",
    [string]$EvidenceDir = "",
    [switch]$SkipBrowser,
    [switch]$SkipReboot
)

$ErrorActionPreference = 'Stop'
$env:WSL_UTF8 = '1'
$root = Split-Path -Parent $PSScriptRoot
$repo = Split-Path -Parent $root
Set-Location $root

if (-not $BundleTar) { $BundleTar = Join-Path $root 'dist\release\h2mp-1.0.0-m11-linux-amd64.tar.gz' }
if (-not $SigningKey) { $SigningKey = $env:H2MP_RELEASE_SIGNING_KEY_FILE }
if (-not $SigningKey) { throw "SigningKey or H2MP_RELEASE_SIGNING_KEY_FILE is required (disposable test key only)" }
if (-not (Test-Path $SigningKey)) { throw "signing key not found: $SigningKey" }
if (-not $PublicKey) { $PublicKey = [System.IO.Path]::ChangeExtension($SigningKey, '.pub') }
if (-not (Test-Path $PublicKey)) { throw "public key not found: $PublicKey" }
if (-not (Test-Path $BundleTar)) { throw "release bundle tar not found: $BundleTar" }
if (-not $EvidenceDir) { $EvidenceDir = Join-Path $repo 'research\m11-evidence\logs' }
New-Item -ItemType Directory -Force -Path $EvidenceDir | Out-Null

function To-WslPath([string]$p) {
    $full = [System.IO.Path]::GetFullPath($p) -replace '\\', '/'
    return '/mnt/' + $full.Substring(0, 1).ToLowerInvariant() + $full.Substring(2)
}

function Invoke-WslLog([string]$label, [string]$command, [switch]$AllowFailure, [switch]$AsDefaultUser) {
    $log = Join-Path $EvidenceDir ($label + '.log')
    $wslLog = To-WslPath $log
    Write-Host "== $label =="
    $full = "( " + $command + " ) > '" + $wslLog + "' 2>&1 && echo RC=0 >> '" + $wslLog + "' || echo RC=1 >> '" + $wslLog + "'"
    if ($AsDefaultUser) {
        & wsl bash -lc $full 2>$null | Out-Null
    } else {
        & wsl -u root bash -lc $full 2>$null | Out-Null
    }
    $text = Get-Content -Raw $log -ErrorAction SilentlyContinue
    $m = [regex]::Match($text, 'RC=(\d+)\s*$')
    $rc = if ($m.Success) { [int]$m.Groups[1].Value } else { 1 }
    if ($rc -ne 0 -and -not $AllowFailure) {
        Get-Content $log -Tail 80 | Write-Host
        throw "$label failed (exit $rc)"
    }
    Write-Host "$label exit=$rc"
}

$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $dist | Out-Null

$oldGOOS = $env:GOOS; $oldGOARCH = $env:GOARCH; $oldCGO = $env:CGO_ENABLED
try {
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    Write-Host "== cross-compile Linux test binaries and release-tool =="
    & go build -trimpath -buildvcs=false -o (Join-Path $dist 'release-tool-linux') ./scripts/release-tool
    if ($LASTEXITCODE -ne 0) { throw "release-tool build failed" }
    foreach ($pair in @(
        @('install.test', './internal/install'),
        @('release.test', './internal/release'),
        @('agent.test', './internal/agent'),
        @('agentgw.test', './internal/agentgw'),
        @('sqlite.test', './internal/store/sqlite'),
        @('postgres.test', './internal/store/postgres'),
        @('crypto.test', './internal/crypto'),
        @('api.test', './internal/api'),
        @('app.test', './internal/app'),
        @('backup.test', './internal/backup'),
        @('schedule.test', './internal/schedule'),
        @('monitor.test', './internal/monitor'),
        @('logging.test', './internal/logging'),
        @('web.test', './internal/web'),
        @('server.test', './internal/server'),
        @('cli.test', './internal/cli'),
        @('clientconfig.test', './internal/clientconfig'),
        @('helper.test', './internal/helper')
    )) {
        & go test -c -o (Join-Path $dist $pair[0]) $pair[1]
        if ($LASTEXITCODE -ne 0) { throw "$($pair[0]) build failed" }
    }
} finally {
    foreach ($pair in @(@('GOOS', $oldGOOS), @('GOARCH', $oldGOARCH), @('CGO_ENABLED', $oldCGO))) {
        if ($null -eq $pair[1]) { Remove-Item "Env:$($pair[0])" -ErrorAction SilentlyContinue } else { Set-Item "Env:$($pair[0])" $pair[1] }
    }
}

$wslBundle = To-WslPath $BundleTar
$wslPub = To-WslPath $PublicKey
$wslKey = To-WslPath $SigningKey
$wslTool = To-WslPath (Join-Path $dist 'release-tool-linux')
$wslEvidence = To-WslPath (Join-Path $repo 'research\m11-evidence')

# Stage the disposable test keypair outside the repository in WSL root-only temp.
Invoke-WslLog 'stage-test-keys' "install -d -m700 /var/tmp/m11-harness-keys && install -m644 '$wslPub' /var/tmp/m11-harness-keys/release-signing.pub && install -m600 '$wslKey' /var/tmp/m11-harness-keys/release-signing.key"

$base = '/mnt/d/Project/hy/implementation'
Invoke-WslLog 'linux-install-release-tests' "cd '$base' && ./dist/install.test -test.v -test.count=1 && ./dist/release.test -test.v -test.count=1"
Invoke-WslLog 'linux-agent-tests' "cd '$base' && ./dist/agent.test -test.v -test.count=1 && ./dist/agentgw.test -test.v -test.count=1"
Invoke-WslLog 'linux-m0-m10-regression' "cd '$base' && ./dist/api.test -test.count=1 && ./dist/app.test -test.count=1 && ./dist/server.test -test.count=1 && ./dist/cli.test -test.count=1 && ./dist/backup.test -test.count=1 && ./dist/schedule.test -test.count=1 && ./dist/monitor.test -test.count=1 && ./dist/logging.test -test.count=1 && ./dist/clientconfig.test -test.count=1 && ./dist/web.test -test.count=1"
Invoke-WslLog 'postgres-linux-regression' "bash /mnt/d/Project/hy/research/m2-evidence/run_m2_linux_tests.sh" -AsDefaultUser
Invoke-WslLog 'm10-root-netns-firewall' "cd '$base' && H2MP_M3_ROOT_TESTS=1 unshare -n ./dist/helper.test -test.v -test.run '^TestM10RootFirewallPortRangePreservesUnrelated$' -test.count=1"
Invoke-WslLog 'm10-real-core-hopping-e2e' "bash /mnt/d/Project/hy/research/m10-evidence/run_m10_core_hopping_e2e.sh"

Write-Host "== M11 installed standalone E2E (part1: install/lifecycle/backup/upgrade/clean-host/uninstall/final install) =="
Invoke-WslLog 'm11-standalone-e2e' "H2MP_M11_DISPOSABLE=1 bash '$wslEvidence/run_m11_e2e.sh' part1 '$wslBundle' /var/tmp/m11-harness-keys/release-signing.pub /var/tmp/m11-harness-keys/release-signing.key '$wslTool'"

$relayStarted = $false
try {
    if (-not $SkipBrowser) {
        Write-Host "== Playwright against installed panel (M9+M10 pages, CSP/Axe) =="
        $relayScript = To-WslPath (Join-Path $repo 'research\m11-evidence\wsl_tcp_relay.py')
        Invoke-WslLog 'start-panel-relay' "nohup python3 '$relayScript' 0.0.0.0 18080 127.0.0.1 8080 >/var/tmp/m11-relay.log 2>&1 & sleep 1; cat /var/tmp/m11-relay.log"
        $relayStarted = $true
        $web = Join-Path $root 'web'
        Push-Location $web
        try {
            $env:H2MP_E2E_BASE_URL = 'http://localhost:18080'
            $env:H2MP_E2E_EXTERNAL_SERVER = '1'
            $env:H2MP_E2E_PASSWORD = 'M11-Owner-Passphrase-2026!'
            $pwLog = Join-Path $EvidenceDir 'playwright-installed-panel.log'
            & cmd.exe /c "npx playwright test > `"$pwLog`" 2>&1"
            $pwrc = $LASTEXITCODE
            if ($pwrc -ne 0) {
                Get-Content $pwLog -Tail 80 | Write-Host
                throw "Playwright against installed panel failed (exit $pwrc)"
            }
            Write-Host "playwright-installed-panel PASS"
        } finally {
            Pop-Location
        }
    }
} finally {
    if ($relayStarted) {
        & wsl -u root bash -lc 'pkill -f wsl_tcp_relay.py 2>/dev/null || true; rm -f /var/tmp/m11-relay.pid' 2>$null
    }
}

if (-not $SkipReboot) {
    Write-Host "== WSL shutdown/relaunch reboot persistence + cleanup =="
    & wsl --shutdown
    Start-Sleep -Seconds 3
    Invoke-WslLog 'reboot-persistence' "H2MP_M11_DISPOSABLE=1 bash '$wslEvidence/run_m11_e2e.sh' post '$wslBundle' /var/tmp/m11-harness-keys/release-signing.pub /var/tmp/m11-harness-keys/release-signing.key '$wslTool'"
} else {
    Invoke-WslLog 'cleanup' "bash '$wslEvidence/run_m11_e2e.sh' cleanup"
}

Write-Host "M11 LINUX TESTS: PASS"
exit 0
