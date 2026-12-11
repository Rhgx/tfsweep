//go:build !windows

package vpk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileMode(t *testing.T) {
	w := NewWriter()
	if err := w.Add("models/a.mdl", []byte("a")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mod.vpk")
	if err := w.WriteFile(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o644 {
		t.Errorf("mode %o, want 644", mode)
	}
}
