package build

import (
	"maps"
	"slices"
	"testing"

	"tfsweep/internal/mdl"
)

func TestGameAustralium(t *testing.T) {
	g := loadTestGame(t)
	var paths []string
	byPath := map[string]australiumModel{}
	for _, m := range g.australium {
		paths = append(paths, m.path)
		byPath[m.path] = m
	}
	t.Logf("%d Australium models: %v", len(paths), paths)
	if len(paths) < 18 {
		t.Errorf("only %d Australium models", len(paths))
	}
	for path, want := range map[string]map[int]int{
		"models/weapons/c_models/c_scattergun.mdl":                      {8: 0, 9: 1},
		"models/weapons/c_models/c_frying_pan/c_frying_pan.mdl":         nil,
		"models/weapons/c_models/c_rocketlauncher/c_rocketlauncher.mdl": nil,
	} {
		m, ok := byPath[path]
		if !ok {
			t.Errorf("%s is not an Australium model", path)
			continue
		}
		if want != nil && !maps.Equal(m.stock, want) {
			t.Errorf("%s: gold skins %v, want %v", path, m.stock, want)
		}
	}

	opts := DefaultOptions()
	p, _, err := g.plan(opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Australiums = true
	ap, ad, err := g.plan(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.Australiums != 0 || ap.Australiums != len(g.australium) || ap.Files != p.Files+len(g.australium) {
		t.Errorf("Australiums: %d models and %d files, off: %d models and %d files", ap.Australiums, ap.Files, p.Australiums, p.Files)
	}

	files, err := g.australiumFiles(ad)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		orig, err := g.readGameFile(f.path)
		if err != nil {
			t.Fatal(err)
		}
		oh, err := mdl.ReadHeader(orig)
		if err != nil {
			t.Fatal(err)
		}
		nh, err := mdl.ReadHeader(f.data)
		if err != nil {
			t.Fatal(err)
		}
		if nh.Checksum != oh.Checksum || len(f.data) != len(orig) {
			t.Errorf("%s: checksum %d -> %d, size %d -> %d", f.path, oh.Checksum, nh.Checksum, len(orig), len(f.data))
		}
		families, err := mdl.SkinFamilies(f.data)
		if err != nil {
			t.Fatal(err)
		}
		for gold, stock := range byPath[f.path].stock {
			if !slices.Equal(families[gold], families[stock]) {
				t.Errorf("%s: skin %d draws %v, skin %d draws %v", f.path, gold, families[gold], stock, families[stock])
			}
		}
	}
}
