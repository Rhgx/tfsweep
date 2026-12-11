package build

import (
	"fmt"
	"slices"
	"strings"

	"tfsweep/internal/mdl"
)

// Australium weapons are the stock weapon's model drawn with gold skins (style 1). A build rewrites
// those models' skin tables so the gold skins draw with the stock skin of the same team. Only the .mdl
// changes: its checksum stays, so the game's own .vvd and .dx90.vtx still go with it.

type australiumModel struct {
	path  string
	stock map[int]int // gold skin family -> the stock family of the same team
	dirs  []string    // the model's material folders ($cdmaterials), lowercase with forward slashes
}

func isGoldMaterial(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "gold") || strings.Contains(name, "australium")
}

// indexAustralium finds the weapon models with gold skins. Only models some item draws with a skin past
// the first two (red and blue) are read; gold skins are never those.
func (g *Game) indexAustralium() error {
	uses := map[string][]int{} // path -> skins items select on RED (even entries) and BLU (odd entries)
	for _, it := range g.schema.Items {
		switch it.Slot {
		case "head", "misc", "action", "taunt", "":
			continue
		}
		for _, m := range it.Models {
			if m.SkinRed > 1 || m.SkinBlue > 1 {
				uses[m.Path] = append(uses[m.Path], m.SkinRed, m.SkinBlue)
			}
		}
	}
	for _, path := range slices.Sorted(mapKeys(uses)) {
		if !g.hasFile(path) {
			continue
		}
		data, err := g.readGameFile(path)
		if err != nil {
			return err
		}
		h, err := mdl.ReadHeader(data)
		if err != nil {
			return fmt.Errorf("build: %s: %w", path, err)
		}
		families, err := mdl.SkinFamilies(data)
		if err != nil {
			return fmt.Errorf("build: %s: %w", path, err)
		}
		m := australiumModel{path: path, stock: map[int]int{}}
		// A gold skin draws a gold material where the first (stock RED) skin does not. Every row lists the
		// gold material, unused, among the skin references; only a changed reference counts.
		gold := func(f int) bool {
			for i, t := range families[f] {
				if t != families[0][i] && isGoldMaterial(h.Materials[t]) {
					return true
				}
			}
			return false
		}
		if len(families) < 2 || gold(1) {
			continue
		}
		for f := 2; f < len(families); f++ {
			if !gold(f) {
				continue
			}
			// Skins 0 and 1 are the stock RED and BLU ones. The team is the one items select the skin on; a
			// skin no item names goes by the usual pairing, RED on even skins and BLU on odd ones.
			team := f % 2
			if i := slices.Index(uses[path], f); i >= 0 {
				team = i % 2
			}
			m.stock[f] = team
		}
		if len(m.stock) == 0 {
			continue
		}
		for _, dir := range h.MaterialDirs {
			if dir = strings.Trim(strings.ToLower(strings.ReplaceAll(dir, `\`, "/")), "/"); dir != "" {
				m.dirs = append(m.dirs, dir)
			}
		}
		g.australium = append(g.australium, m)
	}
	return nil
}

// planAustralium makes Australium weapons look stock. A path already replaced by another model keeps
// that replacement.
func (g *Game) planAustralium(opts Options, p *Plan, d *detail) {
	if !opts.Australiums {
		return
	}
	for _, m := range g.australium {
		if slices.ContainsFunc(d.models, func(pm plannedModel) bool { return pm.path == m.path }) {
			continue
		}
		d.australium = append(d.australium, m)
		p.Australiums++
	}
}

func (g *Game) australiumFiles(d *detail) ([]file, error) {
	files := make([]file, 0, len(d.australium))
	for _, m := range d.australium {
		data, err := g.readGameFile(m.path)
		if err != nil {
			return nil, err
		}
		out, err := mdl.CopySkinFamilies(data, m.stock)
		if err != nil {
			return nil, fmt.Errorf("build: %s: %w", m.path, err)
		}
		files = append(files, file{m.path, out})
	}
	return files, nil
}
