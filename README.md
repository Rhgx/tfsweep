<h1><img src="internal/ui/web/public/favicon.svg" alt="" width="44" height="44" align="top"> TF Sweep</h1>

Removes cosmetics, unusual effects, war paints and other clutter from Team Fortress 2, without the frame drops and hitches of whole-file "no hats" mods.

<img src="docs/assets/screenshot.png" alt="TF Sweep's Remove page" width="820">

## Download and run

Download and unpack the archive for your system from the [latest release](https://github.com/Rhgx/tfsweep/releases/latest). There is nothing to install.

**Windows 10 and 11**

- Run `tfsweep.exe`.
- The exe is not signed, so SmartScreen asks first: click **More info**, then **Run anyway**.
- Opens in its own window via Microsoft Edge WebView2 (included on Windows 11).
- Without WebView2, TF Sweep offers Microsoft's installer and opens in your browser meanwhile.

**Linux**

- Run `./tfsweep` in the unpacked folder (if it is not executable, run `chmod +x tfsweep` once).
- Opens in its own window via WebKitGTK (`libwebkit2gtk-4.1`, already on most desktops), or in your default browser without it.
- Run it as your own user, never with `sudo`: it finds Steam in your home folder, and files written as root cannot be replaced by Steam or the game.

Pick what to remove, then click **Build**. Rebuild after a TF2 update; the app (or `tfsweep status`) tells you when.

TF Sweep never touches the running game. It only writes model, material and particle files that TF2 loads like any other custom content, so VAC has nothing to look at.

## Choosing an output

| Output | Writes | Where it works |
|---|---|---|
| **tf/custom** | `tf/custom/tfsweep.vpk` | Offline and community servers with `sv_pure 0` |
| **[Cueki's Preloader](https://github.com/cueki/casual-pre-loader)** | Addon and particle mod for the preloader | Valve casual servers and `sv_pure` servers |

> [!IMPORTANT]
> Valve casual servers (and community servers with `sv_pure` on) reject custom particle files in `tf/custom`. Use Cueki's Preloader if you want unusual effects, killstreak eyes and Halloween spells removed there.

After building for Cueki's Preloader in TF Sweep:

1. Tick `tfsweep` in the addons list.
2. Pick `tfsweep` for every particle file it offers.
3. Turn off "Attempt to automatically fix broken models". Left on, it brings war paints, sheens and Voodoo-Cursed Soul skins back.
4. Install.

Other mods that replace some of the same files appear on the Mods page. **Set aside** moves one to `%AppData%\tfsweep\set-aside` (Windows) or `~/.config/tfsweep/set-aside` (Linux), where you can move it back from.

## What it removes

- **Cosmetics:** replaced with one tiny shared stub model (about 1 KB to load, nothing to animate, no textures).
- **Default headgear:** comes back wherever a removed hat hid part of the class model, for every class and team.
- **Unusual effects** (hats, taunts, weapons), **killstreak eyes** and **Halloween spells:** emptied one particle system at a time and rebuilt from your installed game, so nothing goes stale or missing.
- **War paints:** each weapon's stock texture draws over the paint, so the backpack and loadout never get stuck loading.
- **Weapon and loadout clutter:** separate switches for killstreak sheens, stat clocks, Australiums, festivizers, botkillers and action items.
- **By update:** remove everything, or keep what existed at a chosen update and remove what came later, with exceptions for single items, effects, weapons and spells.

## Limitations

- **War paints:** removed per weapon, not per paint; a weapon shows all its paints or none.
- **Some war paints on Valve casual:** paints that draw the weapon with their own material (Blackout and other newer workshop paints, plus gold, rainbow and metal looks) still show there. TF2 loads that material only once you are in a match, so `sv_pure` rejects the custom file and uses the stock one; they are removed offline and on `sv_pure 0` community servers.
- **Particle mod overlap:** Cueki's Preloader uses one mod per `.pcf` file. Picking `tfsweep` replaces another particle mod's changes to the same file; changes to one file cannot be combined.
- **In-place patched particles:** in `tf/custom`, particle files patched in place by another tool (such as Cueki's Preloader) are left alone. Use the preloader output for those.

## Uninstall

- **tf/custom:** click **Uninstall** in TF Sweep, run `tfsweep clean`, or delete `tf/custom/tfsweep.vpk`.
- **Cueki's Preloader:** click **Uninstall** in TF Sweep (or run `tfsweep clean`), then install again from the preloader so the game drops TF Sweep's files.

Settings and set-aside mods stay in `%AppData%\tfsweep` (and window data in `%LocalAppData%\tfsweep`) on Windows, or `~/.config/tfsweep` on Linux. Delete those folders to remove everything.

## Benchmarks

Measured in Source SDK 2013 timedemos of recorded 22-bot matches (full TF Sweep build vs stock):

| Test | Result vs stock |
|---|---|
| Typical 22-bot match | +12.7% average FPS |
| Heavy 22-bot match | +17.2% average FPS (up to about 2% less with the shipped war paint method) |
| Loading every replaced model | 2.59 s instead of 18.7 s |

The slowest 1% of frames stayed slightly below stock in both matches. Full tables, setup and method are in [Benchmarks](docs/benchmarks.md).

## CLI

Run `tfsweep <command> -h` for a command's flags.

<details>
<summary>Commands</summary>

```
tfsweep ui [-browser|-no-browser]   open the interface (also when started without a command)
tfsweep build [options]             build with the given or saved options
tfsweep plan [options]              show what a build would do, without writing anything
tfsweep status                      compare the installed build with the game
tfsweep clean                       remove the build
tfsweep items -q TEXT               search items: release date, removed or kept
tfsweep weapons -q TEXT             search weapons: whether their war paints and sheen are removed
tfsweep eras [-all]                 list the updates you can pick
tfsweep version                     print the version
```

</details>

## Documentation

- [How it works](docs/how-it-works.md): each removal, the outputs, other mods
- [Benchmarks](docs/benchmarks.md): frame times and model load cost against stock and No-Hats-Mod bgum
- [Building from source](docs/building.md): build, tests, interface development, releases
- [Credits](docs/credits.md)

## License

[MIT](LICENSE). Game data and art belong to Valve Corporation and the TF2 Wiki (CC BY-NC-SA 3.0); see [credits](docs/credits.md).
