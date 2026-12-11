package build

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"tfsweep/internal/vpk"
)

// preloaderVPKPrefix starts the names of the VPK Cueki's Preloader writes into tf/custom.
const preloaderVPKPrefix = "_casual_preloader"

// vpkPart matches the numbered archives of a multi-file VPK ("name_000.vpk"); they belong to name_dir.vpk.
var vpkPart = regexp.MustCompile(`_\d{3}\.vpk$`)

// OtherMods lists the mods at the output location, other than this tool's builds, that replace some of
// the files a build with these options replaces. Most shared files first.
func (g *Game) OtherMods(opts Options) ([]OtherMod, error) {
	_, d, err := g.plan(opts)
	if err != nil {
		return nil, err
	}
	loc, err := g.location(opts)
	if err != nil {
		return nil, err
	}
	addon, particles := replacedPaths(d)

	var mods []OtherMod
	if opts.output() == OutputCustom {
		ours := mergeSets(addon, particles)
		custom := filepath.Join(g.tfDir, "custom")
		entries, err := os.ReadDir(custom)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("build: %w", err)
		}
		for _, e := range entries {
			full := filepath.Join(custom, e.Name())
			if samePath(full, loc) {
				continue
			}
			var m OtherMod
			switch lower := strings.ToLower(e.Name()); {
			case isDirEntry(custom, e):
				m = compareMod(e.Name(), e.Name(), ours, func() ([]string, error) { return folderFiles(full) })
			case strings.HasSuffix(lower, ".vpk") && !vpkPart.MatchString(lower):
				if own, err := readManifest(full); err == nil && own != nil {
					continue // an older build of this tool
				}
				m = compareMod(e.Name(), e.Name(), ours, func() ([]string, error) { return vpkFiles(full) })
				m.Managed = strings.HasPrefix(lower, preloaderVPKPrefix)
			default:
				continue
			}
			if m.Shared > 0 || m.Error != "" {
				mods = append(mods, m)
			}
		}
	} else {
		for _, kind := range []string{"addons", "particles"} {
			dir := filepath.Join(loc, kind)
			entries, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("build: %w", err)
			}
			for _, e := range entries {
				full := filepath.Join(dir, e.Name())
				if !isDirEntry(dir, e) || strings.HasPrefix(e.Name(), ".") || ownedManifest(full) != nil {
					continue // this tool's build, or an older one
				}
				var m OtherMod
				if kind == "addons" {
					m = compareMod(kind+"/"+e.Name(), addonTitle(full), addon, func() ([]string, error) { return folderFiles(full) })
				} else {
					m = compareMod(kind+"/"+e.Name(), e.Name(), particles, func() ([]string, error) { return actualParticleFiles(full) })
					m.Managed = true // the preloader's particle list picks one mod per file
				}
				if m.Shared > 0 || m.Error != "" {
					mods = append(mods, m)
				}
			}
		}
	}
	slices.SortFunc(mods, func(a, b OtherMod) int {
		return cmp.Or(cmp.Compare(b.Shared, a.Shared), strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
	})
	return mods, nil
}

// replacedPaths returns the lowercase game paths a build replaces: models and materials (the preloader
// addon), and particle files (for the preloader, the names its particle list uses).
func replacedPaths(d *detail) (addon, particles map[string]bool) {
	addon, particles = map[string]bool{}, map[string]bool{}
	for _, m := range d.models {
		base := strings.TrimSuffix(m.path, ".mdl")
		for _, p := range []string{m.path, base + ".vvd", base + ".dx90.vtx"} {
			addon[strings.ToLower(p)] = true
		}
		if m.phy {
			addon[strings.ToLower(base+".phy")] = true
		}
	}
	for _, m := range d.australium {
		addon[strings.ToLower(m.path)] = true
	}
	for name := range d.materials {
		addon[strings.ToLower(name)] = true
	}
	for name, systems := range d.particles {
		if d.opts.output() == OutputPreloader {
			for _, actual := range actualNames(name, systems) {
				particles["particles/"+strings.ToLower(actual)] = true
			}
		} else {
			particles[strings.ToLower(name)] = true
		}
	}
	return addon, particles
}

func mergeSets(a, b map[string]bool) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

func compareMod(name, title string, ours map[string]bool, list func() ([]string, error)) OtherMod {
	m := OtherMod{Name: name, Title: title}
	files, err := list()
	if err != nil {
		m.Error = err.Error()
		return m
	}
	for _, f := range files {
		if ours[f] {
			m.Shared++
			if m.Example == "" || f < m.Example {
				m.Example = f
			}
		}
	}
	return m
}

// isDirEntry reports whether e, an entry of dir, is a folder or a link to one. Mods are often linked
// into tf/custom or the preloader from elsewhere.
func isDirEntry(dir string, e fs.DirEntry) bool {
	if e.Type()&fs.ModeSymlink == 0 {
		return e.IsDir()
	}
	info, err := os.Stat(filepath.Join(dir, e.Name()))
	return err == nil && info.IsDir()
}

// folderFiles lists the files below dir as lowercase slash paths. Links to files and folders are
// followed, each real folder once, so a link loop ends.
func folderFiles(dir string) ([]string, error) {
	var files []string
	seen := map[string]bool{}
	var walk func(root, prefix string) error
	walk = func(root, prefix string) error {
		real, err := filepath.EvalSymlinks(root)
		if err != nil {
			return err
		}
		if seen[real] {
			return nil
		}
		seen[real] = true
		return filepath.WalkDir(real, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			rel, err := filepath.Rel(real, p)
			if err != nil {
				return err
			}
			name := path.Join(prefix, filepath.ToSlash(rel))
			if e.Type()&fs.ModeSymlink != 0 {
				info, err := os.Stat(p)
				if err != nil {
					return nil // a broken link holds no file
				}
				if info.IsDir() {
					return walk(p, name)
				}
			}
			files = append(files, strings.ToLower(name))
			return nil
		})
	}
	return files, walk(dir, "")
}

func vpkFiles(name string) ([]string, error) {
	a, err := vpk.Open(name)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	files := a.Paths()
	for i, f := range files {
		files[i] = strings.ToLower(f)
	}
	return files, nil
}

// actualParticleFiles lists a preloader particle mod's files as game particle paths.
func actualParticleFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "actual_particles"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, "particles/"+strings.ToLower(e.Name()))
		}
	}
	return files, nil
}

// addonTitle is the name the preloader shows for an addon: addon_name from its mod.json, or the folder name.
func addonTitle(dir string) string {
	var mj struct {
		AddonName string `json:"addon_name"`
	}
	if data, err := os.ReadFile(filepath.Join(dir, modJSONName)); err == nil && json.Unmarshal(data, &mj) == nil && mj.AddonName != "" {
		return mj.AddonName
	}
	return filepath.Base(dir)
}

// SetAside moves one of the other mods (OtherMod.Name) out of the output location, into a folder in the
// user's config directory, and returns that folder. Nothing is deleted: moving the files back undoes it.
// The preloader's own VPK and this tool's build are refused.
func (g *Game) SetAside(opts Options, name string) (string, error) {
	loc, err := g.location(opts)
	if err != nil {
		return "", err
	}
	root := filepath.Join(g.tfDir, "custom")
	valid := name != "" && !strings.ContainsAny(name, `/\:`) && name != "." && name != ".."
	if opts.output() == OutputPreloader {
		root = loc
		kind, folder, ok := strings.Cut(name, "/")
		valid = ok && (kind == "addons" || kind == "particles") && folder != "" &&
			!strings.ContainsAny(folder, `/\:`) && folder != "." && folder != ".."
	}
	if !valid {
		return "", fmt.Errorf("build: %q is not a mod at %s", name, root)
	}
	target := filepath.Join(root, filepath.FromSlash(name))
	info, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("build: %w", err)
	}
	switch {
	case samePath(target, loc):
		return "", errors.New("build: that is this tool's own build; use Uninstall")
	case opts.output() == OutputPreloader && ownedManifest(target) != nil:
		return "", errors.New("build: that is this tool's own build; use Uninstall")
	case opts.output() == OutputCustom && strings.HasPrefix(strings.ToLower(name), preloaderVPKPrefix):
		return "", errors.New("build: Cueki's Preloader manages that file; remove the mod in the preloader and install again")
	}

	parts := []string{name}
	if opts.output() == OutputCustom && !info.IsDir() {
		if parts, err = vpkSiblings(root, name); err != nil {
			return "", err
		}
	}
	base, err := configDir()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(base, "set-aside", time.Now().Format("20060102-150405"))
	for _, p := range parts {
		if err := moveAside(filepath.Join(root, filepath.FromSlash(p)), filepath.Join(dest, filepath.FromSlash(p))); err != nil {
			return "", err
		}
	}
	return dest, nil
}

// vpkSiblings returns the files of the VPK name in dir: the directory file, its numbered archives and the
// game's sound cache for it.
func vpkSiblings(dir, name string) ([]string, error) {
	lower := strings.ToLower(name)
	stem := strings.TrimSuffix(strings.TrimSuffix(lower, ".vpk"), "_dir")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("build: %w", err)
	}
	var out []string
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		switch {
		case e.IsDir():
			continue
		case n == stem+".vpk", n == stem+"_dir.vpk", n == stem+".vpk.sound.cache", n == stem+"_dir.vpk.sound.cache":
		case len(n) == len(stem)+len("_000.vpk") && strings.HasPrefix(n, stem) && vpkPart.MatchString(n):
		default:
			continue
		}
		out = append(out, e.Name())
	}
	return out, nil
}

// moveAside renames src to dst, copying instead when they are on different drives.
func moveAside(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("build: %w", err)
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if !crossDevice(err) {
		return fmt.Errorf("build: set aside %s: %w", src, err)
	}
	if err := copyTree(src, dst); err != nil {
		os.RemoveAll(dst)
		return fmt.Errorf("build: set aside %s: %w", src, err)
	}
	if err := os.RemoveAll(src); err != nil {
		return fmt.Errorf("build: copied %s to %s but could not remove it: %w", src, dst, err)
	}
	return nil
}

func crossDevice(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	if runtime.GOOS == "windows" {
		return errno == 17 // ERROR_NOT_SAME_DEVICE
	}
	return errno == syscall.EXDEV
}

// copyTree copies a file or a folder. Links are copied as links, so a linked mod set aside stays a link
// to the same place and nothing outside src is copied or, once src is removed, lost.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if e.Type()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if !filepath.IsAbs(link) {
				link = filepath.Join(filepath.Dir(p), link) // still pointing at the same place from dst
			}
			return os.Symlink(link, target)
		}
		if e.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
