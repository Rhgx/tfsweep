//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// setUpConsole reports whether errors need a dialog: started without a command (from a file manager or
// a desktop entry) with neither stdout nor stderr on a terminal, so a printed error would go unseen.
func setUpConsole(withCommand bool) (gui bool) {
	return !withCommand && !isTerminal(os.Stdout) && !isTerminal(os.Stderr)
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// errorDialogs are the commands that can show an error on a Linux desktop, in order of preference:
// GNOME's and KDE's dialogs, then a desktop notification.
func errorDialogs(text string) [][]string {
	return [][]string{
		{"zenity", "--error", "--title=TF Sweep", "--no-markup", "--text=" + text},
		{"kdialog", "--title", "TF Sweep", "--error", text},
		{"notify-send", "--urgency=critical", "TF Sweep", text},
	}
}

// showError prints text to stderr, which may reach a log, and shows it with the first dialog command
// that is installed and works.
func showError(text string) {
	fmt.Fprintln(os.Stderr, text)
	for _, args := range errorDialogs(text) {
		if _, err := exec.LookPath(args[0]); err != nil {
			continue
		}
		if exec.Command(args[0], args[1:]...).Run() == nil {
			return
		}
	}
}
