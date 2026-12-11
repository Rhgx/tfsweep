package ui

import (
	"fmt"
	"os/exec"
)

// openBrowser opens url in the default browser without waiting for it.
func openBrowser(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("ui: open browser: %w", err)
	}
	go cmd.Wait() // reap the launcher process; its exit status says nothing about the page
	return nil
}
