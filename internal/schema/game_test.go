package schema

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tfsweep/internal/vpk"
)

func gameDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	return dir
}

func loadGameSchema(t *testing.T) *Schema {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(gameDir(t), "scripts", "items", "items_game.txt"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGameSchema(t *testing.T) {
	s := loadGameSchema(t)

	groups := map[string]int{}
	for _, e := range s.Effects {
		groups[e.Group]++
		if e.System == "" {
			t.Errorf("effect %d has no system", e.ID)
		}
	}
	for _, g := range []string{"cosmetic_unusual_effects", "taunt_unusual_effects", "weapon_unusual_effects", "killstreak_eyeglows", "other_particles"} {
		if groups[g] == 0 {
			t.Errorf("no effects in group %s", g)
		}
	}
	t.Logf("effects: %v", groups)

	paths := map[string]bool{}
	combos := map[string]bool{}
	for _, it := range s.CosmeticItems() {
		for _, m := range it.Models {
			paths[m.Path] = true
			if len(m.Bodygroups) == 0 {
				continue
			}
			classes := it.Classes
			if m.Class != "" {
				classes = []string{m.Class}
			}
			for _, c := range classes {
				combos[c+":"+strings.Join(m.Bodygroups, ",")] = true
			}
		}
	}
	festive, attached := map[string]bool{}, map[string]bool{}
	for _, it := range s.Items {
		for _, p := range it.Festive {
			festive[p] = true
		}
		for _, p := range it.Attached {
			attached[p] = true
		}
	}
	// The Voodoo-Cursed Souls (5617 to 5625, one per class) get player_skin_override from the zombie prefab.
	var overrides []int
	for def, it := range s.Items {
		if it.SkinOverride {
			overrides = append(overrides, def)
		}
	}
	slices.Sort(overrides)
	for def := 5617; def <= 5625; def++ {
		if !slices.Contains(overrides, def) {
			t.Errorf("item %d has no skin override", def)
		}
	}
	t.Logf("skin override items: %v", overrides)

	t.Logf("items %d, cosmetics %d, cosmetic paths %d, class+bodygroup combos %d, festive %d, attached %d",
		len(s.Items), len(s.CosmeticItems()), len(paths), len(combos), len(festive), len(attached))
	if len(paths) < 9000 || len(combos) < 100 {
		t.Errorf("suspiciously few cosmetic paths (%d) or bodygroup combos (%d)", len(paths), len(combos))
	}

	archive, err := vpk.Open(filepath.Join(gameDir(t), "tf2_misc_dir.vpk"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	missing := 0
	for p := range paths {
		if !archive.Has(p) {
			missing++
			t.Logf("cosmetic path not in tf2_misc_dir.vpk: %s", p)
		}
	}
	if missing > 0 {
		t.Errorf("%d cosmetic paths are not in the game files", missing)
	}
}

func TestGameLocalization(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(gameDir(t), "resource", "tf_english.txt"))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := LoadLocalization(data)
	if err != nil {
		t.Fatal(err)
	}
	s := loadGameSchema(t)
	if it := s.Items[378]; it == nil || Localize(loc, it.NameToken) == "" {
		t.Errorf("item 378 has no localized name")
	}
	unnamed := 0
	for _, e := range s.Effects {
		if Localize(loc, e.Name) == "" {
			unnamed++
		}
	}
	t.Logf("tokens %d, effects without a localized name %d of %d", len(loc), unnamed, len(s.Effects))
	if unnamed > len(s.Effects)/10 {
		t.Errorf("%d effects have no localized name", unnamed)
	}
}
