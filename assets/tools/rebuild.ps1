# Regenerates assets/src from the installed game and recompiles assets/compiled.
# Usage: powershell -ExecutionPolicy Bypass -File assets\tools\rebuild.ps1 [-Python <python.exe>] [-TF <tf dir>] [-Scratch <dir>]
param(
    # A Python with the vpk package (pip install vpk), on PATH by default.
    [string]$Python = "python",
    [string]$TF = $env:TFSWEEP_TF,
    [string]$Scratch = (Join-Path ([System.IO.Path]::GetTempPath()) "tfsweep_assets")
)
$ErrorActionPreference = "Stop"
if (-not $TF) { $TF = "C:\Program Files (x86)\Steam\steamapps\common\Team Fortress 2\tf" }

$tools = $PSScriptRoot
$assets = Split-Path $tools -Parent
$src = Join-Path $assets "src"
$compiled = Join-Path $assets "compiled"

function Invoke-Step([string]$Script, [string[]]$Arguments) {
    & $Python -I -B (Join-Path $tools $Script) @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Script failed with exit code $LASTEXITCODE" }
}

Invoke-Step "restore_sets.py" @($TF, (Join-Path $src "restore_sets.json"))
# Restore sources are generated; remove the old ones so dropped sets do not linger.
$restoreSrc = Join-Path $src "restore"
if (Test-Path $restoreSrc) { Remove-Item -Recurse -Force $restoreSrc }
Invoke-Step "gen_sources.py" @($TF, $src)
if (Test-Path $compiled) { Remove-Item -Recurse -Force $compiled }
Invoke-Step "build.py" @($TF, $assets, $Scratch)
