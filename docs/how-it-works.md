# How it works

TF Sweep builds a mod from the game you have installed. It reads the item schema, the particle files and the weapon materials at build time, so it never ships stale copies of Valve's files, and a rebuild after a TF2 update takes seconds.

## Why not a whole-file "no hats" mod

The usual approach, used by No-Hats-Mod bgum (compared here as its 2026-10-03 release), has costs that this tool avoids:

- **Empty `.vtx` files.** About 7,800 cosmetics are hidden with zero-byte `.dx90.vtx` files. The stock `.mdl`, `.vvd` and `.phy` still load, so the hat still follows the skeleton (933 of those models have jiggle bones); only the draw is skipped.
- **Rebuilt default headgear per item.** About 2,000 unique restore models, 63 MB of vertex data, where the schema needs at most about 120 class and bodygroup combinations.
- **Frozen particle files.** Whole copies of 32 particle files, which go stale: 65 effects in today's files are missing from them, 15 regular taunt effects among them.
- **Broken war paint textures.** Pattern textures overwritten with 2x2 images break the paint compositor, which explains the endless loading, black textures and lost frames people report.

## Cosmetics: one shared stub model

Every hidden cosmetic path gets the same tiny stub model: one bone (`bip_head`), no visible geometry, no materials, one idle sequence. Identical files are stored once in the VPK, so 10,000 paths cost little more than one model plus directory entries. The game loads about 1 KB per hidden cosmetic, with nothing to animate, no jiggle bones and no textures.

- The stub's bone carries an `unusual` attachment, like most stock hats, so an unusual effect you keep on a removed hat still sits on the head.
- Where the stock cosmetic has a `.phy`, a stub `.phy` with the stub's checksum goes with it, so the game never pairs the stub with the stock collision model.
- The internal model name is the same in every copy, so every copy is the same file. A per-path name makes no difference in game.

**Voodoo-Cursed Souls** switch their class to its zombie skin during Halloween and full moons. That skin draws with zombie materials that have see-through holes, which the soul's own model fills. When a soul is removed, each zombie material of its class becomes a `patch` material that includes the class's normal material in its place (`scout_red_zombie_alphatest` includes `scout_red`, and so on, über-charge skins included), so the class looks as it does without the soul. A soul you keep leaves its class's zombie materials alone.

## Default headgear

When a removed cosmetic hid part of the class model (a hat, headphones, grenades), the path gets a restore model instead of the stub: just the default parts, bonemerged to the class skeleton. There are about 150 class and bodygroup combinations, served by about 24 distinct restore models, each with enough RED and BLU skin families to cover the skin indexes items use. The meshes are extracted from the installed game's class models. Turn off **Show default headgear** to leave those parts hidden, like the original No Hats Mod.

## Unusual effects, killstreak eyes and Halloween spells

Each chosen particle system is hollowed: its emitters, renderers, operators, initializers and children are removed and its particle limit is set explicitly. The system still exists, so the game never logs an unknown particle system, but it draws nothing. A system is hollowed only when no kept effect uses it.

After hollowing, the file is pruned: elements nothing reaches any more (the operators and child links that only hollowed systems used) are dropped, and the string table is rebuilt. Every other system in the file is left byte for byte as the game has it.

Halloween spells empty only what adds to the game's own effects: footprints, Exorcism ghosts and the embers on players burned by a spectral flamethrower. Pumpkin bombs and spectral flames stay, because they replace explosions and flames, and emptying them would hide gameplay.

## War paints

Every weapon material with a `WeaponSkin` proxy keeps the proxy and gets a detail layer of its own stock `$basetexture` (`$detailblendmode 3`, a straight fade, at factor 1). The proxy only ever swaps `$basetexture` for the finished paint, so the stock texture draws over the paint in color and phong mask alike. Pattern textures are never touched.

The proxy stays because the backpack and loadout show a painted weapon only once the paint is finished, and while one item panel waits, the others on that screen don't load their names. Without the proxy, the paint never finishes and those panels load forever. With it, the paint finishes as in the stock game and the panel shows the weapon with its stock texture.

Paint kits that bring their own material (gold, metal, rainbow and similar looks) get the stock material their base texture belongs to, with the same edit.

War paints are removed per weapon, not per paint: the proxy lives in the weapon's material, so a weapon shows every paint or none. Keep a weapon under Exceptions to see its paints again.

## Killstreak sheens, stat clocks, Australiums

- **Killstreak sheens:** the `AnimatedWeaponSheen` proxy is removed from the weapon's materials and the sheen pass is turned off.
- **Stat clocks:** every Strange decorated weapon attaches the same `models/weapons/c_models/stattrack.mdl`, which gets the stub.
- **Australiums:** an Australium weapon is the stock weapon's model drawn with gold skins. The tool rewrites those models' skin tables so each gold skin family draws with the stock family of the same team. The Golden Frying Pan uses such skins of the Frying Pan's model, so it goes too. Only the `.mdl` changes; its checksum stays, so the game's own `.vvd` and `.dx90.vtx` still go with it.

Festivizer lights, botkiller and MvM loot attachments, and action items (canteens, spellbooks, the ConTracker) get the stub like cosmetics.

## Choosing by update

Each category can keep everything, remove everything, or remove only what came out after a chosen update. Release dates come from the Official TF2 Wiki and are embedded in the binary.

- Several items can share one model path (reskins, promo copies, styles). A path is hidden only if every item using it is hidden; keeping wins.
- Items newer than the embedded data count as newer than every past update.
- Exceptions always keep or always remove a single item, effect, weapon or spell.

## Outputs

| Output | Where | Use |
|---|---|---|
| tf/custom | `tf/custom/tfsweep.vpk` | Community servers and offline. One file; delete it to uninstall. |
| Cueki's Preloader | an addon (`mods/addons/tfsweep`) and a particle mod (`mods/particles/tfsweep`) in Cueki's Preloader | Valve casual servers. |

Valve's casual servers don't accept custom particle files from `tf/custom` (`sv_pure`), so unusual effects only go away there through Cueki's Preloader. In the preloader:

1. Tick `tfsweep` in the addons list.
2. Pick `tfsweep` for every particle file it offers. The preloader takes one mod per particle file, so picking `tfsweep` for a file replaces another particle mod's changes to that same file. `item_fx.pcf` is split the preloader's way, and only the half with removed effects is written, so the other half stays free for another mod.
3. Turn off "Attempt to automatically fix broken models" if it is on. It moves materials that sit under a replacement model's material folder, which brings war paints, sheens and Voodoo-Cursed Soul skins back.
4. Install.

TF Sweep only replaces folders it owns (empty, or carrying its own manifest). Each part is built next to the old one and swapped in.

The tf/custom VPK carries whole copies of the particle files it changes, rebuilt from the installed game, so it goes stale after a TF2 update. Every build records the game version, and `tfsweep status` tells you when to rebuild. A particle file that another tool patched in place (as Cueki's Preloader does) no longer matches the game's index, so the tf/custom output leaves its effects alone and says so.

## Other mods with the same files

After a plan or build, the Mods page lists other mods at the output that replace any of the same files: VPKs and folders in `tf/custom`, or addons and particle mods in the preloader.

- **Set aside** moves a mod, with its VPK parts and sound caches, to `set-aside/<time>/` in TF Sweep's config folder (`%AppData%\tfsweep` on Windows, `~/.config/tfsweep` on Linux). Move it back to restore it.
- Preloader particle mods are not set aside: the preloader's particle list already picks one mod per file.
- The preloader's own `_casual_preloader` VPKs in `tf/custom` are not set aside either; the preloader rewrites them on every install.
- Merging another mod's edits to the same files is not done. When the overlap is small, such as a fix pack that edits a few of the same weapon materials, putting TF Sweep higher in the preloader's load order is the lighter fix.

A build also removes TF Sweep's own older builds at other places (an older file name, or the other output) unless you untick **Replace other installs**.
