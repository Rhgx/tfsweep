package build

import (
	"strings"
	"testing"

	"tfsweep/internal/kv"
)

func TestZombiePatch(t *testing.T) {
	root, err := kv.Parse(zombiePatch("materials/models/player/scout/scout_red.vmt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(root.Children) != 1 {
		t.Fatalf("%d top-level entries", len(root.Children))
	}
	patch := root.Children[0]
	if patch.Key != "patch" || patch.String("include") != "materials/models/player/scout/scout_red.vmt" {
		t.Fatalf("patch %q include %q", patch.Key, patch.String("include"))
	}
}

func TestGameZombieSkins(t *testing.T) {
	g := loadTestGame(t)
	for _, class := range allClasses {
		m := g.zombieSkins[class]
		if len(m) == 0 {
			t.Errorf("%s: no zombie skin materials (%v)", class, g.zombieErrs)
		}
		for zombie, stock := range m {
			if !strings.Contains(zombie, "zombie") || strings.Contains(stock, "zombie") || !g.hasFile(zombie) || !g.hasFile(stock) {
				t.Errorf("%s: %s -> %s", class, zombie, stock)
			}
		}
	}
	if got := g.zombieSkins["scout"]["materials/models/player/scout/scout_red_zombie_alphatest.vmt"]; got != "materials/models/player/scout/scout_red.vmt" {
		t.Errorf("scout red body -> %q", got)
	}
	if got := g.zombieSkins["scout"]["materials/models/player/scout/scout_red_invun_zombie.vmt"]; got != "materials/models/player/scout/scout_red_invun.vmt" {
		t.Errorf("scout red uber -> %q", got)
	}
	if got := g.zombieSkins["spy"]["materials/models/player/spy/spy_head_blue_zombie_alphatest.vmt"]; got != "materials/models/player/spy/spy_head_blue.vmt" {
		t.Errorf("spy blue head -> %q", got)
	}

	// The Voodoo-Cursed Scout Soul (5617) removed with every cosmetic, then kept by an exception.
	const scoutSoul = 5617
	scoutBody := "materials/models/player/scout/scout_blue_zombie_alphatest.vmt"
	p, d, err := g.plan(Options{Cosmetics: ModeAll})
	if err != nil {
		t.Fatal(err)
	}
	if !p.RemovedItems[scoutSoul] || d.materials[scoutBody].include != "materials/models/player/scout/scout_blue.vmt" {
		t.Errorf("removed soul: removed %v, %s -> %+v", p.RemovedItems[scoutSoul], scoutBody, d.materials[scoutBody])
	}
	if p.SkinMaterials == 0 || p.SkinMaterials > len(d.materials) {
		t.Errorf("skin materials %d of %d", p.SkinMaterials, len(d.materials))
	}
	p, d, err = g.plan(Options{Cosmetics: ModeAll, KeepItems: []int{scoutSoul}})
	if err != nil {
		t.Fatal(err)
	}
	if p.RemovedItems[scoutSoul] {
		t.Error("kept soul removed")
	}
	for name := range d.materials {
		if strings.HasPrefix(name, "materials/models/player/scout/") {
			t.Errorf("kept scout soul, but %s is written", name)
		}
	}
	if firstKey(d.materials, "materials/models/player/soldier/") == "" {
		t.Error("the other classes' souls are no longer removed")
	}
}

func firstKey(m map[string]materialEdit, prefix string) string {
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return k
		}
	}
	return ""
}
