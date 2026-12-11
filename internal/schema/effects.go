package schema

import (
	"fmt"
	"strconv"
	"strings"

	"tfsweep/internal/kv"
)

// Effect is one entry of attribute_controlled_attached_particles.
type Effect struct {
	ID     int
	Group  string // "cosmetic_unusual_effects", "taunt_unusual_effects", "weapon_unusual_effects", "killstreak_eyeglows", "other_particles"
	System string
	Name   string // localization token of the effect name, "#Attrib_Particle<ID>" ("#Attrib_KillStreakEffect<ID>" for eyes)
	// RefireTime is refire_time: seconds between re-creations of a taunt effect, 0 for one creation.
	RefireTime float64

	team      string   // the other team's variant, when the schema has an entry for it
	useSuffix bool     // use_suffix_name: the game appends "_" + the item's particle_suffix
	viewmodel bool     // draw_in_viewmodel: the game also creates "<name>_vm" when that system exists
	suffixes  []string // every particle_suffix in the schema, set when useSuffix is
}

// HighGlow is added to a killstreak eye effect's id for its 10 kill streak variant.
const HighGlow = 20000

const (
	teamRed  = "_teamcolor_red"
	teamBlue = "_teamcolor_blue"
)

// Systems returns every particle system name the game may create for this effect. A "_teamcolor_red"
// system is swapped for its "_teamcolor_blue" entry on the other team, but only when the schema has
// that entry. The caller checks which names exist in the particle files.
func (e Effect) Systems() []string {
	if e.System == "" {
		return nil
	}
	names := []string{e.System}
	if e.team != "" {
		names = append(names, e.team)
	}
	if e.useSuffix {
		for _, n := range names {
			for _, s := range e.suffixes {
				names = append(names, n+"_"+s)
			}
		}
	}
	if e.viewmodel {
		for _, n := range names {
			names = append(names, n+"_vm")
		}
	}
	return names
}

// DisplayName returns the effect's English name, or its system name when it has none. A killstreak
// eye's 10 kill streak variant is marked as such, since it shares its name with the base effect.
func (e Effect) DisplayName(tokens map[string]string) string {
	name := Localize(tokens, e.Name)
	switch {
	case name == "":
		return e.System
	case e.Group == "killstreak_eyeglows" && e.ID > HighGlow:
		return name + " (10 kill streak)"
	}
	return name
}

// replaceFold replaces the first case-insensitive occurrence of old with new.
func replaceFold(s, old, new string) string {
	i := strings.Index(strings.ToLower(s), old)
	if i < 0 {
		return s
	}
	return s[:i] + new + s[i+len(old):]
}

// loadEffects skips entries whose key is not a positive number, as the game does.
func loadEffects(n *kv.Node, suffixes []string) []Effect {
	var out []Effect
	for _, group := range children(n) {
		if !group.IsBlock() {
			continue
		}
		for _, entry := range group.Children {
			if !entry.IsBlock() {
				continue
			}
			id, err := strconv.Atoi(entry.Key)
			if err != nil || id <= 0 {
				continue
			}
			e := Effect{
				ID:        id,
				Group:     group.Key,
				System:    entry.String("system"),
				Name:      fmt.Sprintf("#Attrib_Particle%d", id),
				useSuffix: entry.Int("use_suffix_name", 0) != 0,
				viewmodel: entry.Int("draw_in_viewmodel", 0) != 0,
			}
			if e.Group == "killstreak_eyeglows" {
				// At a 10 kill streak the game shows the entry HighGlow above the attribute's value.
				e.Name = fmt.Sprintf("#Attrib_KillStreakEffect%d", id%HighGlow)
			}
			if e.useSuffix {
				e.suffixes = suffixes
			}
			if f, err := strconv.ParseFloat(strings.TrimSpace(entry.String("refire_time")), 64); err == nil && f > 0 {
				e.RefireTime = f
			}
			out = append(out, e)
		}
	}

	systems := make(map[string]string, len(out))
	for _, e := range out {
		systems[strings.ToLower(e.System)] = e.System
	}
	for i := range out {
		if variant := teamVariant(out[i].System); variant != "" {
			out[i].team = systems[strings.ToLower(variant)]
		}
	}
	return out
}

// teamVariant returns the other team's system name for a team colored system, or "".
func teamVariant(system string) string {
	lower := strings.ToLower(system)
	switch {
	case strings.Contains(lower, teamRed):
		return replaceFold(system, teamRed, teamBlue)
	case strings.Contains(lower, teamBlue):
		return replaceFold(system, teamBlue, teamRed)
	}
	return ""
}
