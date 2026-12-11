package build

import (
	"bytes"
	"encoding/json"
	"hash/crc32"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tfsweep/assets"
	"tfsweep/internal/mdl"
	"tfsweep/internal/pcf"
	"tfsweep/internal/vmt"
	"tfsweep/internal/vpk"
)

// The game tests share one loaded Game; loading takes a few seconds.
var (
	gameOnce sync.Once
	gameVal  *Game
	gameErr  error
	gameTime time.Duration
)

func loadTestGame(t *testing.T) *Game {
	t.Helper()
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	gameOnce.Do(func() {
		start := time.Now()
		gameVal, gameErr = LoadGame(dir)
		gameTime = time.Since(start)
	})
	if gameErr != nil {
		t.Fatal(gameErr)
	}
	return gameVal
}

func logPlan(t *testing.T, name string, p *Plan, took time.Duration) {
	t.Helper()
	t.Logf("%s: removed items %d, removed effects %d, hidden paths %d, restored paths %d, systems %d, materials %d, files %d, conflicts %d, unknown %d, skipped %d (plan %v)",
		name, len(p.RemovedItems), len(p.RemovedEffects), p.HiddenPaths, p.RestoredPaths, p.Systems, p.Materials, p.Files,
		len(p.Conflicts), len(p.Unknown), len(p.Skipped), took)
	for _, w := range p.Warnings {
		t.Logf("%s: warning: %s", name, w)
	}
}

func TestGameLoadAndPlan(t *testing.T) {
	g := loadTestGame(t)
	t.Logf("LoadGame %v: patch %d, %d VPKs, %d removable items, %d model paths, %d effects, %d particle systems indexed, %d modified particle files, %d warpaint materials, %d sheen materials, %d unreadable weapon materials, %d restore models",
		gameTime, g.PatchVersion(), len(g.archives), len(g.items), len(g.paths), len(g.effects), len(g.systemFiles), len(g.modifiedPCFs), len(g.warpaints), len(g.sheens), len(g.badVMTs), len(g.restoreModels))
	t.Logf("modified particle files: %v", slices.Sorted(mapKeys(g.modifiedPCFs)))

	if len(g.warpaints) < 150 || len(g.sheens) < 150 {
		t.Errorf("only %d WeaponSkin and %d AnimatedWeaponSheen materials", len(g.warpaints), len(g.sheens))
	}
	// The War Paint items show their paint; it is the item.
	for _, m := range g.warpaints {
		if strings.Contains(m, "paintkit_tool") {
			t.Errorf("War Paint item material %s would be edited", m)
		}
	}
	// Paint kit materials restyle a stock weapon material; a removed paint is written as that material.
	var unmapped []string
	for _, m := range g.warpaints {
		if strings.HasPrefix(m, paintKitMaterialDir) && g.paintStock[m] == "" {
			unmapped = append(unmapped, m)
		}
	}
	t.Logf("paint kit materials: %d mapped to a stock material, unmapped %v", len(g.paintStock), unmapped)
	for m, want := range map[string]string{
		"materials/models/paintkits/c_dragons_fury/c_scattergun_gold.vmt": "materials/models/weapons/c_models/c_scattergun/c_scattergun.vmt",
		"materials/models/paintkits/macaw/c_blackbox.vmt":                 "materials/models/workshop/weapons/c_models/c_blackbox/c_blackbox.vmt",
	} {
		if got := g.paintStock[m]; got != want {
			t.Errorf("paint kit material %s maps to %q, want %q", m, got, want)
		}
	}
	if len(g.items) < 5000 || len(g.paths) < 9000 {
		t.Errorf("only %d items and %d paths", len(g.items), len(g.paths))
	}

	start := time.Now()
	p, err := g.Plan(DefaultOptions())
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	logPlan(t, "defaults", p, took)
	if took > time.Second {
		t.Errorf("Plan took %v", took)
	}
	if p.HiddenPaths+p.RestoredPaths < 9000 || p.RestoredPaths == 0 {
		t.Errorf("defaults: %d hidden, %d restored", p.HiddenPaths, p.RestoredPaths)
	}

	clocks := DefaultOptions()
	clocks.StatClocks = true
	cp, cd, err := g.plan(clocks)
	if err != nil {
		t.Fatal(err)
	}
	if cp.HiddenPaths != p.HiddenPaths+1 || !slices.ContainsFunc(cd.models, func(m plannedModel) bool { return m.path == statClockModel }) {
		t.Errorf("stat clocks: %d hidden (defaults %d), stat clock planned %v", cp.HiddenPaths, p.HiddenPaths,
			slices.ContainsFunc(cd.models, func(m plannedModel) bool { return m.path == statClockModel }))
	}

	everything := DefaultOptions()
	everything.ActionItems = ModeAll
	everything.Festivizers, everything.Botkillers, everything.Warpaints = ModeAll, ModeAll, ModeAll
	everything.KillstreakEyes, everything.KillstreakSheens = true, true
	everything.CosmeticEffects, everything.TauntEffects, everything.WeaponEffects = ModeAll, ModeAll, ModeAll
	start = time.Now()
	p, err = g.Plan(everything)
	took = time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	logPlan(t, "everything", p, took)
	for _, s := range p.Skipped {
		t.Logf("everything: skipped %s: %s", s.Path, s.Reason)
	}
	weaponMaterials := map[string]bool{}
	for _, m := range append(slices.Clone(g.warpaints), g.sheens...) {
		weaponMaterials[m] = true
	}
	if p.Systems == 0 || p.Materials != len(weaponMaterials) {
		t.Errorf("everything: %d systems, %d materials", p.Systems, p.Materials)
	}
	everything.Output = OutputPreloader
	p, err = g.Plan(everything)
	if err != nil {
		t.Fatal(err)
	}
	logPlan(t, "everything, preloader", p, 0)
	if len(p.Skipped) != len(g.brokenPCFs) {
		t.Errorf("preloader plan skipped %v", p.Skipped)
	}

	for _, era := range []string{"2007-10-10", "2010-09-30", "2014-12-17", "2017-10-20"} {
		opts := DefaultOptions()
		opts.Era = era
		opts.Cosmetics = ModeEra
		opts.CosmeticEffects, opts.TauntEffects = ModeEra, ModeEra
		p, err := g.Plan(opts)
		if err != nil {
			t.Fatal(err)
		}
		cosmetics, removed := 0, 0
		for _, it := range g.items {
			if r, ok := g.modelRole(it); ok && r == roleCosmetic {
				cosmetics++
				if p.RemovedItems[it.DefIndex] {
					removed++
				}
			}
		}
		t.Logf("era %s: cosmetics removed %d, kept %d, effects removed %d of %d, hidden %d, restored %d, conflicts %d, unknown %d",
			era, removed, cosmetics-removed, len(p.RemovedEffects), len(g.effects), p.HiddenPaths, p.RestoredPaths, len(p.Conflicts), len(p.Unknown))
		for i, c := range p.Conflicts {
			if i < 3 {
				t.Logf("era %s: conflict %s kept %v removed %v", era, c.Path, c.Kept, c.Removed)
			}
		}
	}

	items := g.Items()
	effects := g.Effects()
	named := 0
	for _, e := range effects {
		if e.Name != "" && !strings.HasPrefix(e.Name, "unusual_") {
			named++
		}
	}
	t.Logf("Items %d, Effects %d (%d localized), updates %d, named %d", len(items), len(effects), named, len(g.Updates()), len(g.NamedUpdates()))
}

// TestGameSpellbooks checks the spellbooks' books, drawn as extra wearables, go with the action items.
func TestGameSpellbooks(t *testing.T) {
	g := loadTestGame(t)
	books := []string{
		"models/player/items/all_class/hwn_spellbook_complete.mdl", // Fancy Spellbook
		"models/player/items/all_class/hwn_spellbook_diary.mdl",    // Secret Diary
	}
	planned := func(opts Options) []string {
		_, d, err := g.plan(opts)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range d.models {
			if slices.Contains(books, m.path) {
				out = append(out, m.path)
			}
		}
		return out
	}
	if got := planned(Options{ActionItems: ModeAll}); len(got) != len(books) {
		t.Errorf("action items removed: books replaced %v, want %v", got, books)
	}
	if got := planned(Options{Cosmetics: ModeAll}); len(got) != 0 {
		t.Errorf("only cosmetics removed: books replaced %v", got)
	}
}

// TestGameBuildCustom builds the custom VPK into a temporary folder and checks it with the VPK reader.
func TestGameBuildCustom(t *testing.T) {
	g := loadTestGame(t)
	dir := t.TempDir()

	// The defaults, for size and timing. The game is the real install, so a build must never remove the
	// player's own builds in tf/custom or in their preloader.
	opts := DefaultOptions()
	opts.KeepOtherBuilds = true
	opts.OutPath = filepath.Join(dir, "defaults.vpk")
	start := time.Now()
	res, err := g.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("custom build, defaults: %d bytes (%.1f MB) in %v, %d files", res.Bytes, float64(res.Bytes)/1e6, time.Since(start), res.Plan.Files)
	logSizes(t, res.OutPath)

	// Name patching stays available: every path then gets its own internal name.
	patched := opts
	patched.PatchNames = true
	patched.OutPath = filepath.Join(dir, "patched.vpk")
	pres, err := g.Build(patched)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("custom build, defaults with names patched: %d bytes (%.1f MB)", pres.Bytes, float64(pres.Bytes)/1e6)
	pa, err := vpk.Open(pres.OutPath)
	if err != nil {
		t.Fatal(err)
	}
	checkModels(t, g, pa, pres.Plan, patched)
	pa.Close()

	opts.ActionItems = ModeAll
	opts.Festivizers, opts.Botkillers, opts.Warpaints, opts.HalloweenSpells = ModeAll, ModeAll, ModeAll, ModeAll
	opts.KillstreakEyes, opts.KillstreakSheens, opts.StatClocks = true, true, true
	opts.CosmeticEffects, opts.TauntEffects, opts.WeaponEffects = ModeAll, ModeAll, ModeAll
	opts.OutPath = filepath.Join(dir, "tfsweep.vpk")

	start = time.Now()
	res, err = g.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("custom build, everything: %d bytes (%.1f MB) in %v, %d files", res.Bytes, float64(res.Bytes)/1e6, time.Since(start), res.Plan.Files)
	logSizes(t, res.OutPath)

	a, err := vpk.Open(res.OutPath)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			a.Close()
		}
	}()
	if n := len(a.Paths()); n != res.Plan.Files {
		t.Errorf("VPK has %d files, plan says %d", n, res.Plan.Files)
	}
	checkModels(t, g, a, res.Plan, opts)

	d := mustDetail(t, g, opts)
	for name, systems := range d.particles {
		data, err := a.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := pcf.Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkHollow(t, name, data, systems, hollowMaxParticles)
		stock, _ := g.readGameFile(name)
		sf, _ := pcf.Parse(stock)
		if got, want := len(f.SystemNames()), len(sf.SystemNames()); got != want {
			t.Errorf("%s: %d systems, the game file has %d", name, got, want)
		}
	}
	for name := range d.materials {
		data, err := a.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		// WeaponSkin always stays, so menus can finish the paint; the sheen is gone.
		edit := d.materials[name]
		src := name
		if stock, ok := g.paintStock[name]; ok && edit.warpaint {
			src = stock
		}
		stockData, _ := g.readGameFile(src)
		hadSkin, _ := vmt.HasProxy(stockData, weaponSkinProxy)
		if has, err := vmt.HasProxy(data, weaponSkinProxy); err != nil || has != hadSkin {
			t.Errorf("%s: %s present %v, want %v (%v)", name, weaponSkinProxy, has, hadSkin, err)
		}
		if has, err := vmt.HasProxy(data, sheenProxy); err != nil || has {
			t.Errorf("%s: %s still present (%v)", name, sheenProxy, err)
		}
		if edit.warpaint {
			base, _, _ := vmt.Param(data, "$basetexture")
			for _, p := range stockOverPaint(base) {
				if v, ok, err := vmt.Param(data, p[0]); err != nil || !ok || v != p[1] {
					t.Errorf("%s: %s is %q, want %q (%v)", name, p[0], v, p[1], err)
				}
			}
		}
		if _, changed, err := vmt.SetParam(data, sheenPassParam, "0"); err != nil || changed {
			t.Errorf("%s: sheen pass still on (%v)", name, err)
		}
		if stock, ok := g.paintStock[name]; ok {
			src, _ := g.readGameFile(stock)
			want, err := editMaterial(src, d.materials[name])
			if err != nil || !bytes.Equal(data, want) {
				t.Errorf("%s: not written as the edited %s (%v)", name, stock, err)
			}
		}
	}
	data, err := a.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	m, err := parseManifest(data)
	if err != nil || m.GamePatch != g.PatchVersion() || m.ToolVersion != ToolVersion {
		t.Errorf("manifest %+v, %v", m, err)
	}

	a.Close()
	closed = true

	st, err := g.Status(opts)
	if err != nil || !st.Exists || st.Stale || st.BuiltPatch != g.PatchVersion() || st.BuiltOptions == nil {
		t.Errorf("status %+v, %v", st, err)
	}
	if err := g.Clean(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(res.OutPath); !os.IsNotExist(err) {
		t.Errorf("Clean left %s", res.OutPath)
	}
}

// TestGameBuildPreloader installs into a temporary preloader and checks both mods.
func TestGameBuildPreloader(t *testing.T) {
	g := loadTestGame(t)
	opts := DefaultOptions()
	opts.KeepOtherBuilds = true // the player's own builds in the real tf/custom stay
	opts.Output = OutputPreloader
	opts.Warpaints, opts.HalloweenSpells = ModeAll, ModeAll
	opts.KillstreakEyes, opts.KillstreakSheens = true, true
	opts.CosmeticEffects, opts.TauntEffects, opts.WeaponEffects = ModeAll, ModeAll, ModeAll
	root := t.TempDir()
	data := filepath.Join(root, "casual-preloader", "userdata", "data")
	mods := filepath.Join(data, "mods")
	for _, dir := range []string{filepath.Join(mods, "addons", "Someone Else"), filepath.Join(mods, "particles")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	opts.PreloaderPath = root // the folder the release zip unpacks to

	// A file the preloader changed in place needs its backup; the game's copy stands in for it here.
	if _, err := g.Build(opts); len(g.modifiedPCFs) > 0 && err == nil {
		t.Error("built without the preloader's backup of the modified particle files")
	}
	for name := range g.modifiedPCFs {
		stock, err := g.readGameFile(name)
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(data, "backup", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, stock, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now()
	res, err := g.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("preloader build: %d bytes (%.1f MB) in %v, %d files", res.Bytes, float64(res.Bytes)/1e6, time.Since(start), res.Plan.Files)
	logPlan(t, "preloader", res.Plan, 0)
	if !samePath(res.OutPath, mods) {
		t.Errorf("out path %s, want %s", res.OutPath, mods)
	}

	inst := newPreloaderInstall(mods)
	count := 0
	for _, dir := range []string{inst.addon, inst.particles} {
		files, err := folderFiles(dir)
		if err != nil {
			t.Fatal(err)
		}
		count += len(files)
	}
	if count != res.Plan.Files {
		t.Errorf("mods have %d files, plan says %d", count, res.Plan.Files)
	}
	raw, err := os.ReadFile(filepath.Join(inst.addon, modJSONName))
	if err != nil {
		t.Fatal(err)
	}
	var mj modJSON
	if err := json.Unmarshal(raw, &mj); err != nil || mj.AddonName != preloaderModName || mj.TFSweep == nil || len(mj.Contents) < 4 {
		t.Errorf("mod.json %s: %v", raw, err)
	}
	if !slices.ContainsFunc(mj.Contents, func(line string) bool { return strings.HasPrefix(line, "Halloween spell") }) {
		t.Errorf("mod.json contents %q: no line for the spells", mj.Contents)
	}
	// The preloader reads mod.json in the system code page on Windows, so the text must be ASCII, and the
	// particle step belongs in the description, which it shows above the list.
	text := mj.Description + strings.Join(mj.Contents, "")
	if strings.ContainsFunc(text, func(r rune) bool { return r > 127 }) {
		t.Errorf("mod.json text is not ASCII: %q", text)
	}
	if !strings.Contains(mj.Description, "\n\nSetup:\nParticles tab: ") || strings.Contains(mj.Description, "patch") {
		t.Errorf("mod.json description %q", mj.Description)
	}
	t.Logf("mod.json:\n%s", raw)

	d := mustDetail(t, g, opts)
	for name, systems := range d.particles {
		data, err := os.ReadFile(filepath.Join(inst.particles, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		f := checkHollow(t, name, data, systems, hollowMaxParticles)
		if f != nil && len(f.SystemNames()) != len(systems) {
			t.Errorf("%s: %d systems, want only the %d hollowed ones", name, len(f.SystemNames()), len(systems))
		}
		stock, _ := g.stockParticles(name, inst.backup)
		sf, _ := pcf.Parse(stock)
		total := 0
		for _, actual := range actualNames(name, systems) {
			data, err := os.ReadFile(filepath.Join(inst.particles, "actual_particles", actual))
			if err != nil {
				t.Fatal(err)
			}
			var mine []string
			for _, s := range systems {
				if actual == path.Base(name) || isUnusualSystem(s) == (actual == unusualsHalf) {
					mine = append(mine, s)
				}
			}
			if f := checkHollow(t, actual, data, mine, hollowMaxParticles); f != nil {
				total += len(f.SystemNames())
			}
		}
		if names := actualNames(name, systems); len(names) == 1 && names[0] == path.Base(name) && total != len(sf.SystemNames()) {
			t.Errorf("actual_particles/%s: %d systems, the game file has %d", names[0], total, len(sf.SystemNames()))
		}
	}

	st, err := g.Status(opts)
	if err != nil || !st.Exists || st.BuiltPatch != g.PatchVersion() {
		t.Errorf("status %+v, %v", st, err)
	}
	// A second build replaces the first; Clean then removes both mods and nothing else.
	if _, err := g.Build(opts); err != nil {
		t.Fatal(err)
	}
	if err := g.Clean(opts); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{inst.addon, inst.particles} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("Clean left %s", dir)
		}
	}
	if _, err := os.Stat(filepath.Join(mods, "addons", "Someone Else")); err != nil {
		t.Errorf("Clean removed another addon: %v", err)
	}
	if entries, _ := os.ReadDir(mods); len(entries) != 2 {
		t.Errorf("leftovers in the mods folder: %v", entries)
	}
}

// logSizes logs the stored size of a VPK by file kind. Shared data is counted once per path, so the
// sum is larger than the file.
func logSizes(t *testing.T, path string) {
	t.Helper()
	a, err := vpk.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	sizes := map[string]int64{}
	unique := map[string]map[uint32]int64{}
	for _, p := range a.Paths() {
		kind := filepath.Ext(p)
		if strings.HasSuffix(p, ".dx90.vtx") {
			kind = ".vtx"
		}
		size, _ := a.Size(p)
		crc, _ := a.CRC(p)
		sizes[kind] += size
		if unique[kind] == nil {
			unique[kind] = map[uint32]int64{}
		}
		unique[kind][crc] = size
	}
	for _, kind := range slices.Sorted(mapKeys(sizes)) {
		var u int64
		for _, s := range unique[kind] {
			u += s
		}
		t.Logf("  %-6s %10d bytes over all paths, %10d unique", kind, sizes[kind], u)
	}
}

func mustDetail(t *testing.T, g *Game, opts Options) *detail {
	t.Helper()
	_, d, err := g.plan(opts)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func checkHollow(t *testing.T, name string, data []byte, systems []string, max int) *pcf.File {
	t.Helper()
	f, err := pcf.Parse(data)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return nil
	}
	// Hollowing an already hollow system changes nothing, which shows the systems are empty.
	before, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	f.Hollow(systems, max)
	after, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("%s: systems are not hollow", name)
	}
	for _, s := range systems {
		if !f.Has(s) {
			t.Errorf("%s: system %s missing", name, s)
		}
	}
	return f
}

// checkModels checks every replaced model: the .mdl, .vvd, .vtx and .phy checksums agree, internal
// names follow the name patch setting, and restored paths carry restore data.
func checkModels(t *testing.T, g *Game, a *vpk.Archive, p *Plan, opts Options) {
	t.Helper()
	d := mustDetail(t, g, opts)
	restored := 0
	for _, m := range d.models {
		base := strings.TrimSuffix(m.path, ".mdl")
		data, err := a.ReadFile(m.path)
		if err != nil {
			t.Fatal(err)
		}
		h, err := mdl.ReadHeader(data)
		if err != nil {
			t.Fatalf("%s: %v", m.path, err)
		}
		vvd, _ := a.ReadFile(base + ".vvd")
		vtx, _ := a.ReadFile(base + ".dx90.vtx")
		vs, err1 := mdl.VVDChecksum(vvd)
		xs, err2 := mdl.VTXChecksum(vtx)
		if err1 != nil || err2 != nil || vs != h.Checksum || xs != h.Checksum {
			t.Errorf("%s: checksums mdl %d vvd %d vtx %d (%v %v)", m.path, h.Checksum, vs, xs, err1, err2)
		}
		if g.hasFile(base+".phy") != a.Has(base+".phy") {
			t.Errorf("%s: .phy in build %v, in game %v", m.path, a.Has(base+".phy"), g.hasFile(base+".phy"))
		}
		if a.Has(base + ".phy") {
			phy, _ := a.ReadFile(base + ".phy")
			if ps, err := mdl.PHYChecksum(phy); err != nil || ps != h.Checksum {
				t.Errorf("%s: phy checksum %d, mdl %d (%v)", m.path, ps, h.Checksum, err)
			}
		}
		if opts.PatchNames && h.Name != strings.TrimPrefix(m.path, "models/") {
			t.Errorf("%s: internal name %q", m.path, h.Name)
		}
		// Without the name patch every path carries the shared model unchanged, so the VPK stores it once.
		shared := assets.Stub().MDL
		if m.restore != "" {
			shared = g.restoreModels[m.restore].model.MDL
		}
		if !opts.PatchNames && !bytes.Equal(data, shared) {
			t.Errorf("%s: not the shared model data", m.path)
		}
		if m.restore != "" {
			restored++
			want := g.restoreModels[m.restore].model.VVD
			if !bytes.Equal(vvd, want) {
				t.Errorf("%s: not the %s restore model", m.path, m.restore)
			}
		}
		if crc, ok := a.CRC(m.path); !ok || crc != crc32.ChecksumIEEE(data) {
			t.Errorf("%s: CRC mismatch", m.path)
		}
	}
	if restored != p.RestoredPaths {
		t.Errorf("%d restored models in the build, plan says %d", restored, p.RestoredPaths)
	}
	t.Logf("checked %d models (%d restored)", len(d.models), restored)
}
