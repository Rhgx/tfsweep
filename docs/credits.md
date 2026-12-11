# Credits

Team Fortress 2 and everything in it belong to Valve Corporation. TF Sweep is a fan-made tool and is not affiliated with or endorsed by Valve.

## Game content

- The restore models in `assets/compiled/restore` are built from Valve's TF2 class models, with meshes extracted from the installed game. The stub model is hand made.
- The update thumbnails in `internal/ui/updateart` are made from Valve's update artwork, through the update art of Era Fortress (the weapon-versions mod) by Rocks.
- Everything a build writes (models, materials, particle files) is derived from the player's own installed game at build time.
- The test fixtures in `internal/vmt/testdata` (weapon materials, and `yeti_hardhat.vmt`, the material of the Yeti Park Hardhat cosmetic) `internal/mdl/testdata` (models) and `internal/pcf/testdata` (`nemesis.pcf`, a particle file) are unchanged files from TF2's VPKs, and `internal/steam/testdata` holds copies of TF2's `gameinfo.txt` and `steam.inf`, kept for the parser tests.

## Data

- Item and update release dates (`internal/eras/items.json`) come from the [Official TF2 Wiki](https://wiki.teamfortress.com), licensed under [CC BY-NC-SA 3.0](https://creativecommons.org/licenses/by-nc-sa/3.0/). They were compiled by the weapon-versions research and converted by `tools/gendata`. The file is under the same license.

## Mods and tools

- [Cueki's Preloader](https://github.com/cueki/casual-pre-loader) by Cueki: the way to use mods on Valve's casual servers. TF Sweep writes its output in the preloader's addon and particle mod formats.
- No-Hats-Mod bgum by Fedora31 and contributors: the research and benchmark reference, and the inspiration for restoring default headgear. Its files and sources are not used.
- [warpaint-viewer](https://github.com/Rhgx/warpaint-viewer) by Rocks: the particle engine and the VertexLitGeneric shader of the effect preview are adapted from it. warpaint-viewer is GPL-3.0; its author provides the adapted code here under TF Sweep's MIT License.

## Libraries

- [React](https://react.dev) and React DOM, Meta Platforms, MIT. The interface.
- [three.js](https://threejs.org), MIT. Draws the effect previews.
- [Lucide](https://lucide.dev) icons through lucide-react, ISC. Used only for interface icons.
- [go-webview2](https://github.com/jchv/go-webview2) by John Chadwick, MIT, with [go-winloader](https://github.com/jchv/go-winloader), ISC, and Microsoft's WebView2 loader, BSD-3-Clause. The Windows app window.
- [purego](https://github.com/ebitengine/purego) by the Ebitengine Authors, Apache-2.0. Loads WebKitGTK for the Linux app window.
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys), BSD-3-Clause. Windows registry and system calls.

The full license texts are in [THIRD_PARTY_NOTICES.txt](../THIRD_PARTY_NOTICES.txt).
