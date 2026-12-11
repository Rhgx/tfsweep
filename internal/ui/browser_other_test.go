//go:build !windows

package ui

import (
	"reflect"
	"testing"
)

func TestLaunchers(t *testing.T) {
	const url = "http://127.0.0.1:1/"
	got := launchers(url, "firefox --new-window:  :chromium %s --incognito")
	want := [][]string{
		{"xdg-open", url},
		{"firefox", "--new-window", url},
		{"chromium", url, "--incognito"},
		{"gio", "open", url},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("launchers = %q, want %q", got, want)
	}
	if got := launchers(url, ""); len(got) != 2 {
		t.Errorf("without $BROWSER: %q", got)
	}
}

func TestLaunchReportsFailure(t *testing.T) {
	if err := launch([]string{"false"}); err == nil {
		t.Error("a launcher that exits with an error counts as a success")
	}
	if err := launch([]string{"true"}); err != nil {
		t.Errorf("a launcher that exits cleanly: %v", err)
	}
	if err := launch([]string{"tfsweep-no-such-command"}); err == nil {
		t.Error("a missing launcher counts as a success")
	}
}
