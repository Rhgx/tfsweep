//go:build !windows

package build

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReplaceFolderMode checks that a preloader mod folder is an ordinary folder, not one only its owner
// can open as the temporary folder it starts as.
func TestReplaceFolderMode(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "addons", "tfsweep")
	if _, err := replaceFolder(root, dst, []file{{"models/a.mdl", []byte("a")}}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o755 {
		t.Errorf("mode %o, want 755", mode)
	}
}
