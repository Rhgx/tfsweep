package schema

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func mustLoad(t *testing.T, text string) *Schema {
	t.Helper()
	s, err := Load([]byte(text))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return s
}

func TestPrefabMergeOrder(t *testing.T) {
	// The first listed prefab overrides later ones, and the item overrides both.
	s := mustLoad(t, `"items_game" {
	"prefabs" {
		"first"  { "item_slot" "head" "name" "from first"  "visuals" { "player_bodygroups" { "hat" "1" } } }
		"Second" { "item_slot" "misc" "name" "from second" "item_name" "#second" "visuals" { "player_bodygroups" { "headphones" "1" } } }
	}
	"items" {
		"default" { "name" "ignored" }
		"1" { "prefab" "first SECOND" "name" "own name" }
		"2" { "prefab" "second first" }
		"3" { "prefab" "missing first" "visuals" { "player_bodygroups" { "hat" "0" } } }
	}
}`)
	if len(s.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(s.Items))
	}
	one := s.Items[1]
	if one.Name != "own name" || one.Slot != "head" || one.NameToken != "#second" {
		t.Errorf("item 1 = %q %q %q, want own name, head, #second", one.Name, one.Slot, one.NameToken)
	}
	if two := s.Items[2]; two.Slot != "misc" || two.Name != "from second" {
		t.Errorf("item 2 = %q %q, want misc, from second", two.Slot, two.Name)
	}
	if three := s.Items[3]; three.Slot != "head" {
		t.Errorf("item 3 slot = %q, want head (unknown prefab skipped)", three.Slot)
	}
}

func TestNestedPrefabsAndBlockMerge(t *testing.T) {
	s := mustLoad(t, `"items_game" {
	"prefabs" {
		"base"  { "item_slot" "misc" "model_player" "models/base.mdl" "used_by_classes" { "scout" "1" } "visuals" { "player_bodygroups" { "hat" "1" "dogtags" "1" } } }
		"outer" { "prefab" "base" "model_player" "models/outer.mdl" "used_by_classes" { "Demoman" "1" } }
	}
	"items" {
		"7" { "prefab" "outer" "visuals" { "player_bodygroups" { "dogtags" "0" "Headphones" "1" } } }
	}
}`)
	it := s.Items[7]
	if want := []string{"scout", "demoman"}; !slices.Equal(it.Classes, want) {
		t.Errorf("classes = %v, want %v", it.Classes, want)
	}
	if len(it.Models) != 1 {
		t.Fatalf("models = %+v, want one shared model", it.Models)
	}
	m := it.Models[0]
	if m.Path != "models/outer.mdl" || m.Class != "" || m.Style != -1 || m.Team != "" {
		t.Errorf("model = %+v", m)
	}
	if want := []string{"hat", "headphones"}; !slices.Equal(m.Bodygroups, want) {
		t.Errorf("bodygroups = %v, want %v", m.Bodygroups, want)
	}
	if m.SkinRed != 0 || m.SkinBlue != 1 {
		t.Errorf("skins = %d/%d, want team defaults 0/1", m.SkinRed, m.SkinBlue)
	}
}

func TestPrefabCycle(t *testing.T) {
	_, err := Load([]byte(`"items_game" { "prefabs" { "a" { "prefab" "b" } "b" { "prefab" "a" } } "items" { "1" { "prefab" "a" } } }`))
	if err == nil {
		t.Fatal("prefab cycle was not reported")
	}
}

func TestBasenameExpansion(t *testing.T) {
	s := mustLoad(t, `"items_game" { "items" {
	"10" {
		"item_slot" "misc"
		"model_player" "models/unused_when_per_class.mdl"
		"model_player_per_class" { "basename" "Models\Player\Items\%s\Hat_%s" "pyro" "models/player/items/pyro/special.mdl" }
		"used_by_classes" { "demoman" "1" "pyro" "1" "heavy" "1" }
	}
	"11" { "item_slot" "misc" "model_player_per_class" { "scout" "models/a.mdl" } "model_player" "models/b.mdl" "used_by_classes" { "scout" "1" "sniper" "1" } }
} }`)
	got := map[string]string{}
	for _, m := range s.Items[10].Models {
		got[m.Class] = m.Path
	}
	want := map[string]string{
		"demoman": "models/player/items/demo/hat_demo.mdl",
		"heavy":   "models/player/items/heavy/hat_heavy.mdl",
		"pyro":    "models/player/items/pyro/special.mdl",
	}
	if len(got) != len(want) {
		t.Errorf("item 10 models = %v, want %v", got, want)
	}
	for class, path := range want {
		if got[class] != path {
			t.Errorf("item 10 %s = %q, want %q", class, got[class], path)
		}
	}

	// A class without a per-class entry falls back to model_player, which is shared by every class.
	got = map[string]string{}
	for _, m := range s.Items[11].Models {
		got[m.Class] = m.Path
	}
	if got["scout"] != "models/a.mdl" || got[""] != "models/b.mdl" || len(got) != 2 {
		t.Errorf("item 11 models = %v", got)
	}
}

func TestStylesAndTeams(t *testing.T) {
	s := mustLoad(t, `"items_game" { "items" { "20" {
	"item_slot" "head"
	"model_player" "models/base.mdl"
	"used_by_classes" { "soldier" "1" "spy" "1" }
	"visuals" {
		"player_bodygroups" { "hat" "1" }
		"styles" {
			"0" { "skin_red" "0" "skin_blu" "1" }
			"1" { "skin" "3" "model_player" "models/style1.mdl" "additional_hidden_bodygroups" { "Headphones" "1" } }
			"2" {
				"skin_red" "4" "skin_blu" "5"
				"model_player_per_class" { "soldier" "models/ignored_by_red.mdl" }
				"model_player_per_class_red" { "soldier" "models/soldier_red.mdl" }
				"model_player_per_class_blue" { "soldier" "models/soldier_blue.mdl" "spy" "models/spy_blue.mdl" }
			}
		}
	}
} } }`)
	it := s.Items[20]
	type key struct {
		class string
		style int
		team  string
	}
	got := map[key]ModelUse{}
	for _, m := range it.Models {
		k := key{m.Class, m.Style, m.Team}
		if _, dup := got[k]; dup {
			t.Errorf("duplicate use %+v", m)
		}
		got[k] = m
	}
	check := func(k key, path string, bodygroups []string, red, blue int) {
		t.Helper()
		m, ok := got[k]
		if !ok {
			t.Errorf("missing %+v", k)
			return
		}
		if m.Path != path || !slices.Equal(m.Bodygroups, bodygroups) || m.SkinRed != red || m.SkinBlue != blue {
			t.Errorf("%+v = %+v, want %s %v %d/%d", k, m, path, bodygroups, red, blue)
		}
	}
	hat := []string{"hat"}
	check(key{"", 0, ""}, "models/base.mdl", hat, 0, 1)
	check(key{"", 1, ""}, "models/style1.mdl", []string{"hat", "headphones"}, 3, 3)
	check(key{"soldier", 2, "red"}, "models/soldier_red.mdl", hat, 4, 5)
	check(key{"soldier", 2, "blue"}, "models/soldier_blue.mdl", hat, 4, 5)
	// Spy has only a BLU model in style 2; RED falls back to the item's model.
	check(key{"spy", 2, "red"}, "models/base.mdl", hat, 4, 5)
	check(key{"spy", 2, "blue"}, "models/spy_blue.mdl", hat, 4, 5)
	if len(got) != 6 {
		t.Errorf("got %d uses, want 6: %+v", len(got), it.Models)
	}
	for _, m := range it.Models {
		if m.Path == "models/ignored_by_red.mdl" {
			t.Errorf("model_player_per_class should be replaced by model_player_per_class_red")
		}
	}
}

func TestItemSkinsAndExtras(t *testing.T) {
	s := mustLoad(t, `"items_game" { "items" {
	"30" {
		"item_slot" "misc"
		"model_player" "models/a.mdl"
		"model_vision_filtered" "models/a_pyrovision.mdl"
		"extra_wearable" "models/x.mdl"
		"visuals" { "skin" "2" "attached_models" { "0" { "model" "models/att.mdl" } } "attached_models_festive" { "0" { "model" "models/fest.mdl" } } }
		"visuals_blu" { "skin" "6" "attached_models" { "0" { "model" "models/att.mdl" } "1" { "model" "models/att_blu.mdl" } } }
	}
	"31" { "item_slot" "misc" "model_player" "models/b.mdl" "default_skin" "9" "image_inventory" "Backpack\Player\Items\B" }
} }`)
	it := s.Items[30]
	if len(it.Models) != 2 || it.Models[0].SkinRed != 2 || it.Models[0].SkinBlue != 6 || it.Models[1].Path != "models/a_pyrovision.mdl" {
		t.Errorf("item 30 models = %+v", it.Models)
	}
	if !slices.Equal(it.Attached, []string{"models/att.mdl", "models/att_blu.mdl"}) || !slices.Equal(it.Festive, []string{"models/fest.mdl"}) {
		t.Errorf("attached = %v, festive = %v", it.Attached, it.Festive)
	}
	if !slices.Equal(it.Extra, []string{"models/x.mdl"}) {
		t.Errorf("extra = %v", it.Extra)
	}
	if m := s.Items[31].Models[0]; m.SkinRed != 9 || m.SkinBlue != 9 {
		t.Errorf("default_skin: %+v", m)
	}
	if got := s.Items[31].Icon; got != "backpack/player/items/b" {
		t.Errorf("icon = %q, want backpack/player/items/b", got)
	}
	if got := s.Items[30].Icon; got != "" {
		t.Errorf("icon without image_inventory = %q, want empty", got)
	}
}

func TestNormalizeModelPath(t *testing.T) {
	cases := map[string]string{
		"":                                 "",
		"models/player/items/a.mdl":        "models/player/items/a.mdl",
		`Models\Player\Items\Foo.MDL`:      "models/player/items/foo.mdl",
		"player/items/pyro/a":              "models/player/items/pyro/a.mdl",
		" /models//player/items/b.mdl ":    "models/player/items/b.mdl",
		"models/player/items/./c/../d.mdl": "models/player/items/d.mdl",
	}
	for in, want := range cases {
		if got := NormalizeModelPath(in); got != want {
			t.Errorf("NormalizeModelPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEffects(t *testing.T) {
	s := mustLoad(t, `"items_game" {
	"items" {
		"40" { "particle_suffix" "Pistol" }
		"41" { "prefab" "p" }
	}
	"prefabs" { "p" { "particle_suffix" "knife" } }
	"attribute_controlled_attached_particles" {
		"cosmetic_unusual_effects" {
			"13" { "system" "superrare_burning1" }
			"3041" { "system" "unusual_orbit_cards_teamcolor_red" }
			"3042" { "system" "Unusual_Orbit_Cards_TeamColor_Blue" }
			"0" { "system" "skipped" }
		}
		"weapon_unusual_effects" {
			"701" { "system" "weapon_unusual_hot" "use_suffix_name" "1" "draw_in_viewmodel" "1" }
		}
		"taunt_unusual_effects" { "3010" { "system" "utaunt_lightning_parent" "refire_time" "0.9" } }
		"killstreak_eyeglows" {
			"2002" { "system" "killstreak_t1_lvl1_teamcolor_blue" }
			"22002" { "system" "killstreak_t1_lvl2" }
		}
	}
}`)
	if len(s.Effects) != 7 {
		t.Fatalf("effects = %+v", s.Effects)
	}
	byID := map[int]Effect{}
	for _, e := range s.Effects {
		byID[e.ID] = e
	}
	if e := byID[13]; e.Group != "cosmetic_unusual_effects" || e.Name != "#Attrib_Particle13" || e.RefireTime != 0 || !slices.Equal(e.Systems(), []string{"superrare_burning1"}) {
		t.Errorf("13 = %+v %v", e, e.Systems())
	}
	if e := byID[3010]; e.Group != "taunt_unusual_effects" || e.RefireTime != 0.9 {
		t.Errorf("3010 = %+v", e)
	}
	if e := byID[22002]; e.Name != "#Attrib_KillStreakEffect2002" {
		t.Errorf("22002 = %+v", e)
	}
	loc := map[string]string{"attrib_particle13": "Burning Flames", "attrib_killstreakeffect2002": "Fire Horns"}
	for id, want := range map[int]string{13: "Burning Flames", 2002: "Fire Horns", 22002: "Fire Horns (10 kill streak)", 701: "weapon_unusual_hot"} {
		if got := byID[id].DisplayName(loc); got != want {
			t.Errorf("%d name = %q, want %q", id, got, want)
		}
	}
	if got := byID[3041].Systems(); !slices.Equal(got, []string{"unusual_orbit_cards_teamcolor_red", "Unusual_Orbit_Cards_TeamColor_Blue"}) {
		t.Errorf("3041 systems = %v", got)
	}
	if got := byID[3042].Systems(); !slices.Equal(got, []string{"Unusual_Orbit_Cards_TeamColor_Blue", "unusual_orbit_cards_teamcolor_red"}) {
		t.Errorf("3042 systems = %v", got)
	}
	// No red entry in the schema, so the game never swaps to one.
	if got := byID[2002].Systems(); !slices.Equal(got, []string{"killstreak_t1_lvl1_teamcolor_blue"}) {
		t.Errorf("2002 systems = %v", got)
	}
	want := []string{
		"weapon_unusual_hot", "weapon_unusual_hot_knife", "weapon_unusual_hot_pistol",
		"weapon_unusual_hot_vm", "weapon_unusual_hot_knife_vm", "weapon_unusual_hot_pistol_vm",
	}
	if got := byID[701].Systems(); !slices.Equal(got, want) {
		t.Errorf("701 systems = %v, want %v", got, want)
	}
}

func TestLoadLocalization(t *testing.T) {
	text := "\"lang\"\r\n{\r\n\"Language\" \"English\"\r\n\"Tokens\"\r\n{\r\n\"TF_TheTeamCaptain\"\t\"The Team Captain\"\r\n\"Attrib_Particle13\" \"Burning Flames\"\r\n\"tf_theteamcaptain\" \"duplicate\"\r\n\"Console\" \"x\" [$X360]\r\n}\r\n}\r\n"
	units := utf16.Encode([]rune(text))
	data := []byte{0xff, 0xfe}
	for _, u := range units {
		data = append(data, byte(u), byte(u>>8))
	}
	loc, err := LoadLocalization(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := Localize(loc, "#TF_TheTeamCaptain"); got != "The Team Captain" {
		t.Errorf("team captain = %q", got)
	}
	if got := loc["attrib_particle13"]; got != "Burning Flames" {
		t.Errorf("particle = %q", got)
	}
	if _, ok := loc["console"]; ok || len(loc) != 2 {
		t.Errorf("tokens = %v", loc)
	}
}

func TestCanWarpaintAndHidden(t *testing.T) {
	s := mustLoad(t, `"items_game" {
	"prefabs" {
		"paintkit_base" {}
		"paintkit_tool" { "prefab" "paintkit_base" "item_name" "#TF_PaintKitTool" }
		"paintkit_weapon" { "prefab" "paintkit_base" }
		"weapon_flame" { "item_slot" "primary" "item_name" "#TF_Flame" "used_by_classes" { "pyro" "1" } "craft_class" "weapon" }
		"weapon_ambi" { "item_slot" "secondary" "item_name" "#TF_Ambi" "used_by_classes" { "spy" "1" } "craft_class" "weapon" }
		"paintkit_weapon_ambi" { "prefab" "paintkit_weapon weapon_ambi" }
	}
	"items" {
		"21" { "name" "Stock Flame" "prefab" "weapon_flame" "baseitem" "1" }
		"208" { "name" "Upgradeable Flame" "prefab" "weapon_flame paintkit_base" }
		"40" { "name" "Backburner" "prefab" "weapon_flame" "item_name" "#TF_Backburner" }
		"61" { "name" "Ambassador" "prefab" "weapon_ambi" }
		"850" { "name" "Deflector" "prefab" "weapon_flame" "item_name" "#TF_Deflector" "baseitem" "0" "show_in_armory" "0" "craft_class" "" }
		"1178" { "name" "Dragon's Fury" "prefab" "paintkit_base" "item_slot" "primary" "item_name" "#TF_Fury" "used_by_classes" { "pyro" "1" } }
		"9536" { "name" "Paintkit" "prefab" "paintkit_tool" }
	}
}`)
	if !s.Items[21].CanWarpaint || !s.Items[208].CanWarpaint || !s.Items[1178].CanWarpaint {
		t.Errorf("want 21, 208 and 1178 paintable: 21=%v 208=%v 1178=%v", s.Items[21].CanWarpaint, s.Items[208].CanWarpaint, s.Items[1178].CanWarpaint)
	}
	// Unused paintkit_weapon_* prefabs (like Ambassador) must not make the weapon paintable.
	if s.Items[40].CanWarpaint || s.Items[61].CanWarpaint || s.Items[850].CanWarpaint || s.Items[9536].CanWarpaint {
		t.Errorf("non-paintable marked paintable: 40=%v 61=%v 850=%v 9536=%v", s.Items[40].CanWarpaint, s.Items[61].CanWarpaint, s.Items[850].CanWarpaint, s.Items[9536].CanWarpaint)
	}
	if !s.Items[850].Hidden || s.Items[21].Hidden || s.Items[40].Hidden {
		t.Errorf("hidden flags: 850=%v 21=%v 40=%v", s.Items[850].Hidden, s.Items[21].Hidden, s.Items[40].Hidden)
	}
}

func TestHelpers(t *testing.T) {
	if ClassModelName("demoman") != "demo" || ClassModelName("heavy") != "heavy" {
		t.Error("ClassModelName")
	}
	s := mustLoad(t, `"items_game" { "items" { "3" { "item_slot" "misc" } "1" { "item_slot" "HEAD" } "2" { "item_slot" "primary" } } }`)
	var got []int
	for _, it := range s.CosmeticItems() {
		got = append(got, it.DefIndex)
	}
	if !slices.Equal(got, []int{1, 3}) {
		t.Errorf("CosmeticItems = %v", got)
	}
}

func TestLoadErrors(t *testing.T) {
	for _, text := range []string{`"other" {}`, `"items_game" { }`, `"items_game" { "items" {`} {
		if _, err := Load([]byte(text)); err == nil || !strings.HasPrefix(err.Error(), "schema: ") {
			t.Errorf("Load(%q) error = %v", text, err)
		}
	}
}
