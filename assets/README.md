# assets

Compiled models that replace hidden cosmetics, embedded into the binary by `assets.go`.

- `compiled/`: what gets embedded. `.mdl`, `.vvd`, `.dx90.vtx` and (stubs only) `.phy`, plus `index.json`, which maps every (class, bodygroup set) to its restore model.
- `src/`: QC and SMD sources. `src/stub/` is hand written; `src/restore/` and `src/restore_sets.json` are generated from the installed game.
- `tools/`: the Python scripts that generate the sources, compile them and verify the output.

DX8 (`.dx80.vtx`) and software (`.sw.vtx`) files are not produced or embedded; the game only reads `.dx90.vtx`.

## Stub model

`Stub()` returns `compiled/stub/degenerate`, built from `src/stub/degenerate.qc`. It has one bone (`bip_head`), an `unusual` attachment on it (where unusual effects anchor, as on most stock hats), one `idle` sequence, a 1 unit cube collision model (so a `.phy` with the matching checksum exists) and the internal name `tfsweep/stub.mdl`.

Its one body part holds one triangle whose three vertices are all at the origin. The triangle uses `hlmv/shadow` (`hl2/hl2_misc_dir.vpk`, which TF2 mounts). It is an opaque `UnlitGeneric` material with `$color [0 0 0]` and no textures, so the only thing loaded is a 101 byte VMT, and being opaque it keeps the wearable out of the translucent render pass. The vertices differ only in texture coordinates; with identical vertices studiomdl drops the triangle.

## Restore models

A restore model draws the default (submodel 0) parts of the class model that a cosmetic hides, so the player does not look incomplete when the cosmetic is removed. One body part per bodygroup, each always on, bonemerged through bone names that are identical to the class skeleton, plus an `unusual` attachment on `bip_head`. No flexes, no LODs, no collision model.

How the sets are found (`tools/restore_sets.py`):

- Items from `tf/scripts/items/items_game.txt` with `item_slot` `head` or `misc` after prefab resolution (space separated, nested prefabs, applied right to left like `MergeDefinitionPrefab`).
- Hidden bodygroups: `visuals/player_bodygroups` entries with value `1` (the game ignores `0` entries, see `CEconEntity::UpdateBodygroups`), plus each style's `additional_hidden_bodygroups`. Every distinct set is recorded for every class in `used_by_classes`.
- Each class model (`models/player/<class>.mdl`, `demo` for Demoman) is read to find which bodygroups exist and whether submodel 0 has a mesh.
- A set keeps only its parts that exist on the class model and are visible by default. Sets with nothing left to draw are listed under `skipped` and need the plain stub. Sets that end up with the same parts share one compiled model.

As of Smissmas 2026 (December 2026): 150 combinations, 62 need a restore model, 88 have nothing to restore, 24 distinct restore models. Highest `skin_red`/`skin_blu` index on a head or misc item: 7 (items 150, 777, 10282), so every restore model has 8 skin families: even indices RED, odd indices BLU.

Mesh source: every part is extracted from the installed game's class model (`tools/gen_sources.py` reads `.mdl` bones, body parts, models and meshes, `.vvd` vertices and bone weights, and `.dx90.vtx` strip groups). Materials, material directories and the RED/BLU texture pairs come from the class model's own skin table.

## Rebuilding

Needs Windows, the installed game and Python with the `vpk` package (`pip install vpk`). `-Python` defaults to `python` on `PATH`; pass the interpreter of a virtual environment to use that instead.

```powershell
powershell -ExecutionPolicy Bypass -File assets\tools\rebuild.ps1 [-Python <python.exe>] [-TF <tf dir>] [-Scratch <dir>]
```

`-TF` defaults to `TFSWEEP_TF`, then to the default Steam path. `-Scratch` defaults to `%TEMP%\tfsweep_assets`. The script runs, in order (each with `python -I -B`, so nothing is imported from the working directory and no `__pycache__` is written):

1. `restore_sets.py <tf> src\restore_sets.json`: finds the needed sets.
2. `gen_sources.py <tf> src`: writes `src\restore\<class>\parts\*.smd` (the class skeleton plus one SMD per needed part) and one QC per restore model.
3. `build.py <tf> . <scratch>`: compiles the stub and every restore QC, copies the output into `compiled\`, verifies it and writes `compiled\index.json`.

After a rebuild, run `go test ./assets/...`.

How `build.py` runs the compiler:

- It writes `<scratch>\mod\gameinfo.txt`, whose only writable search paths are the scratch folder itself; the game's `tf2_misc`, `tf2_textures`, `hl2_misc` and `hl2_textures` VPKs are mounted read only so studiomdl can see the materials.
- It runs `bin\studiomdl.exe -game <scratch>\mod -nop4 -verbose <qc>` (logs in `<scratch>\logs`). The 32-bit compiler is used on purpose: `bin\x64\studiomdl.exe` crashes with an access violation in the mesh optimizer on the degenerate stub triangle.
- It zeroes the runtime pointer fields studiomdl leaks into every `.mdl` (texture material pointers, model and mesh vertex data pointers; stock models carry the same leftovers and the game ignores them), so rebuilds are byte-for-byte reproducible.
- It fails if any file under the game install was modified while it ran.

Verification done by `build.py` for every model: `.mdl`, `.vvd`, `.dx90.vtx` and `.phy` checksums agree, and the body part counts of `.mdl` and `.vtx` agree. For restore models it also compares against the class model: every bone exists in the class skeleton with the same bind pose, every triangle matches a source triangle (positions, normals, texture coordinates, winding, bone weights by bone name), and the skin families alternate the class model's RED and BLU textures.

Conversion details: compiled vertex and bone data are in the same space as SMD source (no axis rotation), the skeleton is rebuilt from the inverse `poseToBone` matrices, texture `v` is stored flipped (`1 - v`), and studiomdl reverses SMD triangle winding, so the extractor writes triangles in reverse order.

## Credits

The restore meshes are extracted from Valve's Team Fortress 2 class models at build time on the developer's machine. No-Hats-Mod bgum (Fedora31 and contributors) was the reference for the restore approach; its sources were not used.
