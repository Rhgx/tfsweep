//go:build windows

package steam

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func steamRoots() ([]string, []string) {
	const keyPath = `Software\Valve\Steam`
	key, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return nil, []string{fmt.Sprintf(`registry HKCU\%s: %v`, keyPath, err)}
	}
	defer key.Close()
	path, _, err := key.GetStringValue("SteamPath")
	if err != nil || path == "" {
		return nil, []string{fmt.Sprintf(`registry HKCU\%s value SteamPath: %v`, keyPath, err)}
	}
	// SteamPath is stored with forward slashes, often lowercase; Clean converts it to a Windows path.
	return []string{filepath.Clean(path)}, nil
}
