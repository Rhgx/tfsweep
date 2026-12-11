package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
)

const maxBody = 1 << 20

// searchLimit is the number of rows a search with a query returns.
const searchLimit = 50

// view is everything the main screen shows about the current options besides the options themselves.
type view struct {
	Removes        bool   `json:"removes"`         // a build with these options removes something
	NeedsPreloader bool   `json:"needs_preloader"` // some effects are only removed by the preloader output
	HasParticles   bool   `json:"has_particles"`   // the build hollows particle systems
	Installed      bool   `json:"installed"`       // a build exists at the output path
	Stale          bool   `json:"stale"`           // the build was made for another game version
	Changed        bool   `json:"changed"`         // the build was made with other options
	OutPath        string `json:"out_path"`        // where the build is or would be written
	StatusError    string `json:"status_error,omitempty"`
	// Other mods at the output location that replace some of the same files.
	Others      []build.OtherMod `json:"others"`
	OthersError string           `json:"others_error,omitempty"`
	// This tool's builds at other places (an older name, or the other output), which a build replaces.
	OtherBuilds []string `json:"other_builds"`
}

type stateResponse struct {
	Options     build.Options `json:"options"`
	ConfigError string        `json:"config_error,omitempty"` // saved options could not be read; defaults are shown
	Updates     []update      `json:"updates"`                // choices for the era, newest first
	Folders     []folder      `json:"folders"`                // the exceptions view's updates to browse, newest first
	View        *view         `json:"view"`
	ViewError   string        `json:"view_error,omitempty"`
}

type buildResponse struct {
	View     *view    `json:"view"`
	Bytes    int64    `json:"bytes"`
	Seconds  float64  `json:"seconds"`
	OutPath  string   `json:"out_path"`
	Warnings []string `json:"warnings"`
	Replaced []string `json:"replaced"` // older builds of this tool the build removed
}

type setAsideRequest struct {
	Options build.Options `json:"options"`
	Name    string        `json:"name"` // build.OtherMod.Name
}

type setAsideResponse struct {
	View    *view  `json:"view"`
	MovedTo string `json:"moved_to"`
}

type searchRequest struct {
	Options build.Options `json:"options"`
	Kind    string        `json:"kind"`    // "items", "effects", "warpaints", "sheens" or "spells"
	Query   string        `json:"q"`       // empty lists the current exceptions, or every entry of the short lists
	Include []int         `json:"include"` // ids listed with an empty query even without an exception
}

type searchRow struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Released string `json:"released"`
	Icon     string `json:"icon,omitempty"`
	Type     string `json:"type,omitempty"` // effects only: what carries the effect, names repeat across types
	Also     string `json:"also,omitempty"` // weapons only: the other weapons kept or removed with it
	Removed  bool   `json:"removed"`
	Override string `json:"override"` // "keep", "remove" or ""
}

func (s *server) handleState(w http.ResponseWriter, r *http.Request) {
	var resp stateResponse
	opts, err := s.store.Load()
	if err != nil {
		resp.ConfigError = err.Error()
		opts = s.store.Defaults()
	}
	resp.Options = opts.Normalized()
	resp.Updates = s.updates(resp.Options.Era)
	resp.Folders = s.folders
	if resp.View, err = s.view(resp.Options); err != nil {
		resp.ViewError = err.Error()
	}
	writeJSON(w, resp)
}

// handleOptions saves the options and returns what the main screen shows for them.
func (s *server) handleOptions(w http.ResponseWriter, r *http.Request) {
	var opts build.Options
	if !readJSON(w, r, &opts) || !checkOptions(w, opts) {
		return
	}
	if err := s.store.Save(opts); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	v, err := s.view(opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, v)
}

func (s *server) handleBuild(w http.ResponseWriter, r *http.Request) {
	var opts build.Options
	if !readJSON(w, r, &opts) || !checkOptions(w, opts) {
		return
	}
	if err := s.store.Save(opts); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.backend.Lock()
	start := time.Now()
	res, err := s.g.Build(opts)
	seconds := time.Since(start).Seconds()
	s.backend.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	resp := buildResponse{Bytes: res.Bytes, Seconds: seconds, OutPath: res.OutPath, Warnings: []string{}, Replaced: []string{}}
	if res.Replaced != nil {
		resp.Replaced = res.Replaced
	}
	if res.Plan != nil {
		resp.Warnings = append(resp.Warnings, res.Plan.Warnings...)
	}
	if resp.View, err = s.view(opts); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("the build finished, but reading it back failed: %w", err))
		return
	}
	writeJSON(w, resp)
}

func (s *server) handleUninstall(w http.ResponseWriter, r *http.Request) {
	var opts build.Options
	if !readJSON(w, r, &opts) || !checkOptions(w, opts) {
		return
	}
	s.backend.Lock()
	err := s.g.Clean(opts)
	s.backend.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	v, err := s.view(opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, v)
}

// handleSetAside moves another mod out of the output location so the build's files take effect.
func (s *server) handleSetAside(w http.ResponseWriter, r *http.Request) {
	var req setAsideRequest
	if !readJSON(w, r, &req) || !checkOptions(w, req.Options) {
		return
	}
	s.backend.Lock()
	dest, err := s.g.SetAside(req.Options, req.Name)
	s.backend.Unlock()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	v, err := s.view(req.Options)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, setAsideResponse{View: v, MovedTo: dest})
}

func (s *server) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if !readJSON(w, r, &req) || !checkOptions(w, req.Options) {
		return
	}
	plan, err := s.plan(req.Options)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	o := req.Options
	var (
		entries      []entry
		keep, remove []int
		removed      map[int]bool
		listAll      bool // short lists show every entry without a query
	)
	switch req.Kind {
	case "items":
		entries, keep, remove, removed = s.itemEntries, o.KeepItems, o.RemoveItems, plan.RemovedItems
	case "effects":
		entries, keep, remove, removed = s.effectEntries, o.KeepEffects, o.RemoveEffects, plan.RemovedEffects
	case "warpaints":
		entries, keep, remove, removed, listAll = s.paintEntries, o.KeepWarpaints, o.RemoveWarpaints, plan.RemovedWarpaints, true
	case "sheens":
		entries, keep, remove, removed, listAll = s.sheenEntries, o.KeepSheens, o.RemoveSheens, plan.RemovedSheens, true
	case "spells":
		entries, keep, remove, removed, listAll = s.spellEntries, o.KeepSpells, o.RemoveSpells, plan.RemovedSpells, true
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid kind %q", req.Kind))
		return
	}

	q := strings.ToLower(strings.TrimSpace(req.Query))
	var found []entry
	if q == "" && listAll {
		found = slices.Clone(entries)
		slices.SortStableFunc(found, compareEntries)
	} else if q == "" {
		for _, e := range entries {
			if slices.Contains(keep, e.id) || slices.Contains(remove, e.id) || slices.Contains(req.Include, e.id) {
				found = append(found, e)
			}
		}
		slices.SortStableFunc(found, compareEntries)
	} else {
		found = search(entries, q, searchLimit)
	}
	writeJSON(w, rows(found, keep, remove, removed))
}

// rows describes entries for the page: what a build does to each, and its exception if it has one.
func rows(found []entry, keep, remove []int, removed map[int]bool) []searchRow {
	out := make([]searchRow, 0, len(found))
	for _, e := range found {
		row := searchRow{ID: e.id, Name: e.name, Released: e.released, Icon: e.icon, Type: e.kind, Also: e.also, Removed: removed[e.id]}
		switch {
		case slices.Contains(keep, e.id): // keeping wins when an id is in both lists
			row.Override = "keep"
		case slices.Contains(remove, e.id):
			row.Override = "remove"
		}
		out = append(out, row)
	}
	return out
}

type entry struct {
	id       int
	name     string
	lower    string // lowercase text the search matches: the name, and for weapons the others sharing it
	released string
	icon     string
	slot     string // items: the schema's item slot
	kind     string // effects: "Hat", "Taunt", "Weapon" or "Eyes"
	also     string // weapons: the other weapons sharing its materials
}

var effectTypes = map[string]string{
	"cosmetic_unusual_effects": "Hat",
	"taunt_unusual_effects":    "Taunt",
	"weapon_unusual_effects":   "Weapon",
	"killstreak_eyeglows":      "Eyes",
}

func weaponEntry(w build.WeaponInfo) entry {
	// Search matches the weapon name, other weapons sharing its materials, and the classes that equip it.
	terms := make([]string, 0, 1+len(w.Also)+len(w.Classes))
	terms = append(terms, w.Name)
	terms = append(terms, w.Also...)
	terms = append(terms, w.Classes...)
	return entry{
		id:       w.DefIndex,
		name:     w.Name,
		lower:    strings.ToLower(strings.Join(terms, " / ")),
		released: w.Released,
		icon:     w.Icon,
		also:     strings.Join(w.Also, ", "),
	}
}

func compareEntries(a, b entry) int {
	if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
		return c
	}
	return a.id - b.id
}

// search returns the entries matching a lowercase query, best first: an exact name or id, then names
// starting with the query, then names with a word starting with it, then any other substring match.
func search(entries []entry, q string, limit int) []entry {
	id, idErr := strconv.Atoi(q)
	type ranked struct {
		entry
		rank int
	}
	var hits []ranked
	for _, e := range entries {
		rank := -1
		nameLower := strings.ToLower(e.name)
		switch at := strings.Index(e.lower, q); {
		case nameLower == q || e.lower == q || idErr == nil && e.id == id:
			rank = 0
		case at == 0:
			rank = 1
		case strings.Contains(e.lower, " "+q):
			rank = 2
		case at > 0:
			rank = 3
		}
		if rank >= 0 {
			hits = append(hits, ranked{e, rank})
		}
	}
	slices.SortStableFunc(hits, func(a, b ranked) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return compareEntries(a.entry, b.entry)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]entry, len(hits))
	for i, h := range hits {
		out[i] = h.entry
	}
	return out
}

// plan returns the plan for the options. The last one is kept: the exceptions view asks for the same
// plan on every keystroke of a search.
func (s *server) plan(opts build.Options) (*build.Plan, error) {
	key, err := json.Marshal(opts)
	if err != nil {
		return nil, err
	}
	s.backend.Lock()
	defer s.backend.Unlock()
	if s.lastPlan != nil && s.lastPlanKey == string(key) {
		return s.lastPlan, nil
	}
	p, err := s.g.Plan(opts)
	if err != nil {
		return nil, err
	}
	s.lastPlanKey, s.lastPlan = string(key), p
	return p, nil
}

// view plans the options and reads the status of the build at their output path.
func (s *server) view(opts build.Options) (*view, error) {
	plan, err := s.plan(opts)
	if err != nil {
		return nil, err
	}
	v := &view{Removes: removes(plan), HasParticles: plan.Systems > 0}

	// Skipped files are worth showing only when the other output would not skip them.
	if opts.Output != build.OutputPreloader && len(plan.Skipped) > 0 {
		alt := opts
		alt.Output = build.OutputPreloader
		s.backend.Lock()
		altPlan, err := s.g.Plan(alt)
		s.backend.Unlock()
		if err != nil {
			return nil, err
		}
		v.NeedsPreloader = len(altPlan.Skipped) < len(plan.Skipped)
	}

	s.backend.Lock()
	st, err := s.g.Status(opts)
	s.backend.Unlock()
	if err != nil {
		v.StatusError = err.Error()
	}
	v.OtherBuilds = []string{}
	if st != nil {
		v.OutPath = st.OutPath
		if st.OtherBuilds != nil {
			v.OtherBuilds = st.OtherBuilds
		}
		v.Installed = st.Exists
		v.Stale = st.Exists && st.Stale
		v.Changed = st.Exists && st.BuiltOptions != nil && !sameChoices(*st.BuiltOptions, opts)
	}

	// Without a location (no preloader found) there is nothing to compare; the status error says why.
	v.Others = []build.OtherMod{}
	if v.StatusError == "" {
		s.backend.Lock()
		others, err := s.g.OtherMods(opts)
		s.backend.Unlock()
		if err != nil {
			v.OthersError = err.Error()
		} else if others != nil {
			v.Others = others
		}
	}
	return v, nil
}

func removes(p *build.Plan) bool {
	// Only items with something to remove (a cosmetic, action item, festivizer or botkiller part) are listed.
	// The stat clock is a hidden path with no item, and Australiums are weapon models with no item either.
	if len(p.RemovedItems) > 0 || len(p.RemovedEffects) > 0 || p.Materials > 0 || p.HiddenPaths > 0 || p.Australiums > 0 {
		return true
	}
	for _, removed := range p.RemovedSpells {
		if removed {
			return true
		}
	}
	return false
}

// update is one choice for the era: a named update, or the saved date when it is not one.
type update struct {
	Date  string `json:"date"`
	Name  string `json:"name"`  // "" for a date that is not a named update
	Image bool   `json:"image"` // /api/update-image has a thumbnail for the date
	added
}

// added counts what an update brought that a build removes by era: what was released after the named
// update before it, up to its own date.
type added struct {
	Cosmetics   int `json:"cosmetics"`    // head and misc items
	ActionItems int `json:"action_items"` // action slot items
	Effects     int `json:"effects"`      // unusual effects
}

func (a added) any() bool { return a.Cosmetics+a.ActionItems+a.Effects > 0 }

// namedUpdateOf returns a function giving the first named update on or after a release date, or "" for
// an undated release or one after the newest named update.
func namedUpdateOf(named []eras.Update) func(released string) string {
	dates := make([]string, len(named))
	for i, u := range named {
		dates[i] = u.Date
	}
	slices.Sort(dates)
	return func(released string) string {
		if released == "" {
			return ""
		}
		if i, _ := slices.BinarySearch(dates, released); i < len(dates) {
			return dates[i]
		}
		return ""
	}
}

// addedByUpdate attributes every dated item and unusual effect to its named update (namedUpdateOf).
// Releases after the newest named update are only told apart by "Today".
func addedByUpdate(named []eras.Update, items []build.ItemInfo, effects []build.EffectInfo) map[string]added {
	updateOf := namedUpdateOf(named)
	out := map[string]added{}
	count := func(released string, add func(*added)) {
		date := updateOf(released)
		if date == "" {
			return
		}
		a := out[date]
		add(&a)
		out[date] = a
	}
	for _, it := range items {
		switch it.Slot {
		case "head", "misc":
			count(it.Released, func(a *added) { a.Cosmetics++ })
		case "action":
			count(it.Released, func(a *added) { a.ActionItems++ })
		}
	}
	for _, e := range effects {
		switch e.Group {
		case "cosmetic_unusual_effects", "taunt_unusual_effects", "weapon_unusual_effects":
			count(e.Released, func(a *added) { a.Effects++ })
		}
	}
	return out
}

// updates lists the named updates that added something a build removes by era, newest first, plus the
// first update as the oldest era and a saved era that is not otherwise listed.
func (s *server) updates(era string) []update {
	var named []eras.Update
	for i, u := range s.g.NamedUpdates() {
		if i == 0 || s.added[u.Date].any() || u.Date == era {
			named = append(named, u)
		}
	}
	if era != "" && !slices.ContainsFunc(named, func(u eras.Update) bool { return u.Date == era }) {
		named = append(named, eras.Update{Date: era})
	}
	slices.SortStableFunc(named, func(a, b eras.Update) int { return strings.Compare(b.Date, a.Date) })
	named = slices.CompactFunc(named, func(a, b eras.Update) bool { return a.Date == b.Date })

	out := make([]update, 0, len(named))
	for _, u := range named {
		_, err := updateArt.Open("updateart/" + u.Date + ".jpg")
		out = append(out, update{Date: u.Date, Name: u.Name, Image: err == nil, added: s.added[u.Date]})
	}
	return out
}

func (s *server) handleUpdateImage(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if !eras.ValidDate(date) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid date %q", date))
		return
	}
	data, err := updateArt.ReadFile("updateart/" + date + ".jpg")
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("no image for %s", date))
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(data)
}

// sameChoices reports whether two sets of options ask for the same build, ignoring exception list order,
// an unused era, how the location was written and whether older builds were replaced.
func sameChoices(a, b build.Options) bool {
	canon := func(o build.Options) build.Options {
		o = o.Normalized()
		o.OutPath, o.PreloaderPath = "", ""
		o.KeepOtherBuilds = false
		usesEra := false
		for _, f := range o.ModeFields() {
			usesEra = usesEra || *f.Mode == build.ModeEra
		}
		if !usesEra {
			o.Era = ""
		}
		for _, ids := range []*[]int{&o.KeepItems, &o.RemoveItems, &o.KeepEffects, &o.RemoveEffects, &o.KeepWarpaints,
			&o.RemoveWarpaints, &o.KeepSheens, &o.RemoveSheens, &o.KeepSpells, &o.RemoveSpells} {
			sorted := slices.Clone(*ids)
			slices.Sort(sorted)
			*ids = slices.Compact(sorted)
			if len(*ids) == 0 {
				*ids = nil
			}
		}
		return o
	}
	return reflect.DeepEqual(canon(a), canon(b))
}

func (s *server) handleIcon(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	size := 48
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 8 || n > 512 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid size %q", v))
			return
		}
		size = n
	}
	data, err := s.icons.png(path, size)
	switch {
	case errors.Is(err, errBadIconPath):
		writeError(w, http.StatusBadRequest, err)
		return
	case errors.Is(err, errNoIcon):
		writeError(w, http.StatusNotFound, err)
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(data)
}

// readJSON decodes the request body into v. On failure it writes the error response and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		return false
	}
	return true
}

// checkOptions validates options from the page. On failure it writes the error response and returns false.
func checkOptions(w http.ResponseWriter, o build.Options) bool {
	if err := validateOptions(o); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// validateOptions accepts what build.Options.Validate accepts, without empty modes or output: the page
// gets normalized options and always sends every value back.
func validateOptions(o build.Options) error {
	if err := o.Validate(); err != nil {
		return err
	}
	for _, f := range o.ModeFields() {
		if *f.Mode == "" {
			return fmt.Errorf("missing mode for %s", f.Name)
		}
	}
	if o.Output == "" {
		return errors.New("missing output")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

func writeError(w http.ResponseWriter, code int, err error) {
	data, _ := json.Marshal(map[string]string{"error": err.Error()}) // a map of strings always marshals
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(data)
}
