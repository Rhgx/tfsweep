package build

import (
	"fmt"
	"slices"
	"strings"

	"tfsweep/assets"
	"tfsweep/internal/mdl"
	"tfsweep/internal/schema"
)

// role is why an item references a model path. Only the first four can be removed.
type role uint8

const (
	roleCosmetic  role = iota // head and misc items' player models
	roleAction                // action slot items' player models
	roleFestive               // festivizer parts (attached_models_festive)
	roleBotkiller             // MvM loot parts (extra wearables under models/player/items/mvm_loot/)
	roleOther                 // anything else that draws the path; always a vote to keep it
)

// botkillerPrefix holds the MvM loot models (botkiller heads and similar). Item.Extra also lists
// banners, the parachute and the Razorback, which are left alone.
const botkillerPrefix = "models/player/items/mvm_loot/"

type vote struct {
	def  int
	role role
}

// stubReason says why a removed path that hides bodygroups gets the stub instead of a restore model.
type stubReason uint8

const (
	reasonNone       stubReason = iota // a restore model is used, or there is nothing to restore
	reasonMultiClass                   // the classes wearing the path need different restore models
	reasonSkin                         // an item uses a skin index past the restore model's skin families
	reasonMissing                      // no compiled restore model draws exactly the needed parts
)

type pathInfo struct {
	path    string
	votes   []vote
	restore string     // restore model key ("<class>/<parts>"), "" for the stub
	reason  stubReason // why there is no restore model when the path hides bodygroups
	phy     bool       // the stock model has a .phy
}

type restoreModel struct {
	model    assets.Model
	families int
}

type effectInfo struct {
	schema.Effect
	systems []string
}

// removableGroups maps the effect groups a build can remove to nothing; other_particles stays.
var removableGroups = map[string]bool{
	"cosmetic_unusual_effects": true,
	"taunt_unusual_effects":    true,
	"weapon_unusual_effects":   true,
	"killstreak_eyeglows":      true,
}

var allClasses = []string{"scout", "sniper", "soldier", "demoman", "medic", "heavy", "pyro", "spy", "engineer"}

// index precomputes everything Plan reads. It needs schema, eras, systemFiles and hasFile.
func (g *Game) index() error {
	byPath := map[string]*pathInfo{}
	addVote := func(path string, v vote) {
		p := byPath[path]
		if p == nil {
			p = &pathInfo{path: path}
			byPath[path] = p
		}
		if !slices.Contains(p.votes, v) {
			p.votes = append(p.votes, v)
		}
	}

	g.indexZombieSkins()
	g.itemByDef = map[int]*schema.Item{}
	defs := make([]int, 0, len(g.schema.Items))
	for def := range g.schema.Items {
		defs = append(defs, def)
	}
	slices.Sort(defs)

	// Removable roles first, so the second pass only records other uses of paths that matter.
	for _, def := range defs {
		it := g.schema.Items[def]
		removable := false
		if r, ok := g.modelRole(it); ok {
			for _, u := range it.Models {
				addVote(u.Path, vote{def, r})
			}
			// Spellbooks have no model_player; the book on the belt is an extra wearable.
			if r == roleAction {
				for _, p := range it.Extra {
					addVote(p, vote{def, r})
				}
			}
			removable = true
		}
		for _, p := range it.Festive {
			addVote(p, vote{def, roleFestive})
			removable = true
		}
		for _, p := range botkillerParts(it) {
			addVote(p, vote{def, roleBotkiller})
			removable = true
		}
		if removable {
			g.items = append(g.items, it)
			g.itemByDef[def] = it
		}
	}
	for _, def := range defs {
		it := g.schema.Items[def]
		var other []string
		r, ok := g.modelRole(it)
		if !ok {
			for _, u := range it.Models {
				other = append(other, u.Path)
			}
		}
		other = append(other, it.Attached...)
		for _, p := range it.Extra {
			if !strings.HasPrefix(p, botkillerPrefix) && r != roleAction {
				other = append(other, p)
			}
		}
		for _, p := range other {
			if byPath[p] != nil {
				addVote(p, vote{def, roleOther})
			}
		}
	}

	restores := map[string]*restoreModel{}
	g.paths = make([]*pathInfo, 0, len(byPath))
	for _, p := range byPath {
		p.phy = g.hasFile(strings.TrimSuffix(p.path, ".mdl") + ".phy")
		if err := g.chooseRestore(p, restores); err != nil {
			return err
		}
		g.paths = append(g.paths, p)
	}
	slices.SortFunc(g.paths, func(a, b *pathInfo) int { return strings.Compare(a.path, b.path) })
	g.restoreModels = restores

	g.keptSys = map[string]bool{}
	g.effects = nil
	for _, e := range g.schema.Effects {
		var systems []string
		for _, s := range e.Systems() {
			if len(g.systemFiles[s]) > 0 && !slices.Contains(systems, s) {
				systems = append(systems, s)
			}
		}
		if !removableGroups[e.Group] {
			for _, s := range systems {
				g.keptSys[s] = true
			}
			continue
		}
		g.effects = append(g.effects, effectInfo{Effect: e, systems: systems})
	}
	return nil
}

// modelRole returns the role of an item's player models when the item is removable by slot.
func (g *Game) modelRole(it *schema.Item) (role, bool) {
	// A Voodoo-Cursed Soul's zombie skin comes from an attribute and stays when the model is replaced;
	// without the class's zombie materials to point back at the normal ones it would show holes.
	if it.SkinOverride && !g.soulRemovable(it) {
		return roleOther, false
	}
	switch it.Slot {
	case "head", "misc":
		return roleCosmetic, true
	case "action":
		return roleAction, true
	}
	return roleOther, false
}

func botkillerParts(it *schema.Item) []string {
	var out []string
	for _, p := range it.Extra {
		if strings.HasPrefix(p, botkillerPrefix) {
			out = append(out, p)
		}
	}
	return out
}

// chooseRestore decides what a removed path is replaced with when headgear restoring is on. One
// restore model is used only when every wearing class needs that same model and it has every skin
// index the items select; otherwise the path gets the stub, with the reason recorded.
func (g *Game) chooseRestore(p *pathInfo, restores map[string]*restoreModel) error {
	hidden := map[string][]string{} // class -> union of hidden bodygroups
	maxSkin := 0
	hides := false
	for _, v := range p.votes {
		if v.role != roleCosmetic && v.role != roleAction {
			continue
		}
		it := g.schema.Items[v.def]
		for _, u := range it.Models {
			if u.Path != p.path {
				continue
			}
			classes := it.Classes
			if u.Class != "" {
				classes = []string{u.Class}
			} else if len(classes) == 0 {
				classes = allClasses
			}
			for _, c := range classes {
				hidden[c] = append(hidden[c], u.Bodygroups...)
			}
			if len(u.Bodygroups) > 0 {
				hides = true
			}
			maxSkin = max(maxSkin, u.SkinRed, u.SkinBlue)
		}
	}
	if !hides {
		return nil
	}

	needs := map[string]bool{} // distinct restore keys, "" for a class with nothing to restore
	var key string
	for _, class := range slices.Sorted(mapKeys(hidden)) {
		m, parts, ok := assets.RestoreReduced(class, hidden[class])
		if len(parts) == 0 {
			needs[""] = true
			continue
		}
		if !ok {
			p.reason = reasonMissing
			return nil
		}
		key = class + "/" + strings.Join(parts, "-")
		needs[key] = true
		if restores[key] == nil {
			h, err := mdl.ReadHeader(m.MDL)
			if err != nil {
				return fmt.Errorf("build: restore model %s: %w", key, err)
			}
			restores[key] = &restoreModel{model: m, families: h.NumSkinFamilies}
		}
	}
	switch {
	case len(needs) == 1 && key == "":
		return nil // nothing visible to restore on any class
	case len(needs) > 1:
		p.reason = reasonMultiClass
		return nil
	case maxSkin >= restores[key].families:
		p.reason = reasonSkin
		return nil
	}
	p.restore = key
	return nil
}

func mapKeys[K comparable, V any](m map[K]V) func(func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
