// Package schema reads the parts of TF2's items_game.txt that decide what is drawn on players: item
// models, styles, hidden bodygroups, attached models and attribute controlled particle effects. Prefabs
// are resolved the way the game does it, so every value read here is the value the game sees.
package schema

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"tfsweep/internal/kv"
)

// Schema is the subset of items_game.txt the build needs.
type Schema struct {
	Items   map[int]*Item
	Effects []Effect
}

// Item is one item definition after prefab resolution.
type Item struct {
	DefIndex  int
	Name      string
	NameToken string     // "item_name" localization token, e.g. "#TF_TheTeamCaptain"
	Slot      string     // item_slot after prefab resolution ("head", "misc", "action", "primary", ...)
	Classes   []string   // used_by_classes, lowercase class names in class index order
	Models    []ModelUse // every model the game may put on a player for this item
	Attached  []string   // attached_models of every visuals block (festive weapon parts, pilot lights and similar)
	Festive   []string   // attached_models_festive of every visuals block
	Extra     []string   // extra_wearable and extra_wearable_vm: separate wearables a weapon spawns (botkiller parts, backpacks, banners)
	Icon      string     // image_inventory (backpack icon material path), lowercase with forward slashes, "" when none
	// SkinOverride is set when the item switches the player model to another skin (player_skin_override).
	SkinOverride bool
	// CanWarpaint is set when the game schema marks this weapon as supporting War Paints (via paintkit_base).
	CanWarpaint bool
	// Hidden marks non-base items explicitly hidden from the armory with no craft class (e.g. MvM boss weapons).
	Hidden bool
}

// ModelUse is one model path an item draws on a player, with the conditions under which it is drawn.
type ModelUse struct {
	Path              string   // lowercase, forward slashes, starts with "models/"
	Class             string   // "" when the path comes from a key used by every class (model_player)
	Style             int      // -1 for an item without styles, otherwise the style index
	Team              string   // "", "red" or "blue"
	Bodygroups        []string // player bodygroups hidden while this model is worn (item level plus style additions), sorted
	SkinRed, SkinBlue int      // model skin the game selects on each team
}

// classNames is indexed by class number.
var classNames = [...]string{"", "scout", "sniper", "soldier", "demoman", "medic", "heavy", "pyro", "spy", "engineer"}

// ClassModelName returns the name a class uses in model file names. Only Demoman differs ("demo").
func ClassModelName(class string) string {
	if class == "demoman" {
		return "demo"
	}
	return class
}

// Load parses items_game.txt and resolves every item.
func Load(itemsGame []byte) (*Schema, error) {
	root, err := kv.Parse(itemsGame)
	if err != nil {
		return nil, fmt.Errorf("schema: parse items_game: %w", err)
	}
	game := root.Get("items_game")
	if !game.IsBlock() {
		return nil, fmt.Errorf("schema: no items_game block")
	}
	items := game.Get("items")
	if !items.IsBlock() {
		return nil, fmt.Errorf("schema: no items block")
	}

	r := newResolver(game.Get("prefabs"))
	paintableTokens := map[string]bool{}
	s := &Schema{Items: make(map[int]*Item)}
	suffixes := map[string]bool{}
	for _, entry := range items.Children {
		if !entry.IsBlock() {
			continue
		}
		def, err := strconv.Atoi(entry.Key)
		if err != nil {
			continue // "default" and any other non-numeric entry
		}
		merged, err := r.resolve(entry)
		if err != nil {
			return nil, fmt.Errorf("schema: item %d: %w", def, err)
		}
		if _, dup := s.Items[def]; dup {
			return nil, fmt.Errorf("schema: item %d is defined twice", def)
		}
		s.Items[def] = newItem(def, merged)
		if r.hasPrefab(entry, "paintkit_base") && !r.hasPrefab(entry, "paintkit_tool") {
			if tok := strings.ToLower(strings.TrimSpace(merged.String("item_name"))); tok != "" {
				paintableTokens[tok] = true
			}
		}
		if suffix := strings.ToLower(merged.String("particle_suffix")); suffix != "" {
			suffixes[suffix] = true
		}
	}
	for _, it := range s.Items {
		if len(it.Classes) > 0 && it.Slot != "" && it.NameToken != "" && paintableTokens[strings.ToLower(strings.TrimSpace(it.NameToken))] {
			it.CanWarpaint = true
		}
	}

	s.Effects = loadEffects(game.Get("attribute_controlled_attached_particles"), sortedKeys(suffixes))
	return s, nil
}

// CosmeticItems returns the items in the head and misc slots, sorted by definition index.
func (s *Schema) CosmeticItems() []*Item {
	var out []*Item
	for _, it := range s.Items {
		if it.Slot == "head" || it.Slot == "misc" {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b *Item) int { return a.DefIndex - b.DefIndex })
	return out
}

func newItem(def int, m *kv.Node) *Item {
	it := &Item{
		DefIndex:  def,
		Name:      m.String("name"),
		NameToken: m.String("item_name"),
		Slot:      strings.ToLower(strings.TrimSpace(m.String("item_slot"))),
		Classes:   usedByClasses(m.Get("used_by_classes")),
		Icon:      strings.ToLower(strings.ReplaceAll(strings.TrimSpace(m.String("image_inventory")), `\`, "/")),

		SkinOverride: skinOverride(m.Get("attributes")),
		Hidden:       m.String("show_in_armory") == "0" && m.String("baseitem") != "1" && m.String("craft_class") == "",
	}
	it.Models = itemModels(m, it.Classes)
	it.Attached, it.Festive = attachedModels(m)
	for _, key := range []string{"extra_wearable", "extra_wearable_vm"} {
		if p := NormalizeModelPath(m.String(key)); p != "" && !slices.Contains(it.Extra, p) {
			it.Extra = append(it.Extra, p)
		}
	}
	return it
}

// skinOverride matches the attribute class too, in case an entry is not keyed by attribute name.
func skinOverride(attrs *kv.Node) bool {
	if !attrs.IsBlock() {
		return false
	}
	for _, a := range attrs.Children {
		if !strings.EqualFold(a.Key, "player skin override") && !strings.EqualFold(a.String("attribute_class"), "player_skin_override") {
			continue
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(a.String("value")), 64); err == nil && v != 0 {
			return true
		}
	}
	return false
}

// usedByClasses returns the classes in used_by_classes in class index order; each key's value ("1" or a
// loadout slot name) does not matter.
func usedByClasses(n *kv.Node) []string {
	var out []string
	for _, class := range classNames[1:] {
		if n.Get(class) != nil {
			out = append(out, class)
		}
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
