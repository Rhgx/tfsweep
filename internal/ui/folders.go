package ui

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
)

// The exceptions view can browse items and effects by the named update that added them. Undated
// releases and those after the newest named update go in a last folder, "Other".

// otherFolder is the date of the folder for releases that belong to no named update.
const otherFolder = "other"

// folder is one update in the exceptions view's browser.
type folder struct {
	Date    string `json:"date"` // the named update's date, or otherFolder
	Name    string `json:"name"`
	Image   bool   `json:"image"` // /api/update-image has a thumbnail for the date
	Items   int    `json:"items"`
	Effects int    `json:"effects"`
}

type folderEntries struct {
	items, effects []entry
}

type folderRequest struct {
	Options build.Options `json:"options"`
	Kind    string        `json:"kind"` // "items" or "effects": the folder's contents of that kind
	Date    string        `json:"date"`
}

// folderSection is one part of a folder, such as its cosmetics or its taunt effects.
type folderSection struct {
	Title string      `json:"title"`
	Kind  string      `json:"kind"` // "items" or "effects": the exception lists its rows go in
	Rows  []searchRow `json:"rows"`
}

// itemSections and effectSections are the sections of a folder, in order, with the item slots or effect
// types each takes. Items of any other slot are weapons with festivizer or botkiller parts.
var (
	itemSections = []struct {
		title string
		slots []string
	}{
		{"Cosmetics", []string{"head", "misc"}},
		{"Action items", []string{"action"}},
		{"Weapons", nil},
	}
	effectSections = []struct{ title, kind string }{
		{"Hat effects", "Hat"},
		{"Taunt effects", "Taunt"},
		{"Weapon effects", "Weapon"},
		{"Killstreak eyes", "Eyes"},
	}
)

// sortFolders files every item and effect under its named update or otherFolder, and lists the folders
// that hold something, newest first.
func (s *server) sortFolders(named []eras.Update) {
	updateOf := namedUpdateOf(named)
	folderOf := func(released string) string {
		if date := updateOf(released); date != "" {
			return date
		}
		return otherFolder
	}
	s.folderEntries = map[string]*folderEntries{}
	add := func(released string) *folderEntries {
		key := folderOf(released)
		f := s.folderEntries[key]
		if f == nil {
			f = &folderEntries{}
			s.folderEntries[key] = f
		}
		return f
	}
	for _, e := range s.itemEntries {
		f := add(e.released)
		f.items = append(f.items, e)
	}
	for _, e := range s.effectEntries {
		f := add(e.released)
		f.effects = append(f.effects, e)
	}

	byDate := slices.Clone(named)
	slices.SortStableFunc(byDate, func(a, b eras.Update) int { return strings.Compare(b.Date, a.Date) })
	byDate = slices.CompactFunc(byDate, func(a, b eras.Update) bool { return a.Date == b.Date })
	s.folders = []folder{}
	for _, u := range byDate {
		f := s.folderEntries[u.Date]
		if f == nil {
			continue
		}
		_, err := updateArt.Open("updateart/" + u.Date + ".jpg")
		s.folders = append(s.folders, folder{Date: u.Date, Name: u.Name, Image: err == nil, Items: len(f.items), Effects: len(f.effects)})
	}
	if f := s.folderEntries[otherFolder]; f != nil {
		s.folders = append(s.folders, folder{Date: otherFolder, Name: "Other", Items: len(f.items), Effects: len(f.effects)})
	}
}

// handleFolder lists the items or the effects one folder holds, by section, with what a build does to each.
func (s *server) handleFolder(w http.ResponseWriter, r *http.Request) {
	var req folderRequest
	if !readJSON(w, r, &req) || !checkOptions(w, req.Options) {
		return
	}
	if req.Date != otherFolder && !eras.ValidDate(req.Date) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid date %q", req.Date))
		return
	}
	if req.Kind != "items" && req.Kind != "effects" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid kind %q", req.Kind))
		return
	}
	plan, err := s.plan(req.Options)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	sections := []folderSection{}
	f := s.folderEntries[req.Date]
	if f == nil {
		writeJSON(w, sections)
		return
	}
	o := req.Options
	if req.Kind == "effects" {
		for _, sec := range effectSections {
			var found []entry
			for _, e := range f.effects {
				if e.kind == sec.kind {
					found = append(found, e)
				}
			}
			if len(found) > 0 {
				slices.SortStableFunc(found, compareEntries)
				sections = append(sections, folderSection{Title: sec.title, Kind: "effects", Rows: rows(found, o.KeepEffects, o.RemoveEffects, plan.RemovedEffects)})
			}
		}
		writeJSON(w, sections)
		return
	}
	placed := map[int]bool{}
	for _, sec := range itemSections {
		var found []entry
		for _, e := range f.items {
			if !placed[e.id] && (sec.slots == nil || slices.Contains(sec.slots, e.slot)) {
				placed[e.id] = true
				found = append(found, e)
			}
		}
		if len(found) > 0 {
			slices.SortStableFunc(found, compareEntries)
			sections = append(sections, folderSection{Title: sec.title, Kind: "items", Rows: rows(found, o.KeepItems, o.RemoveItems, plan.RemovedItems)})
		}
	}
	writeJSON(w, sections)
}
