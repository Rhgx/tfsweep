package build

import (
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"tfsweep/internal/eras"
	"tfsweep/internal/kv"
	"tfsweep/internal/pcf"
	"tfsweep/internal/schema"
	"tfsweep/internal/steam"
	"tfsweep/internal/vmt"
	"tfsweep/internal/vpk"
)

const (
	itemsGamePath    = "scripts/items/items_game.txt"
	localizationPath = "resource/tf_english.txt"
	weaponSkinProxy  = "WeaponSkin"
	sheenProxy       = "AnimatedWeaponSheen"
	// Without the proxy the sheen tint keeps the material's own value (usually white), so the pass
	// itself is turned off as well.
	sheenPassParam = "$sheenPassEnabled"
)

// LoadGame reads the installed game in tfDir ("" finds it through Steam) and indexes its VPKs.
func LoadGame(tfDir string) (*Game, error) {
	if tfDir == "" {
		dir, err := steam.FindTF()
		if err != nil {
			return nil, err
		}
		tfDir = dir
	}
	patch, err := steam.PatchVersion(tfDir)
	if err != nil {
		return nil, err
	}
	g := &Game{tfDir: tfDir, patch: patch}
	for _, path := range steam.GameVPKs(tfDir) {
		a, err := vpk.Open(path)
		if err != nil {
			g.Close()
			return nil, err
		}
		g.archives = append(g.archives, a)
	}
	if len(g.archives) == 0 {
		return nil, fmt.Errorf("build: no game VPKs found in %s", tfDir)
	}
	g.hasFile = func(path string) bool { return g.archiveFor(path) != nil }

	var wg sync.WaitGroup
	var schemaErr, locErr, pcfErr, vmtErr error
	wg.Go(func() {
		data, err := os.ReadFile(filepath.Join(tfDir, filepath.FromSlash(itemsGamePath)))
		if err != nil {
			schemaErr = fmt.Errorf("build: %w", err)
			return
		}
		g.schema, schemaErr = schema.Load(data)
	})
	wg.Go(func() {
		data, err := os.ReadFile(filepath.Join(tfDir, filepath.FromSlash(localizationPath)))
		if err != nil {
			locErr = fmt.Errorf("build: %w", err)
			return
		}
		g.loc, locErr = schema.LoadLocalization(data)
	})
	wg.Go(func() { pcfErr = g.indexParticles() })
	wg.Go(func() { vmtErr = g.indexWeaponMaterials() })
	wg.Wait()
	if err := errors.Join(schemaErr, locErr, pcfErr, vmtErr); err != nil {
		g.Close()
		return nil, err
	}

	if g.eras, err = eras.Embedded(); err != nil {
		g.Close()
		return nil, err
	}
	if err := g.index(); err != nil {
		g.Close()
		return nil, err
	}
	if err := g.indexWeapons(); err != nil {
		g.Close()
		return nil, err
	}
	if err := g.indexAustralium(); err != nil {
		g.Close()
		return nil, err
	}
	g.preview = g.newPreviewer()
	return g, nil
}

// Close releases the game VPKs, and the HL2 VPKs opened for effect previews.
func (g *Game) Close() error {
	var errs []error
	if g.preview != nil {
		errs = append(errs, g.preview.Close())
	}
	for _, a := range g.archives {
		errs = append(errs, a.Close())
	}
	g.archives = nil
	return errors.Join(errs...)
}

// TFDir returns the game's tf directory.
func (g *Game) TFDir() string { return g.tfDir }

// PatchVersion returns the installed game's PatchVersion from steam.inf.
func (g *Game) PatchVersion() int { return g.patch }

// Updates returns every update and patch in the release data, oldest first.
func (g *Game) Updates() []eras.Update { return slices.Clone(g.eras.Updates) }

// NamedUpdates returns the major updates, oldest first.
func (g *Game) NamedUpdates() []eras.Update { return g.eras.Named() }

// Items returns every item a build can remove: head, misc and action items, and weapons with
// festivizer or botkiller parts, sorted by definition index.
func (g *Game) Items() []ItemInfo {
	out := make([]ItemInfo, 0, len(g.items))
	for _, it := range g.items {
		name := schema.Localize(g.loc, it.NameToken)
		if name == "" {
			name = it.Name
		}
		out = append(out, ItemInfo{
			DefIndex: it.DefIndex,
			Name:     name,
			Released: g.eras.Released[it.DefIndex],
			Slot:     it.Slot,
			Classes:  slices.Clone(it.Classes),
			Icon:     it.Icon,
		})
	}
	return out
}

// Effects returns the effects a build can remove (cosmetic, taunt and weapon unusuals and killstreak
// eyes) in schema order, with their English names.
func (g *Game) Effects() []EffectInfo {
	out := make([]EffectInfo, 0, len(g.effects))
	for _, e := range g.effects {
		out = append(out, EffectInfo{ID: e.ID, Name: e.DisplayName(g.loc), Group: e.Group, Released: g.eras.EffectReleased[e.ID]})
	}
	return out
}

// archiveFor returns the first game VPK holding path, like the game's search order, or nil.
func (g *Game) archiveFor(path string) *vpk.Archive {
	for _, a := range g.archives {
		if a.Has(path) {
			return a
		}
	}
	return nil
}

func (g *Game) readGameFile(path string) ([]byte, error) {
	a := g.archiveFor(path)
	if a == nil {
		return nil, fmt.Errorf("build: %s is not in the game VPKs", path)
	}
	return a.ReadFile(path)
}

// gameFiles returns every path with the given prefix and suffix in the game VPKs, each once, sorted.
func (g *Game) gameFiles(prefix, suffix string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range g.archives {
		for _, p := range a.Paths() {
			if strings.HasPrefix(p, prefix) && strings.HasSuffix(p, suffix) && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// parallel runs work for every path on a few goroutines and returns the errors joined.
func parallel(paths []string, work func(path string) error) error {
	var (
		mu   sync.Mutex
		errs []error
		next = make(chan string)
		wg   sync.WaitGroup
	)
	for range min(runtime.NumCPU(), 8) {
		wg.Go(func() {
			for p := range next {
				if err := work(p); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			}
		})
	}
	for _, p := range paths {
		next <- p
	}
	close(next)
	wg.Wait()
	return errors.Join(errs...)
}

// indexParticles records which particle files define each system, and which files were modified in
// place (their data no longer matches the CRC in the VPK tree). Files that do not parse go to brokenPCFs.
func (g *Game) indexParticles() error {
	files := g.gameFiles("particles/", ".pcf")
	var mu sync.Mutex
	g.systemFiles = map[string][]string{}
	g.modifiedPCFs = map[string]bool{}
	err := parallel(files, func(path string) error {
		a := g.archiveFor(path)
		data, err := a.ReadFile(path)
		if err != nil {
			return err
		}
		crc, _ := a.CRC(path)
		modified := crc32.ChecksumIEEE(data) != crc
		f, err := pcf.Parse(data)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			g.brokenPCFs = append(g.brokenPCFs, SkippedFile{Path: path, Reason: "cannot be read: " + err.Error()})
			return nil
		}
		if modified {
			g.modifiedPCFs[path] = true
		}
		for _, name := range f.SystemNames() {
			if !slices.Contains(g.systemFiles[name], path) {
				g.systemFiles[name] = append(g.systemFiles[name], path)
			}
		}
		return nil
	})
	for _, list := range g.systemFiles {
		slices.Sort(list)
	}
	slices.SortFunc(g.brokenPCFs, func(a, b SkippedFile) int { return strings.Compare(a.Path, b.Path) })
	return err
}

// nonWeaponMaterial reports whether a material draws menu items (War Paint tools and cases) or player
// cosmetics rather than weapons held in-game, so weapon rules leave them alone.
func nonWeaponMaterial(path string) bool {
	return strings.Contains(filepath.Base(path), "paintkit_tool") ||
		strings.HasPrefix(path, "materials/models/player/items/")
}

// indexWeaponMaterials finds every material with a WeaponSkin or AnimatedWeaponSheen proxy. Only files
// that mention a proxy name are parsed, so malformed materials are only reported when they could matter.
func (g *Game) indexWeaponMaterials() error {
	files := g.gameFiles("materials/", ".vmt")
	skinNeedle := []byte(strings.ToLower(weaponSkinProxy))
	sheenNeedle := []byte(strings.ToLower(sheenProxy))
	var mu sync.Mutex
	err := parallel(files, func(path string) error {
		data, err := g.readGameFile(path)
		if err != nil {
			return err
		}
		lower := bytes.ToLower(data)
		mayHaveSkin, mayHaveSheen := bytes.Contains(lower, skinNeedle), bytes.Contains(lower, sheenNeedle)
		if !mayHaveSkin && !mayHaveSheen {
			return nil
		}
		var hasSkin, hasSheen bool
		if mayHaveSkin {
			hasSkin, err = vmt.HasProxy(data, weaponSkinProxy)
		}
		if err == nil && mayHaveSheen {
			hasSheen, err = vmt.HasProxy(data, sheenProxy)
		}
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			g.badVMTs = append(g.badVMTs, path)
			return nil
		}
		if !nonWeaponMaterial(path) {
			if hasSkin {
				g.warpaints = append(g.warpaints, path)
			}
			if hasSheen {
				g.sheens = append(g.sheens, path)
			}
		}
		return nil
	})
	slices.Sort(g.warpaints)
	slices.Sort(g.sheens)
	slices.Sort(g.badVMTs)
	if err != nil {
		return err
	}
	return g.indexPaintStock()
}

// paintKitMaterialDir holds the materials some paint kits draw a weapon with instead of its own.
const paintKitMaterialDir = "materials/models/paintkits/"

// indexPaintStock maps each paint kit material to the stock material of the weapon it restyles. These
// keep their own glow, tint and reflections, so a removed paint is written as the stock material
// instead. A stock material without a sheen proxy is not used for one with a sheen proxy.
func (g *Game) indexPaintStock() error {
	isPaint, isSheen := toStringSet(g.warpaints), toStringSet(g.sheens)
	g.paintStock = map[string]string{}
	for _, p := range g.warpaints {
		if !strings.HasPrefix(p, paintKitMaterialDir) {
			continue
		}
		data, err := g.readGameFile(p)
		if err != nil {
			return err
		}
		root, err := kv.Parse(data)
		if err != nil {
			return fmt.Errorf("build: %s: %w", p, err)
		}
		if len(root.Children) == 0 {
			continue
		}
		base := strings.Trim(strings.ToLower(strings.ReplaceAll(root.Children[0].String("$basetexture"), `\`, "/")), "/ ")
		stock := "materials/" + base + ".vmt"
		if base == "" || stock == p || !isPaint[stock] || (isSheen[p] && !isSheen[stock]) {
			continue
		}
		g.paintStock[p] = stock
	}
	return nil
}
