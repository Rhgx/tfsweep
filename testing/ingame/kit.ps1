<#
In-game test kit for tfsweep. It never starts the game; you launch TF2 yourself.

  .\kit.ps1 setup -Config stock         no tfsweep, no no-hats-bgum
  .\kit.ps1 setup -Config tfsweep   builds tfsweep with your saved options into tf/custom
  .\kit.ps1 setup -Config nohats        installs no_hats_bgum.vpk for comparison
  (launch TF2, open the console, run: exec tfd_shots   or   exec tfd_bench)
  .\kit.ps1 collect -Label tfsweep  moves logs and new screenshots into testing/results
  .\kit.ps1 cleanup                     removes everything the kit put in the game folder

Only files named here are touched. A tfsweep.vpk that exists before "setup -Config stock" is moved aside
and put back by "cleanup".

The game's tf folder is -TF when given, else TFSWEEP_TF, else found through Steam (its registry key
and library folders).
#>
param(
    [Parameter(Mandatory = $true, Position = 0)][ValidateSet('setup', 'collect', 'cleanup')][string]$Action,
    [ValidateSet('stock', 'tfsweep', 'nohats')][string]$Config = 'tfsweep',
    [string]$Label = '',
    [string]$TF = $env:TFSWEEP_TF,
    [string]$NoHatsVpk = (Join-Path $env:LOCALAPPDATA 'tfsweep-kit\no_hats_bgum.vpk')
)
$ErrorActionPreference = 'Stop'

# Find-TF returns the tf folder of the first Steam library that has TF2, or $null.
function Find-TF {
    $steam = $null
    foreach ($key in @('HKCU:\Software\Valve\Steam', 'HKLM:\SOFTWARE\WOW6432Node\Valve\Steam', 'HKLM:\SOFTWARE\Valve\Steam')) {
        $props = Get-ItemProperty $key -ErrorAction SilentlyContinue
        if ($props.SteamPath) { $steam = $props.SteamPath; break }
        if ($props.InstallPath) { $steam = $props.InstallPath; break }
    }
    if (-not $steam) { $steam = 'C:\Program Files (x86)\Steam' }
    $libraries = @($steam)
    $vdf = Join-Path $steam 'steamapps\libraryfolders.vdf'
    if (Test-Path $vdf) {
        foreach ($m in Select-String -Path $vdf -Pattern '"path"\s+"([^"]+)"') {
            $libraries += $m.Matches[0].Groups[1].Value -replace '\\\\', '\'
        }
    }
    foreach ($lib in $libraries) {
        $tf = Join-Path $lib 'steamapps\common\Team Fortress 2\tf'
        if (Test-Path (Join-Path $tf 'gameinfo.txt')) { return $tf }
    }
    return $null
}

if (-not $TF) { $TF = Find-TF }
if (-not $TF -or -not (Test-Path (Join-Path $TF 'gameinfo.txt'))) {
    throw "TF2's tf folder was not found ($TF). Pass -TF <path to Team Fortress 2\tf> or set TFSWEEP_TF."
}

$repo = Resolve-Path (Join-Path $PSScriptRoot '..\..')
$stateDir = Join-Path $env:LOCALAPPDATA 'tfsweep-kit'
$statePath = Join-Path $stateDir 'state.json'
$custom = Join-Path $TF 'custom'
$ourVpk = Join-Path $custom 'tfsweep.vpk'
$parkedVpk = Join-Path $stateDir 'tfsweep.vpk.parked'
$noHatsInGame = Join-Path $custom 'zz_tfdkit_no_hats_bgum.vpk'
$cfgNames = @('tfd_shots.cfg', 'tfd_bench.cfg')

function Save-State($state) {
    New-Item -ItemType Directory -Force $stateDir | Out-Null
    $state | ConvertTo-Json | Out-File -Encoding utf8 $statePath
}

function Read-State {
    if (Test-Path $statePath) { return Get-Content $statePath -Raw | ConvertFrom-Json }
    return $null
}

function Assert-GameClosed {
    if (Get-Process tf_win64, tf -ErrorAction SilentlyContinue) { throw 'TF2 is running. Close it first.' }
}

switch ($Action) {
    'setup' {
        Assert-GameClosed
        foreach ($name in $cfgNames) { Copy-Item (Join-Path $PSScriptRoot $name) (Join-Path $TF "cfg\$name") -Force }
        if (Test-Path $noHatsInGame) { Remove-Item $noHatsInGame }

        if ($Config -eq 'stock' -and (Test-Path $ourVpk)) {
            New-Item -ItemType Directory -Force $stateDir | Out-Null
            Move-Item $ourVpk $parkedVpk -Force
        }
        if ($Config -eq 'nohats') {
            if (-not (Test-Path $NoHatsVpk)) { throw "no_hats_bgum.vpk not found at $NoHatsVpk" }
            if (Test-Path $ourVpk) { New-Item -ItemType Directory -Force $stateDir | Out-Null; Move-Item $ourVpk $parkedVpk -Force }
            Copy-Item $NoHatsVpk $noHatsInGame
        }
        if ($Config -eq 'tfsweep') {
            if (Test-Path $parkedVpk) { Remove-Item $parkedVpk }
            Push-Location $repo
            try { go run ./cmd/tfsweep build -tf $TF; if ($LASTEXITCODE -ne 0) { throw 'tfsweep build failed' } }
            finally { Pop-Location }
        }
        Save-State @{ config = $Config; started = (Get-Date).ToUniversalTime().ToString('o') }
        Write-Output "Ready ($Config). Launch TF2, open the console and run: exec tfd_shots   (or exec tfd_bench)"
    }
    'collect' {
        Assert-GameClosed
        $state = Read-State
        if (-not $state) { throw 'Run setup first.' }
        $since = [datetime]::Parse($state.started).ToLocalTime()
        $name = if ($Label) { $Label } else { $state.config }
        $out = Join-Path $repo ("testing\results\{0}-{1}" -f $name, (Get-Date -Format 'yyyyMMdd-HHmmss'))
        New-Item -ItemType Directory -Force $out | Out-Null

        foreach ($log in @('tfsweep_shots.log', 'tfsweep_bench.log')) {
            $path = Join-Path $TF $log
            if (Test-Path $path) { Move-Item $path (Join-Path $out $log) }
        }
        $shots = Get-ChildItem (Join-Path $TF 'screenshots') -Filter '*.jpg' -ErrorAction SilentlyContinue |
            Where-Object { $_.LastWriteTime -ge $since -and $_.Name -like 'ctf_helltrain_event*' }
        foreach ($shot in $shots) { Move-Item $shot.FullName (Join-Path $out $shot.Name) }

        $bench = Join-Path $out 'tfsweep_bench.log'
        if (Test-Path $bench) { Select-String -Path $bench -Pattern 'frames .* fps' | ForEach-Object { $_.Line } }
        Write-Output ("Collected {0} screenshots into {1}" -f @($shots).Count, $out)
    }
    'cleanup' {
        Assert-GameClosed
        foreach ($name in $cfgNames) { $p = Join-Path $TF "cfg\$name"; if (Test-Path $p) { Remove-Item $p } }
        if (Test-Path $noHatsInGame) { Remove-Item $noHatsInGame }
        if (Test-Path $parkedVpk) { Move-Item $parkedVpk $ourVpk -Force }
        if (Test-Path $statePath) { Remove-Item $statePath }
        Write-Output 'Game folder restored. tfsweep.vpk is left in place if it was built; remove it with: tfsweep clean'
    }
}
