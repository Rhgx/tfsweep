package build

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"tfsweep/internal/mdl"
	"tfsweep/internal/schema"
	"tfsweep/internal/vmt"
)

// WeaponInfo is a weapon whose war paints or killstreak sheen can be kept or removed on its own. Items
// drawing the same materials of that kind form one weapon, because a material is either changed or not.
type WeaponInfo struct {
	DefIndex int      `json:"def_index"` // the weapon's first named item; Options lists may name any of its items
	Name     string   `json:"name"`
	Icon     string   `json:"icon"`               // image_inventory path, "" when none
	Classes  []string `json:"classes,omitempty"`  // classes that equip it
	Released string   `json:"released,omitempty"` // when war paints came to this weapon (YYYY-MM-DD), "" for sheens
	// Other weapons sharing its materials of this kind, so kept or removed with it. Variants named
	// after it (Festive, Botkiller) are left out.
	Also []string `json:"also"`
}

type weaponGroup struct {
	def  int // representative item
	defs []int
	// When war paints came to it, for the era rule: its first decorated item (Gun Mettle onward), else
	// the Jungle Inferno Update that brought war paints to the rest.
	paintSince string
	materials  []string
}

// indexWeapons groups war paint materials and sheen materials separately by the weapons that draw them.
// It needs schema, warpaints, sheens and the archives. Materials no item draws follow the categories alone.
func (g *Game) indexWeapons() error {
	target := map[string]bool{}
	for _, p := range g.warpaints {
		target[p] = true
	}
	for _, p := range g.sheens {
		target[p] = true
	}

	modelsOf := map[int][]string{}
	var paths []string
	seen := map[string]bool{}
	for def, it := range g.schema.Items {
		if !g.isWeaponItem(it) {
			continue
		}
		for _, u := range it.Models {
			modelsOf[def] = append(modelsOf[def], u.Path)
		}
		modelsOf[def] = append(modelsOf[def], it.Attached...)
		for _, p := range modelsOf[def] {
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}

	// Model path -> the target materials it draws.
	var mu sync.Mutex
	materialsOf := map[string][]string{}
	err := parallel(paths, func(p string) error {
		a := g.archiveFor(p)
		if a == nil {
			return nil // a model the game does not ship; the item cannot draw anything
		}
		data, err := a.ReadFile(p)
		if err != nil {
			return err
		}
		h, err := mdl.ReadHeader(data)
		if err != nil {
			return nil // not a weapon model this index can read; its materials follow the categories
		}
		var found []string
		for _, name := range h.Materials {
			if m := g.resolveMaterial(name, h.MaterialDirs); m != "" && target[m] && !slices.Contains(found, m) {
				found = append(found, m)
			}
		}
		if len(found) > 0 {
			mu.Lock()
			materialsOf[p] = found
			mu.Unlock()
		}
		return nil
	})
	if err != nil {
		return err
	}

	g.paintWeapons, g.paintWeaponOf, g.paintWeapon = g.groupWeapons(g.warpaints, func(it *schema.Item) bool {
		return it.CanWarpaint
	}, modelsOf, materialsOf)
	for _, grp := range g.paintWeapons {
		grp.paintSince = warPaintsReleased
		for _, def := range grp.defs {
			// Decorated weapons have definition indexes 15000 to 15999.
			if date := g.eras.Released[def]; def >= 15000 && def < 16000 && date != "" && date < grp.paintSince {
				grp.paintSince = date
			}
		}
	}

	g.sheenWeapons, g.sheenWeaponOf, g.sheenWeapon = g.groupWeapons(g.sheens, func(it *schema.Item) bool {
		return !it.Hidden
	}, modelsOf, materialsOf)
	return nil
}

// isWeaponItem reports whether an item is a player-equippable non-cosmetic item (excludes hats,
// action items, crates/cases and menu tools).
func (g *Game) isWeaponItem(it *schema.Item) bool {
	if _, removable := g.modelRole(it); removable {
		return false
	}
	return len(it.Classes) > 0 && it.Slot != ""
}

// groupWeapons partitions one material kind (war paints or sheens) into weapon groups by unioning
// eligible items that draw a shared material of that kind.
func (g *Game) groupWeapons(
	materials []string,
	eligible func(*schema.Item) bool,
	modelsOf map[int][]string,
	materialsOf map[string][]string,
) (list []*weaponGroup, byDef map[int]*weaponGroup, byMat map[string]*weaponGroup) {
	inKind := toStringSet(materials)

	parent := map[string]string{}
	var find func(string) string
	find = func(x string) string {
		if parent[x] == "" || parent[x] == x {
			parent[x] = x
			return x
		}
		root := find(parent[x])
		parent[x] = root
		return root
	}
	union := func(a, b string) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}
	itemKey := func(def int) string { return "#" + strconv.Itoa(def) }

	itemMaterials := map[int][]string{}
	for def, models := range modelsOf {
		if !eligible(g.schema.Items[def]) {
			continue
		}
		for _, p := range models {
			for _, m := range materialsOf[p] {
				if !inKind[m] {
					continue
				}
				if !slices.Contains(itemMaterials[def], m) {
					itemMaterials[def] = append(itemMaterials[def], m)
				}
				union(itemKey(def), m)
			}
		}
	}

	groups := map[string]*weaponGroup{}
	for _, def := range slices.Sorted(mapKeys(itemMaterials)) {
		root := find(itemKey(def))
		grp := groups[root]
		if grp == nil {
			grp = &weaponGroup{def: -1}
			groups[root] = grp
		}
		grp.defs = append(grp.defs, def)
		if grp.def < 0 && g.itemName(g.schema.Items[def]) != "" {
			grp.def = def
		}
	}

	// Model file name -> its weapon, "" when models of that name belong to different weapons.
	modelRoot := map[string]string{}
	for def, models := range modelsOf {
		if _, ok := itemMaterials[def]; !ok {
			continue
		}
		root := find(itemKey(def))
		for _, p := range models {
			base := strings.TrimSuffix(path.Base(p), ".mdl")
			if r, ok := modelRoot[base]; ok {
				if r != root {
					modelRoot[base] = ""
				}
				continue
			}
			modelRoot[base] = root
		}
	}

	byMat = map[string]*weaponGroup{}
	for _, m := range slices.Sorted(mapKeys(inKind)) {
		grp := groups[find(m)]
		if grp == nil {
			grp = groups[materialWeapon(m, modelRoot)]
		}
		if grp == nil {
			continue // drawn by no eligible item; follows the category
		}
		grp.materials = append(grp.materials, m)
		byMat[m] = grp
	}

	byDef = map[int]*weaponGroup{}
	for _, grp := range groups {
		if grp.def < 0 {
			grp.def = grp.defs[0]
		}
		list = append(list, grp)
		for _, def := range grp.defs {
			byDef[def] = grp
		}
	}
	slices.SortFunc(list, func(a, b *weaponGroup) int { return cmp.Compare(a.def, b.def) })
	return list, byDef, byMat
}

// materialWeapon matches a material no model draws to a weapon by name: paint kit materials and wear
// levels are named after the weapon's model, optionally with a suffix, and the longest model name that
// fits wins. It returns the weapon's root or "".
func materialWeapon(material string, modelRoot map[string]string) string {
	name := strings.TrimSuffix(path.Base(material), ".vmt")
	// Collection materials number the "c": c04_knife_metal is the c_knife model's.
	if len(name) > 4 && name[0] == 'c' && isDigit(name[1]) && isDigit(name[2]) && name[3] == '_' {
		name = "c_" + name[4:]
	}
	best := ""
	for base, root := range modelRoot {
		if root != "" && len(base) > len(best) && (name == base || strings.HasPrefix(name, base+"_")) {
			best = base
		}
	}
	return modelRoot[best]
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

// resolveMaterial finds a model material in the game VPKs; see vmt.Resolve.
func (g *Game) resolveMaterial(name string, dirs []string) string {
	return vmt.Resolve(name, dirs, g.hasFile)
}

// itemName is an item's English name, its schema name when the localization has none.
func (g *Game) itemName(it *schema.Item) string {
	if name := schema.Localize(g.loc, it.NameToken); name != "" {
		return name
	}
	return it.Name
}

// PaintWeapons returns every weapon whose war paints can be chosen on its own, by definition index.
func (g *Game) PaintWeapons() []WeaponInfo {
	return g.weaponInfos(g.paintWeapons, true)
}

// SheenWeapons returns every weapon whose killstreak sheen can be chosen on its own, by definition index.
func (g *Game) SheenWeapons() []WeaponInfo {
	return g.weaponInfos(g.sheenWeapons, false)
}

func (g *Game) weaponInfos(groups []*weaponGroup, withDate bool) []WeaponInfo {
	out := make([]WeaponInfo, 0, len(groups))
	for _, grp := range groups {
		it := g.schema.Items[grp.def]
		name := g.itemName(it)
		also := []string{}
		var classes []string
		for _, def := range grp.defs {
			dit := g.schema.Items[def]
			for _, c := range dit.Classes {
				if !slices.Contains(classes, c) {
					classes = append(classes, c)
				}
			}
			other := g.itemName(dit)
			if !slices.ContainsFunc(append([]string{name}, also...), func(n string) bool {
				return strings.Contains(strings.ToLower(other), strings.ToLower(n))
			}) {
				also = append(also, other)
			}
		}
		info := WeaponInfo{
			DefIndex: grp.def,
			Name:     name,
			Icon:     it.Icon,
			Classes:  classes,
			Also:     also,
		}
		if withDate {
			info.Released = grp.paintSince
		}
		out = append(out, info)
	}
	return out
}

func toStringSet(s []string) map[string]bool {
	m := make(map[string]bool, len(s))
	for _, v := range s {
		m[v] = true
	}
	return m
}
