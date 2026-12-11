package ui

import "tfsweep/internal/build"

// The UI is written against Backend so tests can use a fake; the real game must satisfy it.
var _ Backend = (*build.Game)(nil)

func buildStore() Store {
	return Store{
		Load:     build.LoadConfig,
		Save:     build.SaveConfig,
		Defaults: build.DefaultOptions,
	}
}
