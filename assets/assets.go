// Package assets holds the compiled stub and restore models that replace hidden cosmetics. They are
// built from assets/src (see assets/README.md) and embedded from assets/compiled.
package assets

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
)

//go:embed compiled
var compiled embed.FS

// Model is one compiled model. VTX is the .dx90.vtx; PHY may be nil.
type Model struct{ MDL, VVD, VTX, PHY []byte }

// stubName is the stub model in compiled/stub: one zero-area triangle.
const stubName = "degenerate"

type restoreEntry struct {
	Class      string   `json:"class"`
	Bodygroups []string `json:"bodygroups"`
	Model      string   `json:"model"` // "<class>/<parts>", relative to compiled/restore
}

type index struct {
	SkinFamilies int            `json:"skin_families"`
	Restore      []restoreEntry `json:"restore"`
}

// loadIndex parses compiled/index.json, which tools/build.py writes next to the models.
var loadIndex = sync.OnceValues(func() (*index, error) {
	data, err := compiled.ReadFile("compiled/index.json")
	if err != nil {
		return nil, fmt.Errorf("assets: read index: %w", err)
	}
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("assets: parse index: %w", err)
	}
	return &idx, nil
})

// mustIndex panics on a broken index: it is fixed at build time and covered by the package tests.
func mustIndex() *index {
	idx, err := loadIndex()
	if err != nil {
		panic(err)
	}
	return idx
}

// Stub returns the shared stub model used for hidden cosmetics.
func Stub() Model {
	m, err := readModel("compiled/stub/" + stubName)
	if err != nil {
		panic(err)
	}
	return m
}

// Restore returns the default-part model for a class showing exactly these player bodygroups, matched
// regardless of order and case. ok is false when no model exists for that exact set.
func Restore(class string, bodygroups []string) (m Model, ok bool) {
	want := setKey(bodygroups)
	for _, e := range mustIndex().Restore {
		if strings.EqualFold(e.Class, class) && setKey(e.Bodygroups) == want {
			m, err := readModel("compiled/restore/" + e.Model)
			if err != nil {
				panic(err)
			}
			return m, true
		}
	}
	return Model{}, false
}

// RestoreSets returns every bodygroup set Restore accepts for the class, each sorted.
func RestoreSets(class string) [][]string {
	var sets [][]string
	for _, e := range mustIndex().Restore {
		if strings.EqualFold(e.Class, class) {
			sets = append(sets, normalize(e.Bodygroups))
		}
	}
	return sets
}

// RestoreReduced is Restore for sets that may not appear in the index, such as the union of several
// styles' sets. It drops bodygroups no restore model of the class draws (absent or hidden by default)
// and returns the reduced set as parts, sorted. ok is false when parts is empty or has no model.
func RestoreReduced(class string, bodygroups []string) (m Model, parts []string, ok bool) {
	drawn := map[string]bool{}
	for _, e := range mustIndex().Restore {
		if strings.EqualFold(e.Class, class) {
			for _, p := range modelParts(e.Model) {
				drawn[p] = true
			}
		}
	}
	for _, b := range normalize(bodygroups) {
		if drawn[b] {
			parts = append(parts, b)
		}
	}
	if len(parts) == 0 {
		return Model{}, nil, false
	}
	want := setKey(parts)
	for _, e := range mustIndex().Restore {
		if strings.EqualFold(e.Class, class) && setKey(modelParts(e.Model)) == want {
			m, err := readModel("compiled/restore/" + e.Model)
			if err != nil {
				panic(err)
			}
			return m, parts, true
		}
	}
	return Model{}, parts, false
}

// modelParts returns the bodygroups a restore model draws, from its name "<class>/<part>-<part>...".
func modelParts(model string) []string {
	_, name, _ := strings.Cut(model, "/")
	return normalize(strings.Split(name, "-"))
}

// normalize lowercases, sorts and deduplicates bodygroup names.
func normalize(bodygroups []string) []string {
	out := make([]string, 0, len(bodygroups))
	for _, b := range bodygroups {
		out = append(out, strings.ToLower(strings.TrimSpace(b)))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func setKey(bodygroups []string) string {
	return strings.Join(normalize(bodygroups), "\x00")
}

// readModel loads base+".mdl", ".vvd" and ".dx90.vtx", plus ".phy" when present.
func readModel(base string) (Model, error) {
	var m Model
	var err error
	if m.MDL, err = compiled.ReadFile(base + ".mdl"); err != nil {
		return Model{}, fmt.Errorf("assets: %w", err)
	}
	if m.VVD, err = compiled.ReadFile(base + ".vvd"); err != nil {
		return Model{}, fmt.Errorf("assets: %w", err)
	}
	if m.VTX, err = compiled.ReadFile(base + ".dx90.vtx"); err != nil {
		return Model{}, fmt.Errorf("assets: %w", err)
	}
	m.PHY, err = compiled.ReadFile(base + ".phy")
	if errors.Is(err, fs.ErrNotExist) {
		m.PHY, err = nil, nil
	}
	if err != nil {
		return Model{}, fmt.Errorf("assets: %w", err)
	}
	return m, nil
}
