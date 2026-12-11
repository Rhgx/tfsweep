// Command devserver runs the UI against the fake game for visual checks. It is not part of the shipped
// binary. With TFSWEEP_TF set it reads names, icons and effects from the installed game (read-only).
//
//	go run ./internal/ui/devserver -addr 127.0.0.1:8765 -installed stale
//
// For work on the page, give it a fixed token and run "pnpm dev" in internal/ui/web; Vite proxies /api here.
//
//	go run ./internal/ui/devserver -addr 127.0.0.1:8765 -token dev
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/ui"
	"tfsweep/internal/ui/fakegame"
)

func main() {
	addr := flag.String("addr", "", "listen address (default: random port on 127.0.0.1)")
	open := flag.Bool("open", false, "open the browser")
	installed := flag.String("installed", "no", "existing build: no, current (made for this game version) or stale")
	skipped := flag.Bool("skipped", false, "a particle file was modified by another tool, so tf/custom cannot patch it")
	exceptions := flag.Bool("exceptions", false, "start with a few exceptions saved")
	others := flag.Bool("others", false, "other mods at the output location replace some of the same files")
	output := flag.String("output", "custom", "saved output: custom or preloader")
	token := flag.String("token", "", "fixed token instead of a random one, for the Vite proxy")
	flag.Parse()

	g, err := fakegame.Realistic(os.Getenv("TFSWEEP_TF"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	g.BuildDelay = 1200 * time.Millisecond
	if *skipped {
		g.Skipped = []build.SkippedFile{{Path: "particles/item_fx.pcf", Reason: "modified in place by another tool"}}
	}

	if *others {
		g.Others = []build.OtherMod{
			{Name: "addons/Ultimate Visual Fix Pack", Title: "Ultimate Visual Fix Pack", Shared: 302, Example: "materials/models/weapons/c_models/c_shotgun/c_shotgun.vmt"},
			{Name: "addons/NoHats", Title: "No Hats Mod", Shared: 29613, Example: "models/player/items/all_class/all_domination_b.mdl"},
			{Name: "particles/Soaked_Mod", Title: "Soaked_Mod", Shared: 1, Example: "particles/weapon_unusual_cool.pcf", Managed: true},
		}
	}

	opts := fakegame.DefaultOptions()
	opts.Output = build.Output(*output)
	if *exceptions {
		opts.KeepItems = []int{126}
		opts.RemoveItems = []int{940}
		opts.KeepEffects = []int{13}
	}
	switch *installed {
	case "no":
	case "current":
		g.SetBuilt(g.Patch, opts)
	case "stale":
		g.SetBuilt(g.Patch-11021, opts)
	default:
		fmt.Fprintf(os.Stderr, "unknown -installed value %q\n", *installed)
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, "fake game:", g.Describe())

	store := &fakegame.Store{Saved: &opts}
	err = ui.Run(g, ui.RunOptions{
		Addr:        *addr,
		OpenBrowser: *open,
		Token:       *token,
		Store: &ui.Store{
			Load:     store.Load,
			Save:     store.Save,
			Defaults: fakegame.DefaultOptions,
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
