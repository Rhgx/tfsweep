//go:build !windows

package steam

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestLinuxRoots(t *testing.T) {
	home := filepath.Join("home", "deck")
	got := linuxRoots(home)
	for _, want := range []string{
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".steam", "root"),
		filepath.Join(home, ".steam", "debian-installation"),
		filepath.Join(home, "snap", "steam", "common", ".local", "share", "Steam"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"),
	} {
		if !slices.Contains(got, want) {
			t.Errorf("linuxRoots does not include %s", want)
		}
	}
}
