package build

import (
	"slices"
	"strings"
	"testing"
)

func TestGameWeapons(t *testing.T) {
	g := loadTestGame(t)
	paints := g.PaintWeapons()
	sheens := g.SheenWeapons()

	paintMats := 0
	for _, w := range g.paintWeapons {
		paintMats += len(w.materials)
	}
	t.Logf("%d war paint weapons (%d of %d materials), %d sheen weapons (%d of %d materials)",
		len(paints), paintMats, len(g.warpaints), len(sheens), len(g.sheenWeapon), len(g.sheens))

	// Almost every war paint material belongs to one of the war-paintable weapons.
	if len(paints) < 40 || paintMats < len(g.warpaints)-10 || len(sheens) < 150 {
		t.Errorf("%d paint weapons (%d/%d mats), %d sheen weapons", len(paints), paintMats, len(g.warpaints), len(sheens))
	}

	// Non-weapon menu items (cases and War Paint tools) and unpaintable weapons (like Ambassador)
	// must never appear in the war paint list.
	for _, w := range paints {
		if w.DefIndex == 61 || w.DefIndex == 5806 || w.DefIndex == 9536 || len(w.Also) > 0 || w.Released == "" {
			t.Errorf("unexpected war paint weapon: %+v", w)
		}
	}
	for _, w := range sheens {
		if w.DefIndex == 5806 || w.DefIndex == 9536 || slices.Contains(w.Also, "Deflector") {
			t.Errorf("unexpected sheen weapon: %+v", w)
		}
	}

	i := slices.IndexFunc(paints, func(w WeaponInfo) bool { return w.DefIndex == 18 })
	if i < 0 || paints[i].Name != "Rocket Launcher" || paints[i].Icon == "" || paints[i].Released != gunMettleReleased {
		t.Fatalf("rocket launcher paint: %+v", paints)
	}
	// Flame Thrower's sheen shares materials with Backburner and Rainblower, while its war paints do not.
	flamePaint := slices.IndexFunc(paints, func(w WeaponInfo) bool { return w.DefIndex == 21 })
	if flamePaint < 0 || len(paints[flamePaint].Also) != 0 {
		t.Errorf("flame thrower paint: %+v", paints[flamePaint])
	}
	flameSheen := slices.IndexFunc(sheens, func(w WeaponInfo) bool { return w.DefIndex == 21 })
	if flameSheen < 0 || !slices.Contains(sheens[flameSheen].Also, "Backburner") || slices.Contains(sheens[flameSheen].Also, "Festive Flame Thrower") {
		t.Errorf("flame thrower sheen: %+v", sheens[flameSheen])
	}
	// Grenade Launcher's war paints must not pull in Frontier Justice.
	gl := slices.IndexFunc(paints, func(w WeaponInfo) bool { return w.DefIndex == 19 })
	if gl < 0 || len(paints[gl].Also) != 0 {
		t.Errorf("grenade launcher paint: %+v", paints[gl])
	}
	// Multi-class Shotgun collects classes from all its defs.
	sg := slices.IndexFunc(paints, func(w WeaponInfo) bool { return w.DefIndex == 9 })
	if sg < 0 || !slices.Contains(paints[sg].Classes, "soldier") || !slices.Contains(paints[sg].Classes, "engineer") {
		t.Errorf("shotgun classes: %+v", paints[sg])
	}

	rocket := g.paintWeaponOf[18]
	if g.paintWeaponOf[205] != rocket {
		t.Errorf("upgradeable rocket launcher 205 is not in rocket launcher paint group")
	}
	if g.sheenWeaponOf[658] != g.sheenWeaponOf[18] {
		t.Errorf("festive rocket launcher 658 is not in rocket launcher sheen group")
	}
	if g.paintWeapon["materials/models/paintkits/macaw/c_rocketlauncher.vmt"] != rocket {
		t.Errorf("the macaw paint kit's material is not the rocket launcher's: %v", rocket.materials)
	}

	// Removing war paints from the rocket launcher alone changes only its materials.
	opts := DefaultOptions()
	opts.Cosmetics = ModeOff
	opts.RemoveWarpaints = []int{205}
	p, d := mustPlan(t, g, opts)
	if p.Materials != len(rocket.materials) || !p.RemovedWarpaints[18] || len(p.Warnings) != 0 {
		t.Errorf("materials %d (want %d), removed %v, warnings %v", p.Materials, len(rocket.materials), p.RemovedWarpaints[18], p.Warnings)
	}
	for path := range d.materials {
		if g.paintWeapon[path] != rocket {
			t.Errorf("%s changed", path)
		}
	}

	// Unpaintable weapons (like Frontier Justice) must warn and touch nothing in war paint lists.
	opts = DefaultOptions()
	opts.Cosmetics = ModeOff
	opts.RemoveWarpaints = []int{141}
	p, d = mustPlan(t, g, opts)
	if p.Materials != 0 || !slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.Contains(w, "141 not weapons with war paints") }) {
		t.Errorf("frontier justice warpaints: materials %d, warnings %v", p.Materials, p.Warnings)
	}
}
