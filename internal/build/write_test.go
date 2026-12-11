package build

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"tfsweep/internal/vpk"
)

// readWritten checks that every file holds its data at its slash path below dir.
func readWritten(t *testing.T, dir string, files []file) {
	t.Helper()
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.path)))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != string(f.data) {
			t.Errorf("%s holds %q, want %q", f.path, data, f.data)
		}
	}
}

// sameFile reports whether two slash paths below dir are the same file on disk (hard links).
func sameFile(t *testing.T, dir, a, b string) bool {
	t.Helper()
	fa, err := os.Stat(filepath.Join(dir, filepath.FromSlash(a)))
	if err != nil {
		t.Fatal(err)
	}
	fb, err := os.Stat(filepath.Join(dir, filepath.FromSlash(b)))
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(fa, fb)
}

func TestWriteFilesLinksIdenticalContent(t *testing.T) {
	dir := t.TempDir()
	stub, other := []byte("stub model"), []byte("restore model")
	files := []file{
		{"models/a.mdl", stub},
		{"models/b/c.mdl", stub},
		{"models/d.mdl", other},
		{"models/e.vvd", stub},
		{"models/f.mdl", other},
	}
	size, err := writeFiles(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	readWritten(t, dir, files)
	if want := int64(len(stub) + len(other)); size != want {
		t.Errorf("wrote %d bytes, want %d (one copy of each content)", size, want)
	}
	for _, pair := range [][2]string{{"models/a.mdl", "models/b/c.mdl"}, {"models/a.mdl", "models/e.vvd"}, {"models/d.mdl", "models/f.mdl"}} {
		if !sameFile(t, dir, pair[0], pair[1]) {
			t.Errorf("%s and %s are separate files, want one hard linked file", pair[0], pair[1])
		}
	}
	if sameFile(t, dir, "models/a.mdl", "models/d.mdl") {
		t.Error("files with different contents share one file")
	}
}

func TestWriteFilesWithoutLinks(t *testing.T) {
	defer func(saved func(string, string) error) { linkFile = saved }(linkFile)
	linkFile = func(string, string) error { return errors.New("hard links not supported") }

	dir := t.TempDir()
	stub := []byte("stub model")
	files := []file{{"models/a.mdl", stub}, {"models/b.mdl", stub}, {"models/c.mdl", stub}}
	size, err := writeFiles(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	readWritten(t, dir, files)
	if want := int64(3 * len(stub)); size != want {
		t.Errorf("wrote %d bytes, want %d", size, want)
	}
	if sameFile(t, dir, "models/a.mdl", "models/b.mdl") {
		t.Error("files are linked although linking failed")
	}
}

// TestWriteFilesLinkLimit checks that a copy written after a failed link (the per-file link limit)
// becomes the source of the next links.
func TestWriteFilesLinkLimit(t *testing.T) {
	defer func(saved func(string, string) error) { linkFile = saved }(linkFile)
	links := map[string]int{}
	linkFile = func(oldname, newname string) error {
		if links[oldname] == 2 {
			return errors.New("too many links")
		}
		if err := os.Link(oldname, newname); err != nil {
			return err
		}
		links[oldname]++
		return nil
	}

	dir := t.TempDir()
	stub := []byte("stub model")
	var files []file
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		files = append(files, file{"models/" + name + ".mdl", stub})
	}
	size, err := writeFiles(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	readWritten(t, dir, files)
	if want := int64(2 * len(stub)); size != want {
		t.Errorf("wrote %d bytes, want %d", size, want)
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{{"a", "b", true}, {"a", "c", true}, {"a", "d", false}, {"d", "e", true}} {
		if got := sameFile(t, dir, "models/"+c.a+".mdl", "models/"+c.b+".mdl"); got != c.same {
			t.Errorf("%s and %s same file = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

func TestStaleBackup(t *testing.T) {
	const name = "particles/modified.pcf"
	current := []byte("current particles")
	w := vpk.NewWriter()
	for path, data := range map[string][]byte{name: current, "particles/a.pcf": []byte("a")} {
		if err := w.Add(path, data); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "game.vpk")
	if err := w.WriteFile(out); err != nil {
		t.Fatal(err)
	}
	a, err := vpk.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	g := &Game{archives: []*vpk.Archive{a}, modifiedPCFs: map[string]bool{name: true}}

	if note := g.staleBackup(name, current); note != "" {
		t.Errorf("a backup matching the game is stale: %q", note)
	}
	if note, want := g.staleBackup(name, []byte("older")), "modified.pcf (5 bytes, the game's 17)"; note != want {
		t.Errorf("stale backup note = %q, want %q", note, want)
	}
	if note := g.staleBackup("particles/a.pcf", []byte("other")); note != "" {
		t.Errorf("a file the game has unchanged needs no backup: %q", note)
	}
}
