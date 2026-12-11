package preview_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tfsweep/internal/build"
	"tfsweep/internal/preview"
)

// The game tests share one loaded Game; loading takes a few seconds.
var (
	gameOnce sync.Once
	gameVal  *build.Game
	gameErr  error
	gameTime time.Duration
)

// loadTestGame loads the game in TFSWEEP_TF, the tf folder of an installed TF2, or skips the test.
func loadTestGame(t *testing.T) *build.Game {
	t.Helper()
	dir := os.Getenv("TFSWEEP_TF")
	if dir == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	gameOnce.Do(func() {
		start := time.Now()
		gameVal, gameErr = build.LoadGame(dir)
		gameTime = time.Since(start)
	})
	if gameErr != nil {
		t.Fatal(gameErr)
	}
	return gameVal
}

// TestEffectPreviewsGame builds the preview of every effect in the installed game, and every sprite
// those previews use, and reports what failed.
func TestEffectPreviewsGame(t *testing.T) {
	game := loadTestGame(t)
	g := game.Previewer()
	t.Logf("LoadGame %v", gameTime)

	// One effect of each group, checked in detail: Burning Flames, Showstopper (RED), Hot and the
	// first killstreak eye glow.
	samples := map[int]string{13: "superrare_burning1", 3001: "utaunt_firework_teamcolor_red", 701: "weapon_unusual_hot_rocketlauncher", 2002: ""}
	for id, root := range samples {
		b, err := g.EffectBundle(id)
		if err != nil {
			t.Errorf("effect %d: %v", id, err)
			continue
		}
		if root != "" && b.Root != root {
			t.Errorf("effect %d: root %q, want %q", id, b.Root, root)
		}
		// A file modified in place may hold the effect hollowed, so only a stock file must have it.
		if !b.Modified && (b.Systems[b.Root] == nil || len(b.Materials) == 0) {
			t.Errorf("effect %d: root %q missing from %d systems, %d materials", id, b.Root, len(b.Systems), len(b.Materials))
		}
		t.Logf("effect %d: root %s from %s, %d systems, %d materials, modified %v", id, b.Root, b.File, len(b.Systems), len(b.Materials), b.Modified)
	}

	// Effects whose systems are in no particle file have nothing to draw in the game either.
	noSystems := map[int]bool{}
	for _, e := range g.Effects() {
		if len(e.Systems) == 0 {
			noSystems[e.ID] = true
		}
	}
	var (
		ok, failed       int
		byGroup          = map[string][2]int{} // group -> built, failed
		cold, slowest    time.Duration
		slowestID        int
		sprites          = map[string]bool{}
		missing, broken  = map[string]bool{}, map[string]string{}
		multiFile, files = 0, map[string]bool{}
		modified         []int
	)
	for _, e := range game.Effects() {
		start := time.Now()
		b, err := g.EffectBundle(e.ID)
		took := time.Since(start)
		counts := byGroup[e.Group]
		if err != nil {
			failed++
			counts[1]++
			byGroup[e.Group] = counts
			t.Logf("effect %d (%s, %s): %v", e.ID, e.Name, e.Group, err)
			if !noSystems[e.ID] || !errors.Is(err, preview.ErrUnknownEffect) {
				t.Errorf("effect %d has particle systems but no bundle", e.ID)
			}
			continue
		}
		ok++
		counts[0]++
		byGroup[e.Group] = counts
		cold += took
		if took > slowest {
			slowest, slowestID = took, e.ID
		}
		if _, err := json.Marshal(b); err != nil {
			t.Errorf("effect %d: %v", e.ID, err)
		}
		if len(g.SystemFiles(b.Root)) > 1 {
			multiFile++
		}
		if b.Modified {
			modified = append(modified, e.ID)
		}
		files[b.File] = true
		for ref, m := range b.Materials {
			switch {
			case m.Missing:
				missing[ref] = true
			case m.Error != "":
				broken[ref] = m.Error
			default:
				sprites[m.File] = true
			}
		}
	}
	t.Logf("bundles: %d of %d effects built, %d failed; by group (built, failed): %v", ok, ok+failed, failed, byGroup)
	t.Logf("first build per effect: %v on average, slowest %v (effect %d); %d particle files read", cold/time.Duration(max(ok, 1)), slowest, slowestID, len(files))
	t.Logf("roots defined in more than one particle file: %d; bundles from files modified in place: %d %v", multiFile, len(modified), modified)
	t.Logf("effects without any particle system in the game files: %v", slices.Sorted(maps.Keys(noSystems)))

	start := time.Now()
	for _, e := range game.Effects() {
		g.EffectBundle(e.ID)
	}
	t.Logf("cached build: %v per effect", time.Since(start)/time.Duration(len(game.Effects())))

	t.Logf("materials: %d with sprites, %d missing from the game %v, %d undecodable %v", len(sprites), len(missing), slices.Sorted(maps.Keys(missing)), len(broken), broken)
	start = time.Now()
	var spriteErrs []string
	var largest, total int
	var times []time.Duration
	for name := range sprites {
		one := time.Now()
		data, err := g.ParticleSprite(name)
		times = append(times, time.Since(one))
		if err != nil {
			spriteErrs = append(spriteErrs, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		largest = max(largest, len(data))
		total += len(data)
	}
	slices.Sort(times)
	t.Logf("sprites: %d rendered in %v (median %v, 90th percentile %v, slowest %v), PNGs %d bytes in all, largest %d, %d failed",
		len(sprites)-len(spriteErrs), time.Since(start), times[len(times)/2], times[len(times)*9/10], times[len(times)-1], total, largest, len(spriteErrs))
	for _, e := range spriteErrs {
		t.Error(e)
	}
	if _, err := g.ParticleSprite("../materials/x"); !errors.Is(err, preview.ErrBadSpriteName) {
		t.Errorf("traversal: %v", err)
	}
	if _, err := g.ParticleSprite("effects/no_such_sprite_here"); !errors.Is(err, preview.ErrNoSprite) {
		t.Errorf("unknown sprite: %v", err)
	}
	if _, err := g.EffectBundle(-1); !errors.Is(err, preview.ErrUnknownEffect) {
		t.Errorf("unknown effect: %v", err)
	}
}

// TestEffectPreviewParity compares bundles with the ones warpaint-viewer extracted offline.
// TFSWEEP_VIEWER_EFFECTS names the viewer's public/data/effects folder.
func TestEffectPreviewParity(t *testing.T) {
	viewerEffectsDir := os.Getenv("TFSWEEP_VIEWER_EFFECTS")
	if viewerEffectsDir == "" {
		t.Skip("TFSWEEP_VIEWER_EFFECTS is not set")
	}
	if _, err := os.Stat(viewerEffectsDir); err != nil {
		t.Skipf("no warpaint-viewer data: %v", err)
	}
	g := loadTestGame(t).Previewer()
	var index map[string]any
	readJSON(t, filepath.Join(viewerEffectsDir, "particles", "index.json"), &index)

	cases := []struct {
		file string
		id   int // 0 for Community Sparkle, which is not one of Effects
	}{
		{"unusuals/hot/c_rocketlauncher.json", 701},
		{"unusuals/isotope/c_rocketlauncher.json", 702},
		{"unusuals/cool/c_rocketlauncher.json", 703},
		{"unusuals/energy_orb/c_rocketlauncher.json", 704},
		{"unusuals/sparkle.json", 0},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			var want struct {
				Root    string         `json:"root"`
				Systems map[string]any `json:"systems"`
			}
			readJSON(t, filepath.Join(viewerEffectsDir, filepath.FromSlash(c.file)), &want)
			var b *preview.EffectBundle
			var err error
			if c.id == 0 {
				b, err = g.SystemBundle("community_sparkle")
			} else {
				b, err = g.EffectBundle(c.id)
			}
			if err != nil {
				t.Fatal(err)
			}
			if b.Root != want.Root {
				t.Errorf("root %q, want %q", b.Root, want.Root)
			}
			var got struct {
				Systems   map[string]any `json:"systems"`
				Materials map[string]any `json:"materials"`
			}
			data, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}

			diffs := compareJSON("systems", got.Systems, want.Systems)
			for ref, m := range got.Materials {
				entry, _ := m.(map[string]any)
				w, _ := index[ref].(map[string]any)
				if w == nil {
					diffs = append(diffs, fmt.Sprintf("materials[%q]: not in the viewer's index", ref))
					continue
				}
				// File names differ by design, so only whether there is a sprite is compared. Shading
				// beyond the viewer's index is newer than its data.
				for _, key := range []string{"repeatS", "repeatT", "noFrameBlend", "screenSize", "farFade", "ignoreZ", "gamma",
					"noVertexColor", "noVertexAlpha", "transform", "detail", "texture2", "frameRate"} {
					delete(entry, key)
				}
				if sheet, ok := entry["sheet"].(map[string]any); ok {
					sequences, _ := sheet["sequences"].([]any)
					for _, s := range sequences {
						if s, ok := s.(map[string]any); ok {
							delete(s, "times")
						}
					}
				}
				for _, e := range []map[string]any{entry, w} {
					if _, ok := e["file"]; ok {
						e["file"] = true
					}
					if e["shader"] == nil {
						delete(e, "shader")
					}
				}
				diffs = append(diffs, compareJSON(fmt.Sprintf("materials[%q]", ref), entry, w)...)
			}
			t.Logf("%s: %d systems, %d materials, from %s (modified %v)", b.Root, len(b.Systems), len(b.Materials), b.File, b.Modified)
			// The viewer's data is stock, so a modified file that differs cannot be judged against it.
			if b.Modified && len(diffs) > 0 {
				t.Skipf("%s was modified in place and differs from the viewer's stock data in %d places (first: %s); verify the game files in Steam to compare", b.File, len(diffs), diffs[0])
			}
			for _, d := range diffs {
				t.Error(d)
			}
		})
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// compareJSON lists the differences between two decoded JSON values. Numbers match within a relative
// tolerance of 1e-6; object key order does not matter, array order does.
func compareJSON(path string, got, want any) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %v, want an object", path, got)}
		}
		var diffs []string
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			gv, gok := g[k]
			wv, wok := w[k]
			p := path + "." + k
			switch {
			case !gok:
				diffs = append(diffs, fmt.Sprintf("%s: missing, want %s", p, short(wv)))
			case !wok:
				diffs = append(diffs, fmt.Sprintf("%s: extra %s", p, short(gv)))
			default:
				diffs = append(diffs, compareJSON(p, gv, wv)...)
			}
		}
		return diffs
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
		}
		var diffs []string
		for i := range w {
			diffs = append(diffs, compareJSON(fmt.Sprintf("%s[%d]", path, i), g[i], w[i])...)
		}
		return diffs
	case float64:
		g, ok := got.(float64)
		if !ok || math.Abs(g-w) > 1e-6*max(1, math.Abs(w)) {
			return []string{fmt.Sprintf("%s: got %s, want %v", path, short(got), w)}
		}
		return nil
	}
	if got != want {
		return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
	}
	return nil
}

func short(v any) string {
	data, _ := json.Marshal(v)
	s := string(data)
	if len(s) > 120 {
		s = s[:120] + "..."
	}
	return strings.TrimSpace(s)
}
