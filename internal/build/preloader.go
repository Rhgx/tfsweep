package build

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"tfsweep/internal/pcf"
)

// Cueki's Preloader keeps its mods in <data>/mods:
//
//	addons/<folder>/      models/, materials/ and mod.json; every other file is packed into the game
//	particles/<folder>/   actual_particles/<file>.pcf: whole game particle files, which its importer
//	                      makes from a mod's particles/ and the preloader's copy of the game's files
//	                      in <data>/backup/particles
//
// A build installs one of each, both named tfsweep, in the shape the importer would have left them.
// The user then ticks tfsweep in the preloader and installs from there.
const (
	preloaderModName = "tfsweep"
	modJSONName      = "mod.json"
	// The preloader keeps item_fx.pcf as two files: the unusual systems and everything else.
	splitParticleFile = "item_fx.pcf"
	unusualsHalf      = "item_fx_unusuals.pcf"
	gameplayHalf      = "item_fx_gameplay.pcf"
)

// isUnusualSystem is the preloader's rule for the unusuals half of item_fx.pcf ("superare" is Valve's
// spelling in the game file).
func isUnusualSystem(name string) bool {
	return strings.HasPrefix(name, "unusual_") || strings.HasPrefix(name, "superrare_") || name == "superare_balloon"
}

// actualNames returns the actual_particles files a game particle file becomes when the listed systems
// are hollowed in it. Only halves of item_fx.pcf holding one of the systems are written, so the other
// half stays free for another particle mod.
func actualNames(file string, systems []string) []string {
	base := path.Base(file)
	if base != splitParticleFile {
		return []string{base}
	}
	var names []string
	if slices.ContainsFunc(systems, isUnusualSystem) {
		names = append(names, unusualsHalf)
	}
	if slices.ContainsFunc(systems, func(s string) bool { return !isUnusualSystem(s) }) {
		names = append(names, gameplayHalf)
	}
	return names
}

type preloaderInstall struct {
	mods      string // <data>/mods
	addon     string // mods/addons/tfsweep
	particles string // mods/particles/tfsweep
	backup    string // <data>/backup: the preloader's copies of the game files it changes
}

func newPreloaderInstall(mods string) preloaderInstall {
	return preloaderInstall{
		mods:      mods,
		addon:     filepath.Join(mods, "addons", preloaderModName),
		particles: filepath.Join(mods, "particles", preloaderModName),
		backup:    filepath.Join(filepath.Dir(mods), "backup"),
	}
}

// preloaderMods returns the mods folder of the preloader at dir, which may be the preloader's own
// folder (a portable install keeps its data in userdata/data), its data folder or the mods folder.
func preloaderMods(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("build: choose Cueki's Preloader folder")
	}
	dir = filepath.Clean(expandHome(dir))
	for _, candidate := range []string{
		dir,
		filepath.Join(dir, "mods"),
		filepath.Join(dir, "data", "mods"),
		filepath.Join(dir, "userdata", "data", "mods"),
		filepath.Join(dir, "casual-preloader", "userdata", "data", "mods"), // the folder the release zip unpacks to
	} {
		if isPreloaderMods(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("build: %s is not a Cueki's Preloader folder (no mods folder with addons or particles inside); start the preloader once, then choose its folder", dir)
}

// expandHome replaces a leading ~/ (or ~ alone) with the home folder, as a shell would for a path typed
// on Linux. Other paths are returned unchanged.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !(os.PathSeparator == '\\' && strings.HasPrefix(p, `~\`)) {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	return filepath.Join(home, p[1:])
}

// isPreloaderMods reports whether dir is a preloader's mods folder: it has the addons or particles
// folder the preloader creates on its first start.
func isPreloaderMods(dir string) bool {
	return isDir(filepath.Join(dir, "addons")) || isDir(filepath.Join(dir, "particles"))
}

// findPreloader returns the folder of a Cueki's Preloader install, "" when there is none: the standard
// install's data folder, or else the most recently used portable install. The search runs once per process.
var findPreloader = sync.OnceValue(func() string {
	if dir := standardPreloader(); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return findPortablePreloader(portableRoots(home), portableSearchBudget)
})

// standardPreloader returns the data folder of a standard install, "" when there is none. The preloader
// uses platformdirs("casual-pre-loader", "cueki").
func standardPreloader() string {
	var candidates []string
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			candidates = append(candidates, filepath.Join(local, "cueki", "casual-pre-loader"))
		}
	case "darwin":
		if home != "" {
			candidates = append(candidates, filepath.Join(home, "Library", "Application Support", "casual-pre-loader"))
		}
	default:
		// platformdirs uses $XDG_DATA_HOME when set; the preloader may have run without it (from Steam or
		// a desktop entry), so the default location is checked too.
		if data := os.Getenv("XDG_DATA_HOME"); data != "" {
			candidates = append(candidates, filepath.Join(data, "casual-pre-loader"))
		}
		if home != "" {
			candidates = append(candidates, filepath.Join(home, ".local", "share", "casual-pre-loader"))
		}
	}
	for _, c := range candidates {
		if _, err := preloaderMods(c); err == nil {
			return c
		}
	}
	return ""
}

// preloaderNotFound says where findPreloader looked, in this system's terms.
func preloaderNotFound() error {
	var where string
	switch runtime.GOOS {
	case "windows":
		where = "in AppData, on the Desktop, in Downloads or Documents, or at the top of a drive"
	case "darwin":
		where = "in Application Support, on the Desktop, in Downloads or Documents, or in the home folder"
	default:
		where = "in ~/.local/share (or $XDG_DATA_HOME), on the Desktop, in Downloads or Documents, or in the home folder"
	}
	return fmt.Errorf("build: no Cueki's Preloader install found %s; choose the preloader's folder", where)
}

// searchRoot is a folder to look for portable installs in, and how many folders deep below it.
type searchRoot struct {
	dir   string
	depth int
}

const portableSearchBudget = 3 * time.Second

// portableRoots are the places a portable install is usually unpacked: Desktop, Downloads and Documents
// (also under OneDrive) a few folders deep, and the top of each fixed drive.
func portableRoots(home string) []searchRoot {
	var roots []searchRoot
	if home != "" {
		for _, base := range []string{home, filepath.Join(home, "OneDrive")} {
			for _, name := range []string{"Desktop", "Downloads", "Documents"} {
				roots = append(roots, searchRoot{filepath.Join(base, name), 3})
			}
		}
		roots = append(roots, searchRoot{home, 1})
	}
	for _, drive := range fixedDrives() {
		roots = append(roots, searchRoot{drive, 2})
	}
	return roots
}

// skippedFolders hold no preloader, and some are large.
var skippedFolders = map[string]bool{
	"node_modules": true, "appdata": true, "windows": true, "$recycle.bin": true, "system volume information": true,
	"programdata": true, "steamapps": true,
}

// findPortablePreloader walks the roots breadth first for a portable install, whose mods folder is
// userdata/data/mods, and returns the folder of the one used most recently, "" when there is none.
// Folders whose names start with a dot, and links, are not entered.
func findPortablePreloader(roots []searchRoot, budget time.Duration) string {
	type folder struct {
		path  string
		depth int // left to go below it
	}
	var queue []folder
	for _, r := range roots {
		queue = append(queue, folder{r.dir, r.depth})
	}
	deadline := time.Now().Add(budget)
	seen := map[string]bool{}
	best, bestUsed := "", time.Time{}
	for len(queue) > 0 && time.Now().Before(deadline) {
		f := queue[0]
		queue = queue[1:]
		key := filepath.Clean(f.path)
		if os.PathSeparator == '\\' {
			key = strings.ToLower(key) // Windows paths are case-insensitive; Linux ones are not
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if mods := filepath.Join(f.path, "userdata", "data", "mods"); isPreloaderMods(mods) {
			if used := lastUsed(mods); best == "" || used.After(bestUsed) {
				best, bestUsed = f.path, used
			}
			continue
		}
		if f.depth == 0 {
			continue
		}
		entries, err := os.ReadDir(f.path)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() && !strings.HasPrefix(name, ".") && !skippedFolders[strings.ToLower(name)] {
				queue = append(queue, folder{filepath.Join(f.path, name), f.depth - 1})
			}
		}
	}
	return best
}

// lastUsed is when the preloader at a mods folder last ran: its log's time, or the mods folder's.
func lastUsed(mods string) time.Time {
	for _, p := range []string{filepath.Join(filepath.Dir(mods), "casual-pre-loader.log"), mods} {
		if info, err := os.Stat(p); err == nil {
			return info.ModTime()
		}
	}
	return time.Time{}
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// modJSON is a preloader mod.json. The preloader reads addon_name, type, version, description and
// contents (shown in its addon details). The build's manifest rides along under "tfsweep", which the
// preloader ignores; its mod.json editor drops unknown keys, and the folder then no longer counts as ours.
type modJSON struct {
	AddonName   string    `json:"addon_name"`
	Type        string    `json:"type"`
	Version     string    `json:"version"`
	Description string    `json:"description"`
	Contents    []string  `json:"contents"`
	TFSweep     *manifest `json:"tfsweep,omitempty"`
}

// ownedManifest returns the manifest of a preloader mod folder written by this tool, nil when the folder
// does not exist or is not ours.
func ownedManifest(dir string) *manifest {
	data, err := os.ReadFile(filepath.Join(dir, modJSONName))
	if err != nil {
		return nil
	}
	var mj modJSON
	if json.Unmarshal(data, &mj) != nil || mj.TFSweep == nil || mj.TFSweep.Tool != "tfsweep" {
		return nil
	}
	return mj.TFSweep
}

// checkOwnedFolder allows writing to dir when it does not exist, is empty, or is a mod this tool wrote.
func checkOwnedFolder(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("build: %w", err)
	}
	if len(entries) == 0 || ownedManifest(dir) != nil {
		return nil
	}
	return fmt.Errorf("build: %s exists and was not written by TF Sweep; replace it from the list of other mods, or move it away", dir)
}

func preloaderStatus(mods string) *manifest {
	inst := newPreloaderInstall(mods)
	if m := ownedManifest(inst.addon); m != nil {
		return m
	}
	return ownedManifest(inst.particles)
}

// installPreloader writes the addon and the particle mod into the preloader's mods folder. Each folder
// is built next to its place and swapped in, so a failed build leaves the previous one intact. A folder
// the new build has nothing for is removed when it is ours.
func (g *Game) installPreloader(mods string, opts Options, p *Plan, d *detail, m manifest) (int64, error) {
	inst := newPreloaderInstall(mods)
	for _, dir := range []string{inst.addon, inst.particles} {
		if err := checkOwnedFolder(dir); err != nil {
			return 0, err
		}
	}
	content, err := g.contentFiles(d)
	if err != nil {
		return 0, err
	}
	var addon, particles []file
	for _, f := range content {
		if strings.HasPrefix(f.path, "particles/") {
			particles = append(particles, f)
		} else {
			addon = append(addon, f)
		}
	}
	actual, stale, err := g.actualParticles(d, inst.backup)
	if err != nil {
		return 0, err
	}
	if len(stale) > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("Cueki's Preloader's own copies of these particle files are older than the installed game: %s. "+
			"Their hollowed versions are built from those copies, as the preloader's own install would be, so effects Valve changed since may be outdated; "+
			"a newer preloader release brings current copies", strings.Join(stale, ", ")))
	}
	particles = append(particles, actual...)

	mj, err := json.MarshalIndent(g.preloaderModJSON(opts, p, d, m), "", "  ")
	if err != nil {
		return 0, fmt.Errorf("build: encode mod.json: %w", err)
	}
	var size int64
	for _, part := range []struct {
		dir   string
		files []file
	}{{inst.addon, addon}, {inst.particles, particles}} {
		if len(part.files) == 0 {
			if ownedManifest(part.dir) != nil {
				if err := os.RemoveAll(part.dir); err != nil {
					return size, fmt.Errorf("build: remove previous build %s: %w", part.dir, err)
				}
			}
			continue
		}
		n, err := replaceFolder(mods, part.dir, append(part.files, file{modJSONName, mj}))
		size += n
		if err != nil {
			return size, err
		}
	}
	return size, nil
}

// actualParticles writes the files the preloader's importer would put in actual_particles: each changed
// game particle file whole, with the systems hollowed, and item_fx.pcf split the preloader's way. It also
// describes each preloader backup it used that does not match the installed game's file.
func (g *Game) actualParticles(d *detail, backup string) ([]file, []string, error) {
	var out []file
	var stale []string
	for _, name := range slices.Sorted(mapKeys(d.particles)) {
		systems := d.particles[name]
		data, err := g.stockParticles(name, backup)
		if err != nil {
			return nil, nil, err
		}
		if note := g.staleBackup(name, data); note != "" {
			stale = append(stale, note)
		}
		f, err := pcf.Parse(data)
		if err != nil {
			return nil, nil, fmt.Errorf("build: %s: %w", name, err)
		}
		if done := f.Hollow(systems, hollowMaxParticles); len(done) != len(systems) {
			return nil, nil, fmt.Errorf("build: %s: hollowed %d of %d systems", name, len(done), len(systems))
		}
		for _, actual := range actualNames(name, systems) {
			part := f
			if actual != path.Base(name) {
				var half []string
				for _, s := range f.SystemNames() {
					if isUnusualSystem(s) == (actual == unusualsHalf) && !slices.Contains(half, s) {
						half = append(half, s)
					}
				}
				if part, err = f.Subset(half); err != nil {
					return nil, nil, fmt.Errorf("build: %s: %w", name, err)
				}
			}
			b, err := part.Bytes()
			if err != nil {
				return nil, nil, fmt.Errorf("build: %s: %w", name, err)
			}
			out = append(out, file{"actual_particles/" + actual, b})
		}
	}
	return out, stale, nil
}

// staleBackup describes a preloader backup of a particle file whose CRC differs from the one the game's
// VPK directory records; the backups ship with each preloader release, so they can lag a game update.
// Returns "" for a current backup or a file the game still has unchanged.
func (g *Game) staleBackup(name string, data []byte) string {
	if !g.modifiedPCFs[name] {
		return ""
	}
	a := g.archiveFor(name)
	if a == nil {
		return ""
	}
	crc, ok := a.CRC(name)
	if !ok || crc32.ChecksumIEEE(data) == crc {
		return ""
	}
	size, _ := a.Size(name)
	return fmt.Sprintf("%s (%d bytes, the game's %d)", path.Base(name), len(data), size)
}

// stockParticles returns the unmodified game particle file: the game's own copy, or the preloader's
// backup when the preloader changed the game's copy in place.
func (g *Game) stockParticles(name, backup string) ([]byte, error) {
	if !g.modifiedPCFs[name] {
		return g.readGameFile(name)
	}
	data, err := os.ReadFile(filepath.Join(backup, filepath.FromSlash(name)))
	if err != nil {
		return nil, fmt.Errorf("build: %s was changed in place by another tool and the preloader has no copy of the original (%w); verify the game files in Steam and build again", name, err)
	}
	return data, nil
}

// replaceFolder writes files into a new folder in tmpRoot and swaps it in at dst.
func replaceFolder(tmpRoot, dst string, files []file) (int64, error) {
	tmp, err := os.MkdirTemp(tmpRoot, ".tfsweep-*")
	if err != nil {
		return 0, fmt.Errorf("build: %w", err)
	}
	// MkdirTemp makes a folder only its owner can open; the mod folder it becomes is an ordinary one.
	err = os.Chmod(tmp, 0o755)
	var size int64
	if err == nil {
		size, err = writeFiles(tmp, files)
	}
	if err == nil {
		err = os.MkdirAll(filepath.Dir(dst), 0o755)
	}
	if err == nil {
		err = swapFolder(tmp, dst)
	}
	if err != nil {
		os.RemoveAll(tmp)
		return 0, err
	}
	return size, nil
}

// preloaderModJSON describes the build in the preloader's addon details. The preloader shows the
// description as plain text and contents as one bullet per line under "Contains:", reading the file
// in the system code page on Windows, so every line is short and ASCII. Steps the user has to take
// go in the description, above the list, where the small panel shows them first.
func (g *Game) preloaderModJSON(opts Options, p *Plan, d *detail, m manifest) modJSON {
	var cosmetics, action int
	for def := range p.RemovedItems {
		if r, ok := g.modelRole(g.itemByDef[def]); ok {
			switch r {
			case roleCosmetic:
				cosmetics++
			case roleAction:
				action++
			}
		}
	}
	since := ""
	if opts.Era != "" {
		since = readableDate(opts.Era)
		for _, u := range g.eras.Named() {
			if u.Date == opts.Era {
				since = u.Name
			}
		}
	}
	// "Cosmetics removed (9,798 items)", or "Cosmetics after Jungle Inferno removed (...)" by update.
	removed := func(what string, mode Mode, n int, extra string) string {
		if mode == ModeEra && since != "" {
			what += " after " + since
		}
		return fmt.Sprintf("%s removed (%s items%s)", what, groupThousands(n), extra)
	}

	var contents []string
	if cosmetics > 0 {
		extra := ""
		if opts.RestoreHeadgear && p.RestoredPaths > 0 {
			extra = ", default headgear shown"
		}
		contents = append(contents, removed("Cosmetics", opts.Cosmetics, cosmetics, extra))
	}
	if p.SkinMaterials > 0 {
		contents = append(contents, "Voodoo-Cursed Soul zombie skins made normal")
	}
	if action > 0 {
		contents = append(contents, removed("Action items", opts.ActionItems, action, ""))
	}
	var warpaints, sheens bool
	for _, e := range d.materials {
		warpaints = warpaints || e.warpaint
		sheens = sheens || e.sheen
	}
	if warpaints {
		contents = append(contents, "War paints removed")
	}
	if sheens {
		contents = append(contents, "Killstreak sheens removed")
	}
	keep, remove := toSet(opts.KeepItems), toSet(opts.RemoveItems)
	var festive, botkillers bool
	for def := range p.RemovedItems {
		it := g.itemByDef[def]
		festive = festive || len(it.Festive) > 0 && g.voteRemoves(opts, keep, remove, vote{def, roleFestive})
		botkillers = botkillers || len(botkillerParts(it)) > 0 && g.voteRemoves(opts, keep, remove, vote{def, roleBotkiller})
	}
	if festive {
		contents = append(contents, "Festivizer lights removed")
	}
	if botkillers {
		contents = append(contents, "Botkiller and MvM loot parts removed")
	}
	if slices.ContainsFunc(d.models, func(m plannedModel) bool { return m.path == statClockModel }) {
		contents = append(contents, "Stat clocks removed")
	}
	if len(d.australium) > 0 {
		contents = append(contents, "Australium weapons look stock")
	}
	var unusuals, eyes int
	for _, e := range g.effects {
		switch {
		case !p.RemovedEffects[e.ID]:
		case e.Group == "killstreak_eyeglows":
			eyes++
		default:
			unusuals++
		}
	}
	if unusuals > 0 {
		contents = append(contents, fmt.Sprintf("Unusual effects removed (%s effects)", groupThousands(unusuals)))
	}
	if eyes > 0 {
		contents = append(contents, "Killstreak eye glows removed")
	}
	if len(d.spells) > 0 {
		contents = append(contents, "Halloween spells removed: "+strings.Join(d.spells, ", "))
	}

	description := fmt.Sprintf("Removes visual clutter from TF2. Built with TF Sweep on %s. After a TF2 update, build it "+
		"again in TF Sweep, then click Install here.", readableDate(m.BuiltAt[:len("2006-01-02")]))
	var steps []string
	if len(d.particles) > 0 {
		steps = append(steps, "Particles tab: pick tfsweep for every particle file it offers.")
	}
	if g.relocationWarning(d) != "" {
		var back []string
		if warpaints {
			back = append(back, "war paints")
		}
		if sheens {
			back = append(back, "sheens")
		}
		if p.SkinMaterials > 0 {
			back = append(back, "zombie skins")
		}
		steps = append(steps, fmt.Sprintf(`Settings, Advanced: turn off "Attempt to automatically fix broken models", or %s come back.`,
			joinAnd(back)))
	}
	if len(steps) > 0 {
		description += "\n\nSetup:\n" + strings.Join(steps, "\n")
	}
	return modJSON{
		AddonName:   preloaderModName,
		Type:        "Model",
		Version:     ToolVersion,
		Description: description,
		Contents:    contents,
		TFSweep:     &m,
	}
}

// readableDate turns "2026-12-09" into "December 9, 2026", or returns the text as it is.
func readableDate(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.Format("January 2, 2006")
}

// joinAnd joins "a", "b" and "c" as "a, b and c".
func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func groupThousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
