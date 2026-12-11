# Windows resources

`winres.json` describes the resources linked into the Windows executable: the app icon, the version
information and the manifest (Common Controls v6, per-monitor v2 DPI awareness, long paths, run as the
invoking user). Release builds turn it into `.syso` files next to `main.go`, which `go build` links in:

```powershell
go run github.com/tc-hib/go-winres@v0.3.3 make --in cmd/tfsweep/winres/winres.json --out cmd/tfsweep/rsrc --product-version $V --file-version $V
go build -ldflags "-H=windowsgui -X tfsweep/internal/build.ToolVersion=$V" -o tfsweep.exe ./cmd/tfsweep
```

The generated `rsrc_windows_*.syso` files are build output; do not commit them.

The icons are `icon.svg` (the app tile) rendered at 256, 48, 32 and 16 pixels with transparent corners.
ImageMagick's own SVG renderer drops the clip path that puts the front of the ring over the planet, so
the tile is rendered once at 1024 pixels by headless Edge and then scaled down:

```powershell
$dir = Resolve-Path cmd/tfsweep/winres
$tmp = New-Item -ItemType Directory -Force (Join-Path $env:TEMP "tfsweep-icon")
Copy-Item "$dir/icon.svg" $tmp
'<!doctype html><style>html,body{margin:0;background:transparent}img{display:block;width:1024px;height:1024px}</style><img src="icon.svg">' |
    Set-Content -Encoding utf8 "$tmp/render.html"
Start-Process -Wait "${env:ProgramFiles(x86)}\Microsoft\Edge\Application\msedge.exe" -ArgumentList @(
    "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
    "--default-background-color=00000000", "--user-data-dir=$tmp\profile", "--window-size=1024,1024",
    "--screenshot=$tmp\icon1024.png", "file:///$("$tmp" -replace '\\', '/')/render.html")
foreach ($s in 256, 48, 32, 16) {
    magick "$tmp/icon1024.png" -filter Lanczos -resize "${s}x${s}" -strip "PNG32:$dir/icon$s.png"
}
```
