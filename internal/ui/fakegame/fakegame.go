// Package fakegame is an in-memory stand-in for *build.Game, used by the ui tests and the dev server.
// Its plan follows the real rules in a simplified form, so the UI can be exercised without the game.
package fakegame

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
	"tfsweep/internal/mdl"
	"tfsweep/internal/preview"
)

// Game implements the methods of *build.Game that the UI uses.
type Game struct {
	TFDirPath       string
	Patch           int
	AllUpdates      []eras.Update
	ItemList        []build.ItemInfo
	EffectList      []build.EffectInfo
	PaintWeaponList []build.WeaponInfo
	SheenWeaponList []build.WeaponInfo
	// SharedPaths maps a model path to the items drawing it; a path with removed and kept items is a conflict.
	SharedPaths map[string][]int
	// Festive and Botkiller mark weapons with festivizer or botkiller parts.
	Festive, Botkiller map[int]bool
	// Skipped lists particle files the tf/custom output cannot patch; the preloader output can.
	Skipped []build.SkippedFile
	// BuildWarnings are added to the warnings of every plan.
	BuildWarnings []string
	BuildDelay    time.Duration
	// Others are the other mods at the output location, whatever the options.
	Others []build.OtherMod
	// OtherBuilds are this tool's builds at other places; a build removes them unless asked to keep them.
	OtherBuilds []string

	mu       sync.Mutex
	status   build.Status
	Builds   int // number of Build calls
	Cleans   int
	LastPlan build.Options
}

// New returns a game with the given data and no existing build.
func New(patch int, updates []eras.Update, items []build.ItemInfo, effects []build.EffectInfo) *Game {
	return &Game{
		Patch:           patch,
		AllUpdates:      updates,
		ItemList:        items,
		EffectList:      effects,
		PaintWeaponList: SamplePaintWeapons(),
		SheenWeaponList: SampleSheenWeapons(),
		SharedPaths:     map[string][]int{},
		Festive:         map[int]bool{},
		Botkiller:       map[int]bool{},
		status:          build.Status{GamePatch: patch},
	}
}

// SetBuilt records an existing build made for the given patch with these options.
func (g *Game) SetBuilt(patch int, opts build.Options) {
	g.mu.Lock()
	defer g.mu.Unlock()
	o := opts
	g.status = build.Status{Exists: true, BuiltPatch: patch, GamePatch: g.Patch, Stale: patch != g.Patch, ToolVersion: "0.1.0", BuiltOptions: &o}
}

func (g *Game) TFDir() string          { return g.TFDirPath }
func (g *Game) PatchVersion() int      { return g.Patch }
func (g *Game) Updates() []eras.Update { return slices.Clone(g.AllUpdates) }

func (g *Game) NamedUpdates() []eras.Update {
	var out []eras.Update
	for _, u := range g.AllUpdates {
		if u.Name != "Patch" {
			out = append(out, u)
		}
	}
	return out
}

func (g *Game) Items() []build.ItemInfo          { return slices.Clone(g.ItemList) }
func (g *Game) Effects() []build.EffectInfo      { return slices.Clone(g.EffectList) }
func (g *Game) PaintWeapons() []build.WeaponInfo { return slices.Clone(g.PaintWeaponList) }
func (g *Game) SheenWeapons() []build.WeaponInfo { return slices.Clone(g.SheenWeaponList) }

// SamplePaintWeapons and SampleSheenWeapons are a few of the real game's weapons, grouped as in build.
func SamplePaintWeapons() []build.WeaponInfo {
	return []build.WeaponInfo{
		{DefIndex: 13, Name: "Scattergun", Classes: []string{"scout"}, Released: "2015-07-02", Also: []string{}},
		{DefIndex: 18, Name: "Rocket Launcher", Classes: []string{"soldier"}, Released: "2015-07-02", Also: []string{}},
		{DefIndex: 21, Name: "Flame Thrower", Classes: []string{"pyro"}, Released: "2015-07-02", Also: []string{}},
		{DefIndex: 228, Name: "Black Box", Classes: []string{"soldier"}, Released: "2017-10-20", Also: []string{}},
	}
}

func SampleSheenWeapons() []build.WeaponInfo {
	return []build.WeaponInfo{
		{DefIndex: 0, Name: "Bat", Classes: []string{"scout"}, Also: []string{}},
		{DefIndex: 13, Name: "Scattergun", Classes: []string{"scout"}, Also: []string{}},
		{DefIndex: 18, Name: "Rocket Launcher", Classes: []string{"soldier"}, Also: []string{}},
		{DefIndex: 21, Name: "Flame Thrower", Classes: []string{"pyro"}, Also: []string{"Backburner", "Rainblower"}},
		{DefIndex: 61, Name: "Ambassador", Classes: []string{"spy"}, Also: []string{}},
		{DefIndex: 127, Name: "Direct Hit", Classes: []string{"soldier"}, Also: []string{}},
	}
}

func removesByMode(m build.Mode, released, era string) bool {
	switch m {
	case build.ModeAll:
		return true
	case build.ModeEra:
		return era != "" && (released == "" || released > era)
	}
	return false
}

func (g *Game) itemRemoved(opts build.Options, it build.ItemInfo, keep, remove map[int]bool) bool {
	switch {
	case keep[it.DefIndex]:
		return false
	case remove[it.DefIndex]:
		return true
	}
	switch it.Slot {
	case "head", "misc":
		return removesByMode(opts.Cosmetics, it.Released, opts.Era)
	case "action":
		return removesByMode(opts.ActionItems, it.Released, opts.Era)
	}
	// Festivizers came with Smissmas 2014; a weapon released later has its lights from its own date.
	return g.Festive[it.DefIndex] && removesByMode(opts.Festivizers, max(it.Released, "2014-12-22"), opts.Era) ||
		g.Botkiller[it.DefIndex] && removesByMode(opts.Botkillers, it.Released, opts.Era)
}

func (g *Game) Plan(opts build.Options) (*build.Plan, error) {
	g.mu.Lock()
	g.LastPlan = opts
	g.mu.Unlock()

	p := &build.Plan{
		RemovedItems:     map[int]bool{},
		RemovedEffects:   map[int]bool{},
		RemovedWarpaints: map[int]bool{},
		RemovedSheens:    map[int]bool{},
		RemovedSpells:    map[int]bool{},
		Conflicts:        []build.Conflict{},
		Unknown:          []int{},
		Skipped:          []build.SkippedFile{},
		Warnings:         []string{},
	}
	keep, remove := set(opts.KeepItems), set(opts.RemoveItems)
	shared := map[int]bool{}
	for _, defs := range g.SharedPaths {
		for _, d := range defs {
			shared[d] = true
		}
	}
	for _, it := range g.ItemList {
		if !g.itemRemoved(opts, it, keep, remove) {
			continue
		}
		p.RemovedItems[it.DefIndex] = true
		if (it.Slot == "head" || it.Slot == "misc") && !shared[it.DefIndex] {
			p.HiddenPaths++
		}
		if it.Released == "" && opts.Era != "" && !remove[it.DefIndex] && (it.Slot == "head" || it.Slot == "misc") && opts.Cosmetics == build.ModeEra {
			p.Unknown = append(p.Unknown, it.DefIndex)
		}
	}
	paths := make([]string, 0, len(g.SharedPaths))
	for path := range g.SharedPaths {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		var kept, removed []int
		for _, d := range g.SharedPaths[path] {
			if p.RemovedItems[d] {
				removed = append(removed, d)
			} else {
				kept = append(kept, d)
			}
		}
		switch {
		case len(removed) == 0:
		case len(kept) == 0:
			p.HiddenPaths++
		default:
			p.Conflicts = append(p.Conflicts, build.Conflict{Path: path, Kept: kept, Removed: removed})
		}
	}
	if opts.RestoreHeadgear {
		p.RestoredPaths = p.HiddenPaths / 5
		p.HiddenPaths -= p.RestoredPaths
	}

	keepFx, removeFx := set(opts.KeepEffects), set(opts.RemoveEffects)
	for _, e := range g.EffectList {
		var removed bool
		switch {
		case keepFx[e.ID]:
		case removeFx[e.ID]:
			removed = true
		case e.Group == "cosmetic_unusual_effects":
			removed = removesByMode(opts.CosmeticEffects, e.Released, opts.Era)
		case e.Group == "taunt_unusual_effects":
			removed = removesByMode(opts.TauntEffects, e.Released, opts.Era)
		case e.Group == "weapon_unusual_effects":
			removed = removesByMode(opts.WeaponEffects, e.Released, opts.Era)
		case e.Group == "killstreak_eyeglows":
			removed = opts.KillstreakEyes
		}
		if removed {
			p.RemovedEffects[e.ID] = true
			p.Systems += 3 // root system plus team color variants
		}
	}
	keepSp, removeSp := set(opts.KeepSpells), set(opts.RemoveSpells)
	for _, sp := range build.Spells() {
		if !keepSp[sp.ID] && (removesByMode(opts.HalloweenSpells, "2014-10-29", opts.Era) || removeSp[sp.ID]) {
			p.RemovedSpells[sp.ID] = true
			p.Systems += 2 // about what the real spells empty
		}
	}
	// Like the real plan, particle files another tool modified are skipped only by the tf/custom output.
	if p.Systems > 0 && opts.Output != build.OutputPreloader {
		p.Skipped = slices.Clone(g.Skipped)
	}
	// The real game has ~164 war paint materials and ~784 with a killstreak sheen; each sample weapon
	// stands for a few.
	paints := g.materials(opts.KeepWarpaints, opts.RemoveWarpaints, 164, p.RemovedWarpaints, g.PaintWeaponList,
		func(w build.WeaponInfo) bool { return removesByMode(opts.Warpaints, w.Released, opts.Era) })
	sheens := g.materials(opts.KeepSheens, opts.RemoveSheens, 784, p.RemovedSheens, g.SheenWeaponList,
		func(build.WeaponInfo) bool { return opts.KillstreakSheens })
	p.Materials = max(paints, sheens)
	if p.Materials > 0 {
		p.Warnings = append(p.Warnings, "2 weapon materials could not be read, left unchanged: "+
			"models/weapons/c_models/c_dex_shotgun/c_dex_shotgun.vmt, models/weapons/c_models/c_tele_shotgun/c_tele_shotgun.vmt")
	}
	p.Warnings = append(p.Warnings, g.BuildWarnings...)
	if opts.StatClocks {
		p.HiddenPaths++ // the one stat clock model
	}
	if opts.Australiums {
		p.Australiums = 20 // the real game's weapon models with gold skins
	}
	p.Files = 3*(p.HiddenPaths+p.RestoredPaths) + p.Materials + p.Australiums + 1
	if p.Systems > 0 {
		p.Files += 18
	}
	return p, nil
}

// materials decides one kind of weapon material for every sample weapon and returns how many materials
// change: all of them with the category on, less a few per kept weapon, or a few per removed weapon.
func (g *Game) materials(keep, remove []int, all int, removed map[int]bool, list []build.WeaponInfo, byCategory func(build.WeaponInfo) bool) int {
	const perWeapon = 3
	keepSet, removeSet := set(keep), set(remove)
	anyOn := false
	for _, w := range list {
		if byCategory(w) {
			anyOn = true
			break
		}
	}
	n := 0
	if anyOn {
		n = all
	}
	for _, w := range list {
		on := byCategory(w)
		r := !keepSet[w.DefIndex] && (on || removeSet[w.DefIndex])
		removed[w.DefIndex] = r
		switch {
		case anyOn && !r:
			n -= perWeapon
		case !anyOn && r:
			n += perWeapon
		}
	}
	return n
}

func (g *Game) Build(opts build.Options) (*build.Result, error) {
	p, err := g.Plan(opts)
	if err != nil {
		return nil, err
	}
	time.Sleep(g.BuildDelay)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Builds++
	o := opts
	g.status = build.Status{OutPath: g.outPath(opts), Exists: true, BuiltPatch: g.Patch, GamePatch: g.Patch, ToolVersion: "0.1.0", BuiltOptions: &o}
	replaced := []string{}
	if !opts.KeepOtherBuilds {
		replaced, g.OtherBuilds = g.OtherBuilds, nil
	}
	return &build.Result{Plan: p, OutPath: g.outPath(opts), Bytes: int64(p.Files)*1180 + 1<<20, Replaced: replaced}, nil
}

func (g *Game) Status(opts build.Options) (*build.Status, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.status
	st.OutPath = g.outPath(opts)
	st.GamePatch = g.Patch
	st.OtherBuilds = slices.Clone(g.OtherBuilds)
	return &st, nil
}

func (g *Game) Clean(opts build.Options) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Cleans++
	g.status = build.Status{OutPath: g.outPath(opts), GamePatch: g.Patch}
	return nil
}

func (g *Game) OtherMods(opts build.Options) ([]build.OtherMod, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.Others), nil
}

// SetAside removes the named mod from Others, like moving it out of the output location.
func (g *Game) SetAside(opts build.Options, name string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := slices.IndexFunc(g.Others, func(m build.OtherMod) bool { return m.Name == name })
	switch {
	case i < 0:
		return "", fmt.Errorf("%q is not a mod at %s", name, g.outPath(opts))
	case g.Others[i].Managed:
		return "", fmt.Errorf("Cueki's Preloader manages %s", name)
	}
	g.Others = slices.Delete(g.Others, i, i+1)
	return filepath.Join("C:\\", "Users", "player", "AppData", "Roaming", "tfsweep", "set-aside", "20261208-120000"), nil
}

// FakeSprite is the one sprite the fake has: the material of every effect preview.
const FakeSprite = "effects/fake_sprite"

// EffectBundle returns a tiny preview for every effect in EffectList: one system that keeps a few
// particles alive around control point 0, drawn with FakeSprite.
func (g *Game) EffectBundle(id int) (*preview.EffectBundle, error) {
	if !slices.ContainsFunc(g.EffectList, func(e build.EffectInfo) bool { return e.ID == id }) {
		return nil, fmt.Errorf("%w %d", preview.ErrUnknownEffect, id)
	}
	fn := func(name string, params map[string]any) []preview.ParticleFunction {
		return []preview.ParticleFunction{{FunctionName: name, Params: params}}
	}
	root := fmt.Sprintf("fake_effect_%d", id)
	return &preview.EffectBundle{
		Root: root,
		Systems: map[string]*preview.ParticleSystem{root: {
			Attributes:   map[string]any{"max_particles": 16, "material": FakeSprite + ".vmt", "radius": 4},
			Children:     []string{},
			Initializers: fn("Position Within Sphere Random", map[string]any{"distance_max": 12.0, "control_point_number": 0}),
			Operators:    fn("Lifespan Decay", map[string]any{}),
			Emitters:     fn("emit_continuously", map[string]any{"emission_rate": 8.0}),
			Renderers:    fn("render_animated_sprites", map[string]any{}),
			Forces:       []preview.ParticleFunction{},
			Constraints:  []preview.ParticleFunction{},
		}},
		Materials: map[string]preview.ParticleMaterial{FakeSprite + ".vmt": {File: FakeSprite, Frames: 1, Width: 1, Height: 1, Additive: true, Shader: "SpriteCard"}},
		File:      "particles/fake.pcf",
	}, nil
}

// ParticleSprite returns a white pixel for FakeSprite.
func (g *Game) ParticleSprite(name string) ([]byte, error) {
	name, ok := preview.SpriteName(name)
	switch {
	case !ok:
		return nil, preview.ErrBadSpriteName
	case name != FakeSprite:
		return nil, fmt.Errorf("%w: %s", preview.ErrNoSprite, name)
	}
	return whitePixel()
}

// FakeTexture is the one texture Texture has.
const FakeTexture = "materials/models/fake/fake.vtf"

// Texture returns a white pixel for each face of FakeTexture.
func (g *Game) Texture(path string, face int) ([]byte, error) {
	switch {
	case face < 0 || face > 5 || strings.Contains(path, ".."):
		return nil, preview.ErrBadTexturePath
	case path != FakeTexture:
		return nil, fmt.Errorf("%s: %w", path, preview.ErrNotInVPKs)
	}
	return whitePixel()
}

func whitePixel() ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	copy(img.Pix, []byte{255, 255, 255, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (g *Game) outPath(opts build.Options) string {
	if opts.Output == build.OutputPreloader && opts.PreloaderPath != "" {
		return filepath.Join(opts.PreloaderPath, "userdata", "data", "mods")
	}
	if opts.Output != build.OutputPreloader && opts.OutPath != "" {
		return opts.OutPath
	}
	return DefaultOutPath(g.TFDirPath, opts.Output)
}

// DefaultOutPath mirrors build.DefaultOutPath.
func DefaultOutPath(tfDir string, out build.Output) string {
	if tfDir == "" {
		tfDir = filepath.Join("C:\\", "Games", "Team Fortress 2", "tf")
	}
	if out == build.OutputPreloader {
		return filepath.Join("C:\\", "Users", "player", "AppData", "Local", "cueki", "casual-pre-loader", "mods")
	}
	return filepath.Join(tfDir, "custom", "tfsweep.vpk")
}

// Store keeps saved options in memory.
type Store struct {
	mu    sync.Mutex
	Saved *build.Options
	Saves int
}

// DefaultOptions returns the options a first run starts with.
func DefaultOptions() build.Options {
	return build.Options{
		Era:              "2010-09-30",
		Cosmetics:        build.ModeEra,
		RestoreHeadgear:  true,
		ActionItems:      build.ModeAll,
		Festivizers:      build.ModeAll,
		Botkillers:       build.ModeAll,
		Warpaints:        build.ModeAll,
		CosmeticEffects:  build.ModeAll,
		TauntEffects:     build.ModeAll,
		WeaponEffects:    build.ModeAll,
		KillstreakEyes:   true,
		KillstreakSheens: true,
		HalloweenSpells:  build.ModeAll,
		Output:           build.OutputCustom,
	}
}

func (s *Store) Load() (build.Options, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Saved == nil {
		return DefaultOptions(), nil
	}
	return *s.Saved, nil
}

func (s *Store) Save(opts build.Options) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Saved = &opts
	s.Saves++
	return nil
}

func set(ids []int) map[int]bool {
	m := make(map[int]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func (g *Game) Describe() string {
	return fmt.Sprintf("%d items, %d effects, %d updates, %d shared paths", len(g.ItemList), len(g.EffectList), len(g.AllUpdates), len(g.SharedPaths))
}

// Figure returns boxes for a player, a hat and a weapon, with the bones and attachment the page looks
// up, in the same space as the real posed figures (Source model space: x forward, z up, feet at 0).
func (g *Game) Figure(class string) (*preview.Figure, error) {
	if !slices.Contains([]string{"scout", "soldier", "pyro", "demoman", "heavy", "engineer", "medic", "sniper", "spy"}, class) {
		return nil, fmt.Errorf("%w %q", preview.ErrUnknownClass, class)
	}
	bone := func(name string, parent int, x, y, z float32) mdl.Bone {
		return mdl.Bone{Name: name, Parent: parent, PoseToBone: [12]float32{1, 0, 0, -x, 0, 1, 0, -y, 0, 0, 1, -z}}
	}
	head := bone("bip_head", 0, 0, 0, 75)
	hand := bone("weapon_bone", 0, 14, -8, 40)
	material := &preview.ModelMaterial{Shader: "vertexlitgeneric", BaseTexture: FakeTexture, PhongBoost: 1, RimLightExponent: 4, RimLightBoost: 1}
	player := &preview.Model{
		Path:        "models/player/" + class + ".mdl",
		Bones:       []mdl.Bone{bone("bip_pelvis", -1, 0, 0, 42), head, hand},
		Attachments: []mdl.Attachment{{Name: "eyeglow_L", Bone: 1, Local: [12]float32{1, 0, 0, 5, 0, 1, 0, 3, 0, 0, 1, 2}}},
		Parts:       []preview.ModelPart{{Part: box([3]float32{-6, -12, 0}, [3]float32{6, 12, 80}), Material: material}},
	}
	hat := &preview.Model{
		Path:  "models/player/items/" + class + "/" + class + "_bill.mdl",
		Bones: []mdl.Bone{head},
		Parts: []preview.ModelPart{{Part: box([3]float32{-7, -7, 80}, [3]float32{7, 7, 88}), Material: material}},
	}
	weapon := &preview.Model{
		Path:  "models/weapons/c_models/c_shotgun/c_shotgun.mdl",
		Bones: []mdl.Bone{hand},
		Parts: []preview.ModelPart{{Part: box([3]float32{6, -10, 38}, [3]float32{40, -6, 42}), Material: material}},
	}
	return &preview.Figure{Player: player, Hat: hat, Weapon: weapon}, nil
}

// box is an axis-aligned box with outward normals and counter-clockwise front faces.
func box(lo, hi [3]float32) mdl.Part {
	var p mdl.Part
	for axis := range 3 {
		for _, side := range []float32{-1, 1} {
			u, v := (axis+1)%3, (axis+2)%3
			if side < 0 {
				u, v = v, u
			}
			base := uint32(len(p.Positions) / 3)
			for _, c := range [][2]int{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
				var pt, n [3]float32
				pt[axis] = hi[axis]
				if side < 0 {
					pt[axis] = lo[axis]
				}
				pt[u], pt[v] = [2]float32{lo[u], hi[u]}[c[0]], [2]float32{lo[v], hi[v]}[c[1]]
				n[axis] = side
				p.Positions = append(p.Positions, pt[:]...)
				p.Normals = append(p.Normals, n[:]...)
				p.UVs = append(p.UVs, float32(c[0]), float32(c[1]))
			}
			p.Indices = append(p.Indices, base, base+1, base+2, base, base+2, base+3)
		}
	}
	return p
}
