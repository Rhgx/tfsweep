//go:build !windows

package steam

import (
	"fmt"
	"os"
	"path/filepath"
)

// steamRoots returns the usual Linux Steam folders (native, Debian package, Snap, Flatpak), plus notes
// describing any failure.
func steamRoots() ([]string, []string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, []string{fmt.Sprintf("home directory: %v", err)}
	}
	return linuxRoots(home), nil
}

// linuxRoots lists the Steam folders under home. Several are often links to the same folder; findTFIn
// skips the duplicates.
func linuxRoots(home string) []string {
	return []string{
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".steam", "root"),
		filepath.Join(home, ".steam", "debian-installation"),
		filepath.Join(home, "snap", "steam", "common", ".local", "share", "Steam"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"),
	}
}
