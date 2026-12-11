<#
Reference screenshots of unusual effects in the TF2 SDK build, for comparing other renderers with the game.
It starts only the SDK mod, never TF2, and runs with the stock config (nothing in the mod's custom folder).

  .\unusuals.ps1                         hat effects on Bill's Hat, the default list
  .\unusuals.ps1 -Effects 13,14,58       only these "attach particle effect" values
  .\unusuals.ps1 -Killstreak             killstreak eyes 2002-2008 (streak 10, so the lvl2 systems)

One frozen RED Heavy stands in front of a fixed camera. For each effect the bot is given the item, then
-Frames screenshots are taken -Interval seconds apart after -Warmup seconds. Every effect runs in one game
session from a generated cfg. Taunt effects are not covered: no command makes a bot taunt.
Results go to testing/results/sdk-unusuals-<kind>-<time>/: <id>-<frame>.jpg, empty.jpg (no effect),
shots.json (what each file shows, and the camera) and console.log.
#>
param(
    [int[]]$Effects = @(6..19 + 28..40 + 43..47 + 56..72),
    [switch]$Killstreak,
    [int]$Frames = 3,
    [double]$Interval = 0.6,
    [double]$Warmup = 3.5,
    # The bot stands this far in front of the camera; the camera is levelled to -Pitch.
    [double]$Distance = 90,
    [double]$CameraZ = -112,
    [double]$Pitch = 4,
    [string]$Sdk = (Join-Path $PSScriptRoot '..\..\..\source-sdk-2013'),
    [int]$TimeoutSec = 900
)
$ErrorActionPreference = 'Stop'

$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$game = (Resolve-Path (Join-Path $Sdk 'game')).Path
$mod = Join-Path $game 'mod_tf'
$exe = Join-Path $game 'mod_tf_win64.exe'
$cfgDir = Join-Path $mod 'cfg'

if (-not (Test-Path (Join-Path $mod 'bin\x64\client.dll'))) { throw "The SDK mod is not built: $mod\bin\x64\client.dll is missing." }
for ($i = 0; (Get-Process mod_tf_win64 -ErrorAction SilentlyContinue) -and $i -lt 30; $i++) { Start-Sleep -Seconds 1 }
if (Get-Process mod_tf_win64 -ErrorAction SilentlyContinue) { throw 'The SDK mod is already running. Close it first.' }

function Move-WhenFree([string]$From, [string]$To) {
    # The game can hold its log open for a moment after the process exits.
    for ($i = 0; ; $i++) {
        try { Move-Item $From $To -ErrorAction Stop; return }
        catch { if ($i -ge 20) { throw } ; Start-Sleep -Milliseconds 500 }
    }
}

# Same as run.ps1 -Config stock: a tfsweep build or no-hats pack in custom would remove the effects.
foreach ($name in 'tfsweep.vpk', 'no_hats_bgum.vpk') {
    $path = Join-Path $mod "custom\$name"
    if (Test-Path $path) { Remove-Item $path }
}
New-Item -ItemType Directory -Force $cfgDir | Out-Null
Get-ChildItem $cfgDir -Filter 'tfdu_*.cfg' | Remove-Item

# Each shot set: the cfg line that puts the effect on the bot, and the file name prefix.
$sets = @()
if ($Killstreak) {
    # Killstreak eyes follow the active weapon, and only refresh when the weapon slot changes, so the
    # weapons take turns. Each eye effect gets a different sheen, which sets the eye color.
    $weapons = @(202, 199, 195)  # upgradeable Minigun, Shotgun, Fists
    for ($i = 0; $i -lt 7; $i++) {
        $effect = 2002 + $i
        $sheen = $i + 1
        $sets += [pscustomobject]@{
            Name = "ks$effect-sheen$sheen"
            Line = "tfd_equip tfdu $($weapons[$i % 3]) `"killstreak tier=3`" `"killstreak idleeffect=$sheen`" `"killstreak effect=$effect`""
            Effect = $effect; Sheen = $sheen
        }
    }
}
else {
    foreach ($effect in $Effects) {
        # 126 is Bill's Hat, which every class can wear.
        $sets += [pscustomobject]@{ Name = "$effect"; Line = "tfd_equip tfdu 126 `"attach particle effect=$effect`""; Effect = $effect; Sheen = 0 }
    }
}

$lines = @(
    'echo "TFDU_BEGIN"'
    'sv_cheats 1'
    'cl_disablehtmlmotd 1'
    'jpeg_quality 95'
    'tf_spec_xray 0'
    'fov_desired 75'
    '// The mouse turns the spectator camera even while the window is in the background. Raw input'
    '// ignores cl_mouseenable, so it is off for the run and turned back on (the default) before quitting.'
    'cl_mouseenable 0'
    'm_rawinput 0'
    '// The window is usually in the background; without this the engine sleeps 50 ms every frame.'
    'engine_no_focus_sleep 0'
    'map itemtest'
    'tfd_after 2 "jointeam spectator"'
    '// 7 is free roaming; 6 is the point of interest mode, which turns the camera by itself.'
    'tfd_after 3 "spec_mode 7"'
    'tfd_after 3 "bot -class heavy -team red -frozen -name tfdu"'
    '// The waiting for players period ends about 30 s in and respawns everyone, which would take the bot'
    '// out of the shot and drop its items. End it now, before the lineup.'
    'tfd_after 4 "mp_waitingforplayers_cancel 1"'
    'tfd_after 8 "cl_drawhud 0"'
    'tfd_after 8 "r_drawviewmodel 0"'
    "tfd_after 9 `"setpos 0 0 $CameraZ`""
    'tfd_after 9 "setang 0 0 0"'
    "tfd_after 10 `"tfd_lineup red $Distance 0`""
    # Two level shots from 150 units further back, 50 units apart in height, show the whole bot. The
    # feet move by a known amount between them, which gives the floor height and the real field of view.
    'tfd_after 11 "setang 0 0 0"'
    "tfd_after 11 `"setpos -150 0 $CameraZ`""
    'tfd_after 12 "jpeg"'
    "tfd_after 12.5 `"setpos -150 0 $($CameraZ + 50)`""
    'tfd_after 13 "jpeg"'
    "tfd_after 13.5 `"setpos 0 0 $CameraZ`""
    "tfd_after 13.5 `"setang $Pitch 0 0`""
)
if ($Killstreak) {
    # tfd_dress with killstreak sets a streak of 10; nothing else is given with these settings.
    $lines += 'tfd_after 13.5 "tfd_dress tfdu seed=1 cosmetics=0 unusual=0 warpaint=0 killstreak=100"'
}
$lines += 'tfd_after 14 "jpeg"'
$shots = @(
    [pscustomobject]@{ file = 'calibrate-low.jpg'; effect = 0; sheen = 0; frame = 0; seconds = 0 }
    [pscustomobject]@{ file = 'calibrate-high.jpg'; effect = 0; sheen = 0; frame = 0; seconds = 0 }
    [pscustomobject]@{ file = 'empty.jpg'; effect = 0; sheen = 0; frame = 0; seconds = 0 }
)

$t = 15.0
foreach ($set in $sets) {
    $cfgName = "tfdu_$($set.Name)"
    $set.Line | Out-File -Encoding ascii (Join-Path $cfgDir "$cfgName.cfg")
    # tfd_after joins its arguments, and a cfg line cannot nest quotes, so the equip line lives in its own cfg.
    $lines += "tfd_after $t `"echo TFDU_EFFECT $($set.Name)`""
    # The lineup again first, so a respawn could never leave the bot out of the shot.
    $lines += "tfd_after $t `"tfd_lineup red $Distance 0`""
    $lines += "tfd_after $t `"exec $cfgName`""
    $lines += "tfd_after $t `"setang $Pitch 0 0`""
    for ($f = 0; $f -lt $Frames; $f++) {
        $at = $Warmup + $f * $Interval
        $lines += "tfd_after $([math]::Round($t + $at, 2)) `"jpeg`""
        $shots += [pscustomobject]@{ file = "$($set.Name)-$f.jpg"; effect = $set.Effect; sheen = $set.Sheen; frame = $f; seconds = $at }
    }
    $t = [math]::Round($t + $Warmup + $Frames * $Interval + 0.4, 2)
}
$lines += "tfd_after $t `"m_rawinput 1`""
$lines += "tfd_after $t `"quit`""
$lines | Out-File -Encoding ascii (Join-Path $cfgDir 'tfd_unusuals.cfg')

$kind = if ($Killstreak) { 'killstreak' } else { 'cosmetic' }
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$results = Join-Path $repo "testing\results\sdk-unusuals-$kind-$stamp"
New-Item -ItemType Directory -Force $results | Out-Null

Get-ChildItem (Join-Path $mod 'console.log') -ErrorAction SilentlyContinue | Remove-Item
$started = Get-Date
$launchArgs = @('-novid', '-windowed', '-noborder', '-w', '1600', '-h', '900', '-condebug', '-nojoy', '-nosound', '+exec', 'tfd_unusuals')
$p = Start-Process -FilePath $exe -ArgumentList $launchArgs -WorkingDirectory $game -PassThru
Write-Output "Started mod_tf_win64 (PID $($p.Id)), about $([int]$t + 40) s"

$deadline = $started.AddSeconds($TimeoutSec)
while (-not $p.HasExited) {
    if ((Get-Date) -gt $deadline) {
        Stop-Process -Id $p.Id
        throw "The run did not finish within $TimeoutSec seconds and was stopped."
    }
    $p.Refresh()
    if ($p.MainWindowTitle -eq 'Launcher Error') {
        Stop-Process -Id $p.Id
        throw 'The SDK launcher could not reach Steam. Start Steam, log in, and run again.'
    }
    Start-Sleep -Seconds 1
}

# The generated cfgs are only needed while the game runs; leave the SDK's cfg folder as it was.
Get-ChildItem $cfgDir -Filter 'tfdu_*.cfg' | Remove-Item
Remove-Item (Join-Path $cfgDir 'tfd_unusuals.cfg') -ErrorAction SilentlyContinue

$log = Join-Path $mod 'console.log'
if (Test-Path $log) { Move-WhenFree $log (Join-Path $results 'console.log') }
# The engine numbers screenshots itself, so they are matched to the plan by the order they were taken.
$taken = @(Get-ChildItem (Join-Path $mod 'screenshots') -Filter '*.jpg' -ErrorAction SilentlyContinue |
        Where-Object { $_.LastWriteTime -ge $started } | Sort-Object Name)
if ($taken.Count -ne $shots.Count) { Write-Warning "Expected $($shots.Count) screenshots, found $($taken.Count); names may not match." }
for ($i = 0; $i -lt [math]::Min($taken.Count, $shots.Count); $i++) {
    Move-WhenFree $taken[$i].FullName (Join-Path $results $shots[$i].file)
}

$camera = [pscustomobject]@{
    note = 'Source units. The bot stands Distance in front of the camera along +x, facing it (yaw 180), on the floor. The calibrate shots are level, from x = -150 at z and z + 50.'
    position = @(0, 0, $CameraZ); pitch = $Pitch; yaw = 0; fovDesired = 75; width = 1600; height = 900; distance = $Distance
    bot = 'heavy'; team = 'red'
}
[pscustomobject]@{ kind = $kind; camera = $camera; shots = $shots } | ConvertTo-Json -Depth 4 | Out-File -Encoding utf8 (Join-Path $results 'shots.json')

Write-Output "Exit code $($p.ExitCode), $([int]((Get-Date) - $started).TotalSeconds) s, $($taken.Count) screenshots"
if (Test-Path (Join-Path $results 'console.log')) {
    Select-String -Path (Join-Path $results 'console.log') -Pattern '^setpos|^tfd_|could not|no item' | Select-Object -First 12 | ForEach-Object { '  ' + $_.Line }
}
Write-Output "Results: $results"
