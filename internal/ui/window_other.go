//go:build !windows && !linux

package ui

import "errors"

// showWindow has no app window to show outside Windows and Linux; Run opens the browser instead.
func showWindow(string) error {
	return errors.New("the app window is only available on Windows and Linux")
}

// windowFailed has nothing to add to the printed message here.
func windowFailed(error) {}
