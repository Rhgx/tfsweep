package build

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"tfsweep/internal/mdl"
	"tfsweep/internal/schema"
)

// A Voodoo-Cursed Soul switches its class to the zombie skin while Halloween or a full moon is on:
// player skins 4 to 7, or 22 to 25 for Spy (C_TFPlayer::AdjustSkinIndexForZombie). Those skins draw
// with zombie materials that have holes the soul's own model fills. When a soul is removed, each
// zombie material of its class becomes a patch material that includes the normal material drawn in
// the same place, so the class looks as it does without the soul.

// zombieSkinOffset is how far a class's zombie skins sit from its four normal ones.
func zombieSkinOffset(class string) int {
	if class == "spy" {
		return 22
	}
	return 4
}

// indexZombieSkins maps, for each class with a Voodoo-Cursed Soul, every zombie material of the class
// model to the normal material in its place. A class whose model cannot be read gets no map and keeps
// its soul (see modelRole); the reason goes to zombieErrs for the plan's warnings.
func (g *Game) indexZombieSkins() {
	g.zombieSkins = map[string]map[string]string{}
	g.zombieErrs = nil
	for _, def := range slices.Sorted(maps.Keys(g.schema.Items)) {
		it := g.schema.Items[def]
		if !it.SkinOverride {
			continue
		}
		for _, class := range it.Classes {
			if _, done := g.zombieSkins[class]; done {
				continue
			}
			m, err := g.zombieMaterials(class)
			if err != nil {
				g.zombieErrs = append(g.zombieErrs, err.Error())
			}
			g.zombieSkins[class] = m
		}
	}
}

func (g *Game) zombieMaterials(class string) (map[string]string, error) {
	path := "models/player/" + schema.ClassModelName(class) + ".mdl"
	data, err := g.readGameFile(path)
	if err != nil {
		return nil, err
	}
	h, err := mdl.ReadHeader(data)
	if err != nil {
		return nil, err
	}
	families, err := mdl.SkinFamilies(data)
	if err != nil {
		return nil, err
	}
	offset := zombieSkinOffset(class)
	if len(families) < offset+4 {
		return nil, fmt.Errorf("build: %s has %d skins, no zombie skins", path, len(families))
	}
	out := map[string]string{}
	// Red, blue, red invulnerable, blue invulnerable. A zombie material both teams share (the head, the
	// eyes) takes the red one, the same texture in the game's own files.
	for normal := range 4 {
		for ref, z := range families[normal+offset] {
			zombie := g.resolveMaterial(h.Materials[z], h.MaterialDirs)
			stock := g.resolveMaterial(h.Materials[families[normal][ref]], h.MaterialDirs)
			if zombie == "" || stock == "" || zombie == stock {
				continue
			}
			if _, taken := out[zombie]; !taken {
				out[zombie] = stock
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("build: %s has no zombie materials", path)
	}
	return out, nil
}

// soulRemovable reports whether removing a Voodoo-Cursed Soul can leave its classes looking normal.
func (g *Game) soulRemovable(it *schema.Item) bool {
	if len(it.Classes) == 0 {
		return false
	}
	for _, class := range it.Classes {
		if len(g.zombieSkins[class]) == 0 {
			return false
		}
	}
	return true
}

// planZombieSkins points the zombie skin of each class whose soul is removed at its normal materials.
func (g *Game) planZombieSkins(p *Plan, d *detail) {
	replaced := map[string]bool{}
	for _, m := range d.models {
		replaced[m.path] = true
	}
	for _, it := range g.items {
		// Only a soul with a model: 5616 is the Armory's entry for every class, with none.
		if !it.SkinOverride || !p.RemovedItems[it.DefIndex] || len(it.Models) == 0 {
			continue
		}
		// A soul model kept for another item still fills the holes.
		if slices.ContainsFunc(it.Models, func(u schema.ModelUse) bool { return !replaced[u.Path] }) {
			continue
		}
		for _, class := range it.Classes {
			for zombie, stock := range g.zombieSkins[class] {
				if _, ok := d.materials[zombie]; !ok {
					d.materials[zombie] = materialEdit{include: stock}
					p.SkinMaterials++
				}
			}
		}
	}
	if len(g.zombieErrs) > 0 && len(p.RemovedItems) > 0 {
		p.Warnings = append(p.Warnings, "some Voodoo-Cursed Souls are kept, their zombie skin could not be read: "+
			strings.Join(g.zombieErrs, "; "))
	}
}

// zombiePatch is the material written over a zombie material: the normal material, included whole, so
// another mod's change to it applies here too.
func zombiePatch(stock string) []byte {
	return fmt.Appendf(nil, "\"patch\"\r\n{\r\n\t\"include\" \"%s\"\r\n}\r\n", stock)
}
