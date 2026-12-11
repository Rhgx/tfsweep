package build

import (
	"fmt"
	"slices"
	"strings"

	"tfsweep/assets"
	"tfsweep/internal/mdl"
)

// detail is the part of a plan only Build needs: what to write for each file.
type detail struct {
	opts       Options
	models     []plannedModel
	australium []australiumModel       // weapon models written with their gold skins made stock
	particles  map[string][]string     // particle file -> systems to hollow in it
	materials  map[string]materialEdit // weapon materials to change
	spells     []string                // names of the spells whose systems are hollowed
}

// Release dates of what came out all at once, for the era rule: the festivizer, Halloween spells, the
// first decorated weapons with war paints, and war paints for every other weapon.
const (
	festivizerReleased = "2014-12-22" // Smissmas 2014
	spellsReleased     = "2014-10-29" // Scream Fortress 2014
	gunMettleReleased  = "2015-07-02" // Gun Mettle Update
	warPaintsReleased  = "2017-10-20" // Jungle Inferno Update
)

// keptSince reports whether something released on date is kept by the era: an empty era keeps
// everything, and an empty date counts as newer than every past era.
func keptSince(date, era string) bool {
	return era == "" || date != "" && date <= era
}

// spells are the Halloween spell effects that only add to what the game already shows. Pumpkin bombs
// and spectral flames replace explosions, rocket trails and flames, so emptying those would hide
// gameplay; they stay.
type spell struct {
	SpellInfo
	systems []string
}

var spells = []spell{
	{SpellInfo{1005, "Footprints"}, []string{"halloween_boss_foot_impact", "halloween_boss_foot_impact_customcolor"}},
	{SpellInfo{1009, "Exorcism"}, []string{"halloween_player_death", "halloween_player_death_blue"}},
	{SpellInfo{1008, "Spectral flame embers"}, []string{"halloween_burningplayer_flyingbits"}},
}

// Spells returns the spells whose effects a build can remove.
func Spells() []SpellInfo {
	out := make([]SpellInfo, len(spells))
	for i, s := range spells {
		out[i] = s.SpellInfo
	}
	return out
}

type materialEdit struct {
	warpaint bool   // draw the stock texture over the paint (stockOverPaint); the WeaponSkin proxy stays
	sheen    bool   // remove the AnimatedWeaponSheen proxy and turn the sheen pass off
	include  string // a zombie skin material: written as a patch that includes this normal material
}

type plannedModel struct {
	path    string // ".mdl" game path
	restore string // restore model key, "" for the stub
	phy     bool   // write a .phy because the stock model has one
}

const modifiedReason = "modified in place by another tool (it no longer matches the game's VPK index), so its " +
	"effects are left alone in the tf/custom output; use the preloader output instead, or verify the game " +
	"files in Steam and rebuild"

// Plan works out what a build with these options would write. It writes nothing.
func (g *Game) Plan(opts Options) (*Plan, error) {
	p, _, err := g.plan(opts)
	return p, err
}

func (g *Game) plan(opts Options) (*Plan, *detail, error) {
	if err := opts.Validate(); err != nil {
		return nil, nil, err
	}
	p := &Plan{
		RemovedItems:     map[int]bool{},
		RemovedEffects:   map[int]bool{},
		RemovedWarpaints: map[int]bool{},
		RemovedSheens:    map[int]bool{},
		RemovedSpells:    map[int]bool{},
		Conflicts:        []Conflict{},
		Unknown:          []int{},
		Skipped:          []SkippedFile{},
		Warnings:         []string{},
	}
	d := &detail{opts: opts, particles: map[string][]string{}, materials: map[string]materialEdit{}}

	g.planItems(opts, p)
	g.planPaths(opts, p, d)
	g.planStatClock(opts, p, d)
	g.planAustralium(opts, p, d)
	g.planEffects(opts, p, d)
	g.planMaterials(opts, p, d)
	if p.Materials > 0 && len(g.badVMTs) > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d weapon materials could not be read, left unchanged: %s",
			len(g.badVMTs), strings.Join(g.badVMTs, ", ")))
	}
	g.planZombieSkins(p, d)
	p.Skipped = append(p.Skipped, g.brokenPCFs...)
	if opts.output() == OutputPreloader {
		if w := g.relocationWarning(d); w != "" {
			p.Warnings = append(p.Warnings, w)
		}
	}

	models := len(d.australium) // only the .mdl of an Australium weapon changes
	for _, m := range d.models {
		models += 3
		if m.phy {
			models++
		}
	}
	if opts.output() == OutputCustom {
		p.Files = models + len(d.particles) + len(d.materials) + 1 // and tfsweep/manifest.json
		return p, d, nil
	}
	// The preloader addon, then the particle mod with its particles/ and actual_particles/ files; each
	// has a mod.json.
	if addon := models + len(d.materials); addon > 0 {
		p.Files += addon + 1
	}
	if len(d.particles) > 0 {
		p.Files += len(d.particles) + 1
		for file, systems := range d.particles {
			p.Files += len(actualNames(file, systems))
		}
	}
	return p, d, nil
}

// relocationWarning checks the preloader's model fix-up, which moves materials/<dir>/ to
// materials/console/<dir>/ when an addon ships files under a model's $cdmaterials. Materials moved that
// way would no longer be found by the stock models, so war paints, sheens or zombie skins would come back.
func (g *Game) relocationWarning(d *detail) string {
	if len(d.materials) == 0 || len(d.models)+len(d.australium) == 0 {
		return ""
	}
	models := map[string][]byte{}
	if len(d.models) > 0 {
		models[""] = assets.Stub().MDL
	}
	for _, m := range d.models {
		if m.restore != "" {
			models[m.restore] = g.restoreModels[m.restore].model.MDL
		}
	}
	var dirs []string
	for _, m := range d.australium {
		for _, dir := range m.dirs {
			if !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	for _, data := range models {
		h, err := mdl.ReadHeader(data)
		if err != nil {
			continue // the embedded models are checked by the assets tests
		}
		for _, dir := range h.MaterialDirs {
			dir = strings.Trim(strings.ToLower(strings.ReplaceAll(dir, `\`, "/")), "/")
			if dir != "" && !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	moved := 0
	for name := range d.materials {
		for _, dir := range dirs {
			if strings.HasPrefix(name, "materials/"+dir+"/") {
				moved++
				break
			}
		}
	}
	if moved == 0 {
		return ""
	}
	return fmt.Sprintf("%d materials are under a material folder of the replacement models; the preloader's "+
		"option to fix broken models would move them, so turn that option off", moved)
}

// roleRemoved decides one role of an item, before overrides.
func (g *Game) roleRemoved(opts Options, r role, def int) bool {
	switch r {
	case roleCosmetic:
		return modeRemoves(opts.Cosmetics, g.eras.Kept(def, opts.Era))
	case roleAction:
		return modeRemoves(opts.ActionItems, g.eras.Kept(def, opts.Era))
	case roleFestive:
		// The festivizer brought the lights; a weapon released later has them from its own date.
		return modeRemoves(opts.Festivizers, keptSince(max(g.eras.Released[def], festivizerReleased), opts.Era))
	case roleBotkiller:
		return modeRemoves(opts.Botkillers, g.eras.Kept(def, opts.Era))
	}
	return false
}

func modeRemoves(m Mode, keptInEra bool) bool {
	switch m {
	case ModeAll:
		return true
	case ModeEra:
		return !keptInEra
	}
	return false
}

// voteRemoves is the final decision for one vote: overrides win over the category, and keeping wins
// over removing when an item is in both lists.
func (g *Game) voteRemoves(opts Options, keep, remove map[int]bool, v vote) bool {
	switch {
	case v.role == roleOther, keep[v.def]:
		return false
	case remove[v.def]:
		return true
	}
	return g.roleRemoved(opts, v.role, v.def)
}

// planItems fills RemovedItems and Unknown, and warns about override entries that name no removable item.
func (g *Game) planItems(opts Options, p *Plan) {
	keep, remove := toSet(opts.KeepItems), toSet(opts.RemoveItems)
	for _, it := range g.items {
		def := it.DefIndex
		var roles []role
		if r, ok := g.modelRole(it); ok {
			roles = append(roles, r)
		}
		if len(it.Festive) > 0 {
			roles = append(roles, roleFestive)
		}
		if len(botkillerParts(it)) > 0 {
			roles = append(roles, roleBotkiller)
		}
		removed := false
		for _, r := range roles {
			removed = removed || g.voteRemoves(opts, keep, remove, vote{def, r})
		}
		if !removed {
			continue
		}
		p.RemovedItems[def] = true
		// Unknown lists the items removed only because the era rule has no date for them.
		r, ok := g.modelRole(it)
		if !ok || remove[def] {
			continue
		}
		mode := opts.Cosmetics
		if r == roleAction {
			mode = opts.ActionItems
		}
		if _, dated := g.eras.Released[def]; mode == ModeEra && !dated && opts.Era != "" {
			p.Unknown = append(p.Unknown, def)
		}
	}
	for _, list := range []struct {
		name string
		defs []int
	}{{"keep", opts.KeepItems}, {"remove", opts.RemoveItems}} {
		var unknown []string
		for _, def := range list.defs {
			if g.itemByDef[def] == nil {
				unknown = append(unknown, fmt.Sprint(def))
			}
		}
		if len(unknown) > 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s list: %s not removable items, ignored", list.name, strings.Join(unknown, ", ")))
		}
	}
}

// planPaths decides every model path: replaced only when every item drawing it is removed.
func (g *Game) planPaths(opts Options, p *Plan, d *detail) {
	keep, remove := toSet(opts.KeepItems), toSet(opts.RemoveItems)
	var multiClass, skin, missing int
	for _, info := range g.paths {
		var kept, removed []int
		for _, v := range info.votes {
			if g.voteRemoves(opts, keep, remove, v) {
				removed = appendUnique(removed, v.def)
			} else {
				kept = appendUnique(kept, v.def)
			}
		}
		// An item that both keeps and removes the path (two roles) counts as keeping it.
		removed = slices.DeleteFunc(removed, func(def int) bool { return slices.Contains(kept, def) })
		if len(removed) == 0 {
			continue
		}
		if len(kept) > 0 {
			slices.Sort(kept)
			slices.Sort(removed)
			p.Conflicts = append(p.Conflicts, Conflict{Path: info.path, Kept: kept, Removed: removed})
			continue
		}

		m := plannedModel{path: info.path, phy: info.phy}
		if opts.RestoreHeadgear {
			m.restore = info.restore
			switch info.reason {
			case reasonMultiClass:
				multiClass++
			case reasonSkin:
				skin++
			case reasonMissing:
				missing++
			}
		}
		if m.restore != "" {
			p.RestoredPaths++
		} else {
			p.HiddenPaths++
		}
		d.models = append(d.models, m)
	}
	if multiClass > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d removed models are worn by classes that would need different default parts; they get the empty model, so those parts stay hidden", multiClass))
	}
	if skin > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d removed models use a skin the default part models do not have; they get the empty model, so those parts stay hidden", skin))
	}
	if missing > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%d removed models hide a combination of parts with no default part model; they get the empty model, so those parts stay hidden", missing))
	}
}

// statClockModel is the stat clock the game attaches to strange decorated weapons; nothing else draws it.
const statClockModel = "models/weapons/c_models/stattrack.mdl"

func (g *Game) planStatClock(opts Options, p *Plan, d *detail) {
	if !opts.StatClocks || !g.hasFile(statClockModel) {
		return
	}
	d.models = append(d.models, plannedModel{path: statClockModel, phy: g.hasFile(strings.TrimSuffix(statClockModel, ".mdl") + ".phy")})
	p.HiddenPaths++
}

// planEffects picks the removed effects and the particle files to change. A system is hollowed only when
// no kept effect uses it, in every particle file that defines it, except files another tool modified in
// place when the output is the custom VPK.
func (g *Game) planEffects(opts Options, p *Plan, d *detail) {
	keep, remove := toSet(opts.KeepEffects), toSet(opts.RemoveEffects)
	keptSys := map[string]bool{}
	for s := range g.keptSys {
		keptSys[s] = true
	}
	var removedSys []string
	known := map[int]bool{}
	for _, e := range g.effects {
		known[e.ID] = true
		removed := false
		switch {
		case keep[e.ID]:
		case remove[e.ID]:
			removed = true
		default:
			removed = g.effectGroupRemoves(opts, e.Group, e.ID)
		}
		if !removed {
			for _, s := range e.systems {
				keptSys[s] = true
			}
			continue
		}
		p.RemovedEffects[e.ID] = true
		removedSys = append(removedSys, e.systems...)
	}
	keepSpell, removeSpell := toSet(opts.KeepSpells), toSet(opts.RemoveSpells)
	for _, sp := range spells {
		if !keepSpell[sp.ID] && (modeRemoves(opts.HalloweenSpells, keptSince(spellsReleased, opts.Era)) || removeSpell[sp.ID]) {
			p.RemovedSpells[sp.ID] = true
			removedSys = append(removedSys, sp.systems...)
		}
	}

	skipped := map[string]bool{}
	hollowed := map[string]bool{}
	for _, s := range removedSys {
		if keptSys[s] || hollowed[s] {
			continue
		}
		for _, file := range g.systemFiles[s] {
			// The preloader ignores DX8 and DX9 variants in a mod and writes them itself.
			if opts.output() == OutputPreloader && (strings.Contains(file, "dx80") || strings.Contains(file, "dx90")) {
				continue
			}
			if opts.output() == OutputCustom && g.modifiedPCFs[file] {
				skipped[file] = true
				continue
			}
			if !slices.Contains(d.particles[file], s) {
				d.particles[file] = append(d.particles[file], s)
			}
			hollowed[s] = true
		}
	}
	p.Systems = len(hollowed)
	for _, sp := range spells {
		if slices.ContainsFunc(sp.systems, func(s string) bool { return hollowed[s] }) {
			d.spells = append(d.spells, sp.Name)
		}
	}
	for _, file := range slices.Sorted(mapKeys(skipped)) {
		p.Skipped = append(p.Skipped, SkippedFile{Path: file, Reason: modifiedReason})
	}

	for _, list := range []struct {
		name string
		ids  []int
	}{{"keep effects", opts.KeepEffects}, {"remove effects", opts.RemoveEffects}} {
		var unknown []string
		for _, id := range list.ids {
			if !known[id] {
				unknown = append(unknown, fmt.Sprint(id))
			}
		}
		if len(unknown) > 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s list: %s not removable effects, ignored", list.name, strings.Join(unknown, ", ")))
		}
	}
	var unknownSpells []string
	for _, id := range append(slices.Clone(opts.KeepSpells), opts.RemoveSpells...) {
		if !slices.ContainsFunc(spells, func(sp spell) bool { return sp.ID == id }) && !slices.Contains(unknownSpells, fmt.Sprint(id)) {
			unknownSpells = append(unknownSpells, fmt.Sprint(id))
		}
	}
	if len(unknownSpells) > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("spell lists: %s not spells, ignored", strings.Join(unknownSpells, ", ")))
	}
}

// planMaterials decides the war paint and sheen of every weapon: overrides win over the category, and
// keeping wins when a weapon is in both lists. Materials no weapon draws follow the category.
func (g *Game) planMaterials(opts Options, p *Plan, d *detail) {
	// The category's choice for a weapon; nil stands for the materials of no weapon, which came with the
	// first decorated weapons.
	paintCategory := func(w *weaponGroup) bool {
		since := gunMettleReleased
		if w != nil {
			since = w.paintSince
		}
		return modeRemoves(opts.Warpaints, keptSince(since, opts.Era))
	}
	kinds := []struct {
		name         string
		category     func(*weaponGroup) bool
		keep, remove []int
		materials    []string
		byDef        map[int]*weaponGroup
		weaponOf     map[string]*weaponGroup
		removed      map[int]bool
		edit         func(*materialEdit)
	}{
		{"war paints", paintCategory, opts.KeepWarpaints, opts.RemoveWarpaints, g.warpaints, g.paintWeaponOf, g.paintWeapon,
			p.RemovedWarpaints, func(e *materialEdit) { e.warpaint = true }},
		{"sheens", func(*weaponGroup) bool { return opts.KillstreakSheens }, opts.KeepSheens, opts.RemoveSheens, g.sheens,
			g.sheenWeaponOf, g.sheenWeapon, p.RemovedSheens, func(e *materialEdit) { e.sheen = true }},
	}
	for _, k := range kinds {
		keep, remove, unknown := weaponSets(k.byDef, k.keep, k.remove)
		for _, path := range k.materials {
			w := k.weaponOf[path]
			removed := k.category(w)
			if w != nil {
				removed = !keep[w] && (removed || remove[w])
				k.removed[w.def] = removed
			}
			if removed {
				edit := d.materials[path]
				k.edit(&edit)
				d.materials[path] = edit
			}
		}
		if len(unknown) > 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s lists: %s not weapons with %s, ignored", k.name, strings.Join(unknown, ", "), k.name))
		}
	}
	p.Materials = len(d.materials)
}

// weaponSets turns lists of definition indexes into sets of weapons, with the indexes of no weapon.
func weaponSets(byDef map[int]*weaponGroup, keep, remove []int) (keepSet, removeSet map[*weaponGroup]bool, unknown []string) {
	keepSet, removeSet = map[*weaponGroup]bool{}, map[*weaponGroup]bool{}
	for _, l := range []struct {
		defs []int
		set  map[*weaponGroup]bool
	}{{keep, keepSet}, {remove, removeSet}} {
		for _, def := range l.defs {
			if w := byDef[def]; w != nil {
				l.set[w] = true
			} else {
				unknown = append(unknown, fmt.Sprint(def))
			}
		}
	}
	return keepSet, removeSet, unknown
}

func (g *Game) effectGroupRemoves(opts Options, group string, id int) bool {
	kept := g.eras.EffectKept(id, opts.Era)
	switch group {
	case "cosmetic_unusual_effects":
		return modeRemoves(opts.CosmeticEffects, kept)
	case "taunt_unusual_effects":
		return modeRemoves(opts.TauntEffects, kept)
	case "weapon_unusual_effects":
		return modeRemoves(opts.WeaponEffects, kept)
	case "killstreak_eyeglows":
		return opts.KillstreakEyes
	}
	return false
}

func toSet(ids []int) map[int]bool {
	m := make(map[int]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func appendUnique(s []int, v int) []int {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}
