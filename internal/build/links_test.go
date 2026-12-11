package build

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// symlink links link to target, skipping the test where links cannot be made (Windows without
// Developer Mode).
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

// linkedSteam makes a Steam folder at root/real and a link to it at root/link, as ~/.steam/steam links
// to ~/.local/share/Steam on Linux, and returns the tf folder by both paths.
func linkedSteam(t *testing.T) (realTF, linkTF string) {
	t.Helper()
	root := t.TempDir()
	realTF = filepath.Join(root, "real", "Team Fortress 2", "tf")
	if err := os.MkdirAll(filepath.Join(realTF, "custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(root, "real"), filepath.Join(root, "link"))
	return realTF, filepath.Join(root, "link", "Team Fortress 2", "tf")
}

func TestSamePathThroughLinks(t *testing.T) {
	realTF, linkTF := linkedSteam(t)
	vpk := filepath.Join("custom", "tfsweep.vpk")
	mkfile(t, filepath.Join(realTF, vpk), "x")
	mkfile(t, filepath.Join(realTF, "custom", "other.vpk"), "x")

	if !samePath(filepath.Join(linkTF, vpk), filepath.Join(realTF, vpk)) {
		t.Error("an existing file through a link differs from itself")
	}
	if !samePath(filepath.Join(linkTF, "custom"), filepath.Join(realTF, "custom")) {
		t.Error("a folder through a link differs from itself")
	}
	if !samePath(filepath.Join(linkTF, "custom", "new.vpk"), filepath.Join(realTF, "custom", "new.vpk")) {
		t.Error("a file not written yet differs from itself through a link")
	}
	if samePath(filepath.Join(linkTF, vpk), filepath.Join(realTF, "custom", "other.vpk")) {
		t.Error("two files compare the same")
	}
	if samePath(filepath.Join(linkTF, "custom", "a.vpk"), filepath.Join(realTF, "custom", "b.vpk")) {
		t.Error("two missing files compare the same")
	}
}

func TestCheckOutPathThroughLinks(t *testing.T) {
	realTF, linkTF := linkedSteam(t)
	for _, tf := range []string{realTF, linkTF} {
		g := &Game{tfDir: tf}
		// tf/custom reached through the other path is still tf/custom.
		for _, custom := range []string{filepath.Join(realTF, "custom"), filepath.Join(linkTF, "custom")} {
			if err := g.checkOutPath(filepath.Join(custom, "tfsweep.vpk"), OutputCustom); err != nil {
				t.Errorf("tf %s: %v", tf, err)
			}
		}
		for _, bad := range []string{filepath.Join(realTF, "x.vpk"), filepath.Join(linkTF, "x.vpk"),
			filepath.Join(filepath.Dir(realTF), "bin", "x.vpk")} {
			if err := g.checkOutPath(bad, OutputCustom); err == nil {
				t.Errorf("tf %s: %s accepted", tf, bad)
			}
		}
	}

	// A folder outside the install that links into it does not lead a build there.
	out := filepath.Join(t.TempDir(), "out")
	symlink(t, realTF, out)
	g := &Game{tfDir: linkTF}
	if err := g.checkOutPath(filepath.Join(out, "x.vpk"), OutputCustom); err == nil {
		t.Error("a link into the tf folder was accepted")
	}
	if err := g.checkOutPath(filepath.Join(out, "custom", "x.vpk"), OutputCustom); err != nil {
		t.Errorf("a link to tf/custom: %v", err)
	}
}

// TestBuildThroughLinkKeepsOutput checks that a build whose output is named through another link than
// the game does not take its own fresh VPK for an older build and delete it.
func TestBuildThroughLinkKeepsOutput(t *testing.T) {
	realTF, linkTF := linkedSteam(t)
	g := newTestGame(t)
	g.tfDir = linkTF
	opts := off()
	opts.PreloaderPath = t.TempDir() // no preloader there
	opts.OutPath = filepath.Join(realTF, "custom", "tfsweep.vpk")
	for range 2 { // the second build finds the first in place
		res, err := g.Build(opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Replaced) != 0 {
			t.Errorf("replaced %v", res.Replaced)
		}
		if _, err := os.Stat(opts.OutPath); err != nil {
			t.Fatalf("the build is gone: %v", err)
		}
	}
}

func TestOtherModsFollowsLinkedFolders(t *testing.T) {
	g := newTestGame(t)
	g.tfDir = filepath.Join(t.TempDir(), "tf")
	custom := filepath.Join(g.tfDir, "custom")
	elsewhere := filepath.Join(t.TempDir(), "mods")
	mkfile(t, filepath.Join(elsewhere, "nohats", "models", "scout_hat.mdl"), "")
	mkfile(t, filepath.Join(elsewhere, "shared", "scout_hat.vvd"), "")
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(elsewhere, "nohats"), filepath.Join(custom, "nohats"))
	// A linked folder inside the mod, and a loop back to the mod, which is listed once.
	symlink(t, filepath.Join(elsewhere, "shared"), filepath.Join(elsewhere, "nohats", "models", "more"))
	symlink(t, filepath.Join(elsewhere, "nohats"), filepath.Join(elsewhere, "nohats", "loop"))

	files, err := folderFiles(filepath.Join(custom, "nohats"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	if want := []string{"models/more/scout_hat.vvd", "models/scout_hat.mdl"}; !slices.Equal(files, want) {
		t.Errorf("folderFiles = %q, want %q", files, want)
	}

	opts := off()
	opts.Cosmetics = ModeAll
	mods, err := g.OtherMods(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].Name != "nohats" || mods[0].Shared != 1 || mods[0].Example != "models/scout_hat.mdl" {
		t.Errorf("other mods = %+v", mods)
	}
}

func TestCopyTreeKeepsLinks(t *testing.T) {
	src := filepath.Join(t.TempDir(), "mod")
	target := filepath.Join(t.TempDir(), "target")
	mkfile(t, filepath.Join(src, "a.txt"), "a")
	mkfile(t, filepath.Join(target, "b.txt"), "b")
	symlink(t, target, filepath.Join(src, "linked"))
	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(dst, "linked")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was not copied as a link: %v, %v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "linked", "b.txt")); err != nil || string(data) != "b" {
		t.Errorf("through the copied link: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "a.txt")); err != nil || string(data) != "a" {
		t.Errorf("copied file: %q, %v", data, err)
	}
}

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	for in, want := range map[string]string{
		"~":                          home,
		"~/casual-preloader":         filepath.Join(home, "casual-preloader"),
		"~/a/b":                      filepath.Join(home, "a", "b"),
		"/opt/preloader":             "/opt/preloader",
		"~other/preloader":           "~other/preloader",
		filepath.Join("x", "~", "y"): filepath.Join("x", "~", "y"),
	} {
		if got := expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}

	mods := filepath.Join(home, "casual-preloader", "userdata", "data", "mods")
	if err := os.MkdirAll(filepath.Join(mods, "addons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := preloaderMods("~/casual-preloader"); err != nil || got != mods {
		t.Errorf("preloaderMods(~/casual-preloader) = %q, %v", got, err)
	}
}
