# Building from source

You need:

- Go 1.26 or newer
- Node.js 22.12 or newer (or 20.19 or newer)
- pnpm 11 (the version in `internal/ui/web/package.json`; `corepack enable` picks it up)

## Build

```
go generate ./internal/ui
go build -ldflags=-H=windowsgui ./cmd/tfsweep
```

On Linux, leave out the flag:

```
go generate ./internal/ui
go build ./cmd/tfsweep
```

`go generate` installs the interface's dependencies and builds it (Vite, React and TypeScript in `internal/ui/web`) into `internal/ui/web/dist`, which the binary embeds. Without that step everything still builds and the tests pass, but the page only says that the interface is not built.

`-H=windowsgui` makes a Windows GUI program, so a double click opens only the app window. Commands run from a terminal still print there, but the terminal does not wait for them; in PowerShell, pipe the output (`.\tfsweep status | Out-Host`) to wait. Without the flag it is a console program, whose console window flashes up before it hides.

## Tests

```
go test ./...
```

Tests that read the installed game run only when `TFSWEEP_TF` points to the game's `tf` folder, and skip otherwise:

```powershell
$env:TFSWEEP_TF = 'C:\Program Files (x86)\Steam\steamapps\common\Team Fortress 2\tf'
go test ./...
```

The interface has a type check of its own:

```
cd internal/ui/web
pnpm typecheck
```

## Working on the interface

Run the dev server with a fixed token and Vite next to it, then open `http://127.0.0.1:5173`. Vite reloads the page on every change and passes `/api` on to the dev server, which uses a made-up game (or the installed one, read only, when `TFSWEEP_TF` is set):

```
go run ./internal/ui/devserver -addr 127.0.0.1:8765 -token dev
cd internal/ui/web
pnpm install
pnpm dev
```

The dev server stops 15 seconds after the page is closed. `go run ./internal/ui/devserver -help` lists the states it can show.

## Maintainer tools

These need files that are not in this repository, and only matter when the embedded data or art changes.

- `tools/gendata` converts the release dates of the weapon-versions research (`eras.txt`, compiled from the Official TF2 Wiki) into `internal/eras/items.json`:
  `go run ./tools/gendata -eras <path to eras.txt> -out internal/eras/items.json`
- `tools/genthumbs` makes the update thumbnails in `internal/ui/updateart` from the update art of the weapon-versions mod:
  `go run ./tools/genthumbs -mod <weapon-versions>/game/mod_tf -out internal/ui/updateart`
- `assets/tools` rebuilds the stub and restore models from the installed game; see `assets/README.md`.
- `testing/sdk` runs the in-game checks and benchmarks in a Source SDK 2013 build of TF2; see `testing/sdk/README.md`. `testing/ingame` is the kit for checks in TF2 itself. `testing/demos` holds benchmark demos recorded there that also play in TF2.

## Releases

Pushing a tag like `v0.1.0` runs `.github/workflows/release.yml`. It builds the interface, runs the tests and cross-compiles Windows (amd64, arm64) and Linux (amd64, arm64) binaries with the version from the tag. Windows builds get their icon and version info from `cmd/tfsweep/winres/winres.json` through go-winres. The archives, each with `README.md`, `LICENSE` and `THIRD_PARTY_NOTICES.txt` (the Linux ones in a folder named like the archive), and a `SHA256SUMS.txt` go to a draft GitHub release, which is published by hand after a check.

Running the workflow by hand (workflow_dispatch) builds the same archives as version `dev` and uploads them as workflow artifacts, without a release.
