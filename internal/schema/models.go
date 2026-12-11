package schema

import (
	"path"
	"slices"
	"strings"

	"tfsweep/internal/kv"
)

// perClass holds one model path per class index (1 to 9); "" means no entry for that class.
type perClass [len(classNames)]string

// perClassModels reads a per-class block: a class key gives that class's path, otherwise "basename" is
// formatted with the class name ("demo" for Demoman). ok is false when the block is missing.
func perClassModels(n *kv.Node) (pc perClass, ok bool) {
	if !n.IsBlock() {
		return pc, false
	}
	base := n.String("basename")
	for i := 1; i < len(classNames); i++ {
		if v := n.String(classNames[i]); v != "" {
			pc[i] = v
		} else if base != "" {
			pc[i] = strings.ReplaceAll(base, "%s", ClassModelName(classNames[i]))
		}
	}
	return pc, true
}

// teamModels is what one style (or the item) puts on one class: red is also BLU's model unless blue is
// set. perClass reports whether the path came from a per-class key rather than model_player.
type teamModels struct {
	red, blue string
	perClass  bool
}

// itemDisplay is the item-level model choice: model_player_per_class wins over model_player.
type itemDisplay struct {
	base     string
	perClass perClass
	hasPC    bool
}

func (d itemDisplay) model(class int) teamModels {
	if d.hasPC && d.perClass[class] != "" {
		return teamModels{red: d.perClass[class], perClass: true}
	}
	return teamModels{red: d.base}
}

// styleDisplay: "model_player" fills every class; otherwise model_player_per_class (replaced as a whole by
// model_player_per_class_red when present) gives the red and default models, and _blue the BLU ones.
type styleDisplay struct {
	base      string
	red, blue perClass
	hasPC     bool
}

func newStyleDisplay(st *kv.Node) styleDisplay {
	if base := st.String("model_player"); base != "" {
		return styleDisplay{base: base}
	}
	var d styleDisplay
	if pc, ok := perClassModels(st.Get("model_player_per_class")); ok {
		d.red, d.hasPC = pc, true
	}
	if pc, ok := perClassModels(st.Get("model_player_per_class_red")); ok {
		d.red, d.hasPC = pc, true
	}
	if pc, ok := perClassModels(st.Get("model_player_per_class_blue")); ok {
		d.blue, d.hasPC = pc, true
	}
	return d
}

// model picks the style's per-class model for the team, then the style's model_player, then the item's.
func (d styleDisplay) model(class int, item itemDisplay) teamModels {
	if d.base != "" {
		return teamModels{red: d.base}
	}
	if d.hasPC && d.red[class] != "" {
		return teamModels{red: d.red[class], blue: d.blue[class], perClass: true}
	}
	fallback := item.model(class)
	if d.hasPC && d.blue[class] != "" {
		fallback.blue = d.blue[class]
		fallback.perClass = true
	}
	return fallback
}

// itemModels lists every model the item may put on a player, including style, alternate and Pyrovision
// models but not model_world, extra wearables or attached models. Paths are resolved only for the classes
// in used_by_classes: "basename" paths for other classes do not exist.
func itemModels(m *kv.Node, classes []string) []ModelUse {
	visuals := m.Get("visuals")
	hidden := hiddenBodygroups(visuals.Get("player_bodygroups"))
	usable := classIndices(classes)

	item := itemDisplay{base: m.String("model_player")}
	item.perClass, item.hasPC = perClassModels(m.Get("model_player_per_class"))

	var out []ModelUse
	add := func(u ModelUse) {
		u.Path = NormalizeModelPath(u.Path)
		if u.Path == "" {
			return
		}
		for _, have := range out {
			if sameUse(have, u) {
				return
			}
		}
		out = append(out, u)
	}
	emit := func(class int, tm teamModels, style int, bodygroups []string, skinRed, skinBlue int) {
		if tm.red == "" {
			return
		}
		name := ""
		if tm.perClass {
			name = classNames[class]
		}
		u := ModelUse{Class: name, Style: style, Bodygroups: bodygroups, SkinRed: skinRed, SkinBlue: skinBlue}
		if tm.blue == "" || strings.EqualFold(tm.blue, tm.red) {
			u.Path = tm.red
			add(u)
			return
		}
		u.Path, u.Team = tm.red, "red"
		add(u)
		u.Path, u.Team = tm.blue, "blue"
		add(u)
	}

	// One context per style (the game always has an active style when styles exist).
	type context struct {
		style             int
		display           func(class int) teamModels
		bodygroups        []string
		skinRed, skinBlue int
	}
	var contexts []context
	styles := styleBlocks(visuals)
	if len(styles) == 0 {
		skinRed, skinBlue := itemSkins(m)
		contexts = append(contexts, context{-1, item.model, hidden, skinRed, skinBlue})
	}
	for i, st := range styles {
		d := newStyleDisplay(st)
		skinRed, skinBlue := styleSkins(st)
		display := func(class int) teamModels { return d.model(class, item) }
		contexts = append(contexts, context{i, display, withStyleBodygroups(hidden, st.Get("additional_hidden_bodygroups")), skinRed, skinBlue})
	}

	// The alternate and Pyrovision models replace the display model, so they share its bodygroups and skins.
	alt, hasAlt := perClassModels(m.Get("model_player_per_class_alt"))
	visionFiltered := m.String("model_vision_filtered")
	for _, ctx := range contexts {
		for _, c := range usable {
			emit(c, ctx.display(c), ctx.style, ctx.bodygroups, ctx.skinRed, ctx.skinBlue)
			if hasAlt {
				emit(c, teamModels{red: alt[c], perClass: true}, ctx.style, ctx.bodygroups, ctx.skinRed, ctx.skinBlue)
			}
		}
		emit(0, teamModels{red: visionFiltered}, ctx.style, ctx.bodygroups, ctx.skinRed, ctx.skinBlue)
	}
	return out
}

// The game indexes styles by position, not by the key text.
func styleBlocks(visuals *kv.Node) []*kv.Node {
	var out []*kv.Node
	for _, st := range children(visuals.Get("styles")) {
		if st.IsBlock() {
			out = append(out, st)
		}
	}
	return out
}

func classIndices(classes []string) []int {
	var out []int
	for i := 1; i < len(classNames); i++ {
		if len(classes) == 0 || slices.Contains(classes, classNames[i]) {
			out = append(out, i)
		}
	}
	return out
}

// hiddenBodygroups returns the player_bodygroups the game hides: only entries whose value is the equip
// state (1) hide anything.
func hiddenBodygroups(n *kv.Node) []string {
	var out []string
	for _, c := range children(n) {
		if !c.IsBlock() && strings.TrimSpace(c.Value) == "1" {
			out = append(out, strings.ToLower(c.Key))
		}
	}
	return sortedUnique(out)
}

func withStyleBodygroups(hidden []string, extra *kv.Node) []string {
	if extra == nil || len(extra.Children) == 0 {
		return hidden
	}
	out := slices.Clone(hidden)
	for _, c := range extra.Children {
		out = append(out, strings.ToLower(c.Key))
	}
	return sortedUnique(out)
}

// styleSkins: skin_red and skin_blu default to 0, and "skin" overrides both.
func styleSkins(st *kv.Node) (red, blue int) {
	red, blue = st.Int("skin_red", 0), st.Int("skin_blu", 0)
	if skin := st.Int("skin", -1); skin != -1 {
		red, blue = skin, skin
	}
	return red, blue
}

// itemSkins, for an item without styles: the team's visuals block ("visuals_red"/"visuals_blu", else
// "visuals") gives "skin", else "default_skin"; -1 means the team default (0 for RED, 1 for BLU).
func itemSkins(m *kv.Node) (red, blue int) {
	teamSkin := func(section string, teamDefault int) int {
		skin := -1
		switch {
		case m.Get(section) != nil:
			skin = m.Get(section).Int("skin", -1)
		case m.Get("visuals") != nil:
			skin = m.Get("visuals").Int("skin", -1)
		default:
			skin = m.Int("default_skin", -1)
		}
		if skin < 0 {
			return teamDefault
		}
		return skin
	}
	return teamSkin("visuals_red", 0), teamSkin("visuals_blu", 1)
}

var visualSections = []string{"visuals", "visuals_red", "visuals_blu", "visuals_mvm_boss"}

func attachedModels(m *kv.Node) (attached, festive []string) {
	for _, section := range visualSections {
		v := m.Get(section)
		attached = appendModels(attached, v.Get("attached_models"))
		festive = appendModels(festive, v.Get("attached_models_festive"))
	}
	return attached, festive
}

func appendModels(out []string, list *kv.Node) []string {
	for _, entry := range children(list) {
		p := NormalizeModelPath(entry.String("model"))
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// NormalizeModelPath returns a model path as the game loads it: lowercase, forward slashes, under
// "models/" and ending in ".mdl". It returns "" for an empty path.
func NormalizeModelPath(p string) string {
	p = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(p, `\`, "/")))
	if p == "" {
		return ""
	}
	p = path.Clean(strings.TrimLeft(p, "/"))
	if !strings.HasPrefix(p, "models/") {
		p = "models/" + p
	}
	if !strings.HasSuffix(p, ".mdl") {
		p += ".mdl"
	}
	return p
}

func sameUse(a, b ModelUse) bool {
	return a.Path == b.Path && a.Class == b.Class && a.Style == b.Style && a.Team == b.Team &&
		a.SkinRed == b.SkinRed && a.SkinBlue == b.SkinBlue && slices.Equal(a.Bodygroups, b.Bodygroups)
}

func sortedUnique(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	slices.Sort(s)
	return slices.Compact(s)
}

func children(n *kv.Node) []*kv.Node {
	if n == nil {
		return nil
	}
	return n.Children
}
