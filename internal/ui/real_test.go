package ui

import (
	"fmt"
	"os"
	"testing"

	"tfsweep/internal/build"
	"tfsweep/internal/preview"
	"tfsweep/internal/ui/fakegame"
)

// TestRealGame runs the read-only endpoints against the installed game. Options are kept in memory and
// nothing is built, so neither the user's config nor the game directory is written.
func TestRealGame(t *testing.T) {
	tfDir := os.Getenv("TFSWEEP_TF")
	if tfDir == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	g, err := build.LoadGame(tfDir)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	opts := build.DefaultOptions()
	opts.OutPath = t.TempDir() + string(os.PathSeparator) + "tfsweep.vpk" // never look at the user's own build
	store := &fakegame.Store{Saved: &opts}
	s, err := newServer(g, Store{Load: store.Load, Save: store.Save, Defaults: build.DefaultOptions}, testHost)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	e := &testEnv{s: s, store: store}

	st := decode[stateResponse](t, e.do(t, "GET", "/api/state", nil))
	if st.ViewError != "" || st.View == nil || len(st.Updates) < 50 {
		t.Fatalf("state: view error %q, view %+v, %d updates", st.ViewError, st.View, len(st.Updates))
	}
	if !st.View.Removes || st.View.Installed {
		t.Errorf("view = %+v", st.View)
	}
	if newest := st.Updates[0]; !newest.Image {
		t.Errorf("newest update %+v has no thumbnail", newest)
	}

	opts.Era = "2010-09-30"
	opts.Cosmetics = build.ModeEra
	opts.CosmeticEffects, opts.TauntEffects, opts.WeaponEffects = build.ModeAll, build.ModeAll, build.ModeAll
	opts.Warpaints, opts.KillstreakEyes = build.ModeAll, true
	v := decode[view](t, e.do(t, "POST", "/api/options", opts))
	if !v.Removes {
		t.Errorf("view = %+v", v)
	}
	t.Logf("needs preloader: %v", v.NeedsPreloader)

	rows := searchRows(t, e, searchRequest{Options: opts, Kind: "items", Query: "bill's hat"})
	if len(rows) == 0 || rows[0].Name != "Bill's Hat" || rows[0].Removed || rows[0].Icon == "" {
		t.Errorf("q=bill's hat: %+v", rows)
	}
	if w := e.do(t, "GET", "/api/icon?size=64&path="+rows[0].Icon, nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("icon: status %d", w.Code)
	}
	// Every item and effect is in exactly one folder.
	var inFolders, effects int
	for _, f := range st.Folders {
		inFolders += f.Items
		effects += f.Effects
	}
	if len(st.Folders) < 50 || inFolders != len(e.s.itemEntries) || effects != len(e.s.effectEntries) {
		t.Errorf("%d folders hold %d items and %d effects, want %d and %d", len(st.Folders), inFolders, effects, len(e.s.itemEntries), len(e.s.effectEntries))
	}
	sections := decode[[]folderSection](t, e.do(t, "POST", "/api/folder", folderRequest{Options: opts, Kind: "items", Date: "2010-09-30"}))
	if len(sections) == 0 || sections[0].Title != "Cosmetics" || len(sections[0].Rows) == 0 {
		t.Errorf("Mann-Conomy Update folder = %+v", sections)
	}

	rows = searchRows(t, e, searchRequest{Options: opts, Kind: "effects", Query: "burning flames"})
	if len(rows) == 0 || !rows[0].Removed || rows[0].Type != "Hat" {
		t.Errorf("q=burning flames: %+v", rows)
	}

	b := decode[preview.EffectBundle](t, e.do(t, "GET", fmt.Sprintf("/api/effect?id=%d", rows[0].ID), nil))
	if b.Systems[b.Root] == nil || len(b.Materials) == 0 {
		t.Fatalf("effect %d: %+v", rows[0].ID, b)
	}
	for ref, m := range b.Materials {
		if m.File == "" {
			continue
		}
		if w := e.do(t, "GET", m.File, nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("sprite of %s: status %d", ref, w.Code)
		}
	}
}
