package build

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"tfsweep/assets"
	"tfsweep/internal/mdl"
	"tfsweep/internal/pcf"
	"tfsweep/internal/vmt"
	"tfsweep/internal/vpk"
)

const (
	// manifestPath is the manifest inside the custom VPK. The preloader install keeps it in mod.json.
	manifestPath = "tfsweep/manifest.json"
	// phyChecksumOffset is the offset of the checksum in the .phy header.
	phyChecksumOffset = 12
	// hollowMaxParticles is the max_particles a hollowed particle system keeps (see pcf.File.Hollow).
	hollowMaxParticles = 1
)

// manifest records how a build was made, so Status can tell whether it matches the installed game.
type manifest struct {
	Tool        string  `json:"tool"`
	ToolVersion string  `json:"tool_version"`
	GamePatch   int     `json:"game_patch"`
	DataSource  string  `json:"data_source"`
	BuiltAt     string  `json:"built_at"` // UTC, RFC 3339
	Options     Options `json:"options"`
	Counts      counts  `json:"counts"`
}

type counts struct {
	RemovedItems   int `json:"removed_items"`
	RemovedEffects int `json:"removed_effects"`
	HiddenPaths    int `json:"hidden_paths"`
	RestoredPaths  int `json:"restored_paths"`
	Systems        int `json:"systems"`
	Materials      int `json:"materials"`
	Files          int `json:"files"`
}

type file struct {
	path string
	data []byte
}

// Build writes the mod the options describe and returns the plan it followed.
func (g *Game) Build(opts Options) (*Result, error) {
	p, d, err := g.plan(opts)
	if err != nil {
		return nil, err
	}
	out, err := g.location(opts)
	if err != nil {
		return nil, err
	}
	if err := g.checkOutPath(out, opts.output()); err != nil {
		return nil, err
	}
	m := g.manifest(opts, p)

	var size int64
	if opts.output() == OutputCustom {
		files, err := g.contentFiles(d)
		if err != nil {
			return nil, err
		}
		data, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("build: encode manifest: %w", err)
		}
		size, err = writeCustom(out, files, data)
		if err != nil {
			return nil, err
		}
	} else if size, err = g.installPreloader(out, opts, p, d, m); err != nil {
		return nil, err
	}
	res := &Result{Plan: p, OutPath: out, Bytes: size, Replaced: []string{}}
	if !opts.KeepOtherBuilds {
		// The new build is in place; a failure here leaves an old one behind, which the user is told.
		for _, old := range g.otherBuilds(opts, out) {
			if err := removeBuild(old); err != nil {
				p.Warnings = append(p.Warnings, fmt.Sprintf("Could not remove the older build %s: %v", old, err))
				continue
			}
			res.Replaced = append(res.Replaced, old)
		}
	}
	return res, nil
}

// otherBuilds returns this tool's builds other than the one at out: VPKs in tf/custom and folders in
// the preloader's mods, each carrying this tool's manifest.
func (g *Game) otherBuilds(opts Options, out string) []string {
	found := []string{}
	custom := filepath.Join(g.tfDir, "custom")
	entries, _ := os.ReadDir(custom)
	for _, e := range entries {
		full := filepath.Join(custom, e.Name())
		lower := strings.ToLower(e.Name())
		if e.IsDir() || !strings.HasSuffix(lower, ".vpk") || vpkPart.MatchString(lower) ||
			strings.HasPrefix(lower, preloaderVPKPrefix) || samePath(full, out) {
			continue
		}
		if m, err := readManifest(full); err == nil && m != nil {
			found = append(found, full)
		}
	}

	dir := opts.PreloaderPath
	if dir == "" {
		dir = findPreloader()
	}
	mods, err := preloaderMods(dir)
	if err != nil {
		return found
	}
	target := newPreloaderInstall(mods)
	for _, kind := range []string{"addons", "particles"} {
		entries, _ := os.ReadDir(filepath.Join(mods, kind))
		for _, e := range entries {
			full := filepath.Join(mods, kind, e.Name())
			if !e.IsDir() || opts.output() == OutputPreloader && (samePath(full, target.addon) || samePath(full, target.particles)) {
				continue
			}
			if ownedManifest(full) != nil {
				found = append(found, full)
			}
		}
	}
	return found
}

// removeBuild deletes one of this tool's builds found by otherBuilds: a preloader mod folder, or a VPK
// with the game's sound cache for it.
func removeBuild(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.RemoveAll(path)
	}
	parts, err := vpkSiblings(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err := os.Remove(filepath.Join(filepath.Dir(path), p)); err != nil {
			return err
		}
	}
	return nil
}

// location is where a build with these options goes: the custom VPK, or the preloader's mods folder.
func (g *Game) location(opts Options) (string, error) {
	if opts.output() == OutputPreloader {
		dir := opts.PreloaderPath
		if dir == "" {
			if dir = findPreloader(); dir == "" {
				return "", preloaderNotFound()
			}
		}
		return preloaderMods(dir)
	}
	if opts.OutPath != "" {
		return filepath.Clean(opts.OutPath), nil
	}
	return DefaultOutPath(g.tfDir, OutputCustom), nil
}

// checkOutPath refuses any output inside the game install except a VPK directly in tf/custom. Both the
// path as given and its real location (folder links resolved, as with ~/.steam/steam on Linux) are
// checked, so a link cannot lead a build into the install.
func (g *Game) checkOutPath(out string, kind Output) error {
	if out == "" || out == "." {
		return errors.New("build: no output path")
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return fmt.Errorf("build: output path: %w", err)
	}
	install, err := filepath.Abs(filepath.Dir(g.tfDir))
	if err != nil {
		return fmt.Errorf("build: game path: %w", err)
	}
	custom := filepath.Join(install, filepath.Base(g.tfDir), "custom")
	// The output itself is replaced by a rename, which replaces a link rather than writing through it,
	// so only its folder is resolved.
	real := filepath.Join(resolvePath(filepath.Dir(abs)), filepath.Base(abs))
	if !within(abs, install) && !within(real, resolvePath(install)) {
		return nil
	}
	if kind == OutputCustom && samePath(filepath.Dir(abs), custom) && strings.EqualFold(filepath.Ext(abs), ".vpk") {
		return nil
	}
	return fmt.Errorf("build: refusing to write %s: inside the game install only a .vpk directly in %s is allowed", abs, custom)
}

// within reports whether path is dir or below it. Windows paths compare case-insensitively.
func within(path, dir string) bool {
	if os.PathSeparator == '\\' {
		path, dir = strings.ToLower(path), strings.ToLower(dir)
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// samePath reports whether a and b are the same file or folder, also when they are reached through
// different links (on Linux, ~/.steam/steam is usually a link to ~/.local/share/Steam). Paths that do not
// exist yet compare by their real folders.
func samePath(a, b string) bool {
	if ia, err := os.Stat(a); err == nil {
		if ib, err := os.Stat(b); err == nil {
			return os.SameFile(ia, ib)
		}
	}
	a, b = resolvePath(a), resolvePath(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// resolvePath returns p as an absolute path with links resolved. When p does not exist yet, the deepest
// folder above it that does is resolved and the rest is joined on unchanged.
func resolvePath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	rest := ""
	for dir := abs; ; {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return abs
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}

func (g *Game) manifest(opts Options, p *Plan) manifest {
	return manifest{
		Tool:        "tfsweep",
		ToolVersion: ToolVersion,
		GamePatch:   g.patch,
		DataSource:  g.eras.Source,
		BuiltAt:     time.Now().UTC().Format(time.RFC3339),
		Options:     opts,
		Counts: counts{
			RemovedItems:   len(p.RemovedItems),
			RemovedEffects: len(p.RemovedEffects),
			HiddenPaths:    p.HiddenPaths,
			RestoredPaths:  p.RestoredPaths,
			Systems:        p.Systems,
			Materials:      p.Materials,
			Files:          p.Files,
		},
	}
}

// contentFiles produces every model, particle and material file of the plan at its game path. Particle
// files are whole game files with the chosen systems hollowed for the custom output, and only those
// systems for the preloader.
func (g *Game) contentFiles(d *detail) ([]file, error) {
	var files []file
	models, err := g.modelFiles(d)
	if err != nil {
		return nil, err
	}
	files = append(files, models...)
	australium, err := g.australiumFiles(d)
	if err != nil {
		return nil, err
	}
	files = append(files, australium...)

	for _, name := range slices.Sorted(mapKeys(d.particles)) {
		data, err := g.particleFile(name, d.particles[name], d.opts)
		if err != nil {
			return nil, err
		}
		files = append(files, file{name, data})
	}

	for _, name := range slices.Sorted(mapKeys(d.materials)) {
		if stock := d.materials[name].include; stock != "" {
			files = append(files, file{name, zombiePatch(stock)})
			continue
		}
		src := name
		if stock, ok := g.paintStock[name]; ok && d.materials[name].warpaint {
			src = stock // a removed paint kit material becomes its weapon's stock material
		}
		data, err := g.readGameFile(src)
		if err != nil {
			return nil, err
		}
		out, err := editMaterial(data, d.materials[name])
		if err != nil {
			return nil, fmt.Errorf("build: %s: %w", name, err)
		}
		files = append(files, file{name, out})
	}
	return files, nil
}

// stockOverPaint are the shader parameters that draw the stock texture over a weapon's paint: detail
// blend mode 3 is lerp(base, detail, $detailblendfactor), and $detailscale 1 puts the detail on the
// base texture's coordinates.
func stockOverPaint(base string) [][2]string {
	return [][2]string{
		{"$detail", base},
		{"$detailscale", "1"},
		{"$detailblendmode", "3"},
		{"$detailblendfactor", "1"},
	}
}

func editMaterial(data []byte, edit materialEdit) ([]byte, error) {
	var removed bool
	var err error
	if edit.warpaint {
		// The WeaponSkin proxy stays: menus wait for it to finish the paint before they show the item. The
		// finished paint only replaces $basetexture, so a full crossfade detail layer of the stock texture
		// draws over it, color and alpha (the phong mask) alike.
		base, ok, err := vmt.Param(data, "$basetexture")
		if err != nil {
			return nil, err
		}
		if !ok || base == "" {
			return nil, fmt.Errorf("no $basetexture to draw over the paint")
		}
		if data, err = vmt.SetParams(data, stockOverPaint(base)); err != nil {
			return nil, err
		}
	}
	if edit.sheen {
		if data, removed, err = vmt.RemoveProxy(data, sheenProxy); err != nil {
			return nil, err
		}
		if !removed {
			return nil, fmt.Errorf("no %s proxy to remove", sheenProxy)
		}
		if data, _, err = vmt.SetParam(data, sheenPassParam, "0"); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// modelFiles writes .mdl, .vvd, .dx90.vtx and, where the stock model has one, .phy for every replaced
// path. Every path shares the .vvd and .vtx data of its model (the name patch leaves the checksum alone).
func (g *Game) modelFiles(d *detail) ([]file, error) {
	stub := assets.Stub()
	// Restore models have no collision model. Where the stock cosmetic has a .phy, the game would pair
	// it with the restore model, so ship the stub's .phy carrying the restore model's checksum instead.
	restorePHY := map[string][]byte{}
	phyFor := func(key string, m assets.Model) ([]byte, error) {
		if data, ok := restorePHY[key]; ok {
			return data, nil
		}
		h, err := mdl.ReadHeader(m.MDL)
		if err != nil {
			return nil, fmt.Errorf("build: restore model %s: %w", key, err)
		}
		data := slices.Clone(stub.PHY)
		binary.LittleEndian.PutUint32(data[phyChecksumOffset:], uint32(h.Checksum))
		restorePHY[key] = data
		return data, nil
	}

	files := make([]file, 0, len(d.models)*4)
	for _, pm := range d.models {
		src, phy := stub, stub.PHY
		if pm.restore != "" {
			src = g.restoreModels[pm.restore].model
			var err error
			if phy, err = phyFor(pm.restore, src); err != nil {
				return nil, err
			}
		}
		model := src.MDL
		if d.opts.PatchNames {
			// studiomdl stores the model path below models/ as the internal name.
			var err error
			if model, err = mdl.PatchName(src.MDL, strings.TrimPrefix(pm.path, "models/")); err != nil {
				return nil, fmt.Errorf("build: %s: %w", pm.path, err)
			}
		}
		base := strings.TrimSuffix(pm.path, ".mdl")
		files = append(files, file{pm.path, model}, file{base + ".vvd", src.VVD}, file{base + ".dx90.vtx", src.VTX})
		if pm.phy {
			files = append(files, file{base + ".phy", phy})
		}
	}
	return files, nil
}

// particleFile hollows the systems in a game particle file. For the preloader it keeps only those systems,
// since the preloader merges by system into its own copy of the game file.
func (g *Game) particleFile(name string, systems []string, opts Options) ([]byte, error) {
	data, err := g.readGameFile(name)
	if err != nil {
		return nil, err
	}
	f, err := pcf.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("build: %s: %w", name, err)
	}
	if done := f.Hollow(systems, hollowMaxParticles); len(done) != len(systems) {
		return nil, fmt.Errorf("build: %s: hollowed %d of %d systems", name, len(done), len(systems))
	}
	if opts.output() == OutputPreloader {
		if f, err = f.Subset(systems); err != nil {
			return nil, fmt.Errorf("build: %s: %w", name, err)
		}
	}
	out, err := f.Bytes()
	if err != nil {
		return nil, fmt.Errorf("build: %s: %w", name, err)
	}
	return out, nil
}

// writeCustom writes one VPK with the manifest inside it. Identical data is stored once.
func writeCustom(out string, files []file, manifest []byte) (int64, error) {
	w := vpk.NewWriter()
	for _, f := range files {
		if err := w.Add(f.path, f.data); err != nil {
			return 0, err
		}
	}
	if err := w.Add(manifestPath, manifest); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return 0, fmt.Errorf("build: %w", err)
	}
	if err := w.WriteFile(out); err != nil {
		return 0, err
	}
	info, err := os.Stat(out)
	if err != nil {
		return 0, fmt.Errorf("build: %w", err)
	}
	return info.Size(), nil
}

// linkFile makes a hard link; tests replace it to exercise the fallback.
var linkFile = os.Link

// linkChunk is how many paths share one written copy: below the NTFS limit of 1,024 links per file, and
// small enough that the thousands of paths of one model are linked in parallel.
const linkChunk = 256

// writeFiles writes files (slash paths) below dir and returns the bytes written to disk. Identical
// contents are written once per chunk of linkChunk paths and hard linked at the others; where a link
// cannot be made, the file is written in full and becomes the source for the next links.
func writeFiles(dir string, files []file) (int64, error) {
	dirs := map[string]bool{}
	for _, f := range files {
		dirs[path.Dir(f.path)] = true
	}
	for d := range dirs {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o755); err != nil {
			return 0, fmt.Errorf("build: %w", err)
		}
	}
	// Group the paths by content, in order of first appearance.
	byPath := make(map[string][]byte, len(files))
	groups := map[[sha256.Size]byte][]string{}
	var order [][sha256.Size]byte
	for _, f := range files {
		if _, dup := byPath[f.path]; dup {
			continue
		}
		byPath[f.path] = f.data
		sum := sha256.Sum256(f.data)
		if len(groups[sum]) == 0 {
			order = append(order, sum)
		}
		groups[sum] = append(groups[sum], f.path)
	}
	chunks := map[string][]string{}
	var firsts []string
	for _, sum := range order {
		for chunk := range slices.Chunk(groups[sum], linkChunk) {
			chunks[chunk[0]] = chunk
			firsts = append(firsts, chunk[0])
		}
	}

	full := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }
	var size atomic.Int64
	write := func(name string) error {
		data := byPath[name]
		if err := os.WriteFile(full(name), data, 0o644); err != nil {
			return fmt.Errorf("build: %w", err)
		}
		size.Add(int64(len(data)))
		return nil
	}
	err := parallel(firsts, func(first string) error {
		if err := write(first); err != nil {
			return err
		}
		source := first
		for _, name := range chunks[first][1:] {
			if linkFile(full(source), full(name)) == nil {
				continue
			}
			if err := write(name); err != nil {
				return err
			}
			source = name
		}
		return nil
	})
	return size.Load(), err
}

// swapFolder moves the finished folder tmp to out, replacing out (already checked to be ours or empty).
func swapFolder(tmp, out string) error {
	if _, err := os.Stat(out); errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(tmp, out); err != nil {
			return fmt.Errorf("build: %w", err)
		}
		return nil
	}
	old := fmt.Sprintf("%s.old%d", out, time.Now().UnixNano())
	if err := os.Rename(out, old); err != nil {
		return fmt.Errorf("build: replace %s: %w", out, err)
	}
	if err := os.Rename(tmp, out); err != nil {
		if back := os.Rename(old, out); back != nil {
			return fmt.Errorf("build: replace %s: %w (previous build left at %s)", out, err, old)
		}
		return fmt.Errorf("build: replace %s: %w", out, err)
	}
	if err := os.RemoveAll(old); err != nil {
		return fmt.Errorf("build: remove previous build %s: %w", old, err)
	}
	return nil
}

func parseManifest(data []byte) (*manifest, error) {
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("build: parse manifest: %w", err)
	}
	if m.Tool != "tfsweep" {
		return nil, errors.New("build: manifest was not written by TF Sweep")
	}
	return &m, nil
}

// readManifest returns the manifest of the custom VPK at out, nil when out does not exist.
func readManifest(out string) (*manifest, error) {
	if _, err := os.Stat(out); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	a, err := vpk.Open(out)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	data, err := a.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("build: %s has no TF Sweep manifest", out)
	}
	return parseManifest(data)
}

// Status compares the build at the options' output location with the installed game.
func (g *Game) Status(opts Options) (*Status, error) {
	s := &Status{GamePatch: g.patch}
	out, err := g.location(opts)
	if err != nil {
		return s, err
	}
	s.OutPath = out
	s.OtherBuilds = g.otherBuilds(opts, out)
	var m *manifest
	if opts.output() == OutputPreloader {
		m = preloaderStatus(out)
	} else if m, err = readManifest(out); err != nil {
		s.Exists = true
		return s, err
	}
	if m == nil {
		return s, nil
	}
	s.Exists = true
	s.BuiltPatch = m.GamePatch
	s.ToolVersion = m.ToolVersion
	s.Stale = m.GamePatch != g.patch
	built := m.Options
	s.BuiltOptions = &built
	return s, nil
}

// Clean removes the build at the options' output location, only what carries this tool's manifest.
func (g *Game) Clean(opts Options) error {
	out, err := g.location(opts)
	if err != nil {
		return err
	}
	if opts.output() == OutputPreloader {
		inst := newPreloaderInstall(out)
		for _, dir := range []string{inst.addon, inst.particles} {
			if ownedManifest(dir) != nil {
				if err := os.RemoveAll(dir); err != nil {
					return fmt.Errorf("build: %w", err)
				}
			}
		}
		return nil
	}
	if _, err := os.Stat(out); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := readManifest(out); err != nil {
		return fmt.Errorf("build: not removing %s: %w", out, err)
	}
	if err := os.Remove(out); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	return nil
}
