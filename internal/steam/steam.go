// Package steam locates the Team Fortress 2 install and reads basic facts about it.
package steam

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"tfsweep/internal/kv"
)

var tfInLibrary = filepath.Join("steamapps", "common", "Team Fortress 2", "tf")

// FindTF returns the ".../Team Fortress 2/tf" directory, searching every library in each known Steam
// install's libraryfolders.vdf, then the Steam install itself.
func FindTF() (string, error) {
	roots, notes := steamRoots()
	return findTFIn(roots, notes)
}

// findTFIn searches the given Steam roots. A stale copy of the game can stay behind in an old library, so
// a library Steam says holds app 440 ("apps" in libraryfolders.vdf, or appmanifest_440.acf) wins over
// one that merely has a tf/gameinfo.txt.
func findTFIn(roots []string, notes []string) (string, error) {
	tried := append([]string(nil), notes...)
	seen := map[string]bool{}
	var fallback string
	for _, root := range roots {
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			tried = append(tried, fmt.Sprintf("Steam folder %s: not found", root))
			continue
		}
		vdf := filepath.Join(root, "steamapps", "libraryfolders.vdf")
		libraries, err := readLibraryFolders(vdf)
		if err != nil {
			tried = append(tried, err.Error())
		}
		// The install folder is normally library "0" as well; it is checked last as a fallback because
		// the paths in libraryfolders.vdf keep the folder's real letter case on Windows.
		for _, lib := range append(libraries, library{path: root}) {
			dir := filepath.Join(lib.path, tfInLibrary)
			key := filepath.Clean(dir)
			// Linux roots such as ~/.steam/steam are often links to another root; compare real paths.
			if real, err := filepath.EvalSymlinks(key); err == nil {
				key = real
			}
			if runtime.GOOS == "windows" {
				key = strings.ToLower(key)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			if !isTFDir(dir) {
				tried = append(tried, dir)
				continue
			}
			if lib.hasTF2 || hasManifest(lib.path) {
				return dir, nil
			}
			if fallback == "" {
				fallback = dir
			}
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	if len(tried) == 0 {
		tried = append(tried, "no Steam folder candidates")
	}
	return "", fmt.Errorf("steam: Team Fortress 2 not found (use -tf to give its tf folder); tried:\n  %s",
		strings.Join(tried, "\n  "))
}

const tf2AppID = "440"

func hasManifest(lib string) bool {
	info, err := os.Stat(filepath.Join(lib, "steamapps", "appmanifest_"+tf2AppID+".acf"))
	return err == nil && !info.IsDir()
}

func isTFDir(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "gameinfo.txt"))
	return err == nil && !info.IsDir()
}

type library struct {
	path   string
	hasTF2 bool // its "apps" block lists TF2
}

func readLibraryFolders(path string) ([]library, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("steam: read %s: %w", path, err)
	}
	libraries, err := parseLibraryFolders(data)
	if err != nil {
		return nil, fmt.Errorf("steam: parse %s: %w", path, err)
	}
	return libraries, nil
}

// parseLibraryFolders accepts the current format ("0" { "path" "..." "apps" { "440" "..." } }) and the
// older one ("1" "D:\\SteamLibrary"), which has no app list.
func parseLibraryFolders(data []byte) ([]library, error) {
	root, err := kv.Parse([]byte(kv.DecodeText(data)))
	if err != nil {
		return nil, err
	}
	folders := root.Get("libraryfolders")
	if folders == nil {
		return nil, errors.New(`no "libraryfolders" block`)
	}
	var libraries []library
	for _, entry := range folders.Children {
		if _, err := strconv.Atoi(entry.Key); err != nil {
			continue // other keys such as "contentstatsid"
		}
		lib := library{path: entry.Value}
		if entry.IsBlock() {
			lib.path = entry.String("path")
			lib.hasTF2 = entry.Get("apps").Get(tf2AppID) != nil
		}
		if lib.path != "" {
			lib.path = filepath.Clean(lib.path)
			libraries = append(libraries, lib)
		}
	}
	return libraries, nil
}

// PatchVersion returns the PatchVersion value from tf/steam.inf.
func PatchVersion(tfDir string) (int, error) {
	path := filepath.Join(tfDir, "steam.inf")
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("steam: read %s: %w", path, err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "PatchVersion") {
			continue
		}
		version, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return 0, fmt.Errorf("steam: %s: bad PatchVersion %q", path, value)
		}
		return version, nil
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("steam: read %s: %w", path, err)
	}
	return 0, fmt.Errorf("steam: %s has no PatchVersion", path)
}

// defaultVPKOrder is the VPK search order of an unmodified gameinfo.txt.
var defaultVPKOrder = []string{"tf2_textures", "tf2_sound_vo_english", "tf2_sound_misc", "tf2_misc"}

// GameVPKs returns the paths of the game's own *_dir.vpk files in tfDir in the order gameinfo.txt
// searches them, or the stock order when gameinfo.txt is unreadable. Nothing under tf/custom is returned.
func GameVPKs(tfDir string) []string {
	var names []string
	if data, err := os.ReadFile(filepath.Join(tfDir, "gameinfo.txt")); err == nil {
		names = searchPathVPKs(data)
	}
	// Stock VPKs missing from an edited gameinfo.txt are still the game's own files; keep them, last.
	names = append(names, defaultVPKOrder...)

	var paths []string
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		path := filepath.Join(tfDir, name+"_dir.vpk")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			paths = append(paths, path)
		}
	}
	return paths
}

// searchPathVPKs returns the base names of tf2_*.vpk files directly in tf that gameinfo.txt mounts,
// skipping game_lv and subfolders, or nil when the file cannot be parsed.
func searchPathVPKs(gameinfo []byte) []string {
	root, err := kv.Parse([]byte(kv.DecodeText(gameinfo)))
	if err != nil {
		return nil
	}
	searchPaths := root.Get("GameInfo").Get("FileSystem").Get("SearchPaths")
	var names []string
	for _, entry := range searchPaths.Children {
		if entry.IsBlock() || isLowViolence(entry.Key) {
			continue
		}
		value := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(entry.Value), `\`, "/"))
		var rest string
		switch {
		case strings.HasPrefix(value, "tf/"):
			rest = strings.TrimPrefix(value, "tf/")
		case strings.HasPrefix(value, "|gameinfo_path|"):
			rest = strings.TrimPrefix(strings.TrimPrefix(value, "|gameinfo_path|"), "/")
		default:
			continue
		}
		if !strings.HasPrefix(rest, "tf2_") || !strings.HasSuffix(rest, ".vpk") || strings.ContainsAny(rest, "/*") {
			continue
		}
		names = append(names, strings.TrimSuffix(rest, ".vpk"))
	}
	return names
}

func isLowViolence(pathIDs string) bool {
	for _, id := range strings.Split(pathIDs, "+") {
		if strings.EqualFold(strings.TrimSpace(id), "game_lv") {
			return true
		}
	}
	return false
}
