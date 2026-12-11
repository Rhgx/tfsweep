# Benchmarks

Measured on December 8, 2026 on an Intel Core i9-13900KF and NVIDIA GeForce RTX 4070 Ti (Windows, Direct3D 9), on recorded 22-bot `ctf_2fort` demos, alternating configs across runs. TF Sweep was built with every category removed and default headgear on. No-Hats-Mod bgum is its 2026-10-03 `no_hats_bgum.vpk` release.

In the tables, **Avg FPS** and **1% low FPS** (the average frame rate of the slowest 1% of frames) are better when higher. **Mean**, **p50** (median) and **p99** (99th percentile) are frame times in milliseconds, better when lower. **vs stock** is the change in average FPS from Stock. Each row pools the frames of all its runs.

## Typical 22-bot match

5,957 frames, 5 runs per config. Every bot wears 3 cosmetics; about 60% have an unusual hat, 50% a war paint, 25% an unusual weapon and 30% a killstreak.

| Config | Avg FPS | vs stock | Mean (ms) | p50 (ms) | p99 (ms) | 1% low FPS |
|---|---:|---:|---:|---:|---:|---:|
| Stock | 308.4 | | 3.24 | 2.74 | 15.5 | 35.7 |
| No-Hats-Mod bgum | 307.4 | -0.3% | 3.25 | 2.72 | 19.3 | 34.4 |
| TF Sweep | 347.5 | +12.7% | 2.88 | 2.42 | 13.2 | 35.0 |

## Heavy cosmetics, unusual effects, war paints and killstreaks

5,967 frames, 5 runs per config. Every bot wears 3 cosmetics, an unusual hat, a war paint, an unusual weapon and a killstreak.

| Config | Avg FPS | vs stock | Mean (ms) | p50 (ms) | p99 (ms) | 1% low FPS |
|---|---:|---:|---:|---:|---:|---:|
| Stock | 273.7 | | 3.65 | 3.19 | 14.8 | 37.1 |
| No-Hats-Mod bgum | 276.0 | +0.8% | 3.62 | 3.05 | 20.5 | 31.3 |
| TF Sweep | 320.7 | +17.2% | 3.12 | 2.62 | 17.0 | 34.0 |

These runs removed war paints by stripping the `WeaponSkin` proxy. The shipped method keeps the proxy so the backpack and loadout never get stuck loading (see [How it works](how-it-works.md#war-paints)), which costs up to about 2% of the average FPS on this demo.

In both matches TF Sweep lowered the average and median frame times, but not the slowest frames: 1% low FPS stayed slightly below stock (and p99 was higher on the heavy demo), though ahead of No-Hats-Mod bgum.

## Halloween spells

5,846 frames, 2 runs per config. Halloween is forced on and every bot wears the heavy demo's items plus spells: footprints, Exorcism and spectral flames. Both TF Sweep builds remove every other category; No-Hats-Mod bgum was not run on this demo. With every bot using spells, this is a worst case.

| Config | Avg FPS | vs stock | Mean (ms) | p50 (ms) | p99 (ms) | 1% low FPS |
|---|---:|---:|---:|---:|---:|---:|
| Stock | 83.2 | | 12.02 | 10.70 | 45.7 | 15.8 |
| TF Sweep (spells kept) | 92.4 | +11.1% | 10.83 | 9.49 | 45.0 | 17.1 |
| TF Sweep (spells removed) | 110.1 | +32.3% | 9.10 | 7.31 | 40.3 | 19.1 |

## Model load cost

A synthetic test: every one of the 10,125 model paths a full build replaced when measured (8,075 stubs and 2,050 default headgear models, for cosmetics, action items, festivizers and botkillers) is loaded once, back to back, and the total is timed. It measures the model loading behind the hitches when items appear mid-match (see [How it works](how-it-works.md#why-not-a-whole-file-no-hats-mod)), not how long a match takes to load.

| Config | Total load time | Vertices loaded |
|---|---:|---:|
| Stock | 18.7 s | 13.43M |
| No-Hats-Mod bgum | 5.87 s | 11.75M |
| TF Sweep | 2.59 s | 0.98M |

## File size

No-Hats-Mod bgum's `no_hats_bgum.vpk` is 131.8 MB, which also holds whole copies of 32 particle files and its war paint textures. A TF Sweep `tf/custom` build of the models alone (cosmetics, action items, festivizers and botkillers, default headgear on) was 3.5 MB for 10,321 model paths at the time of measurement. With everything removed, particle files included, a build is 7.0 MB (TF2 patch 11331831).

## How they were measured

The runs use the timedemo harness in [`testing/sdk`](../testing/sdk/README.md). It plays the demos in a 64-bit Source SDK 2013 build that mounts TF2's own files, so the game install is never touched, in a 1600x900 window with sound off. It adds console commands that record every frame time and time each model load, and it dresses the bots from a fixed seed while recording; every config then plays back the same recording. That SDK build comes from an unpublished branch, so the harness is for the maintainer only, and its numbers compare configs with each other rather than predict frame rates in TF2 itself.

## Run them yourself

The demos are in [`testing/demos`](../testing/demos/README.md) and play in TF2 itself, with every unusual effect, war paint, killstreak and spell. They are later re-recordings with the same settings, not the exact recordings above, so expect different frame counts and frame rates; compare configs on your own PC rather than against the tables.

1. Copy the `.dem` files into TF2's `tf` folder (for example `C:\Program Files (x86)\Steam\steamapps\common\Team Fortress 2\tf`).
2. Start TF2 without TF Sweep's files, open the console and run `fps_max 0`, then `timedemo tfsweep_typical`. Repeat a few times; the console prints the average FPS after each run.
3. Install a TF Sweep build, restart TF2 and run the same commands the same number of times.

Use `tfsweep_heavy` or `tfsweep_spells` in place of `tfsweep_typical` for the other matches. The first run after starting the game loads everything from disk, so leave it out of the comparison.

The kit in [`testing/ingame`](../testing/ingame/README.md) automates a similar check on a casual match demo you provide (see its README), and also takes screenshots and collects the console log.
