<#
Runs tfsweep tests in the TF2 SDK build (Source SDK 2013 with the tfd_* diagnostic commands).
It starts only the SDK mod, never TF2, and only touches the mod's own folder.

  .\run.ps1 check    -Config tfsweep   screenshots of dressed bots plus tfd_report.json
  .\run.ps1 loadcost -Config stock         time loading every model path tfsweep replaces
  .\run.ps1 record                         record tfd_stress.dem (22 dressed bots on ctf_2fort)
  .\run.ps1 bench    -Config nohats -Runs 2  play tfd_stress.dem as a timedemo, record frame times
  .\run.ps1 hitch    -Config stock         frame times around bots putting on items never loaded before
  -Demo, -Dress and -RecordSec pick another demo name, what the bots wear and the recording length.
  -Holiday sets tf_forced_holiday (2 is Halloween, needed for spells). -Vulkan runs the game's Vulkan renderer.
  -Background runs the game in a small window off-screen, started without taking focus.

Configs: stock (nothing in the mod's custom folder), tfsweep (a fresh build), nohats (no_hats_bgum.vpk).
Results go to testing/results/sdk-<scenario>-<config>-<time>/.
#>
param(
    [Parameter(Mandatory = $true, Position = 0)][ValidateSet('check', 'loadcost', 'record', 'bench', 'hitch')][string]$Scenario,
    [ValidateSet('stock', 'tfsweep', 'nohats')][string]$Config = 'tfsweep',
    [int]$Runs = 1,
    [string]$Sdk = (Join-Path $PSScriptRoot '..\..\..\source-sdk-2013'),
    [string]$NoHatsVpk = (Join-Path $env:LOCALAPPDATA 'tfsweep-kit\no_hats_bgum.vpk'),
    # Everything removed, so every part of the output is exercised.
    [string[]]$BuildArgs = @('-cosmetics', 'all', '-restore', '-action-items', 'all', '-festivizers', 'all', '-botkillers', 'all',
        '-warpaints', 'all', '-cosmetic-effects', 'all', '-taunt-effects', 'all', '-weapon-effects', 'all', '-killstreak-eyes',
        '-killstreak-sheens', '-stat-clocks', '-australiums', '-spells', 'all'),
    # Demo name for record and bench, what bots wear while recording, and how long to record.
    [string]$Demo = 'tfd_stress',
    [string]$Dress = 'seed=3 cosmetics=3 unusual=60 warpaint=50 weaponunusual=25 killstreak=30',
    [int]$RecordSec = 120,
    [int]$Holiday = 0,
    [switch]$Vulkan,
    # A small window far off-screen, started without taking focus, so a run can go on while the machine is in use.
    [switch]$Background,
    # Added to the results folder name, to tell apart runs with other -BuildArgs.
    [string]$Tag = '',
    [int]$TimeoutSec = 900
)
$ErrorActionPreference = 'Stop'

$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$game = (Resolve-Path (Join-Path $Sdk 'game')).Path
$mod = Join-Path $game 'mod_tf'
$exe = Join-Path $game 'mod_tf_win64.exe'
$custom = Join-Path $mod 'custom'
$ourVpk = Join-Path $custom 'tfsweep.vpk'
$noHatsInMod = Join-Path $custom 'no_hats_bgum.vpk'
$work = Join-Path $env:TEMP 'tfsweep-sdk'
$outputs = @('console.log', 'tfd_report.json', 'tfd_frames.json', 'tfd_frames.json.csv', 'tfd_loadmodels.csv', 'tfd_hitch_*.json', 'tfd_hitch_*.json.csv')

if (-not (Test-Path (Join-Path $mod 'bin\x64\client.dll'))) { throw "The SDK mod is not built: $mod\bin\x64\client.dll is missing." }
# A previous run can take a few seconds to close after quitting.
for ($i = 0; (Get-Process mod_tf_win64 -ErrorAction SilentlyContinue) -and $i -lt 30; $i++) { Start-Sleep -Seconds 1 }
if (Get-Process mod_tf_win64 -ErrorAction SilentlyContinue) { throw 'The SDK mod is already running. Close it first.' }
if ($Scenario -eq 'bench' -and -not (Test-Path (Join-Path $mod "$Demo.dem"))) { throw "No $Demo.dem yet. Run: .\run.ps1 record -Demo $Demo" }

function Move-WhenFree([string]$From, [string]$To) {
    # The game can hold its log open for a moment after the process exits.
    for ($i = 0; ; $i++) {
        try { Move-Item $From $To -ErrorAction Stop; return }
        catch { if ($i -ge 20) { throw } ; Start-Sleep -Milliseconds 500 }
    }
}

function Build-TFSweep([string]$OutPath, [string]$LogPath) {
    Push-Location $repo
    # Windows PowerShell turns native stderr lines into errors; let the exit code decide instead.
    $ErrorActionPreference = 'Continue'
    $realAppData = $env:APPDATA
    try {
        # Built with the normal environment: go reads its own settings from APPDATA.
        $tool = Join-Path $work 'tfsweep-test.exe'
        go build -o $tool ./cmd/tfsweep *>&1 | ForEach-Object { "$_" } | Out-File -Encoding utf8 $LogPath
        if ($LASTEXITCODE -ne 0) { throw "go build failed, see $LogPath" }
        # The test build runs with an empty config folder, so the choices saved by the real app never reach
        # it, and with -keep-other-builds, so it never removes the real builds in tf/custom or the preloader.
        $testAppData = Join-Path $work 'appdata'
        if (Test-Path $testAppData) { Remove-Item -Recurse -Force $testAppData }
        New-Item -ItemType Directory -Force $testAppData | Out-Null
        $env:APPDATA = $testAppData
        & $tool build -out custom -o $OutPath -keep-other-builds @BuildArgs *>&1 | ForEach-Object { "$_" } | Out-File -Encoding utf8 -Append $LogPath
        if ($LASTEXITCODE -ne 0) { throw "tfsweep build failed, see $LogPath" }
    }
    finally {
        $env:APPDATA = $realAppData
        Pop-Location
    }
}

# Starts the game without activating its window (SW_SHOWNOACTIVATE), so it never takes focus.
function Start-WithoutFocus([string]$File, [string[]]$Arguments, [string]$Directory) {
    if (-not ('TfdStart' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
public static class TfdStart {
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    struct StartupInfo {
        public int cb; public string reserved, desktop, title;
        public int x, y, xSize, ySize, xChars, yChars, fillAttribute, flags;
        public short showWindow, reserved2; public IntPtr reserved3, stdIn, stdOut, stdErr;
    }
    struct ProcessInfo { public IntPtr process, thread; public int processId, threadId; }
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern bool CreateProcess(string app, string cmd, IntPtr pa, IntPtr ta, bool inherit, int flags,
        IntPtr env, string dir, ref StartupInfo si, out ProcessInfo pi);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);
    public static int Start(string app, string cmd, string dir) {
        var si = new StartupInfo();
        si.cb = Marshal.SizeOf(si);
        si.flags = 1;      // STARTF_USESHOWWINDOW
        si.showWindow = 4; // SW_SHOWNOACTIVATE
        ProcessInfo pi;
        if (!CreateProcess(app, cmd, IntPtr.Zero, IntPtr.Zero, false, 0, IntPtr.Zero, dir, ref si, out pi)) {
            throw new Win32Exception();
        }
        CloseHandle(pi.thread);
        CloseHandle(pi.process);
        return pi.processId;
    }
}
'@
    }
    $quoted = $Arguments | ForEach-Object { if ($_ -match '\s') { '"' + $_ + '"' } else { $_ } }
    $p = Get-Process -Id ([TfdStart]::Start($File, ('"' + $File + '" ' + ($quoted -join ' ')), $Directory))
    $null = $p.Handle # keeps a handle open, so ExitCode is readable after the process exits
    return $p
}

New-Item -ItemType Directory -Force $custom, $work, (Join-Path $mod 'cfg') | Out-Null
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$label = if ($Scenario -in 'record', 'bench') { "$Scenario-$Demo" } else { $Scenario }
$renderer = if ($Vulkan) { '-vk' } else { '' }
$renderer += if ($Tag) { "-$Tag" } else { '' }
$results = Join-Path $repo ("testing\results\sdk-{0}-{1}{2}-{3}" -f $label, $Config, $renderer, $stamp)
New-Item -ItemType Directory -Force $results | Out-Null

# The custom folder holds only what this config needs.
foreach ($path in @($ourVpk, $noHatsInMod)) { if (Test-Path $path) { Remove-Item $path } }
switch ($Config) {
    'tfsweep' { Build-TFSweep $ourVpk (Join-Path $results 'build.log') }
    'nohats' {
        if (-not (Test-Path $NoHatsVpk)) { throw "no_hats_bgum.vpk not found at $NoHatsVpk" }
        Copy-Item $NoHatsVpk $noHatsInMod
    }
}

if ($Scenario -eq 'loadcost') {
    # The same list for every config: every model path a full tfsweep build replaces.
    $listVpk = Join-Path $work 'models-source.vpk'
    Build-TFSweep $listVpk (Join-Path $work 'models-source.log')
    Push-Location $repo
    try { go run ./testing/sdk/mdllist $listVpk | Out-File -Encoding ascii (Join-Path $mod 'tfd_models.txt') }
    finally { Pop-Location }
}

Copy-Item (Join-Path $PSScriptRoot 'cfg\*.cfg') (Join-Path $mod 'cfg') -Force
# The cfgs read these aliases, so one cfg serves every demo. Recording starts 25 s in.
@(
    "alias tfd_v_dress `"tfd_dress @bots $Dress`""
    "alias tfd_v_record `"record $Demo`""
    "alias tfd_v_stop `"tfd_after $(25 + $RecordSec) stop; tfd_after $(27 + $RecordSec) quit`""
    "alias tfd_v_play `"timedemo $Demo`""
    "tf_forced_holiday $Holiday"
) | Out-File -Encoding ascii (Join-Path $mod 'cfg\tfd_vars.cfg')

for ($run = 1; $run -le $Runs; $run++) {
    foreach ($name in $outputs) { Get-ChildItem (Join-Path $mod $name) -ErrorAction SilentlyContinue | Remove-Item }
    $started = Get-Date
    $window = if ($Background) { @('-w', '640', '-h', '480', '-x', '-32000', '-y', '-32000') } else { @('-w', '1600', '-h', '900') }
    $launchArgs = @('-novid', '-windowed', '-noborder') + $window + @('-condebug', '-nojoy', '-nosound', '+exec', "tfd_$Scenario")
    if ($Vulkan) { $launchArgs += '-vulkan' }
    if ($Background) { $p = Start-WithoutFocus $exe $launchArgs $game }
    else { $p = Start-Process -FilePath $exe -ArgumentList $launchArgs -WorkingDirectory $game -PassThru }

    $deadline = $started.AddSeconds($TimeoutSec)
    while (-not $p.HasExited) {
        if ((Get-Date) -gt $deadline) {
            Stop-Process -Id $p.Id
            throw "Run $run did not finish within $TimeoutSec seconds and was stopped."
        }
        $p.Refresh()
        if ($p.MainWindowTitle -eq 'Launcher Error') {
            Stop-Process -Id $p.Id
            throw 'The SDK launcher could not reach Steam. Start Steam, log in, and run again.'
        }
        Start-Sleep -Seconds 1
    }

    $runDir = if ($Runs -gt 1) { Join-Path $results "run$run" } else { $results }
    New-Item -ItemType Directory -Force $runDir | Out-Null
    foreach ($name in $outputs) { Get-ChildItem (Join-Path $mod $name) -ErrorAction SilentlyContinue | ForEach-Object { Move-WhenFree $_.FullName (Join-Path $runDir $_.Name) } }
    Get-ChildItem (Join-Path $mod 'screenshots') -Filter '*.jpg' -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -ge $started } |
        ForEach-Object { Move-WhenFree $_.FullName (Join-Path $runDir $_.Name) }
    # DXVK's log, written next to the exe under -vulkan.
    $dxvkLog = Join-Path $game 'mod_tf_win64_d3d9.log'
    if (Test-Path $dxvkLog) { Move-WhenFree $dxvkLog (Join-Path $runDir 'dxvk_d3d9.log') }
    if ($Scenario -eq 'record' -and (Test-Path (Join-Path $mod "$Demo.dem"))) {
        Copy-Item (Join-Path $mod "$Demo.dem") $runDir
    }

    $log = Join-Path $runDir 'console.log'
    Write-Output "Run $run of ${Runs}: exit code $($p.ExitCode), $([int]((Get-Date) - $started).TotalSeconds) s"
    if (Test-Path $log) {
        Select-String -Path $log -Pattern '^TFD_|frames .* fps|^tfd_' | ForEach-Object { '  ' + $_.Line }
        Select-String -Path $log -Pattern 'checksum|mismatch|Error|Failed|missing|not found' |
            Where-Object { $_.Line -match '\.(mdl|vvd|vtx|phy|pcf|vmt|vtf)\b|particle|studio' } |
            Select-Object -First 15 | ForEach-Object { '  ! ' + $_.Line }
    }
}
Write-Output "Results: $results"
