package build

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"tfsweep/internal/eras"
	"tfsweep/internal/schema"
)

// testItemsGame is a small schema covering every rule Plan applies.
const testItemsGame = `"items_game" {
"items" {
	// Shared path: an old and a new item draw models/shared.mdl.
	"1" { "item_slot" "head" "used_by_classes" { "scout" "1" } "model_player" "models/shared.mdl" }
	"2" { "item_slot" "head" "used_by_classes" { "scout" "1" } "model_player" "models/shared.mdl" }
	// Own path, new, hides the scout hat: restore scout/hat.
	"3" { "item_slot" "head" "used_by_classes" { "scout" "1" } "model_player" "models/scout_hat.mdl" "visuals" { "player_bodygroups" { "hat" "1" } } }
	// No release date.
	"4" { "item_slot" "misc" "used_by_classes" { "scout" "1" } "model_player" "models/undated.mdl" }
	// Demoman: hat and dogtags are not on his model, so this reduces to grenades.
	"5" { "item_slot" "misc" "used_by_classes" { "demoman" "1" } "model_player" "models/demo_belt.mdl" "visuals" { "player_bodygroups" { "hat" "1" "dogtags" "1" "grenades" "1" } } }
	// Styles on one path: the union of hidden groups is hat and headphones.
	"6" { "item_slot" "head" "used_by_classes" { "scout" "1" } "model_player" "models/scout_styles.mdl"
		"visuals" { "player_bodygroups" { "hat" "1" } "styles" { "0" { } "1" { "additional_hidden_bodygroups" { "headphones" "1" } } } } }
	// One model for scout and soldier, both hide their hat: different restore models.
	"7" { "item_slot" "head" "used_by_classes" { "scout" "1" "soldier" "1" } "model_player" "models/two_class.mdl" "visuals" { "player_bodygroups" { "hat" "1" } } }
	// Skin 9 on a restorable path.
	"8" { "item_slot" "head" "used_by_classes" { "scout" "1" } "model_player" "models/scout_skin.mdl"
		"visuals" { "player_bodygroups" { "hat" "1" } "styles" { "0" { "skin_red" "9" "skin_blu" "9" } } } }
	// Pyro parts with no compiled model for the combination.
	"9" { "item_slot" "misc" "used_by_classes" { "pyro" "1" } "model_player" "models/pyro_all.mdl" "visuals" { "player_bodygroups" { "backpack" "1" "grenades" "1" "head" "1" } } }
	// Action item.
	"10" { "item_slot" "action" "used_by_classes" { "scout" "1" } "model_player" "models/canteen.mdl" }
	// Weapon with festivizer, botkiller, banner and attached parts.
	"11" { "item_slot" "primary" "used_by_classes" { "soldier" "1" } "model_player" "models/weapons/rocket.mdl"
		"extra_wearable" "models/player/items/mvm_loot/soldier/robo_head.mdl" "extra_wearable_vm" "models/weapons/banner.mdl"
		"visuals" { "attached_models" { "0" { "model" "models/weapons/attached.mdl" } }
			"attached_models_festive" { "0" { "model" "models/weapons/festive_lights.mdl" } } } }
	// A weapon that draws a cosmetic's path as an attachment: the path must stay.
	"12" { "item_slot" "secondary" "used_by_classes" { "scout" "1" } "visuals" { "attached_models" { "0" { "model" "models/borrowed.mdl" } } } }
	"13" { "item_slot" "misc" "used_by_classes" { "scout" "1" } "model_player" "models/borrowed.mdl" }
	// Same item as 3, but its stock model has a .phy.
	"14" { "item_slot" "head" "used_by_classes" { "scout" "1" } "model_player" "models/with_phy.mdl" }
	// A plain weapon is never removable.
	"15" { "item_slot" "melee" "used_by_classes" { "scout" "1" } "model_player" "models/weapons/bat.mdl" }
}
"attribute_controlled_attached_particles" {
	"cosmetic_unusual_effects" {
		"1" { "system" "old_effect" }
		"2" { "system" "new_effect" }
		"3" { "system" "team_teamcolor_red" }
		"4" { "system" "team_teamcolor_blue" }
		"5" { "system" "not_in_files" }
		"6" { "system" "split_effect" }
	}
	"taunt_unusual_effects" { "7" { "system" "taunt_effect" } }
	"weapon_unusual_effects" { "8" { "system" "weapon_effect" "draw_in_viewmodel" "1" } }
	"killstreak_eyeglows" { "9" { "system" "eyes" } }
	"other_particles" { "10" { "system" "shared_by_other" } "11" { "system" "new_effect_helper" } }
}
}`

func newTestGame(t *testing.T) *Game {
	t.Helper()
	s, err := schema.Load([]byte(testItemsGame))
	if err != nil {
		t.Fatal(err)
	}
	released := map[int]string{}
	for def := range s.Items {
		released[def] = "2012-01-01"
	}
	released[1] = "2008-01-01"
	delete(released, 4)
	g := &Game{
		schema: s,
		loc:    map[string]string{"attrib_particle1": "Old Effect"},
		eras: &eras.Data{
			Updates:        []eras.Update{{Date: "2008-01-01", Name: "Old Update"}, {Date: "2012-01-01", Name: "Patch"}},
			Released:       released,
			EffectReleased: map[int]string{1: "2010-06-10", 2: "2013-01-01", 3: "2013-01-01", 4: "2013-01-01", 7: "2010-06-10", 8: "2016-01-01"},
		},
		systemFiles: map[string][]string{
			"old_effect":          {"particles/a.pcf"},
			"new_effect":          {"particles/a.pcf"},
			"team_teamcolor_red":  {"particles/a.pcf"},
			"team_teamcolor_blue": {"particles/a.pcf"},
			"split_effect":        {"particles/a.pcf", "particles/modified.pcf"},
			"taunt_effect":        {"particles/modified.pcf"},
			"weapon_effect":       {"particles/b.pcf"},
			"weapon_effect_vm":    {"particles/b.pcf"},
			"eyes":                {"particles/b.pcf", "particles/b_dx80.pcf"},
			"shared_by_other":     {"particles/b.pcf"},
		},
		modifiedPCFs: map[string]bool{"particles/modified.pcf": true},
		warpaints:    []string{"materials/models/weapons/a.vmt", "materials/models/weapons/b.vmt"},
		sheens:       []string{"materials/models/weapons/b.vmt", "materials/models/weapons/c.vmt"},
		hasFile:      func(path string) bool { return path == "models/with_phy.phy" },
	}
	if err := g.index(); err != nil {
		t.Fatal(err)
	}
	return g
}

func mustPlan(t *testing.T, g *Game, opts Options) (*Plan, *detail) {
	t.Helper()
	p, d, err := g.plan(opts)
	if err != nil {
		t.Fatal(err)
	}
	return p, d
}

func modelFor(d *detail, path string) (plannedModel, bool) {
	for _, m := range d.models {
		if m.path == path {
			return m, true
		}
	}
	return plannedModel{}, false
}

func off() Options {
	o := DefaultOptions()
	o.Cosmetics = ModeOff
	return o
}

func TestPlanNothing(t *testing.T) {
	g := newTestGame(t)
	p, d := mustPlan(t, g, off())
	if len(p.RemovedItems) != 0 || len(d.models) != 0 || p.Files != 1 || len(p.Conflicts) != 0 {
		t.Errorf("plan with everything off: %+v", p)
	}
}

func TestPlanKeepWinsAndConflicts(t *testing.T) {
	g := newTestGame(t)
	opts := off()
	opts.Cosmetics = ModeEra
	opts.Era = "2010-01-01"
	p, d := mustPlan(t, g, opts)

	if p.RemovedItems[1] || !p.RemovedItems[2] || !p.RemovedItems[3] {
		t.Errorf("removed items = %v", p.RemovedItems)
	}
	if _, ok := modelFor(d, "models/shared.mdl"); ok {
		t.Error("shared path replaced although item 1 is kept")
	}
	if _, ok := modelFor(d, "models/scout_hat.mdl"); !ok {
		t.Error("item 3's own path not replaced")
	}
	want := []Conflict{
		{Path: "models/borrowed.mdl", Kept: []int{12}, Removed: []int{13}},
		{Path: "models/shared.mdl", Kept: []int{1}, Removed: []int{2}},
	}
	if !slices.EqualFunc(p.Conflicts, want, func(a, b Conflict) bool {
		return a.Path == b.Path && slices.Equal(a.Kept, b.Kept) && slices.Equal(a.Removed, b.Removed)
	}) {
		t.Errorf("conflicts = %+v, want %+v", p.Conflicts, want)
	}
	// Item 4 has no date: removed for a past era and listed as unknown. Today keeps it.
	if !p.RemovedItems[4] || !slices.Equal(p.Unknown, []int{4}) {
		t.Errorf("undated item: removed %v, unknown %v", p.RemovedItems[4], p.Unknown)
	}
	opts.Era = ""
	if p, _ := mustPlan(t, g, opts); len(p.RemovedItems) != 0 || len(p.Unknown) != 0 {
		t.Errorf("era today removed %v", p.RemovedItems)
	}
}

func TestPlanOverrides(t *testing.T) {
	g := newTestGame(t)
	opts := off()
	opts.Cosmetics = ModeEra
	opts.Era = "2010-01-01"
	opts.KeepItems = []int{3, 4, 99999}
	opts.RemoveItems = []int{1, 4, 15}
	p, d := mustPlan(t, g, opts)
	if !p.RemovedItems[1] || p.RemovedItems[3] || p.RemovedItems[4] || p.RemovedItems[15] {
		t.Errorf("removed items = %v", p.RemovedItems)
	}
	if _, ok := modelFor(d, "models/shared.mdl"); !ok {
		t.Error("shared path kept although both items are removed")
	}
	if len(p.Unknown) != 0 {
		t.Errorf("unknown = %v, want none (item 4 is kept by override)", p.Unknown)
	}
	joined := strings.Join(p.Warnings, "\n")
	if !strings.Contains(joined, "99999") || !strings.Contains(joined, "15") {
		t.Errorf("warnings = %q, want the unknown override entries", p.Warnings)
	}
}

func TestPlanRestore(t *testing.T) {
	g := newTestGame(t)
	opts := DefaultOptions() // every cosmetic removed, restore on
	p, d := mustPlan(t, g, opts)

	cases := map[string]string{
		"models/scout_hat.mdl":    "scout/hat",
		"models/demo_belt.mdl":    "demoman/grenades",     // reduced
		"models/scout_styles.mdl": "scout/hat-headphones", // union of the styles
		"models/two_class.mdl":    "",                     // scout and soldier need different models
		"models/scout_skin.mdl":   "",                     // skin 9 is past the 8 families
		"models/pyro_all.mdl":     "",                     // no model for backpack+grenades+head
		"models/undated.mdl":      "",                     // hides nothing
	}
	for path, want := range cases {
		m, ok := modelFor(d, path)
		if !ok {
			t.Errorf("%s not replaced", path)
			continue
		}
		if m.restore != want {
			t.Errorf("%s: restore %q, want %q", path, m.restore, want)
		}
	}
	if p.RestoredPaths != 3 {
		t.Errorf("restored %d, want 3", p.RestoredPaths)
	}
	joined := strings.Join(p.Warnings, "\n")
	for _, want := range []string{"1 removed models are worn by classes", "1 removed models use a skin", "1 removed models hide a combination"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings %q lack %q", p.Warnings, want)
		}
	}
	if m, _ := modelFor(d, "models/with_phy.mdl"); !m.phy {
		t.Error("with_phy.mdl: .phy not planned")
	}
	if m, _ := modelFor(d, "models/scout_hat.mdl"); m.phy {
		t.Error("scout_hat.mdl: .phy planned without a stock .phy")
	}

	opts.RestoreHeadgear = false
	p, d = mustPlan(t, g, opts)
	if p.RestoredPaths != 0 || len(p.Warnings) != 0 {
		t.Errorf("restore off: restored %d, warnings %q", p.RestoredPaths, p.Warnings)
	}
	if p.HiddenPaths != len(d.models) {
		t.Errorf("restore off: hidden %d of %d", p.HiddenPaths, len(d.models))
	}
}

func TestPlanAttachments(t *testing.T) {
	g := newTestGame(t)
	opts := off()
	opts.ActionItems = ModeAll
	opts.Festivizers = ModeAll
	opts.Botkillers = ModeAll
	p, d := mustPlan(t, g, opts)
	var paths []string
	for _, m := range d.models {
		paths = append(paths, m.path)
	}
	slices.Sort(paths)
	want := []string{"models/canteen.mdl", "models/player/items/mvm_loot/soldier/robo_head.mdl", "models/weapons/festive_lights.mdl"}
	if !slices.Equal(paths, want) {
		t.Errorf("replaced %v, want %v (never the attached model, banner or weapon)", paths, want)
	}
	if !p.RemovedItems[10] || !p.RemovedItems[11] {
		t.Errorf("removed items = %v", p.RemovedItems)
	}
	// Keeping the weapon keeps its parts.
	opts.KeepItems = []int{11}
	if _, d := mustPlan(t, g, opts); len(d.models) != 1 {
		t.Errorf("weapon kept: replaced %v", d.models)
	}
	// Removing it by override works with the switches off.
	opts = off()
	opts.RemoveItems = []int{11}
	if _, d := mustPlan(t, g, opts); len(d.models) != 2 {
		t.Errorf("weapon removed by override: replaced %v", d.models)
	}
}

func TestPlanEffects(t *testing.T) {
	g := newTestGame(t)
	opts := off()
	opts.CosmeticEffects = ModeEra
	opts.Era = "2011-01-01"
	opts.TauntEffects = ModeAll
	opts.WeaponEffects = ModeAll
	opts.KillstreakEyes = true
	opts.KeepEffects = []int{4}
	opts.RemoveEffects = []int{1, 10, 77}
	p, d := mustPlan(t, g, opts)

	wantRemoved := []int{1, 2, 3, 5, 6, 7, 8, 9}
	var removed []int
	for id := range p.RemovedEffects {
		removed = append(removed, id)
	}
	slices.Sort(removed)
	if !slices.Equal(removed, wantRemoved) {
		t.Errorf("removed effects %v, want %v", removed, wantRemoved)
	}
	// Effect 4 (BLU) is kept, and the game swaps it to effect 3's RED system on the other team, so
	// neither team system is hollowed. Effect 5 has no system in the files. The modified file is
	// skipped for the custom output.
	wantA := []string{"new_effect", "old_effect", "split_effect"}
	wantB := []string{"eyes", "weapon_effect", "weapon_effect_vm"}
	got := map[string][]string{}
	for f, s := range d.particles {
		got[f] = slices.Sorted(slices.Values(s))
	}
	if !slices.Equal(got["particles/a.pcf"], wantA) || !slices.Equal(got["particles/b.pcf"], wantB) || len(got) != 3 || !slices.Equal(got["particles/b_dx80.pcf"], []string{"eyes"}) {
		t.Errorf("particles = %v", got)
	}
	if len(p.Skipped) != 1 || p.Skipped[0].Path != "particles/modified.pcf" {
		t.Errorf("skipped = %+v", p.Skipped)
	}
	// split_effect still counts: it is hollowed in a.pcf. taunt_effect is only in the modified file.
	if p.Systems != 6 {
		t.Errorf("systems = %d, want 6", p.Systems)
	}
	if !strings.Contains(strings.Join(p.Warnings, "\n"), "10, 77") {
		t.Errorf("warnings = %q, want effects 10 and 77 reported", p.Warnings)
	}

	// The preloader output takes no game file whole, so the modified file is used; it writes DX8 files itself.
	opts.Output = OutputPreloader
	p, d = mustPlan(t, g, opts)
	if len(p.Skipped) != 0 || len(d.particles["particles/modified.pcf"]) != 2 || p.Systems != 7 || d.particles["particles/b_dx80.pcf"] != nil {
		t.Errorf("preloader: skipped %v, particles %v, systems %d", p.Skipped, d.particles, p.Systems)
	}

	opts = off()
	opts.CosmeticEffects = ModeEra
	if p, _ := mustPlan(t, g, opts); len(p.RemovedEffects) != 0 {
		t.Errorf("era today removed effects %v", p.RemovedEffects)
	}
}

func TestPlanHalloweenSpells(t *testing.T) {
	g := newTestGame(t)
	g.systemFiles["halloween_player_death"] = []string{"particles/halloween.pcf"}
	g.systemFiles["halloween_burningplayer_flyingbits"] = []string{"particles/burningplayer.pcf", "particles/burningplayer_dx80.pcf"}
	g.systemFiles["halloween_boss_foot_impact"] = []string{"particles/scary_ghost.pcf"}
	// A spell system some kept effect also uses stays.
	g.keptSys["halloween_boss_foot_impact"] = true

	opts := off()
	p, d := mustPlan(t, g, opts)
	if p.Systems != 0 || len(d.spells) != 0 || len(d.particles) != 0 || len(p.RemovedSpells) != 0 {
		t.Errorf("spells off: systems %d, spells %v, particles %v", p.Systems, d.spells, d.particles)
	}

	opts.HalloweenSpells = ModeAll
	p, d = mustPlan(t, g, opts)
	want := map[string][]string{
		"particles/halloween.pcf":          {"halloween_player_death"},
		"particles/burningplayer.pcf":      {"halloween_burningplayer_flyingbits"},
		"particles/burningplayer_dx80.pcf": {"halloween_burningplayer_flyingbits"},
	}
	// Footprints count as removed although their system stays for a kept effect; only hollowed spells are
	// named in the preloader's contents.
	if !maps.EqualFunc(d.particles, want, slices.Equal) || p.Systems != 2 || !slices.Equal(d.spells, []string{"Exorcism", "Spectral flame embers"}) ||
		len(p.RemovedEffects) != 0 || len(p.RemovedSpells) != 3 {
		t.Errorf("spells on: particles %v, systems %d, spells %v, removed %v, effects %v", d.particles, p.Systems, d.spells, p.RemovedSpells, p.RemovedEffects)
	}

	// Overrides: keep one spell with the category on, remove one with it off; keeping wins over removing.
	opts.KeepSpells = []int{1009, 7}
	p, d = mustPlan(t, g, opts)
	if p.RemovedSpells[1009] || !p.RemovedSpells[1008] || d.particles["particles/halloween.pcf"] != nil ||
		!slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.Contains(w, "7 not spells") }) {
		t.Errorf("keep exorcism: removed %v, particles %v, warnings %v", p.RemovedSpells, d.particles, p.Warnings)
	}
	opts = off()
	opts.RemoveSpells = []int{1009, 1008}
	opts.KeepSpells = []int{1008}
	p, d = mustPlan(t, g, opts)
	want = map[string][]string{"particles/halloween.pcf": {"halloween_player_death"}}
	if !maps.EqualFunc(d.particles, want, slices.Equal) || !maps.Equal(p.RemovedSpells, map[int]bool{1009: true}) {
		t.Errorf("remove exorcism: particles %v, removed %v", d.particles, p.RemovedSpells)
	}
}

// withWeapons gives the test game two weapons: item 11 draws a.vmt and b.vmt, item 15 draws c.vmt.
func withWeapons(g *Game) {
	rocketPaint := &weaponGroup{def: 11, defs: []int{11}, materials: []string{"materials/models/weapons/a.vmt", "materials/models/weapons/b.vmt"}}
	rocketSheen := &weaponGroup{def: 11, defs: []int{11}, materials: []string{"materials/models/weapons/b.vmt"}}
	batSheen := &weaponGroup{def: 15, defs: []int{15}, materials: []string{"materials/models/weapons/c.vmt"}}
	g.paintWeapons = []*weaponGroup{rocketPaint}
	g.sheenWeapons = []*weaponGroup{rocketSheen, batSheen}
	g.paintWeaponOf = map[int]*weaponGroup{11: rocketPaint}
	g.sheenWeaponOf = map[int]*weaponGroup{11: rocketSheen, 15: batSheen}
	g.paintWeapon = map[string]*weaponGroup{"materials/models/weapons/a.vmt": rocketPaint, "materials/models/weapons/b.vmt": rocketPaint}
	g.sheenWeapon = map[string]*weaponGroup{"materials/models/weapons/b.vmt": rocketSheen, "materials/models/weapons/c.vmt": batSheen}
}

func TestPlanWeaponOverrides(t *testing.T) {
	g := newTestGame(t)
	withWeapons(g)

	// Sheens on, but kept on the rocket launcher; war paints off, but removed on it.
	opts := off()
	opts.KillstreakSheens = true
	opts.KeepSheens = []int{11}
	opts.RemoveWarpaints = []int{11, 424242}
	p, d := mustPlan(t, g, opts)
	want := map[string]materialEdit{
		"materials/models/weapons/a.vmt": {warpaint: true},
		"materials/models/weapons/b.vmt": {warpaint: true},
		"materials/models/weapons/c.vmt": {sheen: true},
	}
	if !maps.Equal(d.materials, want) || p.Materials != 3 {
		t.Errorf("materials %v", d.materials)
	}
	if !maps.Equal(p.RemovedWarpaints, map[int]bool{11: true}) || !maps.Equal(p.RemovedSheens, map[int]bool{11: false, 15: true}) {
		t.Errorf("removed war paints %v, sheens %v", p.RemovedWarpaints, p.RemovedSheens)
	}
	if !slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.Contains(w, "424242 not weapons with war paints") }) {
		t.Errorf("warnings %v", p.Warnings)
	}

	// Keeping wins when a weapon is in both lists.
	opts = off()
	opts.KeepWarpaints, opts.RemoveWarpaints = []int{11}, []int{11}
	if p, _ := mustPlan(t, g, opts); p.Materials != 0 || p.RemovedWarpaints[11] {
		t.Errorf("keep and remove: materials %d, removed %v", p.Materials, p.RemovedWarpaints)
	}
}

// TestPlanNewer checks the release dates the era mode uses for festivizers, botkiller parts, spells and
// war paints.
func TestPlanNewer(t *testing.T) {
	g := newTestGame(t)
	withWeapons(g)
	g.paintWeaponOf[11].paintSince = warPaintsReleased
	opts := off()
	opts.Festivizers, opts.Botkillers, opts.Warpaints, opts.HalloweenSpells = ModeEra, ModeEra, ModeEra, ModeEra

	// The rocket launcher (2012) is older than the era, its festivizer, war paints and spells are newer.
	opts.Era = "2013-06-01"
	p, d := mustPlan(t, g, opts)
	var paths []string
	for _, m := range d.models {
		paths = append(paths, m.path)
	}
	if !slices.Equal(paths, []string{"models/weapons/festive_lights.mdl"}) || !p.RemovedItems[11] {
		t.Errorf("2013: replaced %v, removed %v", paths, p.RemovedItems)
	}
	if !p.RemovedWarpaints[11] || !p.RemovedSpells[1009] {
		t.Errorf("2013: war paints %v, spells %v", p.RemovedWarpaints, p.RemovedSpells)
	}

	// Spells and festivizers are older than this era, war paints still newer.
	opts.Era = "2015-01-01"
	p, d = mustPlan(t, g, opts)
	if len(d.models) != 0 || p.RemovedItems[11] || p.RemovedSpells[1009] || !p.RemovedWarpaints[11] {
		t.Errorf("2015: replaced %v, items %v, spells %v, war paints %v", d.models, p.RemovedItems, p.RemovedSpells, p.RemovedWarpaints)
	}

	opts.Era = ""
	if p, _ := mustPlan(t, g, opts); p.Materials != 0 || p.RemovedWarpaints[11] {
		t.Errorf("today: materials %d", p.Materials)
	}
}

func TestModes(t *testing.T) {
	var o Options
	if got := len(o.ModeFields()); got != 9 {
		t.Errorf("%d mode fields, want 9", got)
	}
	// Every Mode field of Options is listed, by its JSON name.
	typ := reflect.TypeFor[Options]()
	names := map[string]bool{}
	for _, f := range o.ModeFields() {
		names[f.Name] = true
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Type == reflect.TypeFor[Mode]() && !names[f.Tag.Get("json")] {
			t.Errorf("ModeFields misses %s", f.Name)
		}
	}
	n := o.Normalized()
	for _, f := range n.ModeFields() {
		if *f.Mode != ModeOff {
			t.Errorf("normalized %s = %q", f.Name, *f.Mode)
		}
	}
	if n.Output != OutputCustom || o.Cosmetics != "" {
		t.Errorf("normalized output %q, original changed to %q", n.Output, o.Cosmetics)
	}
	for _, m := range []Mode{ModeOff, ModeEra, ModeAll} {
		if !m.Valid() {
			t.Errorf("%q is not valid", m)
		}
	}
	for _, m := range []Mode{"", "true", "some"} {
		if m.Valid() {
			t.Errorf("%q is valid", m)
		}
	}
	// Modes are strings; the booleans of pre-release configs are not read.
	if err := json.Unmarshal([]byte(`{"festivizers": true}`), &o); err == nil {
		t.Error("a boolean is not a mode")
	}
}

func TestPlanWarpaintsAndFiles(t *testing.T) {
	g := newTestGame(t)
	opts := off()
	opts.Warpaints = ModeAll
	p, d := mustPlan(t, g, opts)
	if p.Materials != 2 || len(d.materials) != 2 || p.Files != 3 {
		t.Errorf("warpaints: materials %d, files %d", p.Materials, p.Files)
	}

	// A material with both proxies is written once, with both changes.
	opts.KillstreakSheens = true
	p, d = mustPlan(t, g, opts)
	want := map[string]materialEdit{
		"materials/models/weapons/a.vmt": {warpaint: true},
		"materials/models/weapons/b.vmt": {warpaint: true, sheen: true},
		"materials/models/weapons/c.vmt": {sheen: true},
	}
	if p.Materials != 3 || !maps.Equal(d.materials, want) || p.Files != 4 {
		t.Errorf("warpaints and sheens: materials %d %v, files %d", p.Materials, d.materials, p.Files)
	}

	opts = DefaultOptions()
	p, d = mustPlan(t, g, opts)
	files := 1 // manifest
	for _, m := range d.models {
		files += 3
		if m.phy {
			files++
		}
	}
	if p.Files != files {
		t.Errorf("files = %d, want %d", p.Files, files)
	}
	// The addon's mod.json takes the place of the manifest.
	opts.Output = OutputPreloader
	if p, _ := mustPlan(t, g, opts); p.Files != files {
		t.Errorf("preloader files = %d, want %d", p.Files, files)
	}
	// The particle mod: particles/ and actual_particles/ files and its own mod.json.
	opts = off()
	opts.Output = OutputPreloader
	opts.CosmeticEffects = ModeAll
	p, d = mustPlan(t, g, opts)
	wantFiles := 1
	for f, s := range d.particles {
		wantFiles += 1 + len(actualNames(f, s))
	}
	if p.Files != wantFiles || len(d.particles) == 0 {
		t.Errorf("preloader particle files = %d, want %d", p.Files, wantFiles)
	}
}

func TestActualNames(t *testing.T) {
	for _, c := range []struct {
		file    string
		systems []string
		want    []string
	}{
		{"particles/a.pcf", []string{"x"}, []string{"a.pcf"}},
		{"particles/item_fx.pcf", []string{"unusual_x", "superare_balloon"}, []string{unusualsHalf}},
		{"particles/item_fx.pcf", []string{"eyeboss"}, []string{gameplayHalf}},
		{"particles/item_fx.pcf", []string{"superrare_x", "eyeboss"}, []string{unusualsHalf, gameplayHalf}},
	} {
		if got := actualNames(c.file, c.systems); !slices.Equal(got, c.want) {
			t.Errorf("actualNames(%s, %v) = %v, want %v", c.file, c.systems, got, c.want)
		}
	}
}

func TestPlanRejectsBadOptions(t *testing.T) {
	g := newTestGame(t)
	for _, mutate := range []func(*Options){
		func(o *Options) { o.Era = "2010-13-01" },
		func(o *Options) { o.Cosmetics = "some" },
		func(o *Options) { o.TauntEffects = "x" },
		func(o *Options) { o.Output = "zip" },
		func(o *Options) { o.Festivizers = "true" },
		func(o *Options) { o.HalloweenSpells = "some" },
	} {
		opts := DefaultOptions()
		mutate(&opts)
		if _, err := g.Plan(opts); err == nil {
			t.Errorf("Plan accepted %+v", opts)
		}
	}
}

func TestItemsAndEffects(t *testing.T) {
	g := newTestGame(t)
	var defs []int
	for _, it := range g.Items() {
		defs = append(defs, it.DefIndex)
	}
	if want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 14}; !slices.Equal(defs, want) {
		t.Errorf("items %v, want %v", defs, want)
	}
	effects := g.Effects()
	if len(effects) != 9 || effects[0].Name != "Old Effect" || effects[1].Name != "new_effect" || effects[0].Released != "2010-06-10" {
		t.Errorf("effects = %+v", effects)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	opts, err := loadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Cosmetics != ModeAll || opts.PatchNames {
		t.Errorf("missing config gave %+v, want the defaults", opts)
	}
	opts.Era = "2010-09-30"
	opts.KeepItems = []int{5, 6}
	if err := saveConfigFile(path, opts); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Era != opts.Era || !slices.Equal(got.KeepItems, opts.KeepItems) || got.Cosmetics != ModeAll {
		t.Errorf("round trip %+v", got)
	}
	// Fields missing from an older file keep their defaults.
	if err := os.WriteFile(path, []byte(`{"era": "2008-01-01"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = loadConfigFile(path)
	if err != nil || got.Era != "2008-01-01" || !got.RestoreHeadgear || got.Cosmetics != ModeAll {
		t.Errorf("partial config %+v, %v", got, err)
	}
	if err := os.WriteFile(path, []byte(`{`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfigFile(path); err == nil {
		t.Error("broken config accepted")
	}
}

func TestCheckOutPath(t *testing.T) {
	root := t.TempDir()
	tf := filepath.Join(root, "Team Fortress 2", "tf")
	g := &Game{tfDir: tf}
	ok := []struct {
		path string
		kind Output
	}{
		{filepath.Join(tf, "custom", "tfsweep.vpk"), OutputCustom},
		{filepath.Join(root, "elsewhere", "x.vpk"), OutputCustom},
		{filepath.Join(root, "preloader-mod"), OutputPreloader},
	}
	for _, c := range ok {
		if err := g.checkOutPath(c.path, c.kind); err != nil {
			t.Errorf("checkOutPath(%s): %v", c.path, err)
		}
	}
	bad := []struct {
		path string
		kind Output
	}{
		{filepath.Join(tf, "tfsweep.vpk"), OutputCustom},
		{filepath.Join(tf, "custom", "sub", "x.vpk"), OutputCustom},
		{filepath.Join(tf, "custom", "x.txt"), OutputCustom},
		{filepath.Join(tf, "custom", "mod"), OutputPreloader},
		{filepath.Join(root, "Team Fortress 2", "bin", "x.vpk"), OutputCustom},
		{"", OutputCustom},
	}
	for _, c := range bad {
		if err := g.checkOutPath(c.path, c.kind); err == nil {
			t.Errorf("checkOutPath(%q) accepted", c.path)
		}
	}
}

func mkfile(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPreloaderMods(t *testing.T) {
	root := t.TempDir()
	if _, err := preloaderMods(root); err == nil {
		t.Error("an empty folder counts as a preloader")
	}
	mods := filepath.Join(root, "casual-preloader", "userdata", "data", "mods")
	if err := os.MkdirAll(filepath.Join(mods, "particles"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, filepath.Join(root, "casual-preloader"), filepath.Join(root, "casual-preloader", "userdata"),
		filepath.Dir(mods), mods} {
		if got, err := preloaderMods(dir); err != nil || got != mods {
			t.Errorf("preloaderMods(%s) = %s, %v", dir, got, err)
		}
	}
}

func TestFindPortablePreloader(t *testing.T) {
	root := t.TempDir()
	install := func(rel string, used time.Time) string {
		dir := filepath.Join(root, rel)
		data := filepath.Join(dir, "userdata", "data")
		if err := os.MkdirAll(filepath.Join(data, "mods", "addons"), 0o755); err != nil {
			t.Fatal(err)
		}
		log := filepath.Join(data, "casual-pre-loader.log")
		if err := os.WriteFile(log, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(log, used, used); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	desktop := searchRoot{filepath.Join(root, "Desktop"), 3}
	if got := findPortablePreloader([]searchRoot{desktop}, time.Minute); got != "" {
		t.Errorf("found %q with no install", got)
	}

	now := time.Now()
	old := install(filepath.Join("Desktop", "Files", "preloader-old"), now.Add(-48*time.Hour))
	if got := findPortablePreloader([]searchRoot{desktop}, time.Minute); got != old {
		t.Errorf("one install: got %q, want %q", got, old)
	}
	// The most recently used install wins; unused folders do not count.
	recent := install(filepath.Join("Desktop", "TF2 Casual Preloader", "casual-preloader"), now)
	install(filepath.Join("Desktop", "node_modules", "casual-preloader"), now.Add(time.Hour))
	install(filepath.Join("Desktop", ".hidden", "casual-preloader"), now.Add(time.Hour))
	if got := findPortablePreloader([]searchRoot{desktop}, time.Minute); got != recent {
		t.Errorf("two installs: got %q, want %q", got, recent)
	}
	// Too deep for the root's depth.
	if got := findPortablePreloader([]searchRoot{{filepath.Join(root, "Desktop"), 1}}, time.Minute); got != "" {
		t.Errorf("depth 1 found %q", got)
	}
	// The found folder is one preloaderMods accepts.
	if mods, err := preloaderMods(recent); err != nil || mods != filepath.Join(recent, "userdata", "data", "mods") {
		t.Errorf("preloaderMods(%s) = %s, %v", recent, mods, err)
	}
}

func TestPreloaderFolderOwnership(t *testing.T) {
	mods := filepath.Join(t.TempDir(), "mods")
	inst := newPreloaderInstall(mods)
	mkfile(t, filepath.Join(inst.addon, "keep.txt"), "user file")
	if err := checkOwnedFolder(inst.addon); err == nil {
		t.Error("a folder without our mod.json counts as ours")
	}
	// The preloader's mod.json editor keeps only the fields it knows, which drops the manifest.
	mkfile(t, filepath.Join(inst.addon, modJSONName), `{"addon_name": "tfsweep", "type": "Model", "contents": []}`)
	if err := checkOwnedFolder(inst.addon); err == nil {
		t.Error("an edited mod.json without the manifest counts as ours")
	}

	mj := `{"addon_name": "tfsweep", "tfsweep": {"tool": "tfsweep", "game_patch": 7}}`
	files := []file{{"models/a.mdl", []byte("m")}, {modJSONName, []byte(mj)}}
	for range 2 {
		if _, err := replaceFolder(mods, inst.particles, files); err != nil {
			t.Fatal(err)
		}
		if err := checkOwnedFolder(inst.particles); err != nil {
			t.Fatal(err)
		}
	}
	if m := preloaderStatus(mods); m == nil || m.GamePatch != 7 {
		t.Errorf("status manifest %+v", m)
	}
	entries, _ := os.ReadDir(mods)
	if len(entries) != 2 {
		t.Errorf("leftovers in the mods folder: %v", entries)
	}
}

func TestOtherModsAndSetAside(t *testing.T) {
	t.Setenv("AppData", t.TempDir()) // os.UserConfigDir on Windows
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	g := newTestGame(t)
	g.tfDir = filepath.Join(t.TempDir(), "tf")
	custom := filepath.Join(g.tfDir, "custom")
	mkfile(t, filepath.Join(custom, "hud", "resource", "ui", "hudlayout.res"), "")
	mkfile(t, filepath.Join(custom, "nohats", "models", "scout_hat.mdl"), "")
	mkfile(t, filepath.Join(custom, "nohats", "models", "scout_hat.vvd"), "")
	mkfile(t, filepath.Join(custom, "nohats", "readme.txt"), "")
	mkfile(t, filepath.Join(custom, "broken.vpk"), "not a vpk")
	mkfile(t, filepath.Join(custom, "broken.vpk.sound.cache"), "")
	mkfile(t, filepath.Join(custom, "readme.txt"), "")

	opts := off()
	opts.Cosmetics = ModeAll
	mods, err := g.OtherMods(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[0].Name != "nohats" || mods[0].Shared != 2 || mods[0].Example != "models/scout_hat.mdl" ||
		mods[1].Name != "broken.vpk" || mods[1].Error == "" {
		t.Fatalf("other mods = %+v", mods)
	}
	for _, bad := range []string{"", "..", "nohats/models", "missing"} {
		if _, err := g.SetAside(opts, bad); err == nil {
			t.Errorf("SetAside(%q) succeeded", bad)
		}
	}
	dest, err := g.SetAside(opts, "nohats")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "nohats", "readme.txt")); err != nil {
		t.Errorf("nohats not moved to %s: %v", dest, err)
	}
	if dest, err = g.SetAside(opts, "broken.vpk"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "broken.vpk.sound.cache")); err != nil {
		t.Errorf("the sound cache stayed behind: %v", err)
	}
	if mods, err := g.OtherMods(opts); err != nil || len(mods) != 0 {
		t.Errorf("after setting aside: %+v, %v", mods, err)
	}

	// The preloader: addons are compared by model and material, particle mods by actual_particles name.
	root := filepath.Join(t.TempDir(), "preloader")
	pmods := filepath.Join(root, "mods")
	mkfile(t, filepath.Join(pmods, "addons", "NoHats", "models", "scout_hat.mdl"), "")
	mkfile(t, filepath.Join(pmods, "addons", "NoHats", modJSONName), `{"addon_name": "No Hats Mod"}`)
	mkfile(t, filepath.Join(pmods, "addons", "Sounds", "sound", "x.wav"), "")
	mkfile(t, filepath.Join(pmods, "particles", "Effects", "actual_particles", "a.pcf"), "")
	mkfile(t, filepath.Join(pmods, "particles", "Other", "actual_particles", "z.pcf"), "")
	opts.Output, opts.PreloaderPath = OutputPreloader, root
	opts.CosmeticEffects = ModeAll
	mods, err = g.OtherMods(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[1].Name != "addons/NoHats" || mods[1].Title != "No Hats Mod" || mods[0].Name != "particles/Effects" {
		t.Fatalf("preloader mods = %+v", mods)
	}
	if _, err := g.SetAside(opts, "addons/NoHats"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(pmods, "addons", "NoHats")); !os.IsNotExist(err) {
		t.Errorf("addon still in place: %v", err)
	}
}

// TestReplaceOtherBuilds checks that a build removes this tool's builds at other places, and only those.
func TestReplaceOtherBuilds(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	g := newTestGame(t)
	g.tfDir = filepath.Join(t.TempDir(), "tf")
	custom := filepath.Join(g.tfDir, "custom")
	ours := []byte(`{"tool": "tfsweep"}`)
	oldVPK := filepath.Join(custom, "tfsweep-old.vpk")
	if _, err := writeCustom(oldVPK, nil, ours); err != nil {
		t.Fatal(err)
	}
	mkfile(t, oldVPK+".sound.cache", "")
	if _, err := writeCustom(filepath.Join(custom, "someone-else.vpk"), []file{{"models/x.mdl", []byte("x")}}, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "preloader")
	addon := filepath.Join(root, "mods", "addons", preloaderModName)
	mkfile(t, filepath.Join(addon, modJSONName), `{"addon_name": "tfsweep", "tfsweep": {"tool": "tfsweep"}}`)
	other := filepath.Join(root, "mods", "addons", "Other")
	mkfile(t, filepath.Join(other, modJSONName), `{"addon_name": "Other"}`)

	opts := off()
	opts.PreloaderPath = root
	st, err := g.Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{oldVPK, addon}; !slices.Equal(st.OtherBuilds, want) {
		t.Fatalf("other builds = %v, want %v", st.OtherBuilds, want)
	}

	opts.KeepOtherBuilds = true
	res, err := g.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Replaced) != 0 || !isDir(addon) {
		t.Errorf("kept: replaced %v", res.Replaced)
	}

	opts.KeepOtherBuilds = false
	if res, err = g.Build(opts); err != nil {
		t.Fatal(err)
	}
	if want := []string{oldVPK, addon}; !slices.Equal(res.Replaced, want) {
		t.Errorf("replaced = %v, want %v", res.Replaced, want)
	}
	for _, gone := range []string{oldVPK, oldVPK + ".sound.cache", addon} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s still there: %v", gone, err)
		}
	}
	for _, kept := range []string{res.OutPath, filepath.Join(custom, "someone-else.vpk"), other} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s removed: %v", kept, err)
		}
	}
	if st, err = g.Status(opts); err != nil || len(st.OtherBuilds) != 0 {
		t.Errorf("after the build: other builds %v, %v", st.OtherBuilds, err)
	}
}

func TestEditMaterial(t *testing.T) {
	in := []byte("\"VertexLitGeneric\"\n{\n\t\"$basetexture\" \"models/w/a\"\n\t\"$sheenPassEnabled\" \"1\"\n\t\"Proxies\"\n\t{\n" +
		"\t\t\"AnimatedWeaponSheen\"\n\t\t{\n\t\t\t\"animatedtexturevar\" \"$sheenmapmask\"\n\t\t}\n" +
		"\t\t\"WeaponSkin\"\n\t\t{\n\t\t}\n\t}\n}\n")
	detail := "\"VertexLitGeneric\"\n{\n\t\"$detail\" \"models/w/a\"\n\t\"$detailscale\" \"1\"\n\t\"$detailblendmode\" \"3\"\n" +
		"\t\"$detailblendfactor\" \"1\"\n\t\"$basetexture\" \"models/w/a\"\n"
	both := detail + "\t\"$sheenPassEnabled\" \"0\"\n\t\"Proxies\"\n\t{\n\t\t\"WeaponSkin\"\n\t\t{\n\t\t}\n\t}\n}\n"
	out, err := editMaterial(in, materialEdit{warpaint: true, sheen: true})
	if err != nil || string(out) != both {
		t.Errorf("both: %q, %v", out, err)
	}
	out, err = editMaterial(in, materialEdit{warpaint: true})
	if err != nil || !strings.HasPrefix(string(out), detail) || !strings.Contains(string(out), "AnimatedWeaponSheen") ||
		!strings.Contains(string(out), "\"WeaponSkin\"") || !strings.Contains(string(out), "\"$sheenPassEnabled\" \"1\"") {
		t.Errorf("war paint only: %q, %v", out, err)
	}
	if _, err := editMaterial([]byte("\"VertexLitGeneric\" { }"), materialEdit{sheen: true}); err == nil {
		t.Error("sheen edit of a material without the proxy succeeded")
	}
	if _, err := editMaterial([]byte("\"VertexLitGeneric\" { }"), materialEdit{warpaint: true}); err == nil {
		t.Error("war paint edit of a material without $basetexture succeeded")
	}
}
