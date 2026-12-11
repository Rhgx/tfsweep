# SDK tests

> **Maintainer only.** This harness needs a private build of the Source SDK 2013: the `tfdeclutter-diag` branch of a `source-sdk-2013` clone, which is not published. It is not needed to build, test or use tfsweep; `go test ./...` and the in-game kit in `../ingame` do not depend on it.

Automated tests that run in a TF2 SDK build instead of TF2 itself. The SDK mod shares the engine with TF2 and mounts TF2's own VPKs, but has its own folder, config and `custom` folder, so the game install is never touched.

## Setup (once)

The SDK clone lives next to this repository at `../source-sdk-2013` (branch `tfdeclutter-diag`). That branch adds:

- `src/game/server/tf/tfd_diag.cpp`: `tfd_equip`, `tfd_dress`, `tfd_dress_keep`, `tfd_lineup` (put items on bots, line them up for screenshots)
- `src/game/client/tf/tfd_diag.cpp`: `tfd_after`, `tfd_mark`, `tfd_frames_start` / `tfd_frames_stop`, `tfd_report`, `tfd_loadmodels` (timeline, load timing, frame times, scene report, per-model load cost)
- `src/game/client/particlemgr.h`: one accessor so `tfd_report` can list live particle systems
- `game/mod_tf/gameinfo.txt`: mounts `custom/*` next to the mod (the stock line resolves against the SDK Base install)
- `src/game/server/tf/tf_player.cpp`, `tf_objective_resource.cpp` and `player_vs_environment/tf_tank_boss.cpp` (with `src/game/client/tf/c_tf_player.cpp`): network the same properties as TF2's own server (`m_bInPowerPlay` sent, `m_nMannVsMachineWaveHasTanks` and the tank's `m_iszClassIcon` not), so the demos recorded here also play in TF2

Build it with Visual Studio 2022 Build Tools: run `src/devtools/bin/vpc.exe /hl2mp /tf /define:SOURCESDK +everything /mksln everything.sln` in `src`, then build `client_win64_tf` and `server_win64_tf` (Release, win64). Steam must be running and logged in.

## Runs

From this folder in PowerShell:

```powershell
.\run.ps1 check    -Config tfsweep    # 18 dressed bots in a row: screenshots and tfd_report.json
.\run.ps1 loadcost -Config stock          # load every model path tfsweep replaces, timed per model
.\run.ps1 record                          # record tfd_stress.dem: 22 dressed bots on ctf_2fort
.\run.ps1 bench    -Config nohats -Runs 2 # timedemo of tfd_stress.dem with every frame time recorded
.\run.ps1 hitch    -Config stock          # frame times while bots put on items never loaded before
```

`-Demo` names the demo for `record` and `bench` (default `tfd_stress`), `-Dress` sets what bots wear while recording (`tfd_dress` arguments) and `-RecordSec` the recording length. For example, a heavy demo where every bot has an unusual, a war paint and a killstreak:

```powershell
.\run.ps1 record -Demo tfd_heavy -Dress 'seed=5 cosmetics=3 unusual=100 warpaint=100 weaponunusual=100 killstreak=100' -RecordSec 300
.\run.ps1 bench  -Demo tfd_heavy -Config tfsweep
```

The `tfsweep` config builds with an empty config folder (the choices saved by the app are never read) and with `-keep-other-builds`, so a test build never removes the real builds in `tf/custom` or Cueki's Preloader. `-Background` runs the game in a 640x480 window far off-screen, started without taking focus, for runs while the machine is in use.

Spells need a holiday: `-Holiday 2` sets `tf_forced_holiday` (Halloween) for the recording and the playback, and `spells=100` in `-Dress` gives every bot footprints and an Exorcism and spectral flame weapon. `-Vulkan` runs the game's own Vulkan renderer (DXVK, shipped with the SDK Base and TF2) instead of Direct3D 9. `-BuildArgs` changes what the tfsweep build removes, and `-Tag` adds a word to the results folder name to tell such runs apart.

`hitch` records 4 second windows on ctf_2fort with 22 bots, each to its own `tfd_hitch_<name>.json`: a quiet window, six dresses with new seeds (mostly items never loaded before) and three repeats of a seed already worn (the same work with nothing new to load).

Configs: `stock` (empty custom folder), `tfsweep` (a fresh build with everything removed), `nohats` (no_hats_bgum.vpk from `%LOCALAPPDATA%\tfsweep-kit`).

Results go to `testing/results/sdk-<scenario>-<config>[-vk][-<tag>]-<time>/`: `console.log`, screenshots, `tfd_report.json`, `tfd_frames.json` (fps, 1% low, percentiles, frames over 33/50/100 ms) with every frame time in `tfd_frames.json.csv`, `tfd_loadmodels.csv`, `tfd_hitch_*.json` and, under `-Vulkan`, `dxvk_d3d9.log`.

Bots are dressed from a fixed seed, so every config shows the same items.
