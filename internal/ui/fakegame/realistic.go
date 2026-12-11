package fakegame

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
	"tfsweep/internal/schema"
)

// Realistic builds a fake game for the dev server. With a TF directory it reads real item data from the
// installed game (read-only) while keeping the fake plan; without one it generates synthetic data.
func Realistic(tfDir string) (*Game, error) {
	data, err := eras.Embedded()
	if err != nil {
		return nil, err
	}
	var g *Game
	if tfDir == "" {
		g = synthetic(data)
	} else if g, err = fromSchema(tfDir, data); err != nil {
		return nil, err
	}
	g.TFDirPath = tfDir
	return g, nil
}

func fromSchema(tfDir string, data *eras.Data) (*Game, error) {
	itemsGame, err := os.ReadFile(filepath.Join(tfDir, "scripts", "items", "items_game.txt"))
	if err != nil {
		return nil, fmt.Errorf("fakegame: %w", err)
	}
	sch, err := schema.Load(itemsGame)
	if err != nil {
		return nil, err
	}
	locData, err := os.ReadFile(filepath.Join(tfDir, "resource", "tf_english.txt"))
	if err != nil {
		return nil, fmt.Errorf("fakegame: %w", err)
	}
	loc, err := schema.LoadLocalization(locData)
	if err != nil {
		return nil, err
	}

	g := New(11278981, data.Updates, nil, nil)
	byPath := map[string][]int{}
	defs := make([]int, 0, len(sch.Items))
	for def := range sch.Items {
		defs = append(defs, def)
	}
	slices.Sort(defs)
	for _, def := range defs {
		it := sch.Items[def]
		festive := len(it.Festive) > 0
		botkiller := slices.ContainsFunc(it.Extra, func(p string) bool { return strings.Contains(p, "botkiller") })
		switch {
		case it.Slot == "head" || it.Slot == "misc":
			for _, m := range it.Models {
				if !slices.Contains(byPath[m.Path], def) {
					byPath[m.Path] = append(byPath[m.Path], def)
				}
			}
		case it.Slot == "action", festive, botkiller:
		default:
			continue
		}
		name := schema.Localize(loc, it.NameToken)
		if name == "" {
			name = it.Name
		}
		g.ItemList = append(g.ItemList, build.ItemInfo{
			DefIndex: def, Name: name, Released: data.Released[def], Slot: it.Slot,
			Classes: slices.Clone(it.Classes), Icon: it.Icon,
		})
		g.Festive[def] = festive
		g.Botkiller[def] = botkiller
	}
	for _, list := range [][]build.WeaponInfo{g.PaintWeaponList, g.SheenWeaponList} {
		for i, w := range list {
			if it := sch.Items[w.DefIndex]; it != nil {
				list[i].Icon = it.Icon
			}
		}
	}
	for path, users := range byPath {
		if len(users) > 1 {
			g.SharedPaths[path] = users
		}
	}
	for _, e := range sch.Effects {
		if e.Group == "other_particles" {
			continue
		}
		g.EffectList = append(g.EffectList, build.EffectInfo{ID: e.ID, Name: e.DisplayName(loc), Group: e.Group, Released: data.EffectReleased[e.ID]})
	}
	return g, nil
}

// synthetic generates about 11,000 items with real release dates and invented names.
func synthetic(data *eras.Data) *Game {
	adjectives := []string{"Brimmed", "Spiky", "Festive", "Gentle", "Rugged", "Dapper", "Hellish", "Arctic",
		"Tropical", "Infernal", "Stout", "Scrap", "Lucky", "Gilded", "Patriot", "Bushwacka", "Frontier", "Cosmic"}
	nouns := []string{"Bowler", "Helm", "Visor", "Mask", "Scarf", "Vest", "Boots", "Goggles", "Cap", "Bandana",
		"Satchel", "Pocket Pal", "Beanie", "Wig", "Medal", "Spurs", "Gloves", "Coat"}
	classes := []string{"scout", "soldier", "pyro", "demoman", "heavy", "engineer", "medic", "sniper", "spy"}

	defs := make([]int, 0, len(data.Released))
	for def := range data.Released {
		defs = append(defs, def)
	}
	slices.Sort(defs)
	g := New(11278981, data.Updates, nil, nil)
	for i, def := range defs {
		slot := "misc"
		switch {
		case i%7 == 0:
			slot = "head"
		case i%97 == 0:
			slot = "action"
		}
		var cls []string
		if i%5 != 0 {
			cls = []string{classes[i%len(classes)]}
		}
		g.ItemList = append(g.ItemList, build.ItemInfo{
			DefIndex: def,
			Name:     fmt.Sprintf("The %s %s", adjectives[i%len(adjectives)], nouns[(i/len(adjectives))%len(nouns)]),
			Released: data.Released[def],
			Slot:     slot,
			Classes:  cls,
		})
		if i%41 == 0 && i+1 < len(defs) {
			g.SharedPaths[fmt.Sprintf("models/player/items/all_class/shared_%d.mdl", def)] = []int{def, defs[i+1]}
		}
	}
	groups := []struct {
		group string
		n     int
	}{{"cosmetic_unusual_effects", 406}, {"taunt_unusual_effects", 240}, {"weapon_unusual_effects", 4}, {"killstreak_eyeglows", 16}}
	id := 1
	for _, gr := range groups {
		for i := range gr.n {
			g.EffectList = append(g.EffectList, build.EffectInfo{ID: id, Name: fmt.Sprintf("%s %s", adjectives[i%len(adjectives)], nouns[i%len(nouns)]), Group: gr.group})
			id++
		}
	}
	return g
}
