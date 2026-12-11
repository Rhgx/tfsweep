// Command tfsweep builds a TF2 mod that removes cosmetics, unusual effects, war paints and other
// clutter, chosen by era and by category, from the installed game's own files.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
	"tfsweep/internal/ui"
)

const usage = `tfsweep %s: removes cosmetics, unusual effects, war paints and other clutter from TF2.

Usage:
  tfsweep build  [options]   build the mod
  tfsweep plan   [options]   show what a build would do, without writing anything
  tfsweep status [options]   compare the existing build with the installed game
  tfsweep clean  [options]   remove the build
  tfsweep items  -q TEXT     search items: definition index, name, release date, removed or kept
  tfsweep weapons -q TEXT    search weapons: whether their war paints and sheen are removed
  tfsweep eras   [-all]      list the updates an era can be set to
  tfsweep ui     [-tf DIR]   open the user interface (also when started without a command)
  tfsweep version            print the version

Options start from the saved choices (see -save) and the flags change them.
Run "tfsweep <command> -h" for the flags of a command.
`

// errUsage marks a command line mistake; the flag package has already printed the details.
var errUsage = errors.New("usage")

func main() {
	// Started without a command (for example by double-clicking the executable): open the user interface.
	cmd, args := "ui", []string(nil)
	// Double-clicked, there is no console, so errors go to a message box or desktop dialog.
	gui := setUpConsole(len(os.Args) > 1)
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	err := run(cmd, args, os.Stdout)
	switch {
	case errors.Is(err, errUsage):
		os.Exit(2)
	case err != nil && gui:
		showError("tfsweep: " + err.Error())
		os.Exit(1)
	case err != nil:
		fmt.Fprintln(os.Stderr, "tfsweep:", err)
		os.Exit(1)
	}
}

func run(cmd string, args []string, out io.Writer) error {
	switch cmd {
	case "build":
		return runBuild(args, out)
	case "plan":
		return runPlan(args, out)
	case "status":
		return runStatus(args, out)
	case "clean":
		return runClean(args, out)
	case "items":
		return runItems(args, out)
	case "weapons":
		return runWeapons(args, out)
	case "eras":
		return runEras(args, out)
	case "ui":
		return runUI(args, out)
	case "version", "-version", "--version":
		fmt.Fprintf(out, "tfsweep %s\n", build.ToolVersion)
		return nil
	case "help", "-h", "-help", "--help":
		fmt.Fprintf(out, usage, build.ToolVersion)
		return nil
	}
	fmt.Fprintf(os.Stderr, usage, build.ToolVersion)
	return fmt.Errorf("unknown command %q", cmd)
}

// runUI shows the user interface in an app window (or the default browser) and returns when it closes.
func runUI(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	tf := fs.String("tf", "", "the game's tf folder (found through Steam when empty)")
	addr := fs.String("addr", "", "listen address on 127.0.0.1 (a free port when empty)")
	browser := fs.Bool("browser", false, "open the default browser instead of the app window")
	noBrowser := fs.Bool("no-browser", false, "print the address instead of opening a window or the browser")
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	g, err := loadGame(*tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	return ui.Run(g, ui.RunOptions{Addr: *addr, Window: !*browser && !*noBrowser, OpenBrowser: !*noBrowser})
}

// optionFlags are the flags shared by build and plan. Only flags given on the command line change the
// saved options.
type optionFlags struct {
	fs *flag.FlagSet

	tf, era, out, outPath, preloader             string
	cosmetics, actionItems                       string
	cosmeticEffects, tauntEffects, weaponEffects string
	keep, remove                                 string
	keepPaints, removePaints                     string
	keepSheens, removeSheens                     string
	keepSpells, removeSpells                     string
	festivizers, botkillers, warpaints, spells   string
	restore, killstreakEyes, killstreakSheens    bool
	statClocks, australiums                      bool
	keepOtherBuilds, save                        bool
}

func newOptionFlags(name string, choices bool) *optionFlags {
	f := &optionFlags{fs: flag.NewFlagSet(name, flag.ContinueOnError)}
	f.fs.StringVar(&f.tf, "tf", "", "the game's tf folder (found through Steam when empty)")
	f.fs.StringVar(&f.out, "out", "", "output kind: custom (a VPK in tf/custom) or preloader (installed into Cueki's Preloader)")
	f.fs.StringVar(&f.outPath, "o", "", "the custom VPK (default tf/custom/tfsweep.vpk)")
	f.fs.StringVar(&f.preloader, "preloader", "", "Cueki's Preloader folder (default: a standard install)")
	if !choices {
		return f
	}
	f.fs.StringVar(&f.era, "era", "", `era date YYYY-MM-DD for categories in era mode ("today" keeps every item)`)
	f.fs.StringVar(&f.cosmetics, "cosmetics", "", "cosmetics: off, era or all")
	f.fs.BoolVar(&f.restore, "restore", false, "draw the default headgear a removed cosmetic used to hide")
	f.fs.StringVar(&f.actionItems, "action-items", "", "action items (canteens, spellbooks): off, era or all")
	f.fs.StringVar(&f.festivizers, "festivizers", "", "festivizer lights: off, era or all")
	f.fs.StringVar(&f.botkillers, "botkillers", "", "botkiller and other MvM loot parts: off, era or all")
	f.fs.StringVar(&f.warpaints, "warpaints", "", "war paints and weapon skins: off, era or all")
	f.fs.StringVar(&f.cosmeticEffects, "cosmetic-effects", "", "unusual cosmetic effects: off, era or all")
	f.fs.StringVar(&f.tauntEffects, "taunt-effects", "", "unusual taunt effects: off, era or all")
	f.fs.StringVar(&f.weaponEffects, "weapon-effects", "", "unusual weapon effects: off, era or all")
	f.fs.BoolVar(&f.killstreakEyes, "killstreak-eyes", false, "remove killstreak eye glows")
	f.fs.BoolVar(&f.killstreakSheens, "killstreak-sheens", false, "remove killstreak weapon sheens")
	f.fs.BoolVar(&f.statClocks, "stat-clocks", false, "remove the stat clock on strange decorated weapons")
	f.fs.BoolVar(&f.australiums, "australiums", false, "draw Australium weapons like the stock weapon")
	f.fs.StringVar(&f.spells, "spells", "", "Halloween spell footprints, Exorcism ghosts and spectral flame embers: off, era or all")
	f.fs.StringVar(&f.keep, "keep", "", "item definition indexes always kept, comma separated (replaces the saved list)")
	f.fs.StringVar(&f.remove, "remove", "", "item definition indexes always removed, comma separated (replaces the saved list)")
	f.fs.StringVar(&f.keepPaints, "keep-warpaints", "", "weapons (an item definition index of each) whose war paints are always kept, comma separated")
	f.fs.StringVar(&f.removePaints, "remove-warpaints", "", "weapons whose war paints are always removed, comma separated")
	f.fs.StringVar(&f.keepSheens, "keep-sheens", "", "weapons whose killstreak sheen is always kept, comma separated")
	f.fs.StringVar(&f.removeSheens, "remove-sheens", "", "weapons whose killstreak sheen is always removed, comma separated")
	f.fs.StringVar(&f.keepSpells, "keep-spells", "", "spells always kept, comma separated: 1005 footprints, 1009 Exorcism, 1008 spectral flame embers")
	f.fs.StringVar(&f.removeSpells, "remove-spells", "", "spells always removed, comma separated (ids as for -keep-spells)")
	f.fs.BoolVar(&f.keepOtherBuilds, "keep-other-builds", false, "leave this tool's builds at other places (tf/custom, the preloader) in place")
	f.fs.BoolVar(&f.save, "save", false, "save these options as the defaults for the next run")
	return f
}

// parse reads the flags and returns the saved options changed by every flag that was given.
func (f *optionFlags) parse(args []string) (build.Options, error) {
	if err := f.fs.Parse(args); err != nil {
		return build.Options{}, errUsage // the flag package printed the problem or the help
	}
	if f.fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "unexpected arguments: %v\n", f.fs.Args())
		return build.Options{}, errUsage
	}
	opts, err := build.LoadConfig()
	if err != nil {
		return build.Options{}, err
	}
	var errs []error
	f.fs.Visit(func(fl *flag.Flag) {
		var err error
		switch fl.Name {
		case "era":
			opts.Era = f.era
			if f.era == "today" {
				opts.Era = ""
			}
		case "cosmetics":
			opts.Cosmetics, err = parseMode(fl.Name, f.cosmetics)
		case "restore":
			opts.RestoreHeadgear = f.restore
		case "action-items":
			opts.ActionItems, err = parseMode(fl.Name, f.actionItems)
		case "festivizers":
			opts.Festivizers, err = parseMode(fl.Name, f.festivizers)
		case "botkillers":
			opts.Botkillers, err = parseMode(fl.Name, f.botkillers)
		case "warpaints":
			opts.Warpaints, err = parseMode(fl.Name, f.warpaints)
		case "cosmetic-effects":
			opts.CosmeticEffects, err = parseMode(fl.Name, f.cosmeticEffects)
		case "taunt-effects":
			opts.TauntEffects, err = parseMode(fl.Name, f.tauntEffects)
		case "weapon-effects":
			opts.WeaponEffects, err = parseMode(fl.Name, f.weaponEffects)
		case "killstreak-eyes":
			opts.KillstreakEyes = f.killstreakEyes
		case "killstreak-sheens":
			opts.KillstreakSheens = f.killstreakSheens
		case "stat-clocks":
			opts.StatClocks = f.statClocks
		case "australiums":
			opts.Australiums = f.australiums
		case "keep-other-builds":
			opts.KeepOtherBuilds = f.keepOtherBuilds
		case "spells":
			opts.HalloweenSpells, err = parseMode(fl.Name, f.spells)
		case "keep":
			opts.KeepItems, err = parseIDs(fl.Name, f.keep)
		case "remove":
			opts.RemoveItems, err = parseIDs(fl.Name, f.remove)
		case "keep-warpaints":
			opts.KeepWarpaints, err = parseIDs(fl.Name, f.keepPaints)
		case "remove-warpaints":
			opts.RemoveWarpaints, err = parseIDs(fl.Name, f.removePaints)
		case "keep-sheens":
			opts.KeepSheens, err = parseIDs(fl.Name, f.keepSheens)
		case "remove-sheens":
			opts.RemoveSheens, err = parseIDs(fl.Name, f.removeSheens)
		case "keep-spells":
			opts.KeepSpells, err = parseIDs(fl.Name, f.keepSpells)
		case "remove-spells":
			opts.RemoveSpells, err = parseIDs(fl.Name, f.removeSpells)
		case "out":
			switch build.Output(f.out) {
			case build.OutputCustom, build.OutputPreloader:
				opts.Output = build.Output(f.out)
			default:
				err = fmt.Errorf("-out %q: want custom or preloader", f.out)
			}
		}
		errs = append(errs, err)
	})
	if f.outPath != "" {
		opts.OutPath = f.outPath
	}
	if f.preloader != "" {
		opts.PreloaderPath = f.preloader
	}
	if err := errors.Join(errs...); err != nil {
		return build.Options{}, err
	}
	return opts, nil
}

func parseMode(name, value string) (build.Mode, error) {
	if m := build.Mode(value); m.Valid() {
		return m, nil
	}
	return "", fmt.Errorf("-%s %q: want off, era or all", name, value)
}

func parseIDs(name, value string) ([]int, error) {
	var ids []int
	for field := range strings.SplitSeq(value, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		id, err := strconv.Atoi(field)
		if err != nil || id < 0 {
			return nil, fmt.Errorf("-%s: %q is not an item definition index", name, field)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func loadGame(tf string, out io.Writer) (*build.Game, error) {
	start := time.Now()
	g, err := build.LoadGame(tf)
	if err != nil {
		return nil, err
	}
	field(out, "Game", "%s (patch %d, loaded in %s)", g.TFDir(), g.PatchVersion(), seconds(time.Since(start)))
	return g, nil
}

func runBuild(args []string, out io.Writer) error {
	f := newOptionFlags("build", true)
	replace := f.fs.String("replace", "", "other mods to move out of the way first, comma separated, as plan lists them")
	opts, err := f.parse(args)
	if err != nil {
		return err
	}
	g, err := loadGame(f.tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	for name := range strings.SplitSeq(*replace, ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		dest, err := g.SetAside(opts, name)
		if err != nil {
			return err
		}
		field(out, "Set aside", "%s, moved to %s", name, dest)
	}
	start := time.Now()
	res, err := g.Build(opts)
	if err != nil {
		return err
	}
	printPlan(out, g, opts, res.Plan)
	field(out, "Wrote", "%s (%s in %s)", res.OutPath, megabytes(res.Bytes), seconds(time.Since(start)))
	printOtherMods(out, g, opts)
	if opts.Normalized().Output == build.OutputPreloader {
		field(out, "Next", "in Cueki's Preloader, tick tfsweep in the addons list, pick it for every particle file it offers, then install")
	}
	return saveIfAsked(f.save, opts, out)
}

func printOtherMods(out io.Writer, g *build.Game, opts build.Options) {
	mods, err := g.OtherMods(opts)
	if err != nil {
		field(out, "Other mods", "could not be listed: %v", err)
		return
	}
	for _, m := range mods {
		switch {
		case m.Error != "":
			field(out, "Other mod", "%s could not be read: %s", m.Name, m.Error)
		case m.Managed && strings.HasPrefix(m.Name, "particles/"):
			field(out, "Other mod", "%s offers %d of the same particle files, such as %s (pick one mod per file in the preloader's particle list)", m.Title, m.Shared, m.Example)
		case m.Managed:
			field(out, "Other mod", "%s replaces %d of the same files, such as %s (the preloader's own file: remove the mod in the preloader)", m.Name, m.Shared, m.Example)
		case opts.Normalized().Output == build.OutputPreloader:
			field(out, "Other mod", "%s replaces %d of the same files, such as %s (put tfsweep higher in the preloader's load order, or build -replace %q to move it out of the way)", m.Title, m.Shared, m.Example, m.Name)
		default:
			field(out, "Other mod", "%s replaces %d of the same files, such as %s (build -replace %q moves it out of the way)", m.Title, m.Shared, m.Example, m.Name)
		}
	}
}

func runPlan(args []string, out io.Writer) error {
	f := newOptionFlags("plan", true)
	opts, err := f.parse(args)
	if err != nil {
		return err
	}
	g, err := loadGame(f.tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	start := time.Now()
	p, err := g.Plan(opts)
	if err != nil {
		return err
	}
	printPlan(out, g, opts, p)
	field(out, "Planned", "in %s, nothing written", seconds(time.Since(start)))
	printOtherMods(out, g, opts)
	return saveIfAsked(f.save, opts, out)
}

func saveIfAsked(save bool, opts build.Options, out io.Writer) error {
	if !save {
		return nil
	}
	if err := build.SaveConfig(opts); err != nil {
		return err
	}
	field(out, "Saved", "these options for the next run")
	return nil
}

// printPlan writes the plan summary as aligned label and value lines.
func printPlan(out io.Writer, g *build.Game, opts build.Options, p *build.Plan) {
	opts = opts.Normalized()
	era := opts.Era
	if era == "" {
		era = "today"
	} else if name := updateName(g.Updates(), era); name != "" {
		era += " (" + name + ")"
	}
	outPath := opts.OutPath
	if opts.Output == build.OutputPreloader {
		outPath = opts.PreloaderPath
	}
	if outPath == "" {
		outPath = build.DefaultOutPath(g.TFDir(), opts.Output)
	}
	if outPath == "" {
		outPath = "no preloader found, choose it with -preloader"
	}
	restore := "off"
	if opts.RestoreHeadgear {
		restore = "on"
	}
	field(out, "Output", "%s, %s", opts.Output, outPath)
	field(out, "Era", "%s", era)
	field(out, "Categories", "cosmetics %s (default headgear %s), action items %s, festivizers %s, botkillers %s, war paints %s, killstreak sheens %s, stat clocks %s, Australiums %s",
		opts.Cosmetics, restore, opts.ActionItems, opts.Festivizers, opts.Botkillers, opts.Warpaints, onOff(opts.KillstreakSheens), onOff(opts.StatClocks), onOff(opts.Australiums))
	field(out, "Unusuals", "cosmetic %s, taunt %s, weapon %s, killstreak eyes %s, Halloween spells %s",
		opts.CosmeticEffects, opts.TauntEffects, opts.WeaponEffects, onOff(opts.KillstreakEyes), opts.HalloweenSpells)
	for _, o := range []struct {
		label        string
		keep, remove []int
	}{
		{"Overrides", opts.KeepItems, opts.RemoveItems},
		{"Effect overrides", opts.KeepEffects, opts.RemoveEffects},
		{"War paint overrides", opts.KeepWarpaints, opts.RemoveWarpaints},
		{"Sheen overrides", opts.KeepSheens, opts.RemoveSheens},
		{"Spell overrides", opts.KeepSpells, opts.RemoveSpells},
	} {
		if len(o.keep)+len(o.remove) > 0 {
			field(out, o.label, "keep %v, remove %v", o.keep, o.remove)
		}
	}
	field(out, "Items", "%d removed", len(p.RemovedItems))
	field(out, "Models", "%d hidden, %d with default headgear, %d Australium models drawn stock", p.HiddenPaths, p.RestoredPaths, p.Australiums)
	field(out, "Effects", "%d removed, %d particle systems emptied", len(p.RemovedEffects), p.Systems)
	field(out, "Materials", "%d weapon materials changed, %d zombie skin materials made normal", p.Materials, p.SkinMaterials)
	field(out, "Files", "%d", p.Files)
	field(out, "Conflicts", "%d shared models kept because a kept item uses them", len(p.Conflicts))
	const shown = 5
	for i, c := range p.Conflicts {
		if i == shown {
			field(out, "", "  and %d more", len(p.Conflicts)-shown)
			break
		}
		field(out, "", "  %s: kept by %s, removed for %s", c.Path, ids(c.Kept), ids(c.Removed))
	}
	if len(p.Unknown) > 0 {
		field(out, "Unknown", "%d removed items have no release date: %s", len(p.Unknown), ids(p.Unknown))
	}
	for _, s := range p.Skipped {
		field(out, "Skipped", "%s: %s", s.Path, s.Reason)
	}
	for _, warning := range p.Warnings {
		field(out, "Warning", "%s", warning)
	}
}

func runStatus(args []string, out io.Writer) error {
	f := newOptionFlags("status", false)
	opts, err := f.parse(args)
	if err != nil {
		return err
	}
	g, err := loadGame(f.tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	s, err := g.Status(opts)
	if err != nil {
		return err
	}
	field(out, "Output", "%s, %s", opts.Normalized().Output, s.OutPath)
	if !s.Exists {
		field(out, "Build", "none")
		return nil
	}
	state := "up to date"
	if s.Stale {
		state = "stale: built for another game version, run build again"
	}
	field(out, "Build", "patch %d, tool %s, %s", s.BuiltPatch, s.ToolVersion, state)
	if s.BuiltOptions != nil {
		b := s.BuiltOptions.Normalized()
		era := b.Era
		if era == "" {
			era = "today"
		}
		field(out, "Built with", "era %s, cosmetics %s, effects %s/%s/%s", era, b.Cosmetics,
			b.CosmeticEffects, b.TauntEffects, b.WeaponEffects)
	}
	return nil
}

func runClean(args []string, out io.Writer) error {
	f := newOptionFlags("clean", false)
	opts, err := f.parse(args)
	if err != nil {
		return err
	}
	g, err := loadGame(f.tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	s, err := g.Status(opts)
	if err != nil {
		return err
	}
	if !s.Exists {
		field(out, "Removed", "nothing, there is no build at %s", s.OutPath)
		return nil
	}
	if err := g.Clean(opts); err != nil {
		return err
	}
	field(out, "Removed", "%s", s.OutPath)
	return nil
}

func runItems(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("items", flag.ContinueOnError)
	tf := fs.String("tf", "", "the game's tf folder (found through Steam when empty)")
	query := fs.String("q", "", "text in the item name, or a definition index")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errUsage
	}
	opts, err := build.LoadConfig()
	if err != nil {
		return err
	}
	g, err := loadGame(*tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	p, err := g.Plan(opts)
	if err != nil {
		return err
	}
	q := strings.ToLower(strings.TrimSpace(*query))
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Def\tName\tReleased\tSlot\tUnder saved options")
	n := 0
	for _, it := range g.Items() {
		if q != "" && strconv.Itoa(it.DefIndex) != q && !strings.Contains(strings.ToLower(it.Name), q) {
			continue
		}
		released := it.Released
		if released == "" {
			released = "unknown"
		}
		state := "kept"
		if p.RemovedItems[it.DefIndex] {
			state = "removed"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", it.DefIndex, it.Name, released, it.Slot, state)
		n++
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d items\n", n)
	return nil
}

func runWeapons(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("weapons", flag.ContinueOnError)
	tf := fs.String("tf", "", "the game's tf folder (found through Steam when empty)")
	query := fs.String("q", "", "text in the weapon name, or a definition index")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errUsage
	}
	opts, err := build.LoadConfig()
	if err != nil {
		return err
	}
	g, err := loadGame(*tf, out)
	if err != nil {
		return err
	}
	defer g.Close()
	p, err := g.Plan(opts)
	if err != nil {
		return err
	}
	state := func(has bool, removed map[int]bool, def int) string {
		switch {
		case !has:
			return "-"
		case removed[def]:
			return "removed"
		}
		return "kept"
	}
	type row struct {
		def      int
		name     string
		warpaint bool
		sheen    bool
		also     []string
	}
	byDef := map[int]*row{}
	for _, wp := range g.PaintWeapons() {
		byDef[wp.DefIndex] = &row{def: wp.DefIndex, name: wp.Name, warpaint: true}
	}
	for _, wp := range g.SheenWeapons() {
		r := byDef[wp.DefIndex]
		if r == nil {
			r = &row{def: wp.DefIndex, name: wp.Name}
			byDef[wp.DefIndex] = r
		}
		r.sheen = true
		r.also = wp.Also
	}
	var all []*row
	for _, r := range byDef {
		all = append(all, r)
	}
	slices.SortFunc(all, func(a, b *row) int { return a.def - b.def })

	q := strings.ToLower(strings.TrimSpace(*query))
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Def\tName\tWar paints\tSheen\tAlso")
	n := 0
	for _, wp := range all {
		text := strings.ToLower(wp.name + " " + strings.Join(wp.also, " "))
		if q != "" && strconv.Itoa(wp.def) != q && !strings.Contains(text, q) {
			continue
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", wp.def, wp.name, state(wp.warpaint, p.RemovedWarpaints, wp.def),
			state(wp.sheen, p.RemovedSheens, wp.def), strings.Join(wp.also, ", "))
		n++
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d weapons\n", n)
	return nil
}

func runEras(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("eras", flag.ContinueOnError)
	all := fs.Bool("all", false, "list every patch, not only the named updates")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return errUsage
	}
	data, err := eras.Embedded()
	if err != nil {
		return err
	}
	updates := data.Named()
	if *all {
		updates = data.Updates
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	defer w.Flush()
	for _, u := range updates {
		fmt.Fprintf(w, "%s\t%s\n", u.Date, u.Name)
	}
	return nil
}

// updateName returns the name of the update on date, "" when there is none.
func updateName(updates []eras.Update, date string) string {
	for _, u := range updates {
		if u.Date == date {
			return u.Name
		}
	}
	return ""
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func field(out io.Writer, label, format string, args ...any) {
	fmt.Fprintf(out, "%-11s %s\n", label, fmt.Sprintf(format, args...))
}

func ids(list []int) string {
	parts := make([]string, len(list))
	for i, id := range list {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ", ")
}

func megabytes(n int64) string {
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

func seconds(d time.Duration) string {
	return fmt.Sprintf("%.2fs", d.Seconds())
}
