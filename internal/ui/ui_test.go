package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/eras"
	"tfsweep/internal/ui/fakegame"
)

const testHost = "127.0.0.1:41234"

type testEnv struct {
	s     *server
	game  *fakegame.Game
	store *fakegame.Store
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	updates := []eras.Update{
		{Date: "2007-10-10", Name: "Launch"},
		{Date: "2008-02-14", Name: "Patch"},
		{Date: "2010-09-30", Name: "Mann-Conomy Update"},
		{Date: "2010-10-01", Name: "Quiet Update"}, // added nothing a build removes
	}
	items := []build.ItemInfo{
		{DefIndex: 30, Name: "Ghastly Gibus", Released: "2008-10-29", Slot: "head", Icon: "backpack/player/items/all_class/all_domination_b"},
		{DefIndex: 116, Name: "Ghastlier Gibus", Released: "2010-10-27", Slot: "head"},
		{DefIndex: 126, Name: "Bill's Hat", Released: "2009-11-02", Slot: "head"},
		{DefIndex: 489, Name: "Power Up Canteen", Released: "2011-07-20", Slot: "action"},
		{DefIndex: 9999, Name: "Mystery Hat", Slot: "misc", Classes: []string{"soldier"}},
		{DefIndex: 13, Name: "Scattergun", Released: "2007-10-10", Slot: "primary"},
		{DefIndex: 5000, Name: "Hat of Cards", Released: "2012-06-27", Slot: "misc"},
		{DefIndex: 5001, Name: "A Hat to Kill For", Released: "2015-12-17", Slot: "head"},
		{DefIndex: 5002, Name: "Chattering Teeth", Released: "2013-10-29", Slot: "misc"},
		{DefIndex: 965, Name: "Silver Botkiller Rocket Launcher Mk.I", Released: "2013-05-17", Slot: "primary"},
	}
	effects := []build.EffectInfo{
		{ID: 13, Name: "Burning Flames", Group: "cosmetic_unusual_effects", Released: "2010-09-30"},
		{ID: 3001, Name: "Showstopper", Group: "taunt_unusual_effects", Released: "2014-12-08"},
	}
	updates = append(updates, eras.Update{Date: "2011-06-23", Name: "Uber Update"})
	g := fakegame.New(11278981, updates, items, effects)
	g.Festive[13] = true
	g.Botkiller[965] = true
	g.SharedPaths["models/player/items/all_class/ghostly_gibus.mdl"] = []int{30, 116}
	store := &fakegame.Store{}
	s, err := newServer(g, Store{
		Load:     store.Load,
		Save:     store.Save,
		Defaults: fakegame.DefaultOptions,
	}, testHost)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.close() })
	return &testEnv{s: s, game: g, store: store}
}

// do sends a request with the session cookie.
func (e *testEnv) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, "http://"+testHost+path, r)
	req.AddCookie(&http.Cookie{Name: e.s.cookie, Value: e.s.token})
	w := httptest.NewRecorder()
	e.s.ServeHTTP(w, req)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", w.Body.String(), err)
	}
	return v
}

func TestTokenAndHost(t *testing.T) {
	e := newTestEnv(t)
	serve := func(req *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		e.s.ServeHTTP(w, req)
		return w
	}

	// No token, wrong token, wrong cookie.
	if w := serve(httptest.NewRequest("GET", "http://"+testHost+"/api/state", nil)); w.Code != http.StatusForbidden {
		t.Errorf("no token: status %d", w.Code)
	}
	if w := serve(httptest.NewRequest("GET", "http://"+testHost+"/?token=nope", nil)); w.Code != http.StatusForbidden {
		t.Errorf("wrong token: status %d", w.Code)
	}
	req := httptest.NewRequest("GET", "http://"+testHost+"/api/state", nil)
	req.AddCookie(&http.Cookie{Name: e.s.cookie, Value: strings.Repeat("0", 64)})
	if w := serve(req); w.Code != http.StatusForbidden {
		t.Errorf("wrong cookie: status %d", w.Code)
	}

	// Another Host (DNS rebinding) is rejected even with the token.
	for _, host := range []string{"localhost:41234", "evil.example:41234", "127.0.0.1:1"} {
		req := httptest.NewRequest("GET", "http://"+host+"/?token="+e.s.token, nil)
		if w := serve(req); w.Code != http.StatusForbidden {
			t.Errorf("host %s: status %d", host, w.Code)
		}
	}

	// The token on the first load sets the cookie and redirects to the clean URL.
	w := serve(httptest.NewRequest("GET", "http://"+testHost+"/?token="+e.s.token, nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("first load: status %d, location %q", w.Code, w.Header().Get("Location"))
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != e.s.token || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie = %+v", cookies)
	}

	page := e.do(t, "GET", "/", nil)
	if page.Code != http.StatusOK {
		t.Fatalf("page: status %d", page.Code)
	}
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}
	checkPage(t, e, page.Body.String())

	if w := serve(httptest.NewRequest("GET", "http://"+testHost+"/api/state?token="+e.s.token, nil)); w.Code != http.StatusOK {
		t.Errorf("token query on API: status %d", w.Code)
	}
}

// checkPage checks the page and the files it loads. On a checkout where the page was never built
// (go generate ./internal/ui), the server says so instead.
func checkPage(t *testing.T, e *testEnv, page string) {
	t.Helper()
	if _, err := distFiles.Open("web/dist/index.html"); err != nil {
		if !strings.Contains(page, "go generate ./internal/ui") {
			t.Errorf("page without a build = %q", page)
		}
		if w := e.do(t, "GET", "/assets/index.js", nil); w.Code != http.StatusNotFound {
			t.Errorf("asset without a build: status %d", w.Code)
		}
		return
	}
	if !strings.Contains(page, `<div id="root">`) {
		t.Errorf("page = %q", page)
	}
	// The page must not need more than the policy allows: scripts and styles are files of this server.
	if strings.Contains(page, "<style") || strings.Contains(page, "<script>") {
		t.Errorf("page has inline code: %q", page)
	}
	assets := regexp.MustCompile(`(?:src|href)="(/[^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(assets) < 3 {
		t.Fatalf("page should load a script, a style sheet and an icon: %q", page)
	}
	for _, m := range assets {
		if w := e.do(t, "GET", m[1], nil); w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Errorf("%s: status %d", m[1], w.Code)
		}
	}
	// Files of the build that the page does not use are not served.
	if w := e.do(t, "GET", "/.gitkeep", nil); w.Code != http.StatusNotFound {
		t.Errorf("/.gitkeep: status %d", w.Code)
	}
}

func TestState(t *testing.T) {
	e := newTestEnv(t)
	e.game.SetBuilt(11000000, fakegame.DefaultOptions())
	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	if len(st.Updates) != 3 || st.Updates[0].Name != "Uber Update" || st.Updates[2].Name != "Launch" {
		t.Errorf("updates should be the named updates, newest first: %+v", st.Updates)
	}
	if st.Options.Era != fakegame.DefaultOptions().Era {
		t.Errorf("options = %+v", st.Options)
	}
	v := st.View
	if v == nil || !v.Installed || !v.Stale || v.Changed || v.OutPath == "" {
		t.Fatalf("view = %+v", v)
	}
	if !v.Removes {
		t.Errorf("the default options remove something: view = %+v", v)
	}
}

func TestUpdates(t *testing.T) {
	e := newTestEnv(t)
	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	// Each update counts what came out since the named update before it; the Quiet Update added nothing
	// and is left out, but Launch stays as the oldest era. The canteen came after the last update.
	want := []update{
		{Date: "2011-06-23", Name: "Uber Update", Image: true, added: added{Cosmetics: 1}},
		{Date: "2010-09-30", Name: "Mann-Conomy Update", Image: true, added: added{Cosmetics: 2, Effects: 1}},
		{Date: "2007-10-10", Name: "Launch", Image: true},
	}
	if !slices.Equal(st.Updates, want) {
		t.Errorf("updates = %+v, want %+v", st.Updates, want)
	}

	opts := fakegame.DefaultOptions()
	opts.Era = "2010-10-01"
	decode[view](t, e.do(t, "POST", "/api/options", opts))
	st = decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	if len(st.Updates) != 4 || st.Updates[1] != (update{Date: "2010-10-01", Name: "Quiet Update"}) {
		t.Errorf("updates with a quiet saved update = %+v", st.Updates)
	}

	// A saved era that is not a named update is listed by date, without a name or a thumbnail.
	opts.Era = "2009-12-18"
	decode[view](t, e.do(t, "POST", "/api/options", opts))
	st = decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	if len(st.Updates) != 4 || st.Updates[2] != (update{Date: "2009-12-18"}) {
		t.Errorf("updates with a saved date = %+v", st.Updates)
	}
}

func TestUpdateImage(t *testing.T) {
	e := newTestEnv(t)
	w := e.do(t, "GET", "/api/update-image?date=2010-09-30", nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	if cfg, err := jpeg.DecodeConfig(w.Body); err != nil || cfg.Width > 144 || cfg.Height > 96 {
		t.Errorf("thumbnail = %+v, %v", cfg, err)
	}
	for path, code := range map[string]int{
		"/api/update-image?date=2011-06-24":         http.StatusNotFound, // no update that day
		"/api/update-image?date=../ui":              http.StatusBadRequest,
		"/api/update-image?date=2010-09-30.jpg":     http.StatusBadRequest,
		"/api/update-image":                         http.StatusBadRequest,
		"/api/update-image?date=2010-09-30&token=x": http.StatusForbidden,
	} {
		if w := e.do(t, "GET", path, nil); w.Code != code {
			t.Errorf("%s: status %d, want %d", path, w.Code, code)
		}
	}
	req := httptest.NewRequest("GET", "http://"+testHost+"/api/update-image?date=2010-09-30", nil)
	rec := httptest.NewRecorder()
	e.s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("without the cookie: status %d", rec.Code)
	}
}

// Every named update of the shipped data has a thumbnail, and every thumbnail belongs to one.
func TestUpdateArtMatchesNamedUpdates(t *testing.T) {
	data, err := eras.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	for _, u := range data.Named() {
		named[u.Date+".jpg"] = true
	}
	files, err := updateArt.ReadDir("updateart")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !named[f.Name()] {
			t.Errorf("%s is not a named update", f.Name())
		}
		delete(named, f.Name())
	}
	for name := range named {
		t.Logf("no thumbnail for %s (run tools/genthumbs)", name)
	}
}

func TestStateReportsConfigError(t *testing.T) {
	e := newTestEnv(t)
	e.s.store.Load = func() (build.Options, error) { return build.Options{}, io.ErrUnexpectedEOF }
	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	if st.ConfigError == "" || st.Options.Output != build.OutputCustom {
		t.Errorf("config error %q, options %+v", st.ConfigError, st.Options)
	}
}

func TestStateFillsEmptyModes(t *testing.T) {
	e := newTestEnv(t)
	e.s.store.Load = func() (build.Options, error) { return build.Options{Cosmetics: build.ModeAll}, nil }
	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	o := st.Options
	if o.Cosmetics != build.ModeAll || o.ActionItems != build.ModeOff || o.TauntEffects != build.ModeOff || o.Output != build.OutputCustom {
		t.Errorf("options = %+v", o)
	}
}

func TestRemoves(t *testing.T) {
	e := newTestEnv(t)
	nothing := build.Options{}.Normalized() // every mode off, custom output
	cases := map[string]func(o *build.Options){
		"cosmetics":   func(o *build.Options) { o.Cosmetics = build.ModeAll },
		"one item":    func(o *build.Options) { o.RemoveItems = []int{126} },
		"effects":     func(o *build.Options) { o.TauntEffects = build.ModeAll },
		"war paints":  func(o *build.Options) { o.Warpaints = build.ModeAll },
		"action item": func(o *build.Options) { o.ActionItems = build.ModeAll },
		"botkillers":  func(o *build.Options) { o.Botkillers = build.ModeAll },
		"spells":      func(o *build.Options) { o.HalloweenSpells = build.ModeAll },
		"stat clocks": func(o *build.Options) { o.StatClocks = true },
		"australiums": func(o *build.Options) { o.Australiums = true },
	}
	if v := decode[view](t, e.do(t, "POST", "/api/options", nothing)); v.Removes {
		t.Errorf("options that keep everything: view = %+v", v)
	}
	// "Newer" with today as the era removes nothing either.
	today := nothing
	today.Cosmetics = build.ModeEra
	if v := decode[view](t, e.do(t, "POST", "/api/options", today)); v.Removes {
		t.Errorf("cosmetics newer than today: view = %+v", v)
	}
	for name, change := range cases {
		opts := nothing
		change(&opts)
		if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); !v.Removes {
			t.Errorf("%s: view = %+v", name, v)
		}
	}
}

func TestInvalidOptions(t *testing.T) {
	e := newTestEnv(t)
	bad := fakegame.DefaultOptions()
	bad.Cosmetics = "some"
	badEra := fakegame.DefaultOptions()
	badEra.Era = "2010-13-01"
	badOut := fakegame.DefaultOptions()
	badOut.Output = "zip"
	badSpells := fakegame.DefaultOptions()
	badSpells.HalloweenSpells = "some"
	noFestivizers := fakegame.DefaultOptions()
	noFestivizers.Festivizers = ""
	for name, body := range map[string]any{
		"mode":          bad,
		"spells mode":   badSpells,
		"missing mode":  noFestivizers,
		"boolean mode":  map[string]any{"festivizers": true},
		"era":           badEra,
		"output":        badOut,
		"unknown field": map[string]any{"era": "", "colour": "red"},
		"not json":      "nope",
	} {
		for _, path := range []string{"/api/options", "/api/build", "/api/uninstall"} {
			if w := e.do(t, "POST", path, body); w.Code != http.StatusBadRequest {
				t.Errorf("%s %s: status %d", name, path, w.Code)
			}
		}
		if w := e.do(t, "POST", "/api/search", map[string]any{"options": body, "kind": "items"}); w.Code != http.StatusBadRequest {
			t.Errorf("%s /api/search: status %d", name, w.Code)
		}
	}
	if w := e.do(t, "POST", "/api/search", searchRequest{Options: fakegame.DefaultOptions(), Kind: "hats"}); w.Code != http.StatusBadRequest {
		t.Errorf("bad kind: status %d", w.Code)
	}
	if e.store.Saves != 0 || e.game.Builds != 0 || e.game.Cleans != 0 {
		t.Errorf("invalid options reached the backend: saves %d builds %d cleans %d", e.store.Saves, e.game.Builds, e.game.Cleans)
	}
}

func TestOptionsSaveAndView(t *testing.T) {
	e := newTestEnv(t)
	opts := fakegame.DefaultOptions()
	opts.Era = "2008-02-14"
	opts.RemoveItems = []int{126}
	opts.Output = build.OutputPreloader
	opts.PreloaderPath = `D:\Preloader`
	opts.PatchNames = true
	v := decode[view](t, e.do(t, "POST", "/api/options", opts))
	mods := filepath.Join(`D:\Preloader`, "userdata", "data", "mods")
	if v.Installed || v.Stale || v.Changed || v.OutPath != mods || !v.Removes {
		t.Errorf("view = %+v", v)
	}
	if !slices.Equal(e.game.LastPlan.RemoveItems, []int{126}) {
		t.Errorf("backend planned %+v", e.game.LastPlan)
	}
	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	if st.Options.Era != "2008-02-14" || !slices.Equal(st.Options.RemoveItems, []int{126}) ||
		st.Options.Output != build.OutputPreloader || st.Options.PreloaderPath != `D:\Preloader` {
		t.Errorf("reloaded options = %+v", st.Options)
	}
	// Engine-facing fields the UI never shows survive the round trip.
	if !st.Options.PatchNames {
		t.Error("patch_names was lost")
	}
}

func TestOtherModsAndSetAside(t *testing.T) {
	e := newTestEnv(t)
	e.game.Others = []build.OtherMod{
		{Name: "addons/NoHats", Title: "No Hats Mod", Shared: 300, Example: "models/a.mdl"},
		{Name: "particles/Toon_Pack", Title: "Toon_Pack", Shared: 1, Example: "particles/taunt_fx.pcf", Managed: true},
	}
	opts := fakegame.DefaultOptions()
	opts.Output = build.OutputPreloader
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); len(v.Others) != 2 || v.Others[0].Title != "No Hats Mod" {
		t.Fatalf("view others = %+v", v.Others)
	}
	resp := decode[setAsideResponse](t, e.do(t, "POST", "/api/set-aside", setAsideRequest{Options: opts, Name: "addons/NoHats"}))
	if resp.MovedTo == "" || len(resp.View.Others) != 1 {
		t.Errorf("set aside response = %+v", resp)
	}
	if w := e.do(t, "POST", "/api/set-aside", setAsideRequest{Options: opts, Name: "particles/Toon_Pack"}); w.Code != http.StatusInternalServerError {
		t.Errorf("set aside of a managed mod: status %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/set-aside", map[string]any{"options": opts, "name": "x", "extra": 1}); w.Code != http.StatusBadRequest {
		t.Errorf("unknown field: status %d", w.Code)
	}
}

func TestReplaceOtherBuilds(t *testing.T) {
	e := newTestEnv(t)
	old := []string{`C:\TF2\tf\custom\tfsweep-old.vpk`, `C:\Preloader\mods\addons\tfsweep`}
	e.game.OtherBuilds = slices.Clone(old)
	opts := fakegame.DefaultOptions()
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); !slices.Equal(v.OtherBuilds, old) {
		t.Fatalf("view other builds = %v", v.OtherBuilds)
	}
	opts.KeepOtherBuilds = true
	resp := decode[buildResponse](t, e.do(t, "POST", "/api/build", opts))
	if len(resp.Replaced) != 0 || !slices.Equal(resp.View.OtherBuilds, old) {
		t.Errorf("kept: replaced %v, view %v", resp.Replaced, resp.View.OtherBuilds)
	}
	opts.KeepOtherBuilds = false
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); v.Changed {
		t.Error("replacing older builds or not is the same build")
	}
	resp = decode[buildResponse](t, e.do(t, "POST", "/api/build", opts))
	if !slices.Equal(resp.Replaced, old) || len(resp.View.OtherBuilds) != 0 {
		t.Errorf("replaced %v, view %v", resp.Replaced, resp.View.OtherBuilds)
	}
}

func TestNeedsPreloader(t *testing.T) {
	e := newTestEnv(t)
	e.game.Skipped = []build.SkippedFile{{Path: "particles/item_fx.pcf", Reason: "modified in place by another tool"}}
	opts := fakegame.DefaultOptions()
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); !v.NeedsPreloader || !v.HasParticles {
		t.Errorf("custom output with a skipped particle file: view = %+v", v)
	}
	opts.Output = build.OutputPreloader
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); v.NeedsPreloader {
		t.Errorf("preloader output: view = %+v", v)
	}
	// Without removed effects or spells nothing is skipped, so there is nothing to act on.
	opts.Output = build.OutputCustom
	opts.CosmeticEffects, opts.TauntEffects, opts.WeaponEffects, opts.KillstreakEyes = build.ModeOff, build.ModeOff, build.ModeOff, false
	opts.HalloweenSpells = build.ModeOff
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); v.NeedsPreloader || v.HasParticles {
		t.Errorf("no effects removed: view = %+v", v)
	}
}

func TestBuildAndUninstall(t *testing.T) {
	e := newTestEnv(t)
	e.game.BuildWarnings = []string{"something to know"}
	opts := fakegame.DefaultOptions()
	resp := decode[buildResponse](t, e.do(t, "POST", "/api/build", opts))
	if resp.Bytes == 0 || resp.OutPath == "" || !slices.Contains(resp.Warnings, "something to know") {
		t.Fatalf("build response = %+v", resp)
	}
	if resp.View == nil || !resp.View.Installed || resp.View.Stale || resp.View.Changed {
		t.Errorf("view after build = %+v", resp.View)
	}
	if e.store.Saves != 1 || e.game.Builds != 1 {
		t.Errorf("saves %d, builds %d", e.store.Saves, e.game.Builds)
	}

	// Other choices than the build's are reported; the order of the exception lists and an unused era are not.
	changed := opts
	changed.Warpaints = build.ModeOff
	if v := decode[view](t, e.do(t, "POST", "/api/options", changed)); !v.Installed || !v.Changed {
		t.Errorf("view with changed options = %+v", v)
	}
	same := opts
	same.KeepItems = []int{}
	if v := decode[view](t, e.do(t, "POST", "/api/options", same)); v.Changed {
		t.Errorf("view with equal options = %+v", v)
	}

	v := decode[view](t, e.do(t, "POST", "/api/uninstall", opts))
	if v.Installed || v.Changed || e.game.Cleans != 1 {
		t.Errorf("view after uninstall = %+v, cleans %d", v, e.game.Cleans)
	}
}

func TestSameChoices(t *testing.T) {
	a := fakegame.DefaultOptions()
	a.KeepItems, a.RemoveEffects = []int{3, 1, 2}, nil
	b := a
	b.KeepItems, b.RemoveEffects = []int{1, 2, 3, 3}, []int{}
	if !sameChoices(a, b) {
		t.Error("list order, duplicates and empty lists should not matter")
	}
	b.KeepItems = []int{1, 2}
	if sameChoices(a, b) {
		t.Error("another exception list is another build")
	}
	b = a
	b.Era = "2012-01-01"
	if sameChoices(a, b) {
		t.Error("the era matters while a category uses it")
	}
	a.Cosmetics, b.Cosmetics = build.ModeAll, build.ModeAll
	if !sameChoices(a, b) {
		t.Error("the era should not matter when no category uses it")
	}
}

func searchRows(t *testing.T, e *testEnv, req searchRequest) []searchRow {
	t.Helper()
	return decode[[]searchRow](t, e.do(t, "POST", "/api/search", req))
}

func rowIDs(rows []searchRow) []int {
	ids := make([]int, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func TestSearch(t *testing.T) {
	e := newTestEnv(t)
	opts := fakegame.DefaultOptions() // era 2010-09-30, cosmetics by era
	opts.KeepItems = []int{116}
	opts.RemoveItems = []int{126}
	opts.KeepEffects = []int{13}

	// An empty query lists the exceptions, by name, plus the ids the page asks to keep listed.
	rows := searchRows(t, e, searchRequest{Options: opts, Kind: "items"})
	if !slices.Equal(rowIDs(rows), []int{126, 116}) {
		t.Fatalf("exceptions = %+v", rows)
	}
	if rows[0].Override != "remove" || !rows[0].Removed || rows[0].Released != "2009-11-02" {
		t.Errorf("Bill's Hat row = %+v", rows[0])
	}
	if rows[1].Override != "keep" || rows[1].Removed {
		t.Errorf("Ghastlier Gibus row = %+v", rows[1])
	}
	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "items", Include: []int{30}})
	if !slices.Equal(rowIDs(rows), []int{126, 116, 30}) || rows[2].Override != "" || rows[2].Icon == "" {
		t.Errorf("exceptions with include = %+v", rows)
	}

	// A query ranks names starting with it, then words starting with it, then other matches.
	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "items", Query: " HAT "})
	if !slices.Equal(rowIDs(rows), []int{5000, 5001, 126, 9999, 5002}) {
		t.Errorf("q=hat: %v", rowIDs(rows))
	}
	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "items", Query: "126"})
	if len(rows) != 1 || rows[0].Name != "Bill's Hat" {
		t.Errorf("q=126: %+v", rows)
	}
	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "items", Query: "zzz"})
	if rows == nil || len(rows) != 0 {
		t.Errorf("no match should be an empty list, got %+v", rows)
	}

	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "effects", Query: "flames"})
	if len(rows) != 1 || rows[0].ID != 13 || rows[0].Override != "keep" || rows[0].Removed || rows[0].Type != "Hat" {
		t.Errorf("effects q=flames: %+v", rows)
	}
	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "effects"})
	if !slices.Equal(rowIDs(rows), []int{13}) {
		t.Errorf("effect exceptions = %+v", rows)
	}
}

func TestFolders(t *testing.T) {
	e := newTestEnv(t)
	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	// Each item and effect is filed under the first named update on or after its release; undated ones and
	// those after the newest update go last. Updates that added nothing have no folder.
	want := []folder{
		{Date: "2011-06-23", Name: "Uber Update", Image: true, Items: 1},
		{Date: "2010-09-30", Name: "Mann-Conomy Update", Image: true, Items: 2, Effects: 1},
		{Date: "2007-10-10", Name: "Launch", Image: true, Items: 1},
		{Date: otherFolder, Name: "Other", Items: 6, Effects: 1},
	}
	if !slices.Equal(st.Folders, want) {
		t.Errorf("folders = %+v, want %+v", st.Folders, want)
	}

	opts := fakegame.DefaultOptions()
	opts.RemoveItems = []int{126}
	sections := func(kind, date string) []folderSection {
		t.Helper()
		return decode[[]folderSection](t, e.do(t, "POST", "/api/folder", folderRequest{Options: opts, Kind: kind, Date: date}))
	}
	got := sections("items", "2010-09-30")
	if len(got) != 1 || got[0].Title != "Cosmetics" || got[0].Kind != "items" || !slices.Equal(rowIDs(got[0].Rows), []int{126, 30}) {
		t.Fatalf("Mann-Conomy Update items = %+v", got)
	}
	if r := got[0].Rows[0]; r.Override != "remove" || !r.Removed {
		t.Errorf("Bill's Hat row = %+v", r)
	}
	got = sections("effects", "2010-09-30")
	if len(got) != 1 || got[0].Title != "Hat effects" || got[0].Kind != "effects" || !slices.Equal(rowIDs(got[0].Rows), []int{13}) {
		t.Errorf("Mann-Conomy Update effects = %+v", got)
	}
	titles := func(got []folderSection) []string {
		var out []string
		for _, s := range got {
			out = append(out, s.Title)
		}
		return out
	}
	got = sections("items", otherFolder)
	if !slices.Equal(titles(got), []string{"Cosmetics", "Action items", "Weapons"}) ||
		!slices.Equal(rowIDs(got[0].Rows), []int{5001, 5002, 5000, 9999}) || !slices.Equal(rowIDs(got[2].Rows), []int{965}) {
		t.Errorf("other folder items = %+v", got)
	}
	if got := sections("effects", otherFolder); !slices.Equal(titles(got), []string{"Taunt effects"}) {
		t.Errorf("other folder effects = %+v", got)
	}
	if got := sections("items", "2010-10-01"); got == nil || len(got) != 0 {
		t.Errorf("an update without a folder should be an empty list, got %+v", got)
	}
	if w := e.do(t, "POST", "/api/folder", folderRequest{Options: opts, Kind: "items", Date: "../x"}); w.Code != http.StatusBadRequest {
		t.Errorf("invalid date: status %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/folder", folderRequest{Options: opts, Kind: "spells", Date: "2010-09-30"}); w.Code != http.StatusBadRequest {
		t.Errorf("invalid kind: status %d", w.Code)
	}
}

func TestSearchWeaponsAndSpells(t *testing.T) {
	e := newTestEnv(t)
	opts := fakegame.DefaultOptions() // war paints, sheens and spells removed
	opts.KeepWarpaints = []int{18}
	opts.Warpaints = build.ModeAll

	// The short lists show every entry without a query, by name; war paints only weapons that take them.
	rows := searchRows(t, e, searchRequest{Options: opts, Kind: "warpaints"})
	if !slices.Equal(rowIDs(rows), []int{228, 21, 18, 13}) {
		t.Fatalf("war paints = %+v", rows)
	}
	if r := rows[2]; r.Name != "Rocket Launcher" || r.Override != "keep" || r.Removed || r.Released != "2015-07-02" {
		t.Errorf("rocket launcher row = %+v", r)
	}
	if r := rows[1]; r.Also != "" || !r.Removed || r.Override != "" || r.Released != "2015-07-02" {
		t.Errorf("flame thrower warpaint row = %+v", r)
	}
	// Weapons are found by class name too.
	if rows := searchRows(t, e, searchRequest{Options: opts, Kind: "warpaints", Query: "pyro"}); !slices.Equal(rowIDs(rows), []int{21}) {
		t.Errorf("q=pyro: %+v", rows)
	}
	// A sheen weapon is found by the other weapons sharing its sheen materials.
	if rows := searchRows(t, e, searchRequest{Options: opts, Kind: "sheens", Query: "backburner"}); !slices.Equal(rowIDs(rows), []int{21}) {
		t.Errorf("q=backburner: %+v", rows)
	}
	if rows := searchRows(t, e, searchRequest{Options: opts, Kind: "sheens"}); len(rows) != 6 {
		t.Errorf("sheens = %+v", rows)
	}

	opts.HalloweenSpells = build.ModeOff
	opts.RemoveSpells = []int{1009}
	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "spells"})
	if !slices.Equal(rowIDs(rows), []int{1009, 1005, 1008}) || !rows[0].Removed || rows[0].Override != "remove" || rows[1].Removed {
		t.Errorf("spells = %+v", rows)
	}
	if v := decode[view](t, e.do(t, "POST", "/api/options", opts)); !v.Removes {
		t.Errorf("one spell removed: view = %+v", v)
	}
}

func TestSearchLimit(t *testing.T) {
	var entries []entry
	for i := range 200 {
		entries = append(entries, entry{id: i, name: "Hat", lower: "hat"})
	}
	if got := search(entries, "hat", searchLimit); len(got) != searchLimit || got[0].id != 0 {
		t.Errorf("%d results, first %+v", len(got), got[0])
	}
}

func TestIconErrors(t *testing.T) {
	e := newTestEnv(t)
	cases := map[string]int{
		"/api/icon?path=backpack/player/items/soldier/soldier_hat": http.StatusNotFound, // no game VPKs in the fake
		"/api/icon?path=../../secret":                              http.StatusBadRequest,
		"/api/icon?path=":                                          http.StatusBadRequest,
		"/api/icon?path=backpack/a&size=4":                         http.StatusBadRequest,
	}
	for path, code := range cases {
		if w := e.do(t, "GET", path, nil); w.Code != code {
			t.Errorf("%s: status %d, want %d", path, w.Code, code)
		}
	}
}

func TestMethodsAndRoutes(t *testing.T) {
	e := newTestEnv(t)
	if w := e.do(t, "GET", "/api/options", nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/options: status %d", w.Code)
	}
	for _, path := range []string{"/api/items", "/api/effects", "/api/plan", "/api/status", "/api/clean"} {
		if w := e.do(t, "POST", path, fakegame.DefaultOptions()); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status %d", path, w.Code)
		}
	}
	if w := e.do(t, "GET", "/nothing", nil); w.Code != http.StatusNotFound {
		t.Errorf("GET /nothing: status %d", w.Code)
	}
	if w := e.do(t, "POST", "/api/heartbeat", nil); w.Code != http.StatusNoContent {
		t.Errorf("heartbeat: status %d", w.Code)
	}
}

func TestHeartbeatStopsServer(t *testing.T) {
	e := newTestEnv(t)
	var stopped atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		e.s.watchHeartbeat(ctx, 80*time.Millisecond, 0, func() { stopped.Store(true) })
		close(done)
	}()

	time.Sleep(200 * time.Millisecond)
	if stopped.Load() {
		t.Fatal("stopped before any heartbeat")
	}
	for range 5 {
		e.do(t, "POST", "/api/heartbeat", nil)
		time.Sleep(30 * time.Millisecond)
	}
	if stopped.Load() {
		t.Fatal("stopped while heartbeats arrived")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("did not stop after heartbeats ended")
	}
	if !stopped.Load() {
		t.Fatal("watcher returned without stopping")
	}
}

func TestHeartbeatStartTimeout(t *testing.T) {
	e := newTestEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		e.s.watchHeartbeat(ctx, time.Minute, 150*time.Millisecond, func() { close(done) })
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop without a first heartbeat")
	}
}

func TestCheckLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:0":    true,
		"127.0.0.1:8080": true,
		"[::1]:0":        true,
		"0.0.0.0:0":      false,
		":8080":          false,
		"localhost:80":   false,
		"192.168.1.5:80": false,
	} {
		if err := checkLoopback(addr); (err == nil) != ok {
			t.Errorf("%s: err = %v", addr, err)
		}
	}
}
