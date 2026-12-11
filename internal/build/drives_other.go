//go:build !windows

package build

// fixedDrives returns nothing outside Windows: the home folder roots cover the usual places there.
func fixedDrives() []string { return nil }
