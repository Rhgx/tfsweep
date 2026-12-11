// Package eras holds item release dates, the list of TF2 updates, and the rules for which items an era
// keeps. The data comes from the Official TF2 Wiki (CC BY-NC-SA 3.0), generated into items.json by
// tools/gendata.
package eras

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed items.json
var itemsJSON []byte

// Update is one TF2 update or patch.
type Update struct {
	Date string `json:"date"` // "YYYY-MM-DD"
	Name string `json:"name"` // "Patch" for unnamed patches
}

// Data is the release data shipped with the tool.
type Data struct {
	Source             string
	GeneratedFromPatch int            // game PatchVersion the data was checked against, 0 when not recorded
	Updates            []Update       // sorted by date
	Released           map[int]string // defindex -> release date "YYYY-MM-DD"
	EffectReleased     map[int]string // unusual effect id (attribute_controlled_attached_particles) -> release date
}

// File is the JSON form of Data.
type File struct {
	Source             string            `json:"source"`
	GeneratedFromPatch int               `json:"generated_from_patch,omitempty"`
	Updates            []Update          `json:"updates"`
	Released           map[string]string `json:"released"`
	EffectReleased     map[string]string `json:"effect_released,omitempty"`
}

const DateLayout = "2006-01-02"

func Embedded() (*Data, error) {
	return Parse(itemsJSON)
}

// Parse reads items.json data and validates every date and definition index.
func Parse(data []byte) (*Data, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("eras: parse items.json: %w", err)
	}
	d := &Data{
		Source:             f.Source,
		GeneratedFromPatch: f.GeneratedFromPatch,
		Updates:            f.Updates,
		Released:           make(map[int]string, len(f.Released)),
		EffectReleased:     make(map[int]string, len(f.EffectReleased)),
	}
	for _, u := range d.Updates {
		if !ValidDate(u.Date) {
			return nil, fmt.Errorf("eras: update %q has invalid date %q", u.Name, u.Date)
		}
	}
	slices.SortStableFunc(d.Updates, func(a, b Update) int { return strings.Compare(a.Date, b.Date) })
	for key, date := range f.Released {
		def, err := strconv.Atoi(key)
		if err != nil || def < 0 {
			return nil, fmt.Errorf("eras: invalid definition index %q", key)
		}
		if !ValidDate(date) {
			return nil, fmt.Errorf("eras: item %d has invalid date %q", def, date)
		}
		d.Released[def] = date
	}
	for key, date := range f.EffectReleased {
		id, err := strconv.Atoi(key)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("eras: invalid effect id %q", key)
		}
		if !ValidDate(date) {
			return nil, fmt.Errorf("eras: effect %d has invalid date %q", id, date)
		}
		d.EffectReleased[id] = date
	}
	return d, nil
}

// ValidDate reports whether s is a real date in "YYYY-MM-DD" form.
func ValidDate(s string) bool {
	t, err := time.Parse(DateLayout, s)
	return err == nil && t.Format(DateLayout) == s
}

// Kept reports whether an item exists in the given era ("" means today and keeps everything). An item
// without a release date counts as newer than every past era.
func (d *Data) Kept(defIndex int, era string) bool {
	if era == "" {
		return true
	}
	date, ok := d.Released[defIndex]
	return ok && date <= era
}

// EffectKept is Kept for unusual effects.
func (d *Data) EffectKept(id int, era string) bool {
	if era == "" {
		return true
	}
	date, ok := d.EffectReleased[id]
	return ok && date <= era
}

// Named returns the updates not named "Patch", sorted by date.
func (d *Data) Named() []Update {
	var out []Update
	for _, u := range d.Updates {
		if u.Name != "Patch" {
			out = append(out, u)
		}
	}
	slices.SortStableFunc(out, func(a, b Update) int { return strings.Compare(a.Date, b.Date) })
	return out
}

// Unknown returns the definition indices that have no release date, in the given order.
func (d *Data) Unknown(defIndices []int) []int {
	var out []int
	for _, def := range defIndices {
		if _, ok := d.Released[def]; !ok {
			out = append(out, def)
		}
	}
	return out
}
