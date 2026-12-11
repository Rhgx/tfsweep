package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFindTFInstalled(t *testing.T) {
	want := os.Getenv("TFSWEEP_TF")
	if want == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	got, err := FindTF()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Errorf("FindTF = %q, want %q", got, want)
	}
}

func TestParseLibraryFolders(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "libraryfolders.vdf"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseLibraryFolders(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []library{
		{path: filepath.Clean(`C:\Program Files (x86)\Steam`), hasTF2: true},
		{path: filepath.Clean(`D:\SteamLibrary`)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	old := "\"LibraryFolders\"\n{\n\t\"TimeNextStatsReport\" \"1\"\n\t\"ContentStatsID\" \"2\"\n\t\"1\" \"/mnt/games/Steam\"\n}\n"
	got, err = parseLibraryFolders([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	if want := []library{{path: filepath.Clean("/mnt/games/Steam")}}; !reflect.DeepEqual(got, want) {
		t.Errorf("old format: got %+v, want %+v", got, want)
	}

	if _, err := parseLibraryFolders([]byte(`"other" {}`)); err == nil {
		t.Error("expected an error without a libraryfolders block")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindTFInLibrary(t *testing.T) {
	base := t.TempDir()
	steamRoot := filepath.Join(base, "Steam")
	library := filepath.Join(base, "Games", "SteamLibrary")
	vdfPath := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }
	writeFile(t, filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"),
		"\"libraryfolders\"\n{\n\t\"0\" { \"path\" \""+vdfPath(steamRoot)+"\" }\n\t\"1\" { \"path\" \""+vdfPath(library)+"\" }\n}\n")
	tf := filepath.Join(library, "steamapps", "common", "Team Fortress 2", "tf")
	writeFile(t, filepath.Join(tf, "gameinfo.txt"), `"GameInfo" {}`)

	got, err := findTFIn([]string{filepath.Join(base, "missing"), steamRoot}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != tf {
		t.Errorf("got %q, want %q", got, tf)
	}
}

// apps440 names the libraries whose "apps" block lists TF2.
func libraryVDF(t *testing.T, steamRoot string, libraries []string, apps440 map[string]bool) {
	t.Helper()
	vdfPath := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }
	var b strings.Builder
	b.WriteString("\"libraryfolders\"\n{\n")
	for i, lib := range libraries {
		apps := `"apps" { "433340" "1" }`
		if apps440[lib] {
			apps = `"apps" { "440" "1" }`
		}
		fmt.Fprintf(&b, "\t\"%d\" { \"path\" \"%s\" %s }\n", i, vdfPath(lib), apps)
	}
	b.WriteString("}\n")
	writeFile(t, filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"), b.String())
}

func TestFindTFPrefersLibraryWithApp(t *testing.T) {
	base := t.TempDir()
	steamRoot := filepath.Join(base, "Steam")
	stale := filepath.Join(base, "Old")
	current := filepath.Join(base, "Games")
	for _, lib := range []string{steamRoot, stale, current} {
		writeFile(t, filepath.Join(lib, tfInLibrary, "gameinfo.txt"), `"GameInfo" {}`)
	}
	tf := filepath.Join(current, tfInLibrary)

	// The "apps" block of libraryfolders.vdf says where TF2 is.
	libraryVDF(t, steamRoot, []string{steamRoot, stale, current}, map[string]bool{current: true})
	if got, err := findTFIn([]string{steamRoot}, nil); err != nil || got != tf {
		t.Errorf("apps block: got %q, %v, want %q", got, err, tf)
	}

	// Without one, appmanifest_440.acf does.
	libraryVDF(t, steamRoot, []string{steamRoot, stale, current}, nil)
	writeFile(t, filepath.Join(current, "steamapps", "appmanifest_440.acf"), `"AppState" {}`)
	if got, err := findTFIn([]string{steamRoot}, nil); err != nil || got != tf {
		t.Errorf("appmanifest: got %q, %v, want %q", got, err, tf)
	}

	// With neither, the first library with the game wins.
	if err := os.Remove(filepath.Join(current, "steamapps", "appmanifest_440.acf")); err != nil {
		t.Fatal(err)
	}
	if got, err := findTFIn([]string{steamRoot}, nil); err != nil || got != filepath.Join(steamRoot, tfInLibrary) {
		t.Errorf("no marker: got %q, %v", got, err)
	}
}

func TestFindTFThroughLinkedRoots(t *testing.T) {
	base := t.TempDir()
	steamRoot := filepath.Join(base, "share", "Steam")
	libraryVDF(t, steamRoot, []string{steamRoot}, map[string]bool{steamRoot: true})
	tf := filepath.Join(steamRoot, tfInLibrary)
	writeFile(t, filepath.Join(tf, "gameinfo.txt"), `"GameInfo" {}`)
	link := filepath.Join(base, "steam-link")
	if err := os.Symlink(steamRoot, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// The link comes first, as ~/.steam/steam does; the real folder is the same library and is skipped.
	got, err := findTFIn([]string{link, steamRoot}, nil)
	if err != nil {
		t.Fatal(err)
	}
	gotReal, _ := filepath.EvalSymlinks(got)
	wantReal, _ := filepath.EvalSymlinks(tf)
	if gotReal != wantReal {
		t.Errorf("got %q, want %q", got, tf)
	}
}

func TestFindTFNotFound(t *testing.T) {
	base := t.TempDir()
	missing := filepath.Join(base, "missing")
	_, err := findTFIn([]string{missing, base}, []string{"registry note"})
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	for _, part := range []string{"registry note", missing, "libraryfolders.vdf", filepath.Join(base, tfInLibrary)} {
		if !strings.Contains(msg, part) {
			t.Errorf("error does not mention %q:\n%s", part, msg)
		}
	}
}

func TestPatchVersion(t *testing.T) {
	got, err := PatchVersion("testdata")
	if err != nil || got != 11278981 {
		t.Errorf("PatchVersion = %d, %v", got, err)
	}
	dir := t.TempDir()
	if _, err := PatchVersion(dir); err == nil {
		t.Error("expected an error for a missing steam.inf")
	}
	writeFile(t, filepath.Join(dir, "steam.inf"), "ClientVersion=1\n")
	if _, err := PatchVersion(dir); err == nil {
		t.Error("expected an error without PatchVersion")
	}
	writeFile(t, filepath.Join(dir, "steam.inf"), "PatchVersion=abc\n")
	if _, err := PatchVersion(dir); err == nil {
		t.Error("expected an error for a bad PatchVersion")
	}
}

func TestPatchVersionInstalled(t *testing.T) {
	tf := os.Getenv("TFSWEEP_TF")
	if tf == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	got, err := PatchVersion(tf)
	if err != nil || got <= 0 {
		t.Fatalf("PatchVersion = %d, %v", got, err)
	}
	t.Logf("PatchVersion %d", got)
}

func fakeTF(t *testing.T, gameinfo string, vpks ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range vpks {
		writeFile(t, filepath.Join(dir, name+"_dir.vpk"), "")
	}
	if gameinfo != "" {
		writeFile(t, filepath.Join(dir, "gameinfo.txt"), gameinfo)
	}
	return dir
}

func names(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = strings.TrimSuffix(filepath.Base(p), "_dir.vpk")
	}
	return out
}

func TestGameVPKs(t *testing.T) {
	stock, err := os.ReadFile(filepath.Join("testdata", "gameinfo.txt"))
	if err != nil {
		t.Fatal(err)
	}
	all := []string{"tf2_misc", "tf2_sound_misc", "tf2_sound_vo_english", "tf2_textures", "tf2_lv"}

	dir := fakeTF(t, string(stock), all...)
	writeFile(t, filepath.Join(dir, "custom", "tf2_custom_dir.vpk"), "")
	if got, want := names(GameVPKs(dir)), defaultVPKOrder; !reflect.DeepEqual(got, want) {
		t.Errorf("stock gameinfo: got %q, want %q", got, want)
	}

	edited := `"GameInfo" { FileSystem { SearchPaths {
		game+mod+custom_mod tf/custom/*
		game+mod |gameinfo_path|custom/tf2_custom.vpk
		game+mod+vgui tf/tf2_misc.vpk
		game+mod tf/tf2_textures.vpk
		game tf/extra.vpk
	} } }`
	dir = fakeTF(t, edited, all...)
	want := []string{"tf2_misc", "tf2_textures", "tf2_sound_vo_english", "tf2_sound_misc"}
	if got := names(GameVPKs(dir)); !reflect.DeepEqual(got, want) {
		t.Errorf("edited gameinfo: got %q, want %q", got, want)
	}

	dir = fakeTF(t, "\"GameInfo\" { unbalanced", "tf2_misc", "tf2_textures")
	if got, want := names(GameVPKs(dir)), []string{"tf2_textures", "tf2_misc"}; !reflect.DeepEqual(got, want) {
		t.Errorf("broken gameinfo: got %q, want %q", got, want)
	}

	dir = fakeTF(t, "", "tf2_sound_misc", "tf2_misc")
	if got, want := names(GameVPKs(dir)), []string{"tf2_sound_misc", "tf2_misc"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no gameinfo: got %q, want %q", got, want)
	}

	if got := GameVPKs(t.TempDir()); len(got) != 0 {
		t.Errorf("empty folder: got %q", got)
	}
}

func TestGameVPKsInstalled(t *testing.T) {
	tf := os.Getenv("TFSWEEP_TF")
	if tf == "" {
		t.Skip("TFSWEEP_TF is not set")
	}
	got := GameVPKs(tf)
	if !reflect.DeepEqual(names(got), defaultVPKOrder) {
		t.Errorf("GameVPKs = %q", got)
	}
	for _, p := range got {
		if filepath.Dir(p) != filepath.Clean(tf) {
			t.Errorf("%s is not in %s", p, tf)
		}
	}
}
