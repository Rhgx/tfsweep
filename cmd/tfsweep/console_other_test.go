//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
)

func TestErrorDialogs(t *testing.T) {
	const text = "tfsweep: steam: Team Fortress 2 not found <b>"
	got := errorDialogs(text)
	for i, want := range []string{"zenity", "kdialog", "notify-send"} {
		if got[i][0] != want {
			t.Errorf("dialog %d is %s, want %s", i, got[i][0], want)
		}
		if !strings.Contains(strings.Join(got[i], " "), text) {
			t.Errorf("%s does not show the text: %q", want, got[i])
		}
	}
}

func TestSetUpConsoleWithCommand(t *testing.T) {
	if setUpConsole(true) {
		t.Error("a command line run asks for dialogs")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if isTerminal(f) {
		t.Error("a file counts as a terminal")
	}
}
